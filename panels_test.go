package main

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// The panel address is checked before it can land on every member's pages.
func TestCheckPanelURL(t *testing.T) {
	for _, ok := range []string{"https://monitora.example.org/", "http://10.0.0.5:8080/painel", "https://p.example.org/alfa?x=1"} {
		if err := checkPanelURL(ok); err != nil {
			t.Errorf("%q refused: %v", ok, err)
		}
	}
	for _, bad := range []string{"javascript:alert(1)", "ftp://x.example.org/", "https://", "//x.example.org/", "https://u:p@x.example.org/",
		"https://x.example.org/ a", "https://x.example.org/\"><script>", "data:text/html,x", "https://x.example.org/" + strings.Repeat("a", 300)} {
		if err := checkPanelURL(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

// install url sets, replaces and clears the link; only a live installation takes one.
func TestInstallURLCommand(t *testing.T) {
	w := newWorld(t, "gcn")
	in, _ := w.install(t, "alfa", "monitora")
	id := fmt.Sprint(in.ID)
	run := func(args ...string) error {
		return runCommand(append([]string{"install", "url"}, args...), nil, &bytes.Buffer{})
	}
	if err := run(id, "javascript:alert(1)"); err == nil {
		t.Error("javascript: accepted")
	}
	if err := run("999", "https://x.example.org/"); err == nil {
		t.Error("unknown installation accepted")
	}
	if err := run(id, "https://old.example.org/"); err != nil {
		t.Fatal(err)
	}
	if err := run(id, "https://monitora.example.org/"); err != nil {
		t.Fatal(err)
	}
	ins, _ := w.st.installations(context.Background(), "alfa")
	if len(ins) != 1 || ins[0].PanelURL != "https://monitora.example.org/" {
		t.Fatalf("after set: %+v", ins)
	}
	var out bytes.Buffer
	runCommand([]string{"install", "list", "alfa"}, nil, &out)
	if !strings.Contains(out.String(), "https://monitora.example.org/") {
		t.Errorf("install list: %q", out.String())
	}
	if err := run(id, "--clear"); err != nil {
		t.Fatal(err)
	}
	if ins, _ = w.st.installations(context.Background(), "alfa"); ins[0].PanelURL != "" {
		t.Errorf("after clear: %q", ins[0].PanelURL)
	}
	w.st.revokeInstallation(context.Background(), in.ID, time.Now())
	if err := run(id, "https://monitora.example.org/"); err == nil {
		t.Error("revoked installation took a link")
	}
}

// install rename changes the name alone: the token still works, a bad name, an unknown id and a
// revoked installation are refused.
func TestInstallRenameCommand(t *testing.T) {
	w := newWorld(t, "gcn")
	ctx := context.Background()
	in, token := w.install(t, "alfa", "monitora")
	other, _ := w.install(t, "beta", "monitora")
	id := fmt.Sprint(in.ID)
	run := func(args ...string) error {
		return runCommand(append([]string{"install", "rename"}, args...), nil, &bytes.Buffer{})
	}
	for _, bad := range [][]string{{id}, {"x", "novo"}, {id, " "}, {id, "a\nb"}, {id, strings.Repeat("a", 101)}, {"999", "novo"}} {
		if err := run(bad...); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if err := run(id, "monitora", "(casa)"); err != nil {
		t.Fatal(err)
	}
	got, err := w.st.installationByToken(ctx, token)
	if err != nil || got.ID != in.ID || got.Name != "monitora (casa)" {
		t.Errorf("after rename: %+v, %v", got, err)
	}
	if ins, _ := w.st.installations(ctx, "beta"); len(ins) != 1 || ins[0].Name != other.Name {
		t.Errorf("another organization's installation changed: %+v", ins)
	}
	w.st.revokeInstallation(ctx, in.ID, time.Now())
	if err := run(id, "outro"); err == nil {
		t.Error("revoked installation renamed")
	}
}

// The module page links the app's panel when one is set, only for its organization, and
// never for a revoked installation; the org page and the API carry it too.
func TestModulePanelLink(t *testing.T) {
	w := newWorld(t, "gcn")
	ctx := context.Background()
	in, _ := w.install(t, "alfa", "monitora")
	w.install(t, "beta", "monitora")
	if err := w.st.setPanelURL(ctx, in.ID, "https://monitora.example.org/"); err != nil {
		t.Fatal(err)
	}
	admin := w.signIn(t, "ana", "admin")
	page := func(path string) string {
		t.Helper()
		res, err := admin.Get(w.ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		return readAll(res)
	}
	link := `href="https://monitora.example.org/" target="_blank" rel="noopener noreferrer"`
	if p := page("/alfa/monitora?lang=pt"); !strings.Contains(p, link) || !strings.Contains(p, "Abrir o painel do módulo") || !strings.Contains(p, "VPN") {
		t.Errorf("alfa monitora lacks the panel link")
	}
	if p := page("/alfa/?lang=pt"); !strings.Contains(p, link) {
		t.Errorf("alfa org page lacks the panel link")
	}
	if p := page("/beta/monitora"); strings.Contains(p, "monitora.example.org") {
		t.Errorf("beta shows alfa's panel")
	}
	if p := page("/alfa/rastreia"); strings.Contains(p, "monitora.example.org") {
		t.Errorf("rastreia shows monitora's panel")
	}
	var out bytes.Buffer
	if err := runCommand([]string{"token", "add", "claude", "--scope", "read", "--scope", "org:alfa"}, nil, &out); err != nil {
		t.Fatal(err)
	}
	if res, body := get(t, w.ts.URL+"/api/v1/orgs/alfa", "Authorization", "Bearer "+strings.TrimSpace(out.String())); res.StatusCode != 200 ||
		!strings.Contains(strings.ReplaceAll(body, " ", ""), `"panel_url":"https://monitora.example.org/"`) {
		t.Errorf("API: %d %s", res.StatusCode, body)
	}
	w.st.revokeInstallation(ctx, in.ID, time.Now())
	if p := page("/alfa/monitora"); strings.Contains(p, "monitora.example.org") {
		t.Errorf("revoked installation still linked")
	}
	if p := page("/alfa/"); strings.Contains(p, "monitora.example.org") {
		t.Errorf("revoked installation still linked on the org page")
	}
}
