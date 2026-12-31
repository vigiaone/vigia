package main

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gitlab.gutocarvalho.net/open/base/goweb/auth"
	"gitlab.gutocarvalho.net/open/base/goweb/pgkit/pgtest"
)

// The identity of the platform: everything a person, a token, a database or another app
// already holds. Pinned as literals before the 1.0 rename (decision 0011) and kept byte for
// byte after it: the rename moves where settings and secrets are read from, never these. The
// variables are named through idVar (identity_env_test.go), the only name this file does not
// spell out.

var (
	idSecret  = strings.Repeat("s", 40)
	idAuthKey = strings.Repeat("k", 40)
)

// idStart writes settings as the platform's settings file (any name: the variable points at
// it), sets env (by suffix) on a clean environment and starts the configuration as the server
// does.
func idStart(t *testing.T, dir, settings string, env map[string]string) (config, *store) {
	t.Helper()
	clearAppEnv(t)
	path := filepath.Join(dir, "config", "settings.yaml")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	writeAtomic(t, path, settings)
	t.Setenv(idVar("CONFIG"), path)
	for k, v := range env {
		t.Setenv(idVar(k), v)
	}
	c, st, _, err := startConfig()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return c, st
}

// TestProductionIdentity: app.vigia.one's shape (OIDC at the central, roles per organization,
// the invitations service) and the local-accounts shape keep the same sign-in identity: the
// app name goweb names the cookies and signs them with, the session secret, the files, the
// TOTP sealing key, the API token prefix, the callback the central has registered.
func TestProductionIdentity(t *testing.T) {
	configSettle = -1

	t.Run("oidc", func(t *testing.T) {
		dir := t.TempDir()
		// the central: discovery only, enough for /login to send the browser there
		var issuer string
		central := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"issuer": issuer, "authorization_endpoint": issuer + "/oauth/v2/authorize",
				"token_endpoint": issuer + "/oauth/v2/token", "jwks_uri": issuer + "/oauth/v2/keys", "end_session_endpoint": issuer + "/oidc/v1/end_session"})
		}))
		t.Cleanup(central.Close)
		issuer = central.URL
		c, st := idStart(t, dir, `base_url: https://app.vigia.example
lang: pt
family: gcn
trusted_proxies: ["172.31.253.0/24"]
sign_in:
  type: oidc
  client_id: "404566475513266178"
  global_admins: ["oidc:404518134130343938"]
  oidc:
    issuer: `+issuer+`
    scopes: [openid, profile, email]
    org_roles_claim: "urn:zitadel:iam:org:project:404566475311939586:roles"
    end_session: true
    prompt: login
invites:
  url: http://invites.example:8080
`, map[string]string{"LISTEN": ":8080", "DATA_DIR": dir, "DB": testDB(t, dir), "SECRET": idSecret,
			"CLIENT_SECRET": "client-secret-value", "INVITES_TOKEN": strings.Repeat("i", 64)})

		if c.auth.App != "vigia-one" || !bytes.Equal(c.auth.Secret, []byte(idSecret)) || c.auth.SessionsFile != filepath.Join(dir, "sessions.json") ||
			fmt.Sprint(c.auth.GlobalAdmins) != "[oidc:404518134130343938]" || c.auth.BaseURL != "https://app.vigia.example" {
			t.Fatalf("sign-in: %+v", comparable(c))
		}
		o, ok := c.auth.Provider.(*auth.OIDC)
		if !ok || o.ClientID != "404566475513266178" || o.ClientSecret != "client-secret-value" ||
			o.OrgRolesClaim != "urn:zitadel:iam:org:project:404566475311939586:roles" {
			t.Fatalf("provider: %+v", c.auth.Provider)
		}
		if c.invitesURL != "http://invites.example:8080" || c.invitesToken != strings.Repeat("i", 64) {
			t.Fatalf("invites: %q", c.invitesURL)
		}
		tk := c.apiTokens()
		if tk.Prefix != "vigia-one" || tk.Path != filepath.Join(dir, "tokens.json") || fmt.Sprint(tk.TrustedProxies) != "[172.31.253.0/24]" {
			t.Fatalf("API tokens: %+v", tk)
		}

		tmpl, err := parseTemplates()
		if err != nil {
			t.Fatal(err)
		}
		s, err := newServer(c, st, tmpl)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.tokens.Wait)
		rec := httptest.NewRecorder()
		s.routes().ServeHTTP(rec, httptest.NewRequest("GET", "https://app.vigia.example/login", nil))
		loc, err := url.Parse(rec.Header().Get("Location"))
		if err != nil || !strings.HasPrefix(loc.String(), issuer+"/oauth/v2/authorize?") {
			t.Fatalf("/login: %d %q", rec.Code, rec.Header().Get("Location"))
		}
		// the redirect URI registered at the central for the app app.vigia.one
		if q := loc.Query(); q.Get("redirect_uri") != "https://app.vigia.example/auth/callback" || q.Get("client_id") != "404566475513266178" ||
			q.Get("scope") != "openid profile email" || q.Get("prompt") != "login" {
			t.Fatalf("authorize: %v", q)
		}
		if cs := rec.Header().Values("Set-Cookie"); !slices.ContainsFunc(cs, func(v string) bool { return strings.HasPrefix(v, "__Host-vigia-one-state=") }) {
			t.Fatalf("cookies %v", cs)
		}
	})

	t.Run("local", func(t *testing.T) {
		dir := t.TempDir()
		c, st := idStart(t, dir, `base_url: https://vigia.example
lang: en
trusted_proxies: [127.0.0.1]
sign_in:
  type: local
  local: {totp_level: "off"}
`, map[string]string{"DATA_DIR": dir, "DB": testDB(t, dir), "SECRET": idSecret, "AUTH_KEY": idAuthKey})

		if c.auth.App != "vigia-one" || c.auth.SessionsFile != filepath.Join(dir, "sessions.json") || c.listen != ":8080" {
			t.Fatalf("sign-in: %+v", comparable(c))
		}
		l, ok := localProvider(c.auth)
		if !ok || l.Store.(*auth.FileStore).Path != filepath.Join(dir, "users.json") || l.RequireTOTP != auth.TOTPOff || localID(l) != "local" {
			t.Fatalf("local accounts: %+v", l)
		}
		// sha256 of the AUTH_KEY: the key the TOTP secrets in users.json are sealed with
		if got := hex.EncodeToString(l.Key); got != "dc4c5d17d972b66638dd360cf701ca3d0d7ef3b06c5156cd4de5da931555d567" {
			t.Fatalf("TOTP sealing key %s", got)
		}
		// the same as goweb's own reading of the variables 0.13 ran on
		old := map[string]string{"X_BASE_URL": "https://vigia.example", "X_SECRET": idSecret, "X_AUTH_KEY": idAuthKey, "X_AUTH": "local", "X_TOTP_LEVEL": "off"}
		oc, err := auth.FromEnv("X", func(k string) string { return old[k] }, dir)
		if err != nil {
			t.Fatal(err)
		}
		ol, _ := localProvider(oc)
		if !bytes.Equal(oc.Secret, c.auth.Secret) || oc.SessionsFile != c.auth.SessionsFile || !bytes.Equal(ol.Key, l.Key) {
			t.Fatal("sign-in differs from goweb's own")
		}

		tmpl, err := parseTemplates()
		if err != nil {
			t.Fatal(err)
		}
		s, err := newServer(c, st, tmpl)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.tokens.Wait)
		rec := httptest.NewRecorder()
		s.routes().ServeHTTP(rec, httptest.NewRequest("GET", "https://vigia.example/login", nil))
		if cs := rec.Header().Values("Set-Cookie"); !slices.ContainsFunc(cs, func(v string) bool { return strings.HasPrefix(v, "__Host-vigia-one") }) {
			t.Fatalf("cookies %v", cs)
		}
		if langCookie != "vigia-one-lang" {
			t.Fatalf("language cookie %s", langCookie)
		}
	})
}

