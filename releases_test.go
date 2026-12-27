package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gitlab.gutocarvalho.net/open/base/goweb/auth"
	"gitlab.gutocarvalho.net/open/base/goweb/report"
)

func TestLatestOf(t *testing.T) {
	for _, c := range []struct{ declared, tags, want string }{
		{"1.4.1\n", "1.4.0-9 1.4.1-3943 1.4.1-4081 latest", "1.4.1-4081"},
		{"1.4.1", "1.4.1-4081 1.4.2-4090", "1.4.1-4081"}, // 1.4.2 was taken back
		{"1.5.0", "1.4.1-4081 1.4.1-dev", "1.4.1-4081"},  // the image is still being built
		{"1.10.0", "1.9.0-1 1.10.0-2", "1.10.0-2"},
		{"1.10.0", "1.10.0 1.9.0-1", "1.9.0-1"}, // not a build tag
		{"", "1.0.0-1", ""},
		{"1.0.0", "latest", ""},
	} {
		got, err := latestOf(c.declared, strings.Fields(c.tags))
		if got != c.want || (err != nil) != (c.want == "") {
			t.Errorf("%q %q: %q %v", c.declared, c.tags, got, err)
		}
	}
}

func TestIsNewer(t *testing.T) {
	for _, c := range []struct {
		running, latest string
		want            bool
	}{
		{"1.4.0-3829", "1.4.1-4080", true}, {"1.4.1-3943", "1.4.1-4081", false}, {"1.9.0-1", "1.10.0-1", true},
		{"2.0.0-1", "1.9.9-9", false}, {"1.0.0-dev", "1.1.0-3", false}, {"", "1.1.0-3", false}, {"1.0.0-1", "", false},
	} {
		if got := isNewer(c.running, c.latest); got != c.want {
			t.Errorf("%s → %s: %v", c.running, c.latest, got)
		}
	}
}

// upstream is a forge and its registry in one: registra has two pages of tags, atualiza no
// VERSION, rastreia an oversized one, monitora's token is refused.
func upstream(t *testing.T) *releaseCheck {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != "vigia" || r.Header.Get("Cookie") != "" {
			t.Errorf("request says more than it should: %v", r.Header)
		}
		switch p := r.URL.Path; {
		case strings.HasSuffix(p, "/atualiza/-/raw/main/VERSION"):
			http.NotFound(w, r)
		case strings.HasSuffix(p, "/rastreia/-/raw/main/VERSION"):
			io.WriteString(w, strings.Repeat("1", releasesBody+1))
		case strings.HasSuffix(p, "/-/raw/main/VERSION"):
			io.WriteString(w, "1.4.1\n")
		case p == "/jwt/auth" && strings.Contains(r.URL.RawQuery, "monitora"):
			w.WriteHeader(http.StatusForbidden)
		case p == "/jwt/auth":
			io.WriteString(w, `{"token":"anon"}`)
		case r.Header.Get("Authorization") != "Bearer anon":
			w.WriteHeader(http.StatusUnauthorized)
		case r.URL.Query().Get("last") == "":
			// where the next page is, the answer says; the client must not go there
			w.Header().Set("Link", `<https://elsewhere.invalid/x>; rel="next"`)
			io.WriteString(w, `{"tags":["1.3.0-1","1.4.0-2"]}`)
		default:
			fmt.Fprintf(w, `{"tags":["1.4.1-7","1.4.2-8"],"last":%q}`, r.URL.Query().Get("last"))
		}
	}))
	t.Cleanup(srv.Close)
	c := newReleaseCheck()
	c.forge, c.registry = srv.URL, srv.URL
	return c
}

func TestReleaseLookup(t *testing.T) {
	c := upstream(t)
	c.latest = map[string]string{"atualiza": "1.0.0-1"}
	err := c.lookup(context.Background())
	if err == nil {
		t.Fatal("the failures were not reported")
	}
	for _, want := range []string{"atualiza: VERSION: status 404", "rastreia: VERSION: answer too large", "monitora: tags: status 403"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error lacks %q: %v", want, err)
		}
	}
	for comp, want := range map[string]string{"registra": "1.4.1-7", "centraliza": "1.4.1-7", "atualiza": "1.0.0-1", "rastreia": "", "monitora": ""} {
		if got := c.of(comp); got != want {
			t.Errorf("%s: %q, want %q", comp, got, want)
		}
	}
	var off *releaseCheck
	if off.of("registra") != "" {
		t.Error("a lookup that is off knows a version")
	}
}

