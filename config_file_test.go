package main

import (
	"bytes"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"gitlab.gutocarvalho.net/open/base/goweb/auth"
	"gitlab.gutocarvalho.net/open/base/goweb/confkit"
)

// fullEnv is a complete 0.12 environment, every setting a variable: what app.vigia.one ran on
// (OIDC at the central, roles per organization, the invitations service). 0.14 refuses it
// (strayEnv); its settings are the file's (settingsOf), its secrets the environment's.
var fullEnv = map[string]string{
	"CENTRALIZA_LISTEN": ":8080", "CENTRALIZA_DATA_DIR": "/data", "CENTRALIZA_DB": "postgres://vigia_one:pw@pg:5432/vigia_one",
	"CENTRALIZA_SECRET": strings.Repeat("s", 64), "CENTRALIZA_CLIENT_SECRET": "client-secret-value",
	"CENTRALIZA_INVITES_TOKEN": strings.Repeat("i", 64),
	// the settings centraliza.yaml can hold
	"CENTRALIZA_LANG": "pt", "CENTRALIZA_FAMILY": "gcn", "CENTRALIZA_BASE_URL": "https://app.example.org",
	"CENTRALIZA_TRUSTED_PROXIES": "172.30.0.0/24,10.0.0.1",
	"CENTRALIZA_SONDA":           "gcn=https://sonda.example.org/gcn/",
	"CENTRALIZA_INVITES_URL":     "http://vigia-one-invites:8080",
	"CENTRALIZA_AUTH":            "oidc", "CENTRALIZA_OIDC_ISSUER": "https://id.example.org", "CENTRALIZA_CLIENT_ID": "1234567890",
	"CENTRALIZA_OIDC_ORG_ROLES_CLAIM": "urn:zitadel:iam:org:project:42:roles", "CENTRALIZA_OIDC_SCOPES": "openid profile email",
	"CENTRALIZA_OIDC_END_SESSION": "on", "CENTRALIZA_OIDC_PROMPT": "login", "CENTRALIZA_GLOBAL_ADMINS": "oidc:404542406046819331",
	"CENTRALIZA_SESSION_TTL": "8h", "CENTRALIZA_SESSIONS_FILE": "/data/ended.json",
}

// sameFileYAML is fullEnv's settings as centraliza.yaml.
const sameFileYAML = `
base_url: https://app.example.org
lang: pt
family: gcn
trusted_proxies: [172.30.0.0/24, 10.0.0.1]
sonda: ["gcn=https://sonda.example.org/gcn/"]
invites:
  url: http://vigia-one-invites:8080
sign_in:
  type: oidc
  session_ttl: 8h
  sessions_file: /data/ended.json
  global_admins: ["oidc:404542406046819331"]
  client_id: "1234567890"
  oidc:
    issuer: https://id.example.org
    scopes: [openid, profile, email]
    org_roles_claim: urn:zitadel:iam:org:project:42:roles
    end_session: true
    prompt: login
`

// localEnv and sameLocalYAML: the other shape of sign-in, local accounts (the stack, tests).
var localEnv = map[string]string{
	"CENTRALIZA_DATA_DIR": "/data", "CENTRALIZA_SECRET": strings.Repeat("s", 64), "CENTRALIZA_AUTH_KEY": strings.Repeat("k", 64),
	"CENTRALIZA_BASE_URL": "https://vigia.localhost", "CENTRALIZA_AUTH": "local", "CENTRALIZA_TOTP_LEVEL": "editor",
	"CENTRALIZA_USERS_FILE": "/data/people.json", "CENTRALIZA_TRUSTED_PROXIES": "127.0.0.1", "CENTRALIZA_LANG": "en",
}

const sameLocalYAML = `
base_url: https://vigia.localhost
lang: en
trusted_proxies: [127.0.0.1]
sign_in:
  type: local
  local: {users_file: /data/people.json, totp_level: editor}
`

