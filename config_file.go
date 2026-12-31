package main

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gitlab.gutocarvalho.net/open/base/goweb/auth"
	"gitlab.gutocarvalho.net/open/base/goweb/confkit"
	"gitlab.gutocarvalho.net/open/base/goweb/feedback"
	"gitlab.gutocarvalho.net/open/base/goweb/metrics"
	"gitlab.gutocarvalho.net/open/base/goweb/release"
)

// centraliza.yaml (decisions 0009, 0010 and 0011): every setting that is not a secret, in one file the
// pipeline writes, named by CENTRALIZA_CONFIG, which the server and the commands require. Each key
// stands for one CENTRALIZA_* variable and goes through the same checks (loadConfigFrom, with the
// sign-in from goweb's auth.FromEnv), but the variable itself is never read: a setting comes only
// from the file, and a former setting variable still in the environment refuses the start
// (strayEnv). Unknown keys are refused, so a secret pasted in the file is refused too; errors
// name the key, never the value.
//
// Only in the environment (envVars): where the process runs and its data (CENTRALIZA_LISTEN,
// which the healthcheck reads; CENTRALIZA_DATA_DIR; CENTRALIZA_DB, where the file's last good copy
// lives; CENTRALIZA_AUTH_DB; CENTRALIZA_CONFIG) and the fixed secrets CENTRALIZA_SECRET and CENTRALIZA_AUTH_KEY. The
// invitations service reads its own section of the same file (invites_service, invites_file.go)
// and its two secrets; the panel accepts that section and ignores it. The other two secrets
// (the sign-in app's client secret, the invitations service's token) keep their variable, and
// the file may name another with a *_env key.
//
// The server reads the file again every 30 s. lang changes at once; the rest is built at start
// and waits for a restart, which the log says. A file that does not load is refused, logged
// with the reason, and the last good one stays (kept in the database, so a restart with a
// broken file still starts on it).