func TestUpdatesCheckOff(t *testing.T) {
	if w := newWorld(t, "gcn"); w.s.latest == nil {
		t.Error("the lookup is off by default")
	}
	f, err := parseConfigFile([]byte("updates: {check: false}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if c, err := loadConfigFrom(f.over(func(string) string { return "" }), false); err != nil || c.updatesCheck {
		t.Errorf("updates.check: false left it on (%v)", err)
	}
}

// The installations page: where each runs and both versions for everyone, the notice only for
// those who can update.
func TestInstallationVersions(t *testing.T) {
	w := newWorld(t, "gcn")
	in, _ := w.install(t, "acme", "registra")
	w.s.latest.latest = map[string]string{"registra": "1.4.1-7", "centraliza": "999.0.0-1"}
	in.Runtime = report.RuntimeKubernetes
	b := report.Batch{BatchID: strings.Repeat("a", 32), AppVersion: "1.4.0-3", Instance: "x"}
	if err := w.st.ingest(context.Background(), in, b, w.s.now()); err != nil {
		t.Fatal(err)
	}
	p := page{T: w.s.texts["en"], Lang: "en", Family: "gcn", Version: version, ShortVer: "1.12.0"}
	p.Org.Slug, p.Org.Name = "acme", "ACME"
	ins, st, err := w.s.loadInstalls(context.Background(), "acme", w.s.now())
	if err != nil || len(ins) != 1 || !ins[0].Update || ins[0].Latest != "1.4.1-7" || ins[0].Runtime != "kubernetes" || st.Updates != 1 {
		t.Fatalf("%+v %+v %v", ins, st, err)
	}
	p.Installs, p.OrgStats = ins, st
	for role, notice := range map[string]bool{"": true, "owner": true, "admin": true, "editor": false, "viewer": false} {
		p.Role = auth.OrgRole(role)
		var out strings.Builder
		if err := w.s.tmpl.ExecuteTemplate(&out, "org.html", p); err != nil {
			t.Fatal(err)
		}
		html := out.String()
		for _, want := range []string{">Kubernetes<", "1.4.0-3", "1.4.1-7", "new version", `class="ver"`} {
			if !strings.Contains(html, want) {
				t.Errorf("%q: the page lacks %q", role, want)
			}
		}
		if got := strings.Contains(html, w.s.texts["en"]["upd_one"]); got != notice {
			t.Errorf("%q: notice %v", role, got)
		}
	}

	// an app that stops saying where it runs (an older version put back) is not left with the old answer
	in.Runtime = ""
	b.BatchID = strings.Repeat("b", 32)
	if err := w.st.ingest(context.Background(), in, b, w.s.now()); err != nil {
		t.Fatal(err)
	}
	if err := w.st.revokeInstallation(context.Background(), in.ID, w.s.now()); err != nil {
		t.Fatal(err)
	}
	if ins, st, _ = w.s.loadInstalls(context.Background(), "acme", w.s.now()); ins[0].Runtime != "" || ins[0].Latest != "" || st.Updates != 0 {
		t.Errorf("revoked: %+v %+v", ins[0], st)
	}
}

// The header of a batch reaches the list, and a value that isn't one of ours doesn't.
func TestIngestRuntime(t *testing.T) {
	w := newWorld(t, "gcn")
	_, token := w.install(t, "acme", "registra")
	for i, c := range []struct{ header, want string }{{"docker", "docker"}, {"<script>", ""}, {"host", "host"}} {
		body := fmt.Sprintf(`{"schema":%d,"component":"registra","app_version":"1.4.1-1","instance":"x","batch_id":"%032d","sent_at":"2026-12-27T10:00:00Z","items":[{"kind":"round","key":"1","at":"2026-12-27T10:00:00Z","data":%s}]}`,
			report.Version, i, round("published", "6.2.0"))
		req, _ := http.NewRequest("POST", w.ts.URL+report.Path+"registra", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set(report.RuntimeHeader, c.header)
		res, err := insecureClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusAccepted {
			t.Fatalf("status %d", res.StatusCode)
		}
		if ins, _ := w.st.installations(context.Background(), "acme"); ins[0].Runtime != c.want {
			t.Errorf("%q kept as %q", c.header, ins[0].Runtime)
		}
	}
}
