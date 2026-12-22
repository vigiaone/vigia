package main

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gitlab.gutocarvalho.net/open/base/goweb/auth"
	"gitlab.gutocarvalho.net/open/base/goweb/confkit"
)

// vigia.yaml (decisions 0009 and 0010): every setting that is not a secret, in one file the
// pipeline writes, named by VIGIA_ONE_CONFIG, which the server and the commands require. Each key
// stands for one VIGIA_ONE_* variable and goes through the same checks (loadConfigFrom, with the
// sign-in from goweb's auth.FromEnv), but the variable itself is never read: a setting comes only
// from the file, and a former setting variable still in the environment refuses the start
// (strayEnv). Unknown keys are refused, so a secret pasted in the file is refused too; errors
// name the key, never the value.
//
// Only in the environment (envVars): where the process runs and its data (VIGIA_ONE_LISTEN,
// which the healthcheck reads; VIGIA_ONE_DATA_DIR; VIGIA_ONE_DB, where the file's last good copy
// lives; VIGIA_ONE_CONFIG), the fixed secrets VIGIA_ONE_SECRET and VIGIA_ONE_AUTH_KEY, and the
// invitations service's own settings (vigia-one invites reads no file). The other two secrets
// (the sign-in app's client secret, the invitations service's token) keep their variable, and
// the file may name another with a *_env key.
//
// The server reads the file again every 30 s. lang changes at once; the rest is built at start
// and waits for a restart, which the log says. A file that does not load is refused, logged
// with the reason, and the last good one stays (kept in the database, so a restart with a
// broken file still starts on it).

type fileConfig struct {
	BaseURL        *string      `yaml:"base_url"`
	Lang           *string      `yaml:"lang"`
	Family         *string      `yaml:"family"`
	TrustedProxies []string     `yaml:"trusted_proxies"`
	Invites        *fileInvites `yaml:"invites"`
	SignIn         *fileSignIn  `yaml:"sign_in"`
}

type fileInvites struct {
	URL      *string `yaml:"url"`
	TokenEnv *string `yaml:"token_env"`
}

type fileSignIn struct {
	Type            *string  `yaml:"type"`
	ProvidersFile   *string  `yaml:"providers_file"`
	SessionTTL      *string  `yaml:"session_ttl"`
	SessionsFile    *string  `yaml:"sessions_file"`
	GlobalAdmins    []string `yaml:"global_admins"`
	Roles           []string `yaml:"roles"`
	ClientID        *string  `yaml:"client_id"`
	ClientSecretEnv *string  `yaml:"client_secret_env"`
	OIDC            *struct {
		Issuer        *string  `yaml:"issuer"`
		Scopes        []string `yaml:"scopes"`
		RolesClaim    *string  `yaml:"roles_claim"`
		OrgRolesClaim *string  `yaml:"org_roles_claim"`
		RolesOrg      *string  `yaml:"roles_org"`
		EndSession    *bool    `yaml:"end_session"`
		Prompt        *string  `yaml:"prompt"`
	} `yaml:"oidc"`
	Mastodon *struct {
		Instance *string `yaml:"instance"`
	} `yaml:"mastodon"`
	Local *struct {
		UsersFile *string `yaml:"users_file"`
		TOTPLevel *string `yaml:"totp_level"`
	} `yaml:"local"`
}

// fileKey is one key of vigia.yaml and the variable it stands for. A secret key (*_env) holds
// the name of the variable that holds the value; the others hold the value.
type fileKey struct {
	key, env string
	secret   bool
	live     bool // changes without a restart
}