func mapEnv(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

// settingsOf is env's settings only: what goes in the file.
func settingsOf(env map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range env {
		if fk, ok := keyOf(k); ok && !fk.secret {
			out[k] = v
		}
	}
	return out
}

// secretsOnly is env without the settings the file can hold.
func secretsOnly(env map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range env {
		if fk, ok := keyOf(k); !ok || fk.secret {
			out[k] = v
		}
	}
	return out
}

// comparable drops what holds pointers and functions (the sign-in's provider is compared apart).
func comparable(c config) config {
	c.auth.Provider, c.auth.Providers = nil, nil
	return c
}

// TestConfigFile: config.example.yaml is a valid centraliza.yaml for the real parser and sets every
// key; the parser is strict, checks what the variables are checked for and never echoes a value.
func TestConfigFile(t *testing.T) {
	example, err := os.ReadFile("config.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	f, err := parseConfigFile(example)
	if err != nil {
		t.Fatalf("config.example.yaml: %v", err)
	}
	// every key is in the example: set, or commented out where it excludes another
	// (providers_file instead of type; roles_org instead of org_roles_claim)
	got := f.keys()
	for _, k := range fileKeys {
		leaf := k.key[strings.LastIndex(k.key, ".")+1:]
		if !slices.Contains(got, k.key) && !strings.Contains(string(example), "# "+leaf+":") {
			t.Errorf("config.example.yaml lacks %s", k.key)
		}
	}
	env := secretsOnly(fullEnv)
	c, err := f.check(mapEnv(env), true)
	if err != nil {
		t.Fatalf("config.example.yaml with the secrets: %v", err)
	}
	if c.family != "gcn" || c.lang != "en" || c.central != "id.example.org" || c.invitesToken != env["CENTRALIZA_INVITES_TOKEN"] ||
		c.auth.BaseURL != "https://vigia.example.org" {
		t.Errorf("example: %+v", comparable(c))
	}
	o, ok := c.auth.Provider.(*auth.OIDC)
	if !ok || o.ClientSecret != "client-secret-value" || !o.EndSession || strings.Join(o.Scopes, " ") != "openid profile email" {
		t.Errorf("example's sign-in: %+v", c.auth.Provider)
	}
	// and the invitations service's section, every key set (decision 0011)
	for _, k := range invitesKeys {
		if !strings.Contains(string(example), "\n  "+k.key+":") {
			t.Errorf("config.example.yaml lacks invites_service.%s", k.key)
		}
	}
	ic, err := loadInvitesConfig(example, mapEnv(map[string]string{"CENTRALIZA_INVITES_TOKEN": env["CENTRALIZA_INVITES_TOKEN"], "CENTRALIZA_INVITES_CENTRAL_TOKEN": "m"}))
	if err != nil || ic.token != env["CENTRALIZA_INVITES_TOKEN"] || ic.centralHost != "id.example.org" || len(ic.globals) != 1 {
		t.Errorf("example's invites_service: %v %+v", err, ic)
	}

	secretish := "hunter2-SECRET"
	for _, tc := range []struct{ doc, want string }{
		{"secret: abc\n", "secret"},                           // a secret is not a setting: unknown key
		{"sign_in:\n  client_secret: abc\n", "client_secret"}, // at depth too
		{"listen: abc\n", "listen"},                           // where the process runs: only a variable
		{"db: abc\n", "db"},                                   // the database too
		{"data_dir: abc\n", "data_dir"},
		{"lang: en\n---\nlang: pt\n", "more than one"}, // one document
		{"lang: '  '\n", "lang: empty"},                // leave it out instead
		{"sign_in:\n  oidc: {scopes: []}\n", "sign_in.oidc.scopes: empty"},
		{"sign_in:\n  oidc: {scopes: ['openid profile']}\n", "sign_in.oidc.scopes"}, // one entry per item
		{"sign_in:\n  global_admins: ['a,b']\n", "sign_in.global_admins"},
		{"sign_in:\n  roles: [" + secretish + "=boss]\n", "sign_in.roles: entry 1"},
		{"trusted_proxies: [" + secretish + "]\n", "trusted_proxies: entry 1"},
		{"sign_in:\n  client_secret_env: " + secretish + "\n", "sign_in.client_secret_env"},
		{"invites:\n  token_env: abc\n", "invites.token_env"},
		{"sign_in:\n  oidc: {end_session: " + secretish + "}\n", "into "},
	} {
		doc, want := tc.doc, tc.want
		_, err := parseConfigFile([]byte(doc))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", doc, err, want)
		}
		if err != nil && (strings.Contains(err.Error(), "abc") || strings.Contains(err.Error(), secretish)) {
			t.Errorf("%q: the error shows the value: %v", doc, err)
		}
	}
	// the variables' checks (vigia's and goweb's sign-in), in the file's words, without the value:
	// fullEnv's settings as the file, one changed (an empty value removes it)
	env = secretsOnly(fullEnv)
	env["CENTRALIZA_AUTH_KEY"] = strings.Repeat("k", 64)
	for _, tc := range []struct {
		over map[string]string
		want string
	}{
		{map[string]string{"CENTRALIZA_LANG": secretish}, "lang must be"},
		{map[string]string{"CENTRALIZA_FAMILY": secretish}, "family must be"},
		{map[string]string{"CENTRALIZA_INVITES_URL": secretish}, "invites.url must be"},
		{map[string]string{"CENTRALIZA_AUTH": secretish, "CENTRALIZA_ROLES": "Admins=admin"}, "sign_in.type: a value"},
		{map[string]string{"CENTRALIZA_SESSION_TTL": secretish}, "sign_in.session_ttl"},
		{map[string]string{"CENTRALIZA_OIDC_ROLES_ORG": secretish}, "sign_in.oidc.roles_org"},
		{map[string]string{"CENTRALIZA_AUTH": "local", "CENTRALIZA_TOTP_LEVEL": secretish}, "sign_in.local.totp_level"},
		{map[string]string{"CENTRALIZA_AUTH": "mastodon", "CENTRALIZA_ROLES": "Admins=admin"}, "sign_in.type=mastodon needs"},
		{map[string]string{"CENTRALIZA_AUTH_CONFIG": "/nonexistent/" + secretish}, "sign_in.providers_file"},
		{map[string]string{"sign_in.client_secret_env": "NOT_SET_ANYWHERE"}, "NOT_SET_ANYWHERE is not set"},
		// a setting the file leaves out is named by its key too: its variable is not read
		{map[string]string{"CENTRALIZA_BASE_URL": ""}, "base_url"},
	} {
		m := settingsOf(fullEnv)
		maps.Copy(m, tc.over)
		doc := settingsYAML(m)
		f, err := parseConfigFile([]byte(doc))
		if err == nil {
			_, err = f.check(mapEnv(env), true)
		}
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%v: %v, want %q", tc.over, err, tc.want)
		}
		if err != nil && (strings.Contains(err.Error(), secretish) || strings.Contains(err.Error(), "CENTRALIZA_BASE_URL")) {
			t.Errorf("%v: the error shows the value or a variable that is not read: %v", tc.over, err)
		}
	}
}

