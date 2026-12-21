package main

import (
	"bytes"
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

// fullEnv is a complete 0.12 environment, every setting a variable: what app.vigia.one runs on
// (OIDC at the central, roles per organization, the invitations service).
var fullEnv = map[string]string{
	"VIGIA_ONE_LISTEN": ":8080", "VIGIA_ONE_DATA_DIR": "/data", "VIGIA_ONE_DB": "postgres://vigia_one:pw@pg:5432/vigia_one",
	"VIGIA_ONE_SECRET": strings.Repeat("s", 64), "VIGIA_ONE_CLIENT_SECRET": "client-secret-value",
	"VIGIA_ONE_INVITES_TOKEN": strings.Repeat("i", 64),
	// the settings vigia.yaml can hold
	"VIGIA_ONE_LANG": "pt", "VIGIA_ONE_FAMILY": "gcn", "VIGIA_ONE_BASE_URL": "https://app.example.org",
	"VIGIA_ONE_TRUSTED_PROXIES": "172.30.0.0/24,10.0.0.1",
	"VIGIA_ONE_INVITES_URL":     "http://vigia-one-invites:8080",
	"VIGIA_ONE_AUTH":            "oidc", "VIGIA_ONE_OIDC_ISSUER": "https://id.example.org", "VIGIA_ONE_CLIENT_ID": "1234567890",
	"VIGIA_ONE_OIDC_ORG_ROLES_CLAIM": "urn:zitadel:iam:org:project:42:roles", "VIGIA_ONE_OIDC_SCOPES": "openid profile email",
	"VIGIA_ONE_OIDC_END_SESSION": "on", "VIGIA_ONE_OIDC_PROMPT": "login", "VIGIA_ONE_GLOBAL_ADMINS": "oidc:404542406046819331",
	"VIGIA_ONE_SESSION_TTL": "8h", "VIGIA_ONE_SESSIONS_FILE": "/data/ended.json",
}

// sameFileYAML is fullEnv's settings as vigia.yaml.
const sameFileYAML = `
base_url: https://app.example.org
lang: pt
family: gcn
trusted_proxies: [172.30.0.0/24, 10.0.0.1]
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
	"VIGIA_ONE_DATA_DIR": "/data", "VIGIA_ONE_SECRET": strings.Repeat("s", 64), "VIGIA_ONE_AUTH_KEY": strings.Repeat("k", 64),
	"VIGIA_ONE_BASE_URL": "https://vigia.localhost", "VIGIA_ONE_AUTH": "local", "VIGIA_ONE_TOTP_LEVEL": "editor",
	"VIGIA_ONE_USERS_FILE": "/data/people.json", "VIGIA_ONE_TRUSTED_PROXIES": "127.0.0.1", "VIGIA_ONE_LANG": "en",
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

// TestConfigFile: config.example.yaml is a valid vigia.yaml for the real parser and sets every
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
	if c.family != "gcn" || c.lang != "en" || c.central != "id.example.org" || c.invitesToken != env["VIGIA_ONE_INVITES_TOKEN"] ||
		c.auth.BaseURL != "https://vigia.example.org" {
		t.Errorf("example: %+v", comparable(c))
	}
	o, ok := c.auth.Provider.(*auth.OIDC)
	if !ok || o.ClientSecret != "client-secret-value" || !o.EndSession || strings.Join(o.Scopes, " ") != "openid profile email" {
		t.Errorf("example's sign-in: %+v", c.auth.Provider)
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
		{"sign_in:\n  oidc: {end_session: " + secretish + "}\n", "unmarshal"},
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
	// the variables' checks (vigia's and goweb's sign-in), in the file's words, without the value
	for _, tc := range []struct{ doc, want string }{
		{"lang: " + secretish + "\n", "lang must be"},
		{"family: " + secretish + "\n", "family must be"},
		{"invites:\n  url: " + secretish + "\n", "invites.url must be"},
		{"sign_in:\n  type: " + secretish + "\n  roles: [Admins=admin]\n", "sign_in.type: a value"},
		{"sign_in:\n  session_ttl: " + secretish + "\n", "sign_in.session_ttl"},
		{"sign_in:\n  oidc: {roles_org: " + secretish + "}\n", "sign_in.oidc.roles_org"},
		{"sign_in:\n  type: local\n  local: {totp_level: " + secretish + "}\n", "sign_in.local.totp_level"},
		{"sign_in:\n  type: mastodon\n  roles: [Admins=admin]\n", "sign_in.type=mastodon needs"},
		{"sign_in:\n  providers_file: /nonexistent/" + secretish + "\n", "sign_in.providers_file"}, // excludes the environment's type and global admins
		{"sign_in:\n  client_secret_env: NOT_SET_ANYWHERE\n", "NOT_SET_ANYWHERE is not set"},
	} {
		doc, want := tc.doc, tc.want
		f, err := parseConfigFile([]byte(doc))
		if err == nil {
			env := maps.Clone(fullEnv)
			env["VIGIA_ONE_AUTH_KEY"] = strings.Repeat("k", 64)
			_, err = f.check(mapEnv(env), true)
		}
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", doc, err, want)
		}
		if err != nil && strings.Contains(err.Error(), secretish) {
			t.Errorf("%q: the error shows the value: %v", doc, err)
		}
	}
}

// TestFileOverEnv: with no file the environment alone is 0.12's config; the same settings in the
// file give the same config with only the secrets in the environment (OIDC and local accounts);
// and when both hold a setting the file wins, the environment filling what the file leaves out
// (decision 0009).
func TestFileOverEnv(t *testing.T) {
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
		if left := f.envOnly(mapEnv(tc.env)); len(left) != 0 {
			t.Errorf("%s: the file leaves out %v", tc.name, left)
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
	}

	// a role name with a space is a role (goweb's ROLES), in the file as in the variable
	rolesEnv := maps.Clone(fullEnv)
	rolesEnv["VIGIA_ONE_ROLES"] = "Site Admins=admin,Staff"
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

	// precedence: the file's keys win, the environment fills the rest
	env := maps.Clone(fullEnv)
	env["VIGIA_ONE_LISTEN"], env["CENTRAL_CLIENT_SECRET"] = ":9000", "other-secret"
	f, err = parseConfigFile([]byte("family: bolha\nsign_in:\n  client_secret_env: CENTRAL_CLIENT_SECRET\n  oidc: {end_session: false, prompt: select_account}\n"))
	if err != nil {
		t.Fatal(err)
	}
	c, err := f.check(mapEnv(env), true)
	if err != nil {
		t.Fatal(err)
	}
	o := c.auth.Provider.(*auth.OIDC)
	if c.family != "bolha" || o.ClientSecret != "other-secret" || o.EndSession || o.Prompt != "select_account" { // the file
		t.Errorf("file did not win: family %q end_session %v prompt %q secret from the file's variable %v", c.family, o.EndSession, o.Prompt, o.ClientSecret == "other-secret")
	}
	if c.lang != "pt" || c.listen != ":9000" || c.auth.BaseURL != "https://app.example.org" || o.Issuer != "https://id.example.org" || c.invitesURL == "" { // the environment
		t.Errorf("environment did not fill in: %+v", comparable(c))
	}
	if left := f.envOnly(mapEnv(env)); !slices.Contains(left, "VIGIA_ONE_LANG") || slices.Contains(left, "VIGIA_ONE_FAMILY") ||
		slices.Contains(left, "VIGIA_ONE_CLIENT_SECRET") || slices.Contains(left, "VIGIA_ONE_LISTEN") {
		t.Errorf("envOnly: %v", left)
	}
}

// TestEnvAliasRefused: a *_env key names its own variable or a fresh one outside VIGIA_ONE_*,
// never the DSN, VIGIA_ONE_SECRET, VIGIA_ONE_AUTH_KEY, the invitations service's central token
// or another key's secret (its value would go where this key's goes), and two keys never share
// one variable.
func TestEnvAliasRefused(t *testing.T) {
	for _, tc := range []struct{ doc, want string }{
		{"sign_in:\n  client_secret_env: VIGIA_ONE_DB\n", "sign_in.client_secret_env: VIGIA_ONE_DB"},
		{"sign_in:\n  client_secret_env: VIGIA_ONE_SECRET\n", "sign_in.client_secret_env: VIGIA_ONE_SECRET"},
		{"sign_in:\n  client_secret_env: VIGIA_ONE_AUTH_KEY\n", "sign_in.client_secret_env: VIGIA_ONE_AUTH_KEY"},
		{"sign_in:\n  client_secret_env: VIGIA_ONE_INVITES_CENTRAL_TOKEN\n", "VIGIA_ONE_INVITES_CENTRAL_TOKEN"},
		{"sign_in:\n  client_secret_env: VIGIA_ONE_INVITES_TOKEN\n", "sign_in.client_secret_env: VIGIA_ONE_INVITES_TOKEN"}, // another key's default
		{"invites:\n  token_env: VIGIA_ONE_CLIENT_SECRET\n", "invites.token_env: VIGIA_ONE_CLIENT_SECRET"},
		{"invites:\n  token_env: VIGIA_ONE_DB\n", "invites.token_env: VIGIA_ONE_DB"},
		{"invites:\n  token_env: SHARED\nsign_in:\n  client_secret_env: SHARED\n", "already named by invites.token_env"},
	} {
		doc, want := tc.doc, tc.want
		_, err := parseConfigFile([]byte(doc))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", doc, err, want)
		}
	}
	// its own default, or a fresh name, is fine and is what gets read
	f, err := parseConfigFile([]byte("invites:\n  token_env: VIGIA_ONE_INVITES_TOKEN\nsign_in:\n  client_secret_env: CENTRAL_SECRET\n"))
	if err != nil {
		t.Fatal(err)
	}
	env := maps.Clone(fullEnv)
	env["CENTRAL_SECRET"] = "fresh-client-secret"
	c, err := f.check(mapEnv(env), true)
	if err != nil || c.auth.Provider.(*auth.OIDC).ClientSecret != "fresh-client-secret" || c.invitesToken != fullEnv["VIGIA_ONE_INVITES_TOKEN"] {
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
	w := newWorld(t, "bolha") // lang en, family bolha, local accounts: all from the environment
	path := filepath.Join(t.TempDir(), "vigia.yaml")
	configSettle = -1
	t.Cleanup(func() { configSettle = 0 })
	var logs bytes.Buffer
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	writeAtomic(t, path, "lang: pt\nfamily: bolha\n")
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

	writeAtomic(t, path, "lang: en\nfamily: gcn\nsign_in:\n  session_ttl: 2h\n")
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
	if f := cf.settings(); f.vals["VIGIA_ONE_LANG"] != "en" {
		t.Error("a refused file replaced the settings")
	}
	// a file the environment can't complete is refused too
	writeAtomic(t, path, "sign_in:\n  client_secret_env: NOT_SET_ANYWHERE\n")
	if _, err := cf.rl.Check(); err == nil || !strings.Contains(err.Error(), "NOT_SET_ANYWHERE") {
		t.Fatalf("file naming an unset variable: %v", err)
	}

	// a restart with the broken file starts on the last good copy (in the database)
	writeAtomic(t, path, "lang: fr\n")
	cf2, err := openConfigFile(path, w.st, true)
	if err != nil {
		t.Fatalf("restart with a bad file: %v", err)
	}
	f, st := cf2.rl.Current()
	if !st.FromLastGood || f.vals["VIGIA_ONE_LANG"] != "en" || f.vals["VIGIA_ONE_FAMILY"] != "gcn" {
		t.Errorf("last good: %v %+v", f.vals, st)
	}
	if lg, _ := (confkit.DBLastGood{DB: w.st.db}).LoadLastGood(); strings.Contains(string(lg), os.Getenv("VIGIA_ONE_SECRET")) {
		t.Error("a secret reached the database")
	}
	// a command reads the copy but never writes it
	writeAtomic(t, path, "lang: pt\nfamily: bolha\n")
	if _, err := openConfigFile(path, w.st, false); err != nil {
		t.Fatal(err)
	}
	if lg, _ := (confkit.DBLastGood{DB: w.st.db}).LoadLastGood(); !strings.Contains(string(lg), "family: gcn") {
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

// TestStartConfig: the start without VIGIA_ONE_CONFIG is 0.12's (the environment alone); with
// it, the database opens first and the file goes over the environment; the commands (user
// included) read the same file, and the invitations service reads none.
func TestStartConfig(t *testing.T) {
	dir := t.TempDir()
	for k, v := range localEnv {
		t.Setenv(k, v)
	}
	t.Setenv("VIGIA_ONE_DATA_DIR", dir)
	t.Setenv("VIGIA_ONE_USERS_FILE", "")
	t.Setenv("VIGIA_ONE_DB", testDB(t, dir))
	t.Setenv("VIGIA_ONE_CONFIG", "")
	c, st, cf, err := startConfig()
	if err != nil || cf != nil || c.family != "gcn" || c.lang != "en" {
		t.Fatalf("no file: %v %v %+v", err, cf, comparable(c))
	}
	st.Close()

	path := filepath.Join(t.TempDir(), "vigia.yaml")
	writeAtomic(t, path, "family: bolha\nsign_in:\n  local: {users_file: "+filepath.Join(dir, "team.json")+"}\n")
	t.Setenv("VIGIA_ONE_CONFIG", path)
	c, st, cf, err = startConfig()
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
	cfg, get, _, st, err := commandConfig(true)
	if err != nil || cfg.family != "bolha" || !strings.HasSuffix(get("VIGIA_ONE_USERS_FILE"), "team.json") {
		t.Fatalf("command on a broken file: %v %+v", err, comparable(cfg))
	}
	st.Close()

	// a sign-in the file gets wrong: the user command says so in the file's words, no value
	writeAtomic(t, path, "family: bolha\nsign_in:\n  local: {totp_level: hunter2-SECRET}\n")
	err = runCommand([]string{"user", "list"}, nil, out)
	if err == nil || !strings.Contains(err.Error(), "sign_in.local.totp_level") || strings.Contains(err.Error(), "hunter2") {
		t.Errorf("user with a bad sign-in in the file: %v", err)
	}

	// the invitations service reads its variables only, whatever VIGIA_ONE_CONFIG says
	t.Setenv("VIGIA_ONE_CONFIG", "/nonexistent/vigia.yaml")
	inv := map[string]string{"VIGIA_ONE_INVITES_TOKEN": strings.Repeat("t", 32), "VIGIA_ONE_INVITES_CENTRAL_URL": "http://central:8080",
		"VIGIA_ONE_INVITES_CENTRAL_TOKEN": "x", "VIGIA_ONE_INVITES_PROJECT": "100000000000000001", "VIGIA_ONE_INVITES_PEOPLE_ORG": "100000000000000002",
		"VIGIA_ONE_INVITES_ADMIN_ORG": "100000000000000003", "VIGIA_ONE_INVITES_LOGIN_URL": "https://id.example.org"}
	for k, v := range inv {
		t.Setenv(k, v)
	}
	if _, err := loadInvitesConfig(os.Getenv); err != nil {
		t.Errorf("invites with VIGIA_ONE_CONFIG set: %v", err)
	}
}