// fileKeys: every key, in the file's order (config.example.yaml sets them all, TestConfigFile).
var fileKeys = []fileKey{
	{key: "base_url", env: "VIGIA_ONE_BASE_URL"},
	{key: "lang", env: "VIGIA_ONE_LANG", live: true},
	{key: "family", env: "VIGIA_ONE_FAMILY"},
	{key: "trusted_proxies", env: "VIGIA_ONE_TRUSTED_PROXIES"},
	{key: "invites.url", env: "VIGIA_ONE_INVITES_URL"},
	{key: "invites.token_env", env: "VIGIA_ONE_INVITES_TOKEN", secret: true},
	{key: "sign_in.type", env: "VIGIA_ONE_AUTH"},
	{key: "sign_in.providers_file", env: "VIGIA_ONE_AUTH_CONFIG"},
	{key: "sign_in.session_ttl", env: "VIGIA_ONE_SESSION_TTL"},
	{key: "sign_in.sessions_file", env: "VIGIA_ONE_SESSIONS_FILE"},
	{key: "sign_in.global_admins", env: "VIGIA_ONE_GLOBAL_ADMINS"},
	{key: "sign_in.roles", env: "VIGIA_ONE_ROLES"},
	{key: "sign_in.client_id", env: "VIGIA_ONE_CLIENT_ID"},
	{key: "sign_in.client_secret_env", env: "VIGIA_ONE_CLIENT_SECRET", secret: true},
	{key: "sign_in.oidc.issuer", env: "VIGIA_ONE_OIDC_ISSUER"},
	{key: "sign_in.oidc.scopes", env: "VIGIA_ONE_OIDC_SCOPES"},
	{key: "sign_in.oidc.roles_claim", env: "VIGIA_ONE_OIDC_ROLES_CLAIM"},
	{key: "sign_in.oidc.org_roles_claim", env: "VIGIA_ONE_OIDC_ORG_ROLES_CLAIM"},
	{key: "sign_in.oidc.roles_org", env: "VIGIA_ONE_OIDC_ROLES_ORG"},
	{key: "sign_in.oidc.end_session", env: "VIGIA_ONE_OIDC_END_SESSION"},
	{key: "sign_in.oidc.prompt", env: "VIGIA_ONE_OIDC_PROMPT"},
	{key: "sign_in.mastodon.instance", env: "VIGIA_ONE_INSTANCE"},
	{key: "sign_in.local.users_file", env: "VIGIA_ONE_USERS_FILE"},
	{key: "sign_in.local.totp_level", env: "VIGIA_ONE_TOTP_LEVEL"},
}

func keyOf(env string) (fileKey, bool) {
	for _, k := range fileKeys {
		if k.env == env {
			return k, true
		}
	}
	return fileKey{}, false
}

// fileSettings is what the file sets: values by variable name, and for secrets the name of the
// variable that holds them (alias). No secret value is ever held here.
type fileSettings struct {
	vals  map[string]string // VIGIA_ONE_LANG → "en"
	alias map[string]string // VIGIA_ONE_CLIENT_SECRET → CENTRAL_CLIENT_SECRET
}

func (f fileSettings) has(env string) bool {
	_, v := f.vals[env]
	_, a := f.alias[env]
	return v || a
}

// envVars are the variables, other than the secrets (fileKeys' secret ones), the settings are
// built with straight from the environment: none of them is a key of the file.
var envVars = []string{"VIGIA_ONE_LISTEN", "VIGIA_ONE_DATA_DIR", "VIGIA_ONE_DB", "VIGIA_ONE_SECRET", "VIGIA_ONE_AUTH_KEY"}

// over is the getenv loadConfigFrom and goweb's sign-in read through: the file's values for the
// settings (unset when the file leaves them out, whatever the environment holds), each secret
// from the variable the file names or its own, envVars from the environment, "" for any other
// VIGIA_ONE_* name (a variable goweb may read some day is never taken from the environment by
// accident), and the environment for names outside VIGIA_ONE_*: the secrets goweb's providers
// file (sign_in.providers_file) names with its own client_id_env and client_secret_env.
func (f fileSettings) over(getenv func(string) string) func(string) string {
	return func(k string) string {
		if fk, ok := keyOf(k); ok {
			if !fk.secret {
				return f.vals[k]
			}
			if n, ok := f.alias[k]; ok {
				return getenv(n)
			}
			return getenv(k)
		}
		if slices.Contains(envVars, k) || !strings.HasPrefix(k, "VIGIA_ONE_") {
			return getenv(k)
		}
		return ""
	}
}