// TestFileOnly (decision 0010): the same settings in the file give 0.12's config from the
// variables, with only the secrets in the environment (OIDC and local accounts); the
// environment's settings are never read, even when the file leaves one out; and a former setting
// variable in the environment is refused by name and key, never by value.
func TestFileOnly(t *testing.T) {
	for _, tc := range []struct {
		name string
		env  map[string]string
		yaml string
	}{{"oidc", fullEnv, sameFileYAML}, {"local", localEnv, sameLocalYAML}} {
		fromEnv, err := loadConfigFrom(mapEnv(tc.env), true)
		if err != nil {
			t.Fatal(tc.name, err)
		}
		f, err := parseConfigFile([]byte(tc.yaml))
		if err != nil {
			t.Fatal(tc.name, err)
		}
		fromFile, err := f.check(mapEnv(secretsOnly(tc.env)), true)
		if err != nil {
			t.Fatal(tc.name, err)
		}
		if !reflect.DeepEqual(comparable(fromEnv), comparable(fromFile)) {
			t.Errorf("%s: file and environment differ:\nenv  %+v\nfile %+v", tc.name, comparable(fromEnv), comparable(fromFile))
		}
		if !reflect.DeepEqual(fromEnv.auth.Provider, fromFile.auth.Provider) || fromFile.auth.Provider == nil {
			t.Errorf("%s: sign-in differs: %+v %+v", tc.name, fromEnv.auth.Provider, fromFile.auth.Provider)
		}
		// and the test's writer of centraliza.yaml gives the same file
		g, err := parseConfigFile([]byte(settingsYAML(settingsOf(tc.env))))
		if err != nil || !reflect.DeepEqual(f, g) {
			t.Errorf("%s: settingsYAML: %v\n%+v\n%+v", tc.name, err, f, g)
		}
	}

	// a role name with a space is a role (goweb's ROLES), in the file as in the variable
	rolesEnv := maps.Clone(fullEnv)
	rolesEnv["CENTRALIZA_ROLES"] = "Site Admins=admin,Staff"
	fromEnv, err := loadConfigFrom(mapEnv(rolesEnv), true)
	if err != nil {
		t.Fatal(err)
	}
	f, err := parseConfigFile([]byte(sameFileYAML + "  roles: [Site Admins=admin, Staff]\n"))
	if err != nil {
		t.Fatal(err)
	}
	fromFile, err := f.check(mapEnv(secretsOnly(rolesEnv)), true)
	if err != nil || !reflect.DeepEqual(fromEnv.auth.Roles, fromFile.auth.Roles) || len(fromFile.auth.Roles) != 2 {
		t.Errorf("roles: %v %v %v", err, fromEnv.auth.Roles, fromFile.auth.Roles)
	}

	// the environment's settings are not read: a file without lang, proxies or invitations runs
	// on the defaults however the environment sets them; a secret comes from the variable the
	// file names
	env := maps.Clone(fullEnv)
	env["CENTRALIZA_LISTEN"], env["CENTRAL_CLIENT_SECRET"] = ":9000", "other-secret"
	m := settingsOf(fullEnv)
	m["CENTRALIZA_LANG"], m["CENTRALIZA_TRUSTED_PROXIES"], m["CENTRALIZA_INVITES_URL"], m["CENTRALIZA_OIDC_END_SESSION"] = "", "", "", ""
	m["sign_in.client_secret_env"] = "CENTRAL_CLIENT_SECRET"
	f, err = parseConfigFile([]byte(settingsYAML(m)))
	if err != nil {
		t.Fatal(err)
	}
	c, err := f.check(mapEnv(env), true)
	if err != nil {
		t.Fatal(err)
	}
	o := c.auth.Provider.(*auth.OIDC)
	if c.lang != "en" || len(c.proxies) != 0 || c.invitesURL != "" || o.EndSession {
		t.Errorf("a setting came from the environment: %+v end_session %v", comparable(c), o.EndSession)
	}
	if o.ClientSecret != "other-secret" || c.listen != ":9000" {
		t.Errorf("secret or listen: secret from the file's variable %v, listen %q", o.ClientSecret == "other-secret", c.listen)
	}
	// over reads vigia's environment only for the secrets and envVars; a name outside
	// CENTRALIZA_* (a providers file's client_secret_env) is the environment's
	leaky := func(string) string { return "from-the-environment" }
	for _, k := range []string{"CENTRALIZA_LANG", "CENTRALIZA_SOMETHING_NEW"} {
		if v := f.over(leaky)(k); v != "" {
			t.Errorf("over(%s) = %q", k, v)
		}
	}
	for _, k := range append(slices.Clone(envVars), "CENTRALIZA_INVITES_TOKEN", "APP_ID_CLIENT_SECRET") {
		if v := f.over(leaky)(k); v != "from-the-environment" {
			t.Errorf("over(%s) = %q", k, v)
		}
	}

	// a former setting variable refuses the start: every one named with its key, no value
	if err := strayEnv(mapEnv(secretsOnly(fullEnv))); err != nil {
		t.Errorf("secrets only: %v", err)
	}
	stray := secretsOnly(fullEnv)
	stray["CENTRALIZA_LANG"], stray["CENTRALIZA_OIDC_ISSUER"] = "hunter2-SECRET", "https://hunter2.example"
	err = strayEnv(mapEnv(stray))
	if err == nil || !strings.Contains(err.Error(), "CENTRALIZA_LANG (key lang)") || !strings.Contains(err.Error(), "CENTRALIZA_OIDC_ISSUER (key sign_in.oidc.issuer)") ||
		strings.Contains(err.Error(), "hunter2") || strings.Contains(err.Error(), "CENTRALIZA_CLIENT_SECRET") || strings.Contains(err.Error(), "CENTRALIZA_LISTEN") {
		t.Errorf("stray: %v", err)
	}
}

