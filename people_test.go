package main

import (
	"context"
	"html/template"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gitlab.gutocarvalho.net/open/base/goweb/auth"
)

// Without CENTRALIZA_INVITES_URL there is no people page and no link to it.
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
	w := newWorldEnv(t, "gcn", func(string) map[string]string {
		return map[string]string{"CENTRALIZA_INVITES_URL": svc.URL, "CENTRALIZA_INVITES_TOKEN": svcToken}
	})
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
	if res.StatusCode != 200 || !strings.Contains(body, w.s.texts["en"]["err_not_central"]) || strings.Contains(body, `name="email"`) {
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

// Strix vuln-0002 (20/12): a removal the central applied but whose answer was lost still ends
// the person's access, and only for someone who was a member of this organization before.
// removeMember's 200 is what makes change() run endAccess (sessions and tokens).
func TestRemovalAnswerLost(t *testing.T) {
	f, svc, _ := newInvitesWorld(t)
	var lose, abort atomic.Bool // the next DELETE reaches the service, its answer becomes a 504 (lose) or a cut connection (abort)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete && (lose.Load() || abort.Load()) {
			rec := httptest.NewRecorder()
			httputil.NewSingleHostReverseProxy(mustURL(t, svc.URL)).ServeHTTP(rec, r)
			lose.Store(false)
			if abort.Swap(false) {
				panic(http.ErrAbortHandler) // the client gets an error, no answer at all
			}
			http.Error(w, "gateway timeout", http.StatusGatewayTimeout)
			return
		}
		httputil.NewSingleHostReverseProxy(mustURL(t, svc.URL)).ServeHTTP(w, r)
	}))
	t.Cleanup(proxy.Close)
	s := &server{invites: newInvitesClient(proxy.URL, svcToken)}
	ctx := context.Background()
	rui := "oidc:500000002" // admin of alfa

	// eva, an editor of alfa: the central removes her, the answer is lost
	lose.Store(true)
	ans, email, err := s.removeMember(ctx, "alfa", alfaMembers, rui, "500000003")
	if err != nil || ans.Status != 200 || email != "eva@alfa.example" || f.roleOf("500000003", fcAlfa) != "" {
		t.Fatalf("lost answer: %v %+v %q, role now %q", err, ans, email, f.roleOf("500000003", fcAlfa))
	}
	// the retry: she is no longer a member, so nothing is ended for her a second time
	if ans, _, _ := s.removeMember(ctx, "alfa", alfaMembers, rui, "500000003"); ans.Status == 200 {
		t.Fatalf("retry of a removal already done: %+v", ans)
	}
	// zé owns beta and was never a member of alfa: alfa's admin naming him ends nothing,
	// whatever the answer
	lose.Store(true)
	if ans, _, _ := s.removeMember(ctx, "alfa", alfaMembers, rui, "500000004"); ans.Status == 200 || f.roleOf("500000004", fcBeta) != "owner" {
		t.Fatalf("a member of another organization: %+v, beta role %q", ans, f.roleOf("500000004", fcBeta))
	}
	lose.Store(false)
	// a refusal leaves the member in place: not a removal (an admin may not remove an owner)
	if ans, _, _ := s.removeMember(ctx, "alfa", alfaMembers, rui, "500000001"); ans.Status != 403 || f.roleOf("500000001", fcAlfa) != "owner" {
		t.Fatalf("an owner by an admin: %+v", ans)
	}
	// the connection is cut after the central applied it: the client's error path
	f.give("500000003", fcAlfa, "viewer")
	abort.Store(true)
	if ans, email, err := s.removeMember(ctx, "alfa", alfaMembers, rui, "500000003"); err != nil || ans.Status != 200 || email != "eva@alfa.example" || f.roleOf("500000003", fcAlfa) != "" {
		t.Fatalf("cut connection: %v %+v %q", err, ans, email)
	}
	// the plain path: the service answers 200
	f.give("500000003", fcAlfa, "viewer")
	if ans, email, err := s.removeMember(ctx, "alfa", alfaMembers, rui, "500000003"); err != nil || ans.Status != 200 || email != "eva@alfa.example" {
		t.Fatalf("plain removal: %v %+v %q", err, ans, email)
	}
}

func mustURL(t *testing.T, s string) *url.URL {
	t.Helper()
	u, err := url.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return u
}
