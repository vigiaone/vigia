package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gitlab.gutocarvalho.net/open/base/goweb/auth"
	"gitlab.gutocarvalho.net/open/base/goweb/pgkit/pgtest"
	"gitlab.gutocarvalho.net/open/base/goweb/report"
)

// insecureClient talks to the tests' TLS servers (their certificate is self-signed).
var insecureClient = &http.Client{
	Transport:     &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}, // #nosec G402 -- test servers only
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// testDB is a SQLite file, or with GOWEB_TEST_BACKEND=postgres a throwaway PostgreSQL database.
func testDB(t *testing.T, dir string) string {
	t.Helper()
	if os.Getenv(pgtest.BackendEnv) != "postgres" {
		return filepath.Join(dir, "vigia-one.db")
	}
	if os.Getenv(pgtest.Env) == "" {
		t.Fatalf("%s=postgres needs %s", pgtest.BackendEnv, pgtest.Env)
	}
	return pgtest.DSN(t)
}

// world is the real server on TLS, with local accounts and its own database.
type world struct {
	ts  *httptest.Server
	s   *server
	st  *store
	dir string
}

func newWorld(t *testing.T, family string) *world {
	t.Helper()
	return newWorldEnv(t, family, nil)
}

// newWorldEnv is newWorld with some variables changed (dir: the data directory, set first).
func newWorldEnv(t *testing.T, family string, more func(dir string) map[string]string) *world {
	t.Helper()
	dir := t.TempDir()
	// registered after TempDir, so it runs before the directory is removed
	t.Cleanup(func() { waitTokenWrites(dir) })
	ts := httptest.NewUnstartedServer(nil)
	ts.StartTLS()
	t.Cleanup(ts.Close)
	env := map[string]string{"VIGIA_ONE_LANG": "en", "VIGIA_ONE_FAMILY": family, "VIGIA_ONE_DATA_DIR": dir,
		"VIGIA_ONE_DB": testDB(t, dir), "VIGIA_ONE_BASE_URL": ts.URL, "VIGIA_ONE_AUTH": "local",
		"VIGIA_ONE_SECRET": strings.Repeat("s", 32), "VIGIA_ONE_AUTH_KEY": strings.Repeat("k", 32), "VIGIA_ONE_TOTP_LEVEL": "off",
		"VIGIA_ONE_LISTEN": ":0"}
	if more != nil {
		maps.Copy(env, more(dir))
	}
	for k, v := range env {
		t.Setenv(k, v)
	}
	cfg, err := loadConfig(true)
	if err != nil {
		t.Fatal(err)
	}
	st, err := openStore(cfg.db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	tmpl, err := parseTemplates()
	if err != nil {
		t.Fatal(err)
	}
	s, err := newServer(cfg, st, tmpl)
	if err != nil {
		t.Fatal(err)
	}
	ts.Config.Handler = s.routes()
	return &world{ts: ts, s: s, st: st, dir: dir}
}

// waitTokenWrites waits until goweb's background writes to tokens.json are over. A request with
// a token records its last use in a goroutine (auth.Tokens.check → touch) that writes a
// .tokens-* temporary file and tokens.json.lock in the data directory; a test that ends right
// after such a request would race TempDir's RemoveAll ("directory not empty"). The goroutine
// starts before the response is sent, so 50 ms without either file means it is done. No
// tokens.json: no token was ever made, so nothing to wait for.
func waitTokenWrites(dir string) {
	if _, err := os.Stat(filepath.Join(dir, "tokens.json")); err != nil {
		return
	}
	busy := func() bool {
		if _, err := os.Stat(filepath.Join(dir, "tokens.json.lock")); err == nil {
			return true
		}
		m, _ := filepath.Glob(filepath.Join(dir, ".tokens-*"))
		return len(m) > 0
	}
	quiet, deadline := time.Time{}, time.Now().Add(5*time.Second)
	for time.Now().Before(deadline) {
		if busy() {
			quiet = time.Time{}
		} else if quiet.IsZero() {
			quiet = time.Now()
		} else if time.Since(quiet) >= 50*time.Millisecond {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// signIn creates a local account at level and returns a client signed in as it.
func (w *world) signIn(t *testing.T, name, level string) *http.Client {
	t.Helper()
	l, err := auth.LocalFromEnv("VIGIA_ONE", os.Getenv, w.dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := auth.RunCLI(l.Store, []string{"add", name, level, "--password-stdin"}, strings.NewReader("a good long password\n"), io.Discard); err != nil {
		t.Fatal(err)
	}
	return w.logIn(t, name)
}

// logIn signs an existing local account in on a new cookie jar.
func (w *world) logIn(t *testing.T, name string) *http.Client {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Transport: insecureClient.Transport, Jar: jar}
	req, _ := http.NewRequest("POST", w.ts.URL+"/login", strings.NewReader(url.Values{"name": {name}, "password": {"a good long password"}, "next": {"/"}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("sign-in: %d", res.StatusCode)
	}
	return c
}

// install creates an organization (if needed) and an installation, and returns its token.
func (w *world) install(t *testing.T, orgSlug, component string) (installation, string) {
	t.Helper()
	ctx := context.Background()
	if err := w.st.orgs.Ensure(ctx, auth.Org{Slug: orgSlug, Name: strings.ToUpper(orgSlug)}, time.Now()); err != nil {
		t.Fatal(err)
	}
	in, token, err := w.st.addInstallation(ctx, orgSlug, component, "test", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return in, token
}

func (w *world) send(t *testing.T, token, component string, body []byte) (int, string) {
	t.Helper()
	req, _ := http.NewRequest("POST", w.ts.URL+report.Path+component, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := insecureClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func round(status string, to string) json.RawMessage {
	r := report.RegistraRound{Status: status}
	if status == "published" {
		r.PublishedAt = time.Date(2026, 12, 18, 15, 0, 0, 0, time.UTC)
		r.Items = []report.RegistraItem{{App: "psono-server", Name: "Cofre", From: "6.1.0", To: to, Family: "bolha"}}
	} else {
		r.RetractedAt = time.Date(2026, 12, 18, 16, 0, 0, 0, time.UTC)
	}
	b, _ := json.Marshal(r)
	return b
}

var batchN int

func batch(component string, items ...report.Item) []byte {
	batchN++
	b := report.Batch{Schema: report.Version, Component: component, AppVersion: "0.8.0", Instance: "i",
		BatchID: fmt.Sprintf("%032x", batchN), SentAt: time.Now(), Items: items}
	out, _ := json.Marshal(b)
	return out
}

func item(key string, data json.RawMessage) report.Item {
	return report.Item{Kind: report.KindRegistraRound, Key: key, At: time.Now(), Data: data}
}