// TestEnvAliasRefused: a *_env key names its own variable or a fresh one outside CENTRALIZA_*,
// never the DSN, CENTRALIZA_SECRET, CENTRALIZA_AUTH_KEY, the invitations service's central token
// or another key's secret (its value would go where this key's goes), and two keys never share
// one variable.
func TestEnvAliasRefused(t *testing.T) {
	for _, tc := range []struct{ doc, want string }{
		{"sign_in:\n  client_secret_env: CENTRALIZA_DB\n", "sign_in.client_secret_env: CENTRALIZA_DB"},
		{"sign_in:\n  client_secret_env: CENTRALIZA_SECRET\n", "sign_in.client_secret_env: CENTRALIZA_SECRET"},
		{"sign_in:\n  client_secret_env: CENTRALIZA_AUTH_KEY\n", "sign_in.client_secret_env: CENTRALIZA_AUTH_KEY"},
		{"sign_in:\n  client_secret_env: CENTRALIZA_INVITES_CENTRAL_TOKEN\n", "CENTRALIZA_INVITES_CENTRAL_TOKEN"},
		{"sign_in:\n  client_secret_env: CENTRALIZA_INVITES_TOKEN\n", "sign_in.client_secret_env: CENTRALIZA_INVITES_TOKEN"}, // another key's default
		{"invites:\n  token_env: CENTRALIZA_CLIENT_SECRET\n", "invites.token_env: CENTRALIZA_CLIENT_SECRET"},
		{"invites:\n  token_env: CENTRALIZA_DB\n", "invites.token_env: CENTRALIZA_DB"},
		{"invites:\n  token_env: SHARED\nsign_in:\n  client_secret_env: SHARED\n", "already named by invites.token_env"},
	} {
		doc, want := tc.doc, tc.want
		_, err := parseConfigFile([]byte(doc))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", doc, err, want)
		}
	}
	// its own default, or a fresh name, is fine and is what gets read
	m := settingsOf(fullEnv)
	m["invites.token_env"], m["sign_in.client_secret_env"] = "CENTRALIZA_INVITES_TOKEN", "CENTRAL_SECRET"
	f, err := parseConfigFile([]byte(settingsYAML(m)))
	if err != nil {
		t.Fatal(err)
	}
	env := secretsOnly(fullEnv)
	env["CENTRAL_SECRET"] = "fresh-client-secret"
	c, err := f.check(mapEnv(env), true)
	if err != nil || c.auth.Provider.(*auth.OIDC).ClientSecret != "fresh-client-secret" || c.invitesToken != fullEnv["CENTRALIZA_INVITES_TOKEN"] {
		t.Fatalf("own default and fresh name: %v", err)
	}
	// an unset fresh name: the error names the variable, never a value
	delete(env, "CENTRAL_SECRET")
	if _, err := f.check(mapEnv(env), true); err == nil || !strings.Contains(err.Error(), "CENTRAL_SECRET is not set") {
		t.Errorf("unset: %v", err)
	}
}

// writeAtomic replaces path the way a pipeline should (a new file, renamed over the old).
func writeAtomic(t *testing.T, path, s string) {
	t.Helper()
	if err := os.WriteFile(path+".tmp", []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path+".tmp", path); err != nil {
		t.Fatal(err)
	}
}

