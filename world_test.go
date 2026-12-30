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
	"regexp"
	"slices"
	"strconv"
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

// world is the real server on TLS, with local accounts and its own database. Its settings
// (by CENTRALIZA_* name) are in centraliza.yaml at config, the rest of its variables in the
// environment: started through startConfig, as the binary starts.
type world struct {
	ts       *httptest.Server
	s        *server
	st       *store
	dir      string
	settings map[string]string
	config   string
}

func newWorld(t *testing.T, family string) *world {
	t.Helper()
	return newWorldEnv(t, family, nil)
}

// newWorldEnv is newWorld with some variables changed (dir: the data directory, set first). A
// setting (a non-secret key of centraliza.yaml) goes in the file, anything else in the environment;
// an empty value leaves it out.
func newWorldEnv(t *testing.T, family string, more func(dir string) map[string]string) *world {
	t.Helper()
	dir := t.TempDir()
	ts := httptest.NewUnstartedServer(nil)
	ts.StartTLS()
	t.Cleanup(ts.Close)
	env := map[string]string{"CENTRALIZA_LANG": "en", "CENTRALIZA_FAMILY": family, "CENTRALIZA_DATA_DIR": dir,
		"CENTRALIZA_DB": testDB(t, dir), "CENTRALIZA_BASE_URL": ts.URL, "CENTRALIZA_AUTH": "local",
		"CENTRALIZA_SECRET": strings.Repeat("s", 32), "CENTRALIZA_AUTH_KEY": strings.Repeat("k", 32), "CENTRALIZA_TOTP_LEVEL": "off",
		"CENTRALIZA_LISTEN": ":0"}
	if more != nil {
		maps.Copy(env, more(dir))
	}
	settings := map[string]string{}
	for k, v := range env {
		if fk, ok := keyOf(k); ok && !fk.secret {
			settings[k] = v
			continue
		}
		t.Setenv(k, v)
	}
	path := filepath.Join(dir, "centraliza.yaml")
	writeAtomic(t, path, settingsYAML(settings))
	t.Setenv("CENTRALIZA_CONFIG", path)
	return startWorld(t, &world{ts: ts, dir: dir, settings: settings, config: path})
}

// replica is a second server on the same file, environment and databases, with its own
// connections. It answers as if behind the same address.
func (w *world) replica(t *testing.T) *world {
	t.Helper()
	ts := httptest.NewUnstartedServer(nil)
	ts.StartTLS()
	t.Cleanup(ts.Close)
	return startWorld(t, &world{ts: ts, dir: w.dir, settings: w.settings, config: w.config})
}

func startWorld(t *testing.T, w *world) *world {
	t.Helper()
	cfg, st, _, err := startConfig()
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
	// a request with a token records its last use in the background: wait for that write
	// before TempDir removes the directory (registered after TempDir, so it runs first)
	t.Cleanup(s.close)
	t.Cleanup(s.tokens.Wait)
	w.ts.Config.Handler, w.s, w.st = s.routes(), s, st
	return w
}

// with is the world's settings changed by over (an empty value removes one), as centraliza.yaml.
func (w *world) with(over map[string]string) string {
	m := maps.Clone(w.settings)
	maps.Copy(m, over)
	return settingsYAML(m)
}

// settingsYAML writes settings as centraliza.yaml: by CENTRALIZA_* name (lists split as the variable
// splits them, end_session "on" as true), or by file key for the *_env names; an empty value
// is left out.
func settingsYAML(settings map[string]string) string {
	tree := map[string]any{}
	for name, v := range settings {
		if v == "" {
			continue
		}
		key := name
		var val any = v
		if fk, ok := keyOf(name); ok {
			key = fk.key
			switch leaf := key[strings.LastIndex(key, ".")+1:]; leaf {
			case "trusted_proxies", "global_admins", "roles", "sonda":
				val = strings.Split(v, ",")
			case "scopes":
				val = strings.Fields(v)
			case "end_session":
				val = v == "on"
			}
		}
		parts := strings.Split(key, ".")
		node := tree
		for _, p := range parts[:len(parts)-1] {
			if _, ok := node[p]; !ok {
				node[p] = map[string]any{}
			}
			node = node[p].(map[string]any)
		}
		node[parts[len(parts)-1]] = val
	}
	var b strings.Builder
	writeYAML(&b, tree, "")
	return b.String()
}

var plainYAML = regexp.MustCompile(`^[A-Za-z/][A-Za-z0-9_./:-]*$`)

// yamlScalar is s plain when YAML reads it back as the same string, else double quoted.
func yamlScalar(s string) string {
	if plainYAML.MatchString(s) && !slices.Contains([]string{"true", "false", "yes", "no", "on", "off", "null", "y", "n"}, strings.ToLower(s)) &&
		!strings.Contains(s, ": ") {
		return s
	}
	return strconv.Quote(s)
}

func writeYAML(b *strings.Builder, m map[string]any, indent string) {
	for _, k := range slices.Sorted(maps.Keys(m)) {
		switch v := m[k].(type) {
		case map[string]any:
			fmt.Fprintf(b, "%s%s:\n", indent, k)
			writeYAML(b, v, indent+"  ")
		case []string:
			q := make([]string, len(v))
			for i, e := range v {
				q[i] = yamlScalar(e)
			}
			fmt.Fprintf(b, "%s%s: [%s]\n", indent, k, strings.Join(q, ", "))
		case bool:
			fmt.Fprintf(b, "%s%s: %v\n", indent, k, v)
		case string:
			fmt.Fprintf(b, "%s%s: %s\n", indent, k, yamlScalar(v))
		}
	}
}

// signIn creates a local account at level and returns a client signed in as it.
func (w *world) signIn(t *testing.T, name, level string) *http.Client {
	t.Helper()
	l, err := auth.LocalFromEnv("CENTRALIZA", os.Getenv, w.dir)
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