// TestDefaultDatabaseName: without the DSN, the SQLite file is <data dir>/vigia-one.db, so an
// existing one is found.
func TestDefaultDatabaseName(t *testing.T) {
	clearAppEnv(t)
	t.Setenv(idVar("DATA_DIR"), "/srv/data")
	if envDB() != "/srv/data/vigia-one.db" {
		t.Fatal(envDB())
	}
	clearAppEnv(t)
	if envDB() != "data/vigia-one.db" {
		t.Fatal(envDB())
	}
}

// TestStoreIdentity: the tables and, on PostgreSQL, the migration names a database made by
// 0.14 carries; a new step appends, never renames.
func TestStoreIdentity(t *testing.T) {
	st, err := openStore(testDB(t, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	q := `SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'`
	pg := os.Getenv(pgtest.BackendEnv) == "postgres"
	if pg {
		q = `SELECT table_name FROM information_schema.tables WHERE table_schema = current_schema()`
	}
	names := func(q string) []string {
		rows, err := st.db.Query(q)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var n string
			if err := rows.Scan(&n); err != nil {
				t.Fatal(err)
			}
			out = append(out, n)
		}
		slices.Sort(out)
		return out
	}
	want := []string{"auth_org_names", "auth_orgs", "batches", "confkit_last_good", "dropped", "installations", "items", "panel_links", "people_log", "runtimes"}
	if pg {
		want = append(want, "schema_migrations")
		slices.Sort(want)
	}
	if got := names(q); !slices.Equal(got, want) {
		t.Fatalf("tables %v, want %v", got, want)
	}
	if pg {
		if got := names(`SELECT name FROM schema_migrations`); fmt.Sprint(got) != "[goweb-auth-orgs-1 goweb-auth-orgs-2 goweb-confkit-1 vigia-one-1 vigia-one-2 vigia-one-3 vigia-one-4]" {
			t.Fatalf("migrations %v", got)
		}
	}
}

// pinnedToken is an installation token as an app holds it in VIGIA_CENTRAL_TOKEN, and
// pinnedHash its sha256 as the database holds it.
const (
	pinnedToken = "vo1_identity-pinned-token-0123456789abcdefghijklmn"
	pinnedHash  = "5096b9d8b4d346f2440b29b74b79a7a9bb2abfbb625f23c70c0a536628030d25"
)

// TestReportIdentity: what the family's apps send to https://app.vigia.one with their
// VIGIA_CENTRAL_TOKEN keeps arriving: the path, the Bearer token, the token's form and how the
// database finds it.
func TestReportIdentity(t *testing.T) {
	w := newWorld(t, "gcn")
	ctx := context.Background()
	if hashToken(pinnedToken) != pinnedHash || tokenPrefix != "vo1_" {
		t.Fatalf("token hash %s, prefix %s", hashToken(pinnedToken), tokenPrefix)
	}
	if err := w.st.orgs.Ensure(ctx, auth.Org{Slug: "gcn", Name: "GCN"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	// a row as 0.14 wrote it: the hash only
	if _, err := w.st.db.Exec(w.st.q(`INSERT INTO installations (org, component, name, token_hash, created_at) VALUES (?, ?, ?, ?, ?)`),
		"gcn", "registra", "registra.example", pinnedHash, ts(time.Now())); err != nil {
		t.Fatal(err)
	}
	body := batch("registra", item("r-1", round("published", "6.2.0")))
	req, _ := http.NewRequest("POST", w.ts.URL+"/api/ingest/v1/registra", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+pinnedToken)
	res, err := insecureClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusAccepted {
		t.Fatalf("ingest with the pinned token: %d", res.StatusCode)
	}
	// a new installation's token has the same form and is kept the same way
	_, tok, err := w.st.addInstallation(ctx, "gcn", "monitora", "monitora.example", time.Now())
	if err != nil || !strings.HasPrefix(tok, "vo1_") {
		t.Fatalf("new token %v", err)
	}
	var n int
	if err := w.st.db.QueryRow(w.st.q(`SELECT COUNT(*) FROM installations WHERE token_hash = ?`), hashToken(tok)).Scan(&n); err != nil || n != 1 {
		t.Fatalf("new token's hash: %v %d", err, n)
	}
	// what install add tells the operator to put in the app
	var out bytes.Buffer
	if err := runCommand([]string{"install", "add", "gcn", "atualiza", "atualiza.example"}, nil, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "VIGIA_CENTRAL_TOKEN") || !strings.Contains(out.String(), "\nvo1_") {
		t.Fatalf("install add: %s", out.String())
	}
}

// TestInvitesIdentity: the invitations service's contract with the platform: its routes, the
// Bearer token compared by hash, the actor as "oidc:<central id>", the defaults it signs and
// names invitations with.
func TestInvitesIdentity(t *testing.T) {
	_, ts, v := newInvitesWorld(t)
	_, r := v.routes()
	var routes []string
	for _, rt := range r.Routes() {
		routes = append(routes, rt.String())
	}
	if fmt.Sprint(routes) != "[DELETE /api/v1/orgs/{org}/members/{user} GET /api/v1/openapi.json GET /api/v1/orgs/{org}/members POST /api/v1/orgs/{org}/members PUT /api/v1/orgs/{org}/members/{user}]" {
		t.Fatalf("routes %v", routes)
	}
	if v.cfg.source != "oidc" || v.cfg.appName != "vigia" || v.cfg.listen != ":8080" {
		t.Fatalf("defaults: source %q, app name %q, listen %q", v.cfg.source, v.cfg.appName, v.cfg.listen)
	}
	call := func(token, actor string) int {
		req, _ := http.NewRequest("GET", ts.URL+"/api/v1/orgs/300000001/members", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("X-Actor", actor)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if c := call(svcToken, "oidc:500000001"); c != 200 {
		t.Fatalf("owner: %d", c)
	}
	if c := call("wrong", "oidc:500000001"); c != 401 {
		t.Fatalf("wrong token: %d", c)
	}
	if c := call(svcToken, "local:500000001"); c != 403 {
		t.Fatalf("an actor outside the central: %d", c)
	}
	res, err := http.Get(ts.URL + "/healthz")
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("healthz: %v", err)
	}
	res.Body.Close()
}