// TestReload: lang changes at once, the rest waits for a restart (the log says which), a broken
// file is refused and the last good one stays, and a restart with a broken file starts on the
// last good one, kept in the platform's database (both databases: the world's).
func TestReload(t *testing.T) {
	w := newWorld(t, "bolha") // lang en, family bolha, local accounts
	path := filepath.Join(t.TempDir(), "centraliza.yaml")
	configSettle = -1
	t.Cleanup(func() { configSettle = 0 })
	var logs bytes.Buffer
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	writeAtomic(t, path, w.with(map[string]string{"CENTRALIZA_LANG": "pt"}))
	cf, err := openConfigFile(path, w.st, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, st := cf.rl.Current(); st.FromLastGood || st.Err != nil {
		t.Fatalf("start: %+v", st)
	}
	w.s.applyConfig(cf, cf.settings())
	if _, body := get(t, w.ts.URL+"/"); !strings.Contains(body, `lang="pt`) {
		t.Errorf("the page does not follow the file's lang")
	}
	if strings.Contains(logs.String(), "restart to apply") {
		t.Errorf("nothing changed since start: %s", logs.String())
	}

	writeAtomic(t, path, w.with(map[string]string{"CENTRALIZA_LANG": "en", "CENTRALIZA_FAMILY": "gcn", "CENTRALIZA_SESSION_TTL": "2h"}))
	if changed, err := cf.rl.Check(); !changed || err != nil {
		t.Fatalf("check: %v %v", changed, err)
	}
	w.s.applyConfig(cf, cf.settings())
	if w.s.liveLang() != "en" {
		t.Errorf("live lang: %q", w.s.liveLang())
	}
	if !strings.Contains(logs.String(), "restart to apply family, sign_in.session_ttl") {
		t.Errorf("log does not name the restart-only keys: %s", logs.String())
	}
	if _, body := get(t, w.ts.URL+"/"); !strings.Contains(body, `lang="en"`) || !strings.Contains(body, `data-family="bolha"`) {
		t.Errorf("lang must follow, family must wait for a restart")
	}

	// a broken file: refused, the last good one stays
	writeAtomic(t, path, "lang: fr\n")
	if changed, err := cf.rl.Check(); changed || err == nil {
		t.Fatalf("bad file: %v %v", changed, err)
	}
	if f := cf.settings(); f.vals["CENTRALIZA_LANG"] != "en" {
		t.Error("a refused file replaced the settings")
	}
	// a file the environment can't complete is refused too, and so is one without its sign-in
	writeAtomic(t, path, w.with(map[string]string{"sign_in.client_secret_env": "NOT_SET_ANYWHERE"}))
	if _, err := cf.rl.Check(); err == nil || !strings.Contains(err.Error(), "NOT_SET_ANYWHERE") {
		t.Fatalf("file naming an unset variable: %v", err)
	}
	writeAtomic(t, path, "lang: pt\n")
	if _, err := cf.rl.Check(); err == nil || !strings.Contains(err.Error(), "base_url") {
		t.Fatalf("file without the sign-in: %v", err)
	}

	// a restart with the broken file starts on the last good copy (in the database)
	writeAtomic(t, path, "lang: fr\n")
	cf2, err := openConfigFile(path, w.st, true)
	if err != nil {
		t.Fatalf("restart with a bad file: %v", err)
	}
	f, st := cf2.rl.Current()
	if !st.FromLastGood || f.vals["CENTRALIZA_LANG"] != "en" || f.vals["CENTRALIZA_FAMILY"] != "gcn" {
		t.Errorf("last good: %v %+v", f.vals, st)
	}
	if lg, _ := (confkit.DBLastGood{DB: w.st.db}).LoadLastGood(); strings.Contains(string(lg), os.Getenv("CENTRALIZA_SECRET")) {
		t.Error("a secret reached the database")
	}
	// a command reads the copy but never writes it
	writeAtomic(t, path, "lang: pt\nfamily: bolha\n")
	if _, err := openConfigFile(path, w.st, false); err != nil {
		t.Fatal(err)
	}
	if lg, _ := (confkit.DBLastGood{DB: w.st.db}).LoadLastGood(); !strings.Contains(string(lg), "family: gcn") || !strings.Contains(string(lg), "session_ttl") {
		t.Errorf("a command saved the last good copy: %q", lg)
	}
	// no last good copy and a broken file: no start
	writeAtomic(t, path, "lang: fr\n")
	if _, err := w.st.db.Exec(`DELETE FROM confkit_last_good`); err != nil {
		t.Fatal(err)
	}
	if _, err := openConfigFile(path, w.st, true); err == nil {
		t.Error("started on a broken file with no last good copy")
	}
}

// TestStartConfig: the server and the commands need CENTRALIZA_CONFIG and refuse a former setting
// variable before opening anything (by name and key, never the value); with the file the
// database opens first; the commands (user included) and the invitations service read the same
// file.
func TestStartConfig(t *testing.T) {
	dir := t.TempDir()
	for k, v := range secretsOnly(localEnv) {
		t.Setenv(k, v)
	}
	t.Setenv("CENTRALIZA_DATA_DIR", dir)
	t.Setenv("CENTRALIZA_DB", testDB(t, dir))
	t.Setenv("CENTRALIZA_CONFIG", "")
	if _, _, _, err := startConfig(); err == nil || !strings.Contains(err.Error(), "CENTRALIZA_CONFIG is not set") {
		t.Fatalf("no file: %v", err)
	}
	for _, args := range [][]string{{"org", "list"}, {"user", "list"}, {"token", "list"}} {
		if err := runCommand(args, nil, new(strings.Builder)); err == nil || !strings.Contains(err.Error(), "CENTRALIZA_CONFIG is not set") {
			t.Errorf("%v without a file: %v", args, err)
		}
	}

	path := filepath.Join(t.TempDir(), "centraliza.yaml")
	local := settingsOf(localEnv)
	local["CENTRALIZA_FAMILY"], local["CENTRALIZA_USERS_FILE"] = "bolha", filepath.Join(dir, "team.json")
	writeAtomic(t, path, settingsYAML(local))
	t.Setenv("CENTRALIZA_CONFIG", path)

	// a former setting variable: refused by the server and the commands, the value never shown
	t.Setenv("CENTRALIZA_LANG", "hunter2-SECRET")
	if _, _, _, err := startConfig(); err == nil || !strings.Contains(err.Error(), "CENTRALIZA_LANG (key lang)") || strings.Contains(err.Error(), "hunter2") {
		t.Fatalf("stray variable: %v", err)
	}
	if err := runCommand([]string{"org", "list"}, nil, new(strings.Builder)); err == nil || !strings.Contains(err.Error(), "CENTRALIZA_LANG (key lang)") {
		t.Errorf("command with a stray variable: %v", err)
	}
	t.Setenv("CENTRALIZA_LANG", "")

	c, st, cf, err := startConfig()
	if err != nil || cf == nil || c.family != "bolha" || c.lang != "en" {
		t.Fatalf("with a file: %v %+v", err, comparable(c))
	}
	st.Close()

	// the commands: the same file, so "user" manages the server's accounts file
	out := new(strings.Builder)
	if err := runCommand([]string{"user", "add", "ana", "admin", "--password-stdin"}, strings.NewReader("a good long password\n"), out); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "team.json")); err != nil {
		t.Errorf("user did not use the file's users_file: %v", err)
	}
	if err := runCommand([]string{"org", "add", "gcn", "GCN"}, nil, out); err != nil {
		t.Fatal(err)
	}
	// a broken file: the commands run on the last good copy (the server's)
	writeAtomic(t, path, "family: blue\n")
	cfg, get, _, st, err := commandConfig()
	if err != nil || cfg.family != "bolha" || !strings.HasSuffix(get("CENTRALIZA_USERS_FILE"), "team.json") {
		t.Fatalf("command on a broken file: %v %+v", err, comparable(cfg))
	}
	st.Close()

	// a sign-in the file gets wrong: the user command says so in the file's words, no value
	local["CENTRALIZA_TOTP_LEVEL"] = "hunter2-SECRET"
	writeAtomic(t, path, settingsYAML(local))
	err = runCommand([]string{"user", "list"}, nil, out)
	if err == nil || !strings.Contains(err.Error(), "sign_in.local.totp_level") || strings.Contains(err.Error(), "hunter2") {
		t.Errorf("user with a bad sign-in in the file: %v", err)
	}

	// the invitations service needs the same file and refuses one without its section
	if err := runCommand([]string{"invites"}, nil, out); err == nil || !strings.Contains(err.Error(), "invites_service: missing") {
		t.Errorf("invites without its section: %v", err)
	}
	t.Setenv("CENTRALIZA_CONFIG", "")
	if err := runCommand([]string{"invites"}, nil, out); err == nil || !strings.Contains(err.Error(), "CENTRALIZA_CONFIG is not set") {
		t.Errorf("invites without a file: %v", err)
	}
}

