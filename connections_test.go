package main

import (
	"strings"
	"testing"

	"gitlab.gutocarvalho.net/open/base/goweb/auth"
)

// The role map is the four roles in rank order, with the viewer's own marked and none other; a
// global administrator (empty role) marks none.
func TestRoleRows(t *testing.T) {
	want := []string{"owner", "admin", "editor", "viewer"}
	for _, c := range []struct {
		role auth.OrgRole
		cur  string // the role expected to be marked, "" for none
	}{
		{auth.OrgOwner, "owner"}, {auth.OrgAdmin, "admin"}, {auth.OrgEditor, "editor"},
		{auth.OrgViewer, "viewer"}, {"", ""},
	} {
		rows := roleRows(c.role)
		if len(rows) != len(want) {
			t.Fatalf("role %q: %d rows", c.role, len(rows))
		}
		marked := ""
		n := 0
		for i, r := range rows {
			if r.Role != want[i] {
				t.Errorf("role %q: row %d is %q, want %q", c.role, i, r.Role, want[i])
			}
			if r.Current {
				marked, n = r.Role, n+1
			}
		}
		if n > 1 || marked != c.cur {
			t.Errorf("role %q: marked %q (%d), want %q", c.role, marked, n, c.cur)
		}
	}
}

// The connections page is read only, open to a viewer, and says the apps reached with the same
// sign-in: Sonda is connected only where the file names it, the role map is always there, and the
// people note is only for who may manage people.
func TestConnectionsPage(t *testing.T) {
	const at = "https://sonda.example.org/login?provider=vigia&next=/alfa/"
	w := newWorldEnv(t, "gcn", func(string) map[string]string {
		return map[string]string{"CENTRALIZA_SONDA": "alfa=" + at}
	})
	w.install(t, "alfa", "rastreia")
	w.install(t, "beta", "rastreia")
	admin := w.signIn(t, "ana", "admin") // a global administrator reaches every organization
	page := func(path string) string {
		res, err := admin.Get(w.ts.URL + path + "?lang=pt")
		if err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != 200 {
			t.Fatalf("%s: %d", path, res.StatusCode)
		}
		return readAll(res)
	}
	alfa := page("/alfa/connections")
	// the role map (all four roles and their allows) and both apps are on the page
	for _, want := range []string{"Conexões", "Vigia", "Sonda", "dono", "admin", "editor", "leitura",
		"Tudo, inclusive donos", "não muda nada"} {
		if !strings.Contains(alfa, want) {
			t.Errorf("/alfa/connections: missing %q", want)
		}
	}
	// Sonda is connected here: its link is present, and it is not called "not connected"
	if !strings.Contains(alfa, strings.ReplaceAll(at, "&", "&amp;")) || strings.Contains(alfa, "Não conectado") {
		t.Errorf("/alfa/connections: Sonda should be connected")
	}
	// on beta the file names no Sonda: it is shown, but not connected, with no link
	beta := page("/beta/connections")
	if strings.Contains(beta, "sonda.example.org") || !strings.Contains(beta, "Não conectado") {
		t.Errorf("/beta/connections: Sonda should not be connected")
	}
	// no raw i18n keys leaked into either page
	for _, body := range []string{alfa, beta} {
		if strings.Contains(body, "conn_allow_") || strings.Contains(body, "conn_title") {
			t.Error("a raw text key reached the page")
		}
	}
}

// The page carries no affordance to change anything (it is read only), and renders in English too.
func TestConnectionsReadOnly(t *testing.T) {
	w := newWorld(t, "gcn")
	w.install(t, "alfa", "rastreia")
	admin := w.signIn(t, "ana", "admin")
	res, err := admin.Get(w.ts.URL + "/alfa/connections?lang=en")
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != 200 {
		t.Fatalf("status %d", res.StatusCode)
	}
	body := readAll(res)
	if !strings.Contains(body, "Connections") || !strings.Contains(body, "Sees the panels and pages") {
		t.Error("the page or its role map is missing in English")
	}
	// no form and no state-changing method: the page only shows
	if strings.Contains(body, "<form") || strings.Contains(body, `method="post"`) {
		// the sign-out form lives in base.html's header; look only at main
		if i := strings.Index(body, "<main>"); i >= 0 {
			if main := body[i:]; strings.Contains(main, "<form") {
				t.Error("the connections page has a form")
			}
		}
	}
}
