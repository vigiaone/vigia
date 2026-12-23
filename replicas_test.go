package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gitlab.gutocarvalho.net/open/base/goweb/pgkit/pgtest"
)

// TestReplicas: with CENTRALIZA_AUTH_DB two servers answer as one, the commands included, and
// what the data directory held is there (decision 0012).
func TestReplicas(t *testing.T) {
	const pw = "a good long password"
	run := func(args ...string) string {
		t.Helper()
		var out bytes.Buffer
		if err := runCommand(args, strings.NewReader(pw+"\n"), &out); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		return strings.TrimSpace(out.String())
	}
	w := newWorld(t, "gcn")
	run("org", "add", "acme", "Acme")
	run("user", "add", "ana", "admin", "--password-stdin")
	token := func(name string) string {
		out := run("token", "add", name, "--scope", "read", "--scope", "org:acme")
		return out[strings.LastIndex(out, "\n")+1:]
	}
	old := token("old")

	target := filepath.Join(t.TempDir(), "auth.db")
	if os.Getenv(pgtest.BackendEnv) == "postgres" {
		target = pgtest.DSN(t)
	}
	t.Setenv(authDBEnv, target)
	a := w.replica(t)
	// the second one has an empty folder, as a pod without a volume
	t.Setenv("CENTRALIZA_DATA_DIR", filepath.Join(t.TempDir(), "none"))
	b := w.replica(t)

	jar, _ := cookiejar.New(nil) // cookies don't look at the port: one browser, two replicas
	c := &http.Client{Transport: insecureClient.Transport, Jar: jar}
	post := func(x *world, path string, v url.Values) {
		t.Helper()
		req, _ := http.NewRequest("POST", x.ts.URL+path, strings.NewReader(v.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		req.Header.Set("Origin", x.ts.URL)
		res, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
	}
	get := func(x *world, path, tok string) int {
		t.Helper()
		req, _ := http.NewRequest("GET", x.ts.URL+path, nil)
		cl := c
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
			cl = insecureClient
		}
		res, err := cl.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, res.Body)
		res.Body.Close()
		if res.Request.URL.Path != path {
			return http.StatusFound // sent to the sign-in
		}
		return res.StatusCode
	}
	login := url.Values{"name": {"ana"}, "password": {pw}, "next": {"/"}}
	post(b, "/login", login)
	if x, y := get(a, "/acme/", ""), get(b, "/acme/", ""); x != 200 || y != 200 {
		t.Fatalf("signed in at one: %d %d", x, y)
	}
	post(a, "/logout", nil)
	if x, y := get(a, "/acme/", ""), get(b, "/acme/", ""); x == 200 || y == 200 {
		t.Fatalf("signed out at one: %d %d", x, y)
	}
	fresh := token("new")
	const api = "/api/v1/orgs/acme/registra"
	for i, x := range []*world{a, b} {
		for _, tok := range []string{old, fresh} {
			if code := get(x, api, tok); code != 200 {
				t.Fatalf("replica %d: a token answers %d", i, code)
			}
		}
	}
	run("token", "revoke", strings.Split(fresh, "_")[1])
	if x, y := get(a, api, fresh), get(b, api, fresh); x != 401 || y != 401 {
		t.Fatalf("a revoked token: %d %d", x, y)
	}
	// the command line disables the account under the open session
	post(a, "/login", login)
	run("user", "disable", "ana")
	if x, y := get(a, "/acme/", ""), get(b, "/acme/", ""); x == 200 || y == 200 {
		t.Fatalf("a disabled account: %d %d", x, y)
	}
	b.s.close() // a replica that lost the sign-in database takes no requests
	time.Sleep(1100 * time.Millisecond)
	if x, y := get(a, "/readyz", ""), get(b, "/readyz", ""); x != 200 || y != 503 {
		t.Fatalf("readyz: %d %d", x, y)
	}
}