// TestProvidersFileSecrets: goweb's providers file (sign_in.providers_file) names its client id
// and secret with its own *_env keys, outside CENTRALIZA_*: the server reads them from the
// environment, as before 0.14.
func TestProvidersFileSecrets(t *testing.T) {
	w := newWorldEnv(t, "gcn", func(dir string) map[string]string {
		path := filepath.Join(dir, "auth.yaml")
		doc := "auth:\n  providers:\n    - {id: central, type: oidc, issuer: \"https://id.example.org\", org_roles_claim: roles,\n" +
			"       client_id_env: APP_CENTRAL_CLIENT_ID, client_secret_env: APP_CENTRAL_CLIENT_SECRET}\n"
		if err := os.WriteFile(path, []byte(doc), 0o600); err != nil {
			t.Fatal(err)
		}
		return map[string]string{"CENTRALIZA_AUTH": "", "CENTRALIZA_TOTP_LEVEL": "", "CENTRALIZA_AUTH_CONFIG": path,
			"APP_CENTRAL_CLIENT_ID": "central-id", "APP_CENTRAL_CLIENT_SECRET": "central-secret"}
	})
	var o *auth.OIDC
	for _, p := range append([]auth.Provider{w.s.cfg.auth.Provider}, w.s.cfg.auth.Providers...) {
		if x, ok := p.(*auth.OIDC); ok {
			o = x
		}
	}
	if o == nil || o.ClientID != "central-id" || o.ClientSecret != "central-secret" {
		t.Fatalf("providers file's secrets: %+v", o)
	}
}