type fileConfig struct {
	BaseURL        *string        `yaml:"base_url"`
	Lang           *string        `yaml:"lang"`
	Family         *string        `yaml:"family"`
	TrustedProxies []string       `yaml:"trusted_proxies"`
	Sonda          []string       `yaml:"sonda"`
	Invites        *fileInvites   `yaml:"invites"`
	SignIn         *fileSignIn    `yaml:"sign_in"`
	Updates        release.Config `yaml:"updates"` // goweb release
	// the panel's /metrics listener (goweb metrics, its decision 0018)
	Metrics metrics.Config `yaml:"metrics"`
	// Feedback: the links to report a problem or ask for a feature (goweb feedback, its decision 0029)
	Feedback feedback.Config `yaml:"feedback"`
	// the invitations service's settings (decision 0011): read by centraliza invites only
	InvitesService *fileInvitesService `yaml:"invites_service"`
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

// fileKey is one key of centraliza.yaml and the variable it stands for. A secret key (*_env) holds
// the name of the variable that holds the value; the others hold the value.
type fileKey struct {
	key, env string
	secret   bool
	live     bool // changes without a restart
}

// fileKeys: every key, in the file's order (config.example.yaml sets them all, TestConfigFile).
var fileKeys = []fileKey{
	{key: "base_url", env: "CENTRALIZA_BASE_URL"},
	{key: "lang", env: "CENTRALIZA_LANG", live: true},
	{key: "family", env: "CENTRALIZA_FAMILY"},
	{key: "trusted_proxies", env: "CENTRALIZA_TRUSTED_PROXIES"},
	{key: "sonda", env: "CENTRALIZA_SONDA"},
	{key: "invites.url", env: "CENTRALIZA_INVITES_URL"},
	{key: "invites.token_env", env: "CENTRALIZA_INVITES_TOKEN", secret: true},
	{key: "sign_in.type", env: "CENTRALIZA_AUTH"},
	{key: "sign_in.providers_file", env: "CENTRALIZA_AUTH_CONFIG"},
	{key: "sign_in.session_ttl", env: "CENTRALIZA_SESSION_TTL"},
	{key: "sign_in.sessions_file", env: "CENTRALIZA_SESSIONS_FILE"},
	{key: "sign_in.global_admins", env: "CENTRALIZA_GLOBAL_ADMINS"},
	{key: "sign_in.roles", env: "CENTRALIZA_ROLES"},
	{key: "sign_in.client_id", env: "CENTRALIZA_CLIENT_ID"},
	{key: "sign_in.client_secret_env", env: "CENTRALIZA_CLIENT_SECRET", secret: true},
	{key: "sign_in.oidc.issuer", env: "CENTRALIZA_OIDC_ISSUER"},
	{key: "sign_in.oidc.scopes", env: "CENTRALIZA_OIDC_SCOPES"},
	{key: "sign_in.oidc.roles_claim", env: "CENTRALIZA_OIDC_ROLES_CLAIM"},
	{key: "sign_in.oidc.org_roles_claim", env: "CENTRALIZA_OIDC_ORG_ROLES_CLAIM"},
	{key: "sign_in.oidc.roles_org", env: "CENTRALIZA_OIDC_ROLES_ORG"},
	{key: "sign_in.oidc.end_session", env: "CENTRALIZA_OIDC_END_SESSION"},
	{key: "sign_in.oidc.prompt", env: "CENTRALIZA_OIDC_PROMPT"},
	{key: "sign_in.mastodon.instance", env: "CENTRALIZA_INSTANCE"},
	{key: "sign_in.local.users_file", env: "CENTRALIZA_USERS_FILE"},
	{key: "sign_in.local.totp_level", env: "CENTRALIZA_TOTP_LEVEL"},
	{key: "updates.check", env: "CENTRALIZA_UPDATES_CHECK"},
	{key: "metrics.listen", env: "CENTRALIZA_METRICS_LISTEN"},
	{key: "feedback.show", env: "CENTRALIZA_FEEDBACK_SHOW"},
	{key: "feedback.url", env: "CENTRALIZA_FEEDBACK_URL"},
	{key: "feedback.help", env: "CENTRALIZA_FEEDBACK_HELP"},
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
	vals  map[string]string // CENTRALIZA_LANG → "en"
	alias map[string]string // CENTRALIZA_CLIENT_SECRET → CENTRAL_CLIENT_SECRET
}

func (f fileSettings) has(env string) bool {
	_, v := f.vals[env]
	_, a := f.alias[env]
	return v || a
}

// envVars are the variables, other than the secrets (fileKeys' secret ones), the settings are
// built with straight from the environment: none of them is a key of the file.
var envVars = []string{"CENTRALIZA_LISTEN", "CENTRALIZA_DATA_DIR", "CENTRALIZA_DB", authDBEnv, "CENTRALIZA_SECRET", "CENTRALIZA_AUTH_KEY"}

// over is the getenv loadConfigFrom and goweb's sign-in read through: the file's values for the
// settings (unset when the file leaves them out, whatever the environment holds), each secret
// from the variable the file names or its own, envVars from the environment, "" for any other
// CENTRALIZA_* name (a variable goweb may read some day is never taken from the environment by
// accident), and the environment for names outside CENTRALIZA_*: the secrets goweb's providers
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
		if slices.Contains(envVars, k) || !strings.HasPrefix(k, envPrefix) && !strings.HasPrefix(k, oldPrefix) {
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
	return fmt.Errorf("settings come only from centraliza.yaml since 0.14.0 (decision 0010): move %s to the file and remove them from the environment",
		strings.Join(left, ", "))
}

// configPath is CENTRALIZA_CONFIG, which the server, the commands and the invitations service
// require, after checkEnv: an environment still on the old names hears about them first, not
// that CENTRALIZA_CONFIG is missing.
func configPath() (string, error) {
	if err := checkEnv(os.Getenv); err != nil {
		return "", err
	}
	path := strings.TrimSpace(os.Getenv("CENTRALIZA_CONFIG"))
	if path == "" {
		return "", errors.New("CENTRALIZA_CONFIG is not set: every setting that is not a secret is in centraliza.yaml (see config.example.yaml); " +
			"the environment holds only CENTRALIZA_LISTEN, CENTRALIZA_DATA_DIR, CENTRALIZA_DB, CENTRALIZA_AUTH_DB, CENTRALIZA_CONFIG and the secrets")
	}
	return path, nil
}

// envPrefix is the platform's variables' prefix since 1.0; oldPrefix the one up to 0.14
// (decision 0011).
const (
	envPrefix = "CENTRALIZA_"
	oldPrefix = "VIGIA_ONE_"
)

// renamedEnv are the variables up to 0.14 that hold a place or a secret: 1.0 reads them as
// CENTRALIZA_<the same suffix>.
var renamedEnv = []string{"LISTEN", "DATA_DIR", "DB", "CONFIG", "SECRET", "AUTH_KEY", "CLIENT_SECRET", "INVITES_TOKEN", "INVITES_CENTRAL_TOKEN"}

// checkEnv refuses, before anything opens, an environment that still sets a name 1.0 does not
// read: one of 0.14's VIGIA_ONE_* (decision 0011), a former setting variable of the panel
// (strayEnv) or of the invitations service (invitesEnv). Every one is named at once, with what
// to do, never with its value.
func checkEnv(getenv func(string) string) error {
	var errs []string
	set := func(k string) bool { return strings.TrimSpace(getenv(k)) != "" }
	for _, s := range renamedEnv {
		if set(oldPrefix + s) {
			errs = append(errs, oldPrefix+s+" is no longer read: rename it to "+envPrefix+s)
		}
	}
	for _, k := range fileKeys {
		s := strings.TrimPrefix(k.env, envPrefix)
		if set(oldPrefix+s) && !slices.Contains(renamedEnv, s) {
			errs = append(errs, oldPrefix+s+" is no longer read: set "+k.key+" in centraliza.yaml")
		}
	}
	for _, k := range invitesKeys {
		if set(oldPrefix + k.env) {
			errs = append(errs, oldPrefix+k.env+" is no longer read: set invites_service."+k.key+" in centraliza.yaml")
		}
		if set(envPrefix + k.env) {
			errs = append(errs, envPrefix+k.env+" is not read: set invites_service."+k.key+" in centraliza.yaml")
		}
	}
	if err := strayEnv(getenv); err != nil {
		errs = append(errs, err.Error())
	}
	if len(errs) == 0 {
		return nil
	}
	return errors.New("the environment holds names centraliza 1.0 does not read (decisions 0010, 0011); fix them and start again: " + strings.Join(errs, "; "))
}

// parseConfigFile decodes centraliza.yaml (strict) and checks its shape: empty values, list entries,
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
		// a key reads its own variable or one outside vigia's: never another CENTRALIZA_* (the
		// DSN, CENTRALIZA_SECRET, CENTRALIZA_AUTH_KEY, the invitations service's central token or
		// another key's secret would go where this one's goes: to the central, or to the
		// invitations service)
		if strings.HasPrefix(*v, oldPrefix) {
			errs = append(errs, fmt.Errorf("%s: %s is a name centraliza no longer reads (decision 0011): name %s or a variable outside CENTRALIZA_*, and rename the variable", k.key, *v, env))
			return
		}
		if *v != env && strings.HasPrefix(*v, "CENTRALIZA_") {
			errs = append(errs, fmt.Errorf("%s: %s is vigia's own variable for something else; name %s or a variable outside CENTRALIZA_*", k.key, *v, env))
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
	str("CENTRALIZA_BASE_URL", fc.BaseURL)
	str("CENTRALIZA_LANG", fc.Lang)
	str("CENTRALIZA_FAMILY", fc.Family)
	lst("CENTRALIZA_TRUSTED_PROXIES", ",", fc.TrustedProxies, true)
	for i, p := range fc.TrustedProxies { // goweb's error quotes the entry; say which one instead
		if _, err := auth.ParseProxies(p); err != nil {
			fail("CENTRALIZA_TRUSTED_PROXIES", fmt.Sprintf("entry %d: an address or a CIDR range", i+1))
			break
		}
	}
	lst("CENTRALIZA_SONDA", ",", fc.Sonda, true)
	for i, l := range fc.Sonda {
		if _, err := parseSonda(l); err != nil {
			fail("CENTRALIZA_SONDA", fmt.Sprintf("entry %d: organization=https://address", i+1))
			break
		}
	}
	if v := fc.Updates; v.Check != nil {
		f.vals["CENTRALIZA_UPDATES_CHECK"] = map[bool]string{true: "on", false: "off"}[*v.Check]
	}
	if fc.Metrics.Listen != "" {
		f.vals["CENTRALIZA_METRICS_LISTEN"] = fc.Metrics.Listen
	}
	if v := fc.Feedback.Show; v != nil {
		f.vals["CENTRALIZA_FEEDBACK_SHOW"] = strconv.FormatBool(*v)
	}
	if v := fc.Feedback.URL; v != "" {
		f.vals["CENTRALIZA_FEEDBACK_URL"] = v
	}
	if v := fc.Feedback.Help; v != "" {
		f.vals["CENTRALIZA_FEEDBACK_HELP"] = v
	}
	if err := fc.Feedback.Check(); err != nil {
		fail("CENTRALIZA_FEEDBACK_URL", err.Error())
	}
	if v := fc.Invites; v != nil {
		str("CENTRALIZA_INVITES_URL", v.URL)
		secret("CENTRALIZA_INVITES_TOKEN", v.TokenEnv)
	}
	if a := fc.SignIn; a != nil {
		str("CENTRALIZA_AUTH", a.Type)
		str("CENTRALIZA_AUTH_CONFIG", a.ProvidersFile)
		str("CENTRALIZA_SESSION_TTL", a.SessionTTL)
		str("CENTRALIZA_SESSIONS_FILE", a.SessionsFile)
		lst("CENTRALIZA_GLOBAL_ADMINS", ",", a.GlobalAdmins, true)
		lst("CENTRALIZA_ROLES", ",", a.Roles, true)
		for i, r := range a.Roles { // goweb's error names the role; say which entry instead
			if _, err := auth.ParseRoles(r); err != nil {
				fail("CENTRALIZA_ROLES", fmt.Sprintf("entry %d: a role as Name or Name=admin|editor|viewer", i+1))
				break
			}
		}
		str("CENTRALIZA_CLIENT_ID", a.ClientID)
		secret("CENTRALIZA_CLIENT_SECRET", a.ClientSecretEnv)
		if o := a.OIDC; o != nil {
			str("CENTRALIZA_OIDC_ISSUER", o.Issuer)
			lst("CENTRALIZA_OIDC_SCOPES", " ", o.Scopes, false)
			str("CENTRALIZA_OIDC_ROLES_CLAIM", o.RolesClaim)
			str("CENTRALIZA_OIDC_ORG_ROLES_CLAIM", o.OrgRolesClaim)
			str("CENTRALIZA_OIDC_ROLES_ORG", o.RolesOrg)
			if o.EndSession != nil {
				// goweb reads "on"; "off" says false was written, not left out
				f.vals["CENTRALIZA_OIDC_END_SESSION"] = map[bool]string{true: "on", false: "off"}[*o.EndSession]
			}
			str("CENTRALIZA_OIDC_PROMPT", o.Prompt)
		}
		if m := a.Mastodon; m != nil {
			str("CENTRALIZA_INSTANCE", m.Instance)
		}
		if l := a.Local; l != nil {
			str("CENTRALIZA_USERS_FILE", l.UsersFile)
			str("CENTRALIZA_TOTP_LEVEL", l.TOTPLevel)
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
	varName = regexp.MustCompile(`\bCENTRALIZA_[A-Z0-9_]+\b`)
	// a quoted value in an error ("got %q"): never echoed on the file path, it could be a secret
	// pasted under the wrong key
	quotedValue = regexp.MustCompile(`"(?:[^"\\]|\\.)*"`)
)

// fileError says loadConfigFrom's error in the file's words ("CENTRALIZA_LANG must be pt or en" →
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

// configFile is centraliza.yaml while the server runs: the reloader, and what the process started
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

// openConfigFile reads centraliza.yaml with its last good copy in the platform's database (confkit's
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
		return nil, fmt.Errorf("CENTRALIZA_CONFIG %s: %v", path, err)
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

// applyConfig takes a new centraliza.yaml while running: lang at once, the rest named in the log as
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

// envDB is the database the environment names (CENTRALIZA_DB, or the SQLite file in
// CENTRALIZA_DATA_DIR): it opens before the file, as the file's last good copy lives there.
// loadConfigFrom computes the same, since neither variable is a key of the file.
func envDB() string {
	return env("CENTRALIZA_DB", filepath.Join(env("CENTRALIZA_DATA_DIR", "data"), "vigia-one.db"))
}

// startConfig reads the server's settings and opens its database: CENTRALIZA_CONFIG and a clean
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
		return cfg, nil, nil, fmt.Errorf("CENTRALIZA_CONFIG %s: %v", path, err)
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
		return cfg, nil, nil, nil, fmt.Errorf("CENTRALIZA_CONFIG %s: %v", path, err)
	}
	return cfg, f.over(os.Getenv), func(err error) error { return fileError(err, f) }, st, nil
}