// keys are the file keys it sets, in the file's order.
func (f fileSettings) keys() []string {
	var out []string
	for _, k := range fileKeys {
		if f.has(k.env) {
			out = append(out, k.key)
		}
	}
	return out
}

// strayEnv refuses an environment that still sets a former setting variable (0.13 read them
// under the file): one that is ignored would leave the operator believing it counts. The error
// names each variable and its key, never a value. Checked before anything opens, so a refusal
// never falls back to the last good copy.
func strayEnv(getenv func(string) string) error {
	var left []string
	for _, k := range fileKeys {
		if !k.secret && strings.TrimSpace(getenv(k.env)) != "" {
			left = append(left, k.env+" (key "+k.key+")")
		}
	}
	if len(left) == 0 {
		return nil
	}
	return fmt.Errorf("settings come only from vigia.yaml since 0.14.0 (decision 0010): move %s to the file and remove them from the environment",
		strings.Join(left, ", "))
}

// configPath is VIGIA_ONE_CONFIG, which the server and the commands require, after strayEnv.
func configPath() (string, error) {
	path := strings.TrimSpace(os.Getenv("VIGIA_ONE_CONFIG"))
	if path == "" {
		return "", errors.New("VIGIA_ONE_CONFIG is not set: since 0.14.0 every setting that is not a secret is in vigia.yaml (see config.example.yaml); " +
			"the environment holds only VIGIA_ONE_LISTEN, VIGIA_ONE_DATA_DIR, VIGIA_ONE_DB, VIGIA_ONE_CONFIG and the secrets")
	}
	return path, strayEnv(os.Getenv)
}