// productionYAML is app.vigia.one's 0.14 vigia.yaml (infra-config vigia-one/setup.sh step 6,
// ids made up) as the 1.0 cutover leaves it (CHANGELOG > Upgrading): the invitations service's
// address is its new container's, and step 10's settings moved to invites_service.
const productionYAML = `# centraliza.yaml, written by infra-config centraliza/setup.sh: edit it there, not on kuma.
base_url: https://app.example.org
lang: pt
family: gcn
trusted_proxies: ["172.30.0.0/24"]
sign_in:
  type: oidc
  client_id: "100000000000000001"
  global_admins: ["oidc:100000000000000002"]
  oidc:
    issuer: https://central.example.org
    scopes: [openid, profile, email]
    org_roles_claim: "urn:zitadel:iam:org:project:100000000000000003:roles"
    end_session: true
    prompt: login
invites:
  url: http://centraliza-invites:8080
invites_service:
  central_url: http://central-api:8080
  central_host: central.example.org
  project: "100000000000000003"
  people_org: "100000000000000004"
  admin_org: "100000000000000005"
  login_url: https://central.example.org
  global_admins: ["100000000000000002"]
`

// TestProductionShape: app.vigia.one's panel.env after the cutover (0.14's seven variables, each
// renamed in place) and its centraliza.yaml start the panel; invites.env (three variables) and
// the same file start the invitations service.
func TestProductionShape(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "centraliza.yaml")
	writeAtomic(t, path, productionYAML)
	for k, v := range map[string]string{
		"CENTRALIZA_LISTEN": ":8080", "CENTRALIZA_DATA_DIR": dir, "CENTRALIZA_CONFIG": path, "CENTRALIZA_DB": testDB(t, dir),
		"CENTRALIZA_SECRET": strings.Repeat("s", 64), "CENTRALIZA_CLIENT_SECRET": "client-secret-value",
		"CENTRALIZA_INVITES_TOKEN": strings.Repeat("i", 64),
	} {
		t.Setenv(k, v)
	}
	c, st, cf, err := startConfig()
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, status := cf.rl.Current(); status.FromLastGood || status.Err != nil {
		t.Fatalf("file not accepted: %+v", status)
	}
	o, ok := c.auth.Provider.(*auth.OIDC)
	if !ok || o.ClientSecret != "client-secret-value" || o.Issuer != "https://central.example.org" || !o.EndSession || o.Prompt != "login" {
		t.Fatalf("sign-in: %+v", c.auth.Provider)
	}
	if c.lang != "pt" || c.family != "gcn" || c.listen != ":8080" || c.invitesURL != "http://centraliza-invites:8080" ||
		c.invitesToken != strings.Repeat("i", 64) || len(c.proxies) != 1 || c.auth.BaseURL != "https://app.example.org" {
		t.Fatalf("config: %+v", comparable(c))
	}

	// the invitations service: invites.env only (listen, its token, the central's token)
	clearAppEnv(t)
	for k, v := range map[string]string{"CENTRALIZA_LISTEN": ":8080", "CENTRALIZA_CONFIG": path,
		"CENTRALIZA_INVITES_TOKEN": strings.Repeat("i", 64), "CENTRALIZA_INVITES_CENTRAL_TOKEN": "machine-token"} {
		t.Setenv(k, v)
	}
	p, err := configPath()
	if err != nil {
		t.Fatal(err)
	}
	data, err := readConfigFile(p)
	if err != nil {
		t.Fatal(err)
	}
	ic, err := loadInvitesConfig(data, os.Getenv)
	if err != nil || ic.token != c.invitesToken || ic.centralURL != "http://central-api:8080" || ic.centralHost != "central.example.org" ||
		ic.project != "100000000000000003" || ic.peopleOrg != "100000000000000004" || ic.adminOrg != "100000000000000005" ||
		ic.loginURL != "https://central.example.org" || fmt.Sprint(ic.globals) != "[100000000000000002]" || ic.listen != ":8080" {
		t.Fatalf("invites: %v %+v", err, ic)
	}
}

