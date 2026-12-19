package main

import (
	"context"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"gitlab.gutocarvalho.net/open/gcn/goweb/auth"
)

// Without VIGIA_ONE_INVITES_URL there is no people page and no link to it.
func TestPeopleOff(t *testing.T) {
	w := newWorld(t, "gcn")
	w.install(t, "alfa", "registra")
	admin := w.signIn(t, "ana", "admin")
	res, _ := admin.Get(w.ts.URL + "/alfa/people")
	if res.StatusCode != 404 {
		t.Fatalf("people page without the service: %d", res.StatusCode)
	}
	res.Body.Close()
	res, _ = admin.Get(w.ts.URL + "/alfa/")
	if body := readAll(res); strings.Contains(body, "/alfa/people") {
		t.Fatal("a link to a page that doesn't exist")
	}
}

func TestPeoplePage(t *testing.T) {
	_, svc, _ := newInvitesWorld(t)
	t.Setenv("VIGIA_ONE_INVITES_URL", svc.URL)
	t.Setenv("VIGIA_ONE_INVITES_TOKEN", svcToken)
	w := newWorld(t, "gcn")
	ctx := context.Background()
	if err := w.st.orgs.Ensure(ctx, auth.Org{Slug: "alfa", Name: "Alfa", ProviderID: fcAlfa}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := w.st.orgs.Ensure(ctx, auth.Org{Slug: "solta", Name: "Solta"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if res, _ := get(t, w.ts.URL+"/alfa/people"); res.StatusCode == 200 {
		t.Fatal("the people page is public")
	}
	admin := w.signIn(t, "ana", "admin") // a local global administrator: not an account of the central
	res, _ := admin.Get(w.ts.URL + "/alfa/")
	if body := readAll(res); !strings.Contains(body, `href="/alfa/people"`) {
		t.Fatalf("no link to the people page:\n%s", body)
	}
	res, _ = admin.Get(w.ts.URL + "/alfa/people")
	body := readAll(res)
	if res.StatusCode != 200 || !strings.Contains(body, translations["en"]["err_not_central"]) || strings.Contains(body, `name="email"`) {
		t.Fatalf("a local account on the people page: %d\n%s", res.StatusCode, body)
	}
	// an organization not bound to the central has no people page
	res, _ = admin.Get(w.ts.URL + "/solta/people")
	if res.StatusCode != 404 {
		t.Fatalf("an organization without a central id: %d", res.StatusCode)
	}
	res.Body.Close()
	// the forms need CSRF: a cross-site POST never reaches the service
	req, _ := http.NewRequest("POST", w.ts.URL+"/alfa/people/invite", strings.NewReader(url.Values{"email": {"x@y.co"}, "role": {"viewer"}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	res, err := admin.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 403 {
		t.Fatalf("cross-site POST: %d", res.StatusCode)
	}
	// someone without a role there doesn't learn the page exists
	ed := w.signIn(t, "bia", "editor")
	res, _ = ed.Get(w.ts.URL + "/alfa/people")
	if res.StatusCode != 404 {
		t.Fatalf("an outsider: %d", res.StatusCode)
	}
	res.Body.Close()
}

func TestPeopleLog(t *testing.T) {
	w := newWorld(t, "gcn")
	w.install(t, "alfa", "registra")
	w.install(t, "beta", "registra")
	ctx, at := context.Background(), time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	for i, l := range []peopleLog{{Org: "alfa", Actor: "ana", Action: "invite", Target: "x@y.co", Role: "viewer", At: at},
		{Org: "beta", Actor: "zé", Action: "remove", Target: "123", At: at}, {Org: "alfa", Actor: "ana", Action: "role", Target: "456", Role: "admin", At: at.Add(time.Minute)}} {
		if err := w.st.addPeopleLog(ctx, l); err != nil {
			t.Fatal(i, err)
		}
	}
	got, err := w.st.peopleLog(ctx, "alfa", 10)
	if err != nil || len(got) != 2 || got[0].Action != "role" || got[1].Target != "x@y.co" || !got[1].At.Equal(at) {
		t.Fatalf("alfa's log: %v %+v", err, got)
	}
}

func TestPeopleNotices(t *testing.T) {
	for _, k := range peopleNotices {
		if translations["pt"][k] == "" || translations["en"][k] == "" {
			t.Errorf("notice %s has no text", k)
		}
	}
	if validNotice("<script>") || validNotice("title") {
		t.Fatal("a notice outside the list")
	}
	for _, code := range []string{"forbidden", "self", "last_owner", "member", "address", "invalid", "too_many_invites", "too_many_changes", "central", "whatever"} {
		if n := noticeFor(invitesAnswer{Status: 400, Code: code}, "done_x"); !validNotice(n) {
			t.Errorf("code %s gives %s", code, n)
		}
	}
}

// The page as a central admin sees it: forms for the others, none on their own row, and none
// on an owner's row when they are not an owner.
func TestPeopleTemplate(t *testing.T) {
	tmpl, err := parseTemplates()
	if err != nil {
		t.Fatal(err)
	}
	p := page{Lang: "en", Family: "gcn", T: translations["en"], Org: auth.Org{Slug: "alfa", Name: "Alfa", ProviderID: fcAlfa}, Role: auth.OrgAdmin,
		People: &peopleView{You: "2", Roles: orgRoles[1:], Notice: "done_invited", Members: []memberView{
			{UserID: "1", Name: "Ana", Email: "ana@x.co", Role: "owner"}, {UserID: "2", Name: "Rui", Email: "rui@x.co", Role: "admin"},
			{UserID: "3", Name: "Eva <b>", Email: "eva@x.co", Role: "editor"}},
			Log: []peopleLog{{Actor: "rui@x.co", Action: "invite", Target: "eva@x.co", Role: "editor", At: time.Now()}}}}
	var b strings.Builder
	if err := tmpl.ExecuteTemplate(&b, "people.html", p); err != nil {
		t.Fatal(err)
	}
	body := b.String()
	for _, want := range []string{`action="/alfa/people/invite"`, `action="/alfa/people/3/role"`, `action="/alfa/people/3/remove"`,
		"Eva &lt;b&gt;", translations["en"]["done_invited"], translations["en"]["log_invite"]} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	for _, not := range []string{`/alfa/people/1/`, `/alfa/people/2/`, `<option value="owner"`} {
		if strings.Contains(body, not) {
			t.Errorf("an admin's page has %q", not)
		}
	}
}

// The session says admin, the service says no longer: only the notice, no form.
func TestPeopleForbiddenView(t *testing.T) {
	tmpl, err := parseTemplates()
	if err != nil {
		t.Fatal(err)
	}
	p := page{Lang: "en", Family: "gcn", T: translations["en"], Org: auth.Org{Slug: "alfa", Name: "Alfa", ProviderID: fcAlfa},
		People: &peopleView{Notice: "err_forbidden"}}
	var b strings.Builder
	if err := tmpl.ExecuteTemplate(&b, "people.html", p); err != nil {
		t.Fatal(err)
	}
	if body := b.String(); !strings.Contains(body, template.HTMLEscapeString(translations["en"]["err_forbidden"])) || strings.Contains(body, "<form method=\"post\" action=\"/alfa/people") {
		t.Fatalf("forbidden view:\n%s", body)
	}
}