// parseConfigFile decodes vigia.yaml (strict) and checks its shape: empty values, list entries,
// variable names. The values are checked with the environment by check.
func parseConfigFile(data []byte) (fileSettings, error) {
	var fc fileConfig
	if err := confkit.Decode(data, &fc); err != nil {
		return fileSettings{}, err
	}
	f := fileSettings{vals: map[string]string{}, alias: map[string]string{}}
	var errs []error
	fail := func(env, why string) {
		k, _ := keyOf(env)
		errs = append(errs, fmt.Errorf("%s: %s", k.key, why))
	}
	str := func(env string, v *string) {
		if v == nil {
			return
		}
		if strings.TrimSpace(*v) == "" {
			fail(env, "empty (leave the key out instead)")
			return
		}
		f.vals[env] = strings.TrimSpace(*v)
	}
	// a list: one entry each, none empty or holding the variable's separator (sep; a space
	// for the scopes). mayBeEmpty: [] turns the setting off.
	lst := func(env, sep string, v []string, mayBeEmpty bool) {
		if v == nil {
			return
		}
		if len(v) == 0 && !mayBeEmpty {
			fail(env, "empty (leave the key out for the default)")
			return
		}
		for _, e := range v {
			if strings.TrimSpace(e) == "" || strings.Contains(e, ",") || sep == " " && strings.ContainsAny(e, " \t\r\n") {
				fail(env, "one entry per item, none empty, without the separator ("+map[string]string{",": "comma", " ": "space"}[sep]+")")
				return
			}
		}
		f.vals[env] = strings.Join(v, sep)
	}
	secret := func(env string, v *string) {
		if v == nil {
			return
		}
		k, _ := keyOf(env)
		if err := confkit.CheckEnvName(k.key, *v); err != nil {
			errs = append(errs, err)
			return
		}
		if *v == "" {
			fail(env, "empty (leave the key out to read "+env+")")
			return
		}
		// a key reads its own variable or one outside vigia's: never another VIGIA_ONE_* (the
		// DSN, VIGIA_ONE_SECRET, VIGIA_ONE_AUTH_KEY, the invitations service's central token or
		// another key's secret would go where this one's goes: to the central, or to the
		// invitations service)
		if *v != env && strings.HasPrefix(*v, "VIGIA_ONE_") {
			errs = append(errs, fmt.Errorf("%s: %s is vigia's own variable for something else; name %s or a variable outside VIGIA_ONE_*", k.key, *v, env))
			return
		}
		for other, name := range f.alias {
			if name == *v {
				o, _ := keyOf(other)
				errs = append(errs, fmt.Errorf("%s: %s is already named by %s; each secret needs its own variable", k.key, *v, o.key))
				return
			}
		}
		f.alias[env] = *v
	}
	str("VIGIA_ONE_BASE_URL", fc.BaseURL)
	str("VIGIA_ONE_LANG", fc.Lang)
	str("VIGIA_ONE_FAMILY", fc.Family)
	lst("VIGIA_ONE_TRUSTED_PROXIES", ",", fc.TrustedProxies, true)
	for i, p := range fc.TrustedProxies { // goweb's error quotes the entry; say which one instead
		if _, err := auth.ParseProxies(p); err != nil {
			fail("VIGIA_ONE_TRUSTED_PROXIES", fmt.Sprintf("entry %d: an address or a CIDR range", i+1))
			break
		}
	}
	if v := fc.Invites; v != nil {
		str("VIGIA_ONE_INVITES_URL", v.URL)
		secret("VIGIA_ONE_INVITES_TOKEN", v.TokenEnv)
	}
	if a := fc.SignIn; a != nil {
		str("VIGIA_ONE_AUTH", a.Type)
		str("VIGIA_ONE_AUTH_CONFIG", a.ProvidersFile)
		str("VIGIA_ONE_SESSION_TTL", a.SessionTTL)
		str("VIGIA_ONE_SESSIONS_FILE", a.SessionsFile)
		lst("VIGIA_ONE_GLOBAL_ADMINS", ",", a.GlobalAdmins, true)
		lst("VIGIA_ONE_ROLES", ",", a.Roles, true)
		for i, r := range a.Roles { // goweb's error names the role; say which entry instead
			if _, err := auth.ParseRoles(r); err != nil {
				fail("VIGIA_ONE_ROLES", fmt.Sprintf("entry %d: a role as Name or Name=admin|editor|viewer", i+1))
				break
			}
		}
		str("VIGIA_ONE_CLIENT_ID", a.ClientID)
		secret("VIGIA_ONE_CLIENT_SECRET", a.ClientSecretEnv)
		if o := a.OIDC; o != nil {
			str("VIGIA_ONE_OIDC_ISSUER", o.Issuer)
			lst("VIGIA_ONE_OIDC_SCOPES", " ", o.Scopes, false)
			str("VIGIA_ONE_OIDC_ROLES_CLAIM", o.RolesClaim)
			str("VIGIA_ONE_OIDC_ORG_ROLES_CLAIM", o.OrgRolesClaim)
			str("VIGIA_ONE_OIDC_ROLES_ORG", o.RolesOrg)
			if o.EndSession != nil {
				// goweb reads "on"; "off" says false was written, not left out
				f.vals["VIGIA_ONE_OIDC_END_SESSION"] = map[bool]string{true: "on", false: "off"}[*o.EndSession]
			}
			str("VIGIA_ONE_OIDC_PROMPT", o.Prompt)
		}
		if m := a.Mastodon; m != nil {
			str("VIGIA_ONE_INSTANCE", m.Instance)
		}
		if l := a.Local; l != nil {
			str("VIGIA_ONE_USERS_FILE", l.UsersFile)
			str("VIGIA_ONE_TOTP_LEVEL", l.TOTPLevel)
		}
	}
	if len(errs) > 0 {
		return fileSettings{}, errs[0]
	}
	return f, nil
}

