package main

import (
	"strings"
	"testing"

	"gitlab.gutocarvalho.net/open/base/goweb/auth"
)

// Every page of an organization has the bar, with its own link marked, and every module that can
// report has its link there; a page that is not an organization's has no bar.
func TestModuleBar(t *testing.T) {
	for c := range components {
		found := false
		for _, m := range modules {
			found = found || m.Path == "/"+c
		}
		if !found {
			t.Errorf("%s has no link in the bar", c)
		}
	}
	w := newWorld(t, "gcn")
	w.install(t, "alfa", "rastreia")
	admin := w.signIn(t, "ana", "admin")
	page := func(path string) string {
		res, err := admin.Get(w.ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		return readAll(res)
	}
	paths := []string{"/alfa/", "/alfa/connections", "/alfa/agent"}
	for _, m := range modules {
		paths = append(paths, "/alfa"+m.Path)
	}
	for _, at := range paths {
		body := page(at + "?lang=pt")
		i, m := strings.Index(body, `<nav class="orgnav"`), strings.Index(body, `<nav class="mods"`)
		if i < 0 || m < i {
			t.Errorf("%s: no bar", at)
			continue
		}
		bar := body[i : m+strings.Index(body[m:], "</nav>")]
		if strings.Contains(body[m:m+strings.Index(body[m:], "</nav>")], `href="/alfa/"`) {
			t.Errorf("%s: the overview is among the modules", at)
		}
		for _, to := range paths {
			if !strings.Contains(bar, `href="`+to+`"`) {
				t.Errorf("%s: no link to %s", at, to)
			}
		}
		if strings.Count(bar, "aria-current") != 1 || !strings.Contains(bar, `href="`+at+`" aria-current="page"`) {
			t.Errorf("%s: the current page is not the one marked: %s", at, bar)
		}
	}
	for _, at := range []string{"/release-notes", "/api-docs", "/nobody/"} {
		if body := page(at); strings.Contains(body, `class="mods"`) || strings.Contains(body, `class="orgnav"`) {
			t.Errorf("%s: a bar without an organization", at)
		}
	}
}

// Who sees the people link is who the route lets in.
func TestPeopleLink(t *testing.T) {
	org := auth.Org{Slug: "alfa", ProviderID: "1"}
	for _, c := range []struct {
		p    page
		want bool
	}{
		{page{Invites: true, Org: org, Role: auth.OrgOwner}, true},
		{page{Invites: true, Org: org, Role: auth.OrgAdmin}, true},
		{page{Invites: true, Org: org}, true}, // a global administrator
		{page{Invites: true, Org: org, Role: auth.OrgViewer}, false},
		{page{Invites: true, Org: org, Role: auth.OrgEditor}, false},
		{page{Org: org, Role: auth.OrgOwner}, false},
		{page{Invites: true, Org: auth.Org{Slug: "alfa"}, Role: auth.OrgOwner}, false},
	} {
		if c.p.CanPeople() != c.want {
			t.Errorf("role %q, invites %v, provider %q: %v", c.p.Role, c.p.Invites, c.p.Org.ProviderID, !c.want)
		}
	}
}
