package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"gitlab.gutocarvalho.net/open/base/goweb/auth"
	"gitlab.gutocarvalho.net/open/base/goweb/report"
)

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
	w.s.latest.Known(map[string]string{"registra": "1.4.1-7", "centraliza": "999.0.0-1"})
	in.Runtime = report.RuntimeKubernetes
	b := report.Batch{BatchID: strings.Repeat("a", 32), AppVersion: "1.4.0-3", Instance: "x"}
	if err := w.st.ingest(context.Background(), in, b, w.s.now()); err != nil {
		t.Fatal(err)
	}
	p := page{T: w.s.texts["en"], Lang: "en", Family: "gcn", Version: version}
	p.Org.Slug, p.Org.Name = "acme", "ACME"
	ins, st, err := w.s.loadInstalls(context.Background(), "acme", w.s.now())
	if err != nil || len(ins) != 1 || !ins[0].Update || ins[0].Latest != "1.4.1-7" || ins[0].Runtime != "kubernetes" || st.Updates != 1 {
		t.Fatalf("%+v %+v %v", ins, st, err)
	}
	p.Installs, p.OrgStats = ins, st
	for role, notice := range map[string]bool{"": true, "owner": true, "admin": true, "editor": false, "viewer": false} {
		p.Role = auth.OrgRole(role)
		p.Release = w.s.latest.View("centraliza", "1.13.0-1", "en", role == "")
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
		if got := strings.Contains(html, "new version 999.0.0"); got != (role == "") {
			t.Errorf("%q: the platform's own notice %v", role, got)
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