// check runs loadConfigFrom on the file over getenv: every check the variables go through, and
// each variable a *_env key names must be set. The config it returns is the one to run on.
func (f fileSettings) check(getenv func(string) string, withAuth bool) (config, error) {
	for _, k := range fileKeys {
		if n, ok := f.alias[k.env]; ok {
			if _, err := confkit.Env(k.key, n, getenv); err != nil {
				return config{}, err // names the variable, never a value
			}
		}
	}
	c, err := loadConfigFrom(f.over(getenv), withAuth)
	if err != nil {
		return c, fileError(err, f)
	}
	return c, nil
}

var (
	varName = regexp.MustCompile(`\bVIGIA_ONE_[A-Z0-9_]+\b`)
	// a quoted value in an error ("got %q"): never echoed on the file path, it could be a secret
	// pasted under the wrong key
	quotedValue = regexp.MustCompile(`"(?:[^"\\]|\\.)*"`)
)

// fileError says loadConfigFrom's error in the file's words ("VIGIA_ONE_LANG must be pt or en" →
// "lang must be pt or en"), without the value: every setting by its key, since its variable is
// not read; a secret by its key when the file names its variable, else by its own variable.
func fileError(err error, f fileSettings) error {
	msg := varName.ReplaceAllStringFunc(err.Error(), func(v string) string {
		if k, ok := keyOf(v); ok && (!k.secret || f.has(v)) {
			return k.key
		}
		return v
	})
	return errors.New(quotedValue.ReplaceAllString(msg, "a value"))
}

// configFile is vigia.yaml while the server runs: the reloader, and what the process started
// with (the keys that differ from it, outside the live ones, wait for a restart).
type configFile struct {
	rl      *confkit.Reloader[fileSettings]
	started fileSettings

	mu      sync.Mutex
	pending []string
}

// configEvery is how often the file is read again; configSettle is confkit's wait before reading
// a changed file a second time (0: its default, 1 s; the tests turn it off).
var (
	configEvery  = 30 * time.Second
	configSettle time.Duration
)

// loadOnly is the database's last good copy for the commands: they read it, never write it. A
// command checks the file without the sign-in, so a copy it saved could be one the server
// refuses at its next start.
type loadOnly struct{ confkit.LastGood }

func (loadOnly) SaveLastGood([]byte) error { return nil }

// openConfigFile reads vigia.yaml with its last good copy in the platform's database (confkit's
// table): a start on a broken file starts on that copy, and says so. A file is accepted only
// when it passes every check together with the environment: the server's, sign-in included
// (server true); a command's, without it, and then the copy is only read.
func openConfigFile(path string, st *store, server bool) (*configFile, error) {
	parse := func(b []byte) (fileSettings, error) {
		f, err := parseConfigFile(b)
		if err != nil {
			return f, err
		}
		_, err = f.check(os.Getenv, server)
		return f, err
	}
	var lg confkit.LastGood = confkit.DBLastGood{DB: st.db}
	if !server {
		lg = loadOnly{lg}
	}
	rl, err := confkit.NewReloader(path, confkit.Options{LastGood: lg, Settle: configSettle}, parse)
	if err != nil {
		return nil, fmt.Errorf("VIGIA_ONE_CONFIG %s: %v", path, err)
	}
	f, _ := rl.Current()
	return &configFile{rl: rl, started: f}, nil
}

func (c *configFile) settings() fileSettings {
	f, _ := c.rl.Current()
	return f
}

// changed records a new file and returns the keys, outside the live ones, that differ from what
// the process started with.
func (c *configFile) changed(f fileSettings) []string {
	var out []string
	for _, k := range fileKeys {
		if k.live {
			continue
		}
		a, inA := c.started.vals[k.env]
		b, inB := f.vals[k.env]
		x, inX := c.started.alias[k.env]
		y, inY := f.alias[k.env]
		if a != b || inA != inB || x != y || inX != inY {
			out = append(out, k.key)
		}
	}
	c.mu.Lock()
	c.pending = out
	c.mu.Unlock()
	return out
}