// prod014 is app.vigia.one's 0.14 environment, the platform's and the invitations service's
// (infra-config vigia-one/setup.sh steps 6 and 10), with test values.
var prod014 = map[string]string{
	"VIGIA_ONE_LISTEN": ":8080", "VIGIA_ONE_DATA_DIR": "/data", "VIGIA_ONE_CONFIG": "/config/vigia.yaml",
	"VIGIA_ONE_DB": "postgres://vigia_one:pw-SECRET@pg-kuma:5432/vigia_one", "VIGIA_ONE_SECRET": "hunter2-SECRET",
	"VIGIA_ONE_CLIENT_SECRET": "hunter2-SECRET", "VIGIA_ONE_INVITES_TOKEN": "hunter2-SECRET",
	"VIGIA_ONE_INVITES_CENTRAL_URL": "http://central-api:8080", "VIGIA_ONE_INVITES_CENTRAL_HOST": "central.example",
	"VIGIA_ONE_INVITES_CENTRAL_TOKEN": "hunter2-SECRET", "VIGIA_ONE_INVITES_PROJECT": "404566475311939586",
	"VIGIA_ONE_INVITES_PEOPLE_ORG": "404619763273170946", "VIGIA_ONE_INVITES_ADMIN_ORG": "404518134129688578",
	"VIGIA_ONE_INVITES_LOGIN_URL": "https://central.example", "VIGIA_ONE_INVITES_GLOBAL_ADMINS": "404518134130343938",
}

// TestRetiredEnv (decision 0011): every name 0.14 read refuses the server, the commands and the
// invitations service before anything opens, all at once and never with a value: a place or a
// secret with its CENTRALIZA_* name, a setting with its key; an invitations setting under either
// prefix with its invites_service key. The healthcheck is not stopped.
func TestRetiredEnv(t *testing.T) {
	clearAppEnv(t)
	for k, v := range prod014 {
		t.Setenv(k, v)
	}
	t.Setenv("VIGIA_ONE_LANG", "pt")
	t.Setenv("CENTRALIZA_INVITES_PROJECT", "1")
	want := []string{
		"VIGIA_ONE_LISTEN is no longer read: rename it to CENTRALIZA_LISTEN",
		"VIGIA_ONE_DATA_DIR is no longer read: rename it to CENTRALIZA_DATA_DIR",
		"VIGIA_ONE_CONFIG is no longer read: rename it to CENTRALIZA_CONFIG",
		"VIGIA_ONE_DB is no longer read: rename it to CENTRALIZA_DB",
		"VIGIA_ONE_SECRET is no longer read: rename it to CENTRALIZA_SECRET",
		"VIGIA_ONE_CLIENT_SECRET is no longer read: rename it to CENTRALIZA_CLIENT_SECRET",
		"VIGIA_ONE_INVITES_TOKEN is no longer read: rename it to CENTRALIZA_INVITES_TOKEN",
		"VIGIA_ONE_INVITES_CENTRAL_TOKEN is no longer read: rename it to CENTRALIZA_INVITES_CENTRAL_TOKEN",
		"VIGIA_ONE_LANG is no longer read: set lang in centraliza.yaml",
		"VIGIA_ONE_INVITES_CENTRAL_URL is no longer read: set invites_service.central_url in centraliza.yaml",
		"VIGIA_ONE_INVITES_GLOBAL_ADMINS is no longer read: set invites_service.global_admins in centraliza.yaml",
		"CENTRALIZA_INVITES_PROJECT is not read: set invites_service.project in centraliza.yaml",
	}
	check := func(what string, err error) {
		t.Helper()
		if err == nil {
			t.Fatalf("%s started on 0.14's names", what)
		}
		for _, w := range want {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("%s: no %q in %v", what, w, err)
			}
		}
		if strings.Contains(err.Error(), "hunter2") || strings.Contains(err.Error(), "pw-SECRET") || strings.Contains(err.Error(), "CENTRALIZA_CONFIG is not set") {
			t.Errorf("%s: %v", what, err)
		}
	}
	_, _, _, err := startConfig()
	check("server", err)
	for _, args := range [][]string{{"org", "list"}, {"user", "list"}, {"invites"}} {
		check(strings.Join(args, " "), runCommand(args, nil, new(strings.Builder)))
	}
	// the healthcheck reads only CENTRALIZA_LISTEN and never refuses: nothing listens here
	t.Setenv("CENTRALIZA_LISTEN", "127.0.0.1:1")
	if healthcheck() != 1 {
		t.Error("healthcheck")
	}
	// the right names alone pass
	clearAppEnv(t)
	t.Setenv("CENTRALIZA_SECRET", "s")
	t.Setenv("CENTRALIZA_INVITES_CENTRAL_TOKEN", "t")
	if err := checkEnv(os.Getenv); err != nil {
		t.Fatal(err)
	}
	// a *_env key naming a 0.14 name is refused when the file loads, by key
	for _, doc := range []string{"invites:\n  token_env: VIGIA_ONE_INVITES_TOKEN\n", "sign_in:\n  client_secret_env: VIGIA_ONE_CLIENT_SECRET\n",
		"sign_in:\n  client_secret_env: VIGIA_ONE_LOGIN_SECRET\n"} {
		if _, err := parseConfigFile([]byte(doc)); err == nil || !strings.Contains(err.Error(), "no longer reads") {
			t.Errorf("%q: %v", doc, err)
		}
	}
	// and over never hands a 0.14 name to goweb's providers file
	f, _ := parseConfigFile([]byte(sameFileYAML))
	if v := f.over(func(string) string { return "x" })("VIGIA_ONE_LOGIN_CLIENT_SECRET"); v != "" {
		t.Errorf("over(VIGIA_ONE_LOGIN_CLIENT_SECRET) = %q", v)
	}
}