// liveLang is the language in force when the browser asks for neither pt nor en: the start's
// until a new file changes it.
func (s *server) liveLang() string {
	if l := s.lang.Load(); l != nil {
		return *l
	}
	return s.cfg.lang
}

type liveString = atomic.Pointer[string]

// applyConfig takes a new vigia.yaml while running: lang at once, the rest named in the log as
// waiting for a restart. The reloader only hands over a file that passed check.
func (s *server) applyConfig(cf *configFile, f fileSettings) {
	c, err := f.check(os.Getenv, true)
	if err != nil { // the environment changed under the process: never, but say so
		log.Printf("config: new file not applied: %v", err)
		return
	}
	lang := c.lang
	s.lang.Store(&lang)
	_, st := cf.rl.Current()
	msg := fmt.Sprintf("config: %s (%s) applied: lang %s", st.Path, st.Digest, c.lang)
	if p := cf.changed(f); len(p) > 0 {
		msg += "; restart to apply " + strings.Join(p, ", ")
	}
	log.Print(msg)
}

// envDB is the database the environment names (VIGIA_ONE_DB, or the SQLite file in
// VIGIA_ONE_DATA_DIR): it opens before the file, as the file's last good copy lives there.
// loadConfigFrom computes the same, since neither variable is a key of the file.
func envDB() string {
	return env("VIGIA_ONE_DB", filepath.Join(env("VIGIA_ONE_DATA_DIR", "data"), "vigia-one.db"))
}

// startConfig reads the server's settings and opens its database: VIGIA_ONE_CONFIG and a clean
// environment first, then the database, then the file (decision 0010).
func startConfig() (config, *store, *configFile, error) {
	path, err := configPath()
	if err != nil {
		return config{}, nil, nil, err
	}
	st, err := openStore(envDB())
	if err != nil {
		return config{}, nil, nil, err
	}
	cf, err := openConfigFile(path, st, true)
	if err != nil {
		st.Close()
		return config{}, nil, nil, err
	}
	f := cf.settings()
	cfg, err := f.check(os.Getenv, true)
	if err != nil { // the reloader accepted it a moment ago: only a racing environment gets here
		st.Close()
		return cfg, nil, nil, fmt.Errorf("VIGIA_ONE_CONFIG %s: %v", path, err)
	}
	if _, status := cf.rl.Current(); status.FromLastGood {
		log.Printf("config: %s refused (%v): running on the last good copy", path, status.Err)
	} else {
		log.Printf("config: %s (%s), sets %s", path, status.Digest, strings.Join(f.keys(), ", "))
	}
	return cfg, st, cf, nil
}

// commandConfig is startConfig for the commands: the same file, the same environment rules, so
// they act on the server's data with the server's settings; get is the server's view of the
// settings (the user command builds the sign-in from it, as the server does: authConfig), and
// words says an error from it in the file's words, without a value (fileError).
func commandConfig() (cfg config, get func(string) string, words func(error) error, st *store, err error) {
	path, err := configPath()
	if err != nil {
		return cfg, nil, nil, nil, err
	}
	if st, err = openStore(envDB()); err != nil {
		return cfg, nil, nil, nil, err
	}
	cf, err := openConfigFile(path, st, false)
	if err != nil {
		st.Close()
		return cfg, nil, nil, nil, err
	}
	if _, status := cf.rl.Current(); status.FromLastGood {
		fmt.Fprintf(os.Stderr, "config: %s refused (%v): using the last good copy\n", path, status.Err)
	}
	f := cf.settings()
	if cfg, err = f.check(os.Getenv, false); err != nil {
		st.Close()
		return cfg, nil, nil, nil, fmt.Errorf("VIGIA_ONE_CONFIG %s: %v", path, err)
	}
	return cfg, f.over(os.Getenv), func(err error) error { return fileError(err, f) }, st, nil
}
