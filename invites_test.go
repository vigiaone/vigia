package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"gitlab.gutocarvalho.net/open/base/goweb/api"
)

// fakeCentral is the part of Zitadel's API the invitations service uses, in memory.
type fakeCentral struct {
	t       *testing.T
	mu      sync.Mutex
	token   string
	project string
	pgrants map[string]string // org -> project grant id
	users   map[string]*fakeUser
	grants  map[string]*fakeGrant
	invited map[string]string // user id -> url template of the last invitation
	named   map[string]string // user id -> application name of the last invitation
	// lag: after a role change or removal, the next lag grant searches still show the state
	// from before it (the real central's searches may trail a write)
	lag       int
	stale     []any
	staleLeft int
	next      int
}

type fakeUser struct {
	id, org, email, name string
	verified, password   bool
}

type fakeGrant struct {
	id, user, org, pgrant string
	roles                 []string
	seq                   int // grows with every change of the grant, as the central's
}

const (
	fcProject = "100000001"
	fcAdmin   = "200000001" // the administrators' organization
	fcPeople  = "200000002"
	fcAlfa    = "300000001"
	fcBeta    = "300000002"
	fcNone    = "300000009" // an organization without the project
)

func newFakeCentral(t *testing.T) (*fakeCentral, *httptest.Server) {
	f := &fakeCentral{t: t, token: "central-machine-token", project: fcProject, next: 900000000,
		pgrants: map[string]string{fcAlfa: "400000001", fcBeta: "400000002"},
		users:   map[string]*fakeUser{}, grants: map[string]*fakeGrant{}, invited: map[string]string{}, named: map[string]string{}}
	ts := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(ts.Close)
	return f, ts
}

func (f *fakeCentral) id() string { f.next++; return fmt.Sprint(f.next) }

// search is what the grants search answers for org now.
func (f *fakeCentral) search(org string) []any {
	var res []any
	for _, g := range f.grants {
		if g.org == org {
			u := f.users[g.user]
			res = append(res, map[string]any{"id": g.id, "userId": g.user, "displayName": u.name, "email": u.email,
				"roleKeys": slices.Clone(g.roles), "orgId": g.org, "projectGrantId": g.pgrant, // orgId: the granting org, as Zitadel
				"details": map[string]any{"sequence": fmt.Sprint(g.seq)}})
		}
	}
	return res
}

func (f *fakeCentral) user(id, org, email string, verified bool) {
	f.users[id] = &fakeUser{id: id, org: org, email: email, name: strings.Split(email, "@")[0], verified: verified}
}

func (f *fakeCentral) give(user, org, role string) {
	g := &fakeGrant{id: f.id(), user: user, org: org, pgrant: f.pgrants[org], roles: []string{role}}
	f.grants[g.id] = g
}

func (f *fakeCentral) roleOf(user, org string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, g := range f.grants {
		if g.user == user && g.org == org {
			return g.roles[0]
		}
	}
	return ""
}

func (f *fakeCentral) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Header.Get("Authorization") != "Bearer "+f.token {
		http.Error(w, `{"code":16}`, http.StatusUnauthorized)
		return
	}
	var in map[string]any
	_ = json.NewDecoder(r.Body).Decode(&in)
	org := r.Header.Get("x-zitadel-orgid")
	out := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	userJSON := func(u *fakeUser) map[string]any {
		m := map[string]any{"userId": u.id, "username": u.email, "details": map[string]any{"resourceOwner": u.org},
			"human": map[string]any{"profile": map[string]any{"displayName": u.name}, "email": map[string]any{"email": u.email, "isVerified": u.verified}}}
		if u.password {
			m["human"].(map[string]any)["passwordChanged"] = "2026-12-19T00:00:00Z"
		}
		return m
	}
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	switch {
	case r.Method == "POST" && r.URL.Path == "/v2/users":
		q := in["queries"].([]any)[0].(map[string]any)["emailQuery"].(map[string]any)
		var res []any
		for _, u := range f.users {
			if strings.EqualFold(u.email, q["emailAddress"].(string)) {
				res = append(res, userJSON(u))
			}
		}
		out(map[string]any{"result": res})
	case r.Method == "GET" && len(parts) == 3 && parts[0] == "v2":
		u, ok := f.users[parts[2]]
		if !ok {
			http.NotFound(w, r)
			return
		}
		out(map[string]any{"user": userJSON(u)})
	case r.Method == "POST" && r.URL.Path == "/v2/users/human":
		o := in["organization"].(map[string]any)["orgId"].(string)
		e := in["email"].(map[string]any)["email"].(string)
		id := f.id()
		f.user(id, o, e, false)
		out(map[string]any{"userId": id})
	case r.Method == "POST" && len(parts) == 4 && parts[3] == "invite_code":
		if u := f.users[parts[2]]; u == nil || u.password {
			http.Error(w, `{"code":9,"message":"User is already initialized (COMMAND-EF34g)"}`, http.StatusBadRequest)
			return
		}
		f.invited[parts[2]] = in["sendCode"].(map[string]any)["urlTemplate"].(string)
		f.named[parts[2]] = in["sendCode"].(map[string]any)["applicationName"].(string)
		out(map[string]any{})
	case r.Method == "POST" && r.URL.Path == "/management/v1/projects/"+f.project+"/grants/_search":
		var res []any
		for o, id := range f.pgrants {
			res = append(res, map[string]any{"grantId": id, "grantedOrgId": o, "grantedOrgName": "Org " + o, "state": "PROJECT_GRANT_STATE_ACTIVE"})
		}
		out(map[string]any{"result": res})
	case r.Method == "POST" && r.URL.Path == "/management/v1/users/grants/_search":
		if f.staleLeft > 0 {
			f.staleLeft--
			out(map[string]any{"result": f.stale})
			return
		}
		out(map[string]any{"result": f.search(org)})
	case r.Method == "POST" && len(parts) == 5 && parts[4] == "grants":
		if org == fcAdmin || org == fcPeople {
			http.Error(w, `{"code":7}`, http.StatusForbidden)
			return
		}
		g := &fakeGrant{id: f.id(), user: parts[3], org: org, pgrant: in["projectGrantId"].(string)}
		for _, x := range in["roleKeys"].([]any) {
			g.roles = append(g.roles, x.(string))
		}
		f.grants[g.id] = g
		out(map[string]any{"userGrantId": g.id})
	case (r.Method == "PUT" || r.Method == "DELETE") && len(parts) == 6 && parts[4] == "grants":
		if f.lag > 0 {
			f.stale, f.staleLeft = f.search(org), f.lag
		}
		g, ok := f.grants[parts[5]]
		if !ok || g.org != org || g.user != parts[3] {
			http.NotFound(w, r)
			return
		}
		if r.Method == "DELETE" {
			delete(f.grants, g.id)
		} else if nr := in["roleKeys"].([]any)[0].(string); len(g.roles) == 1 && g.roles[0] == nr {
			http.Error(w, `{"code":9,"message":"User grant has not been changed (COMMAND-Rs8fy)"}`, http.StatusBadRequest)
			return
		} else {
			g.roles = []string{in["roleKeys"].([]any)[0].(string)}
			g.seq++
			out(map[string]any{"details": map[string]any{"sequence": fmt.Sprint(g.seq)}})
			return
		}
		out(map[string]any{})
	default:
		f.t.Errorf("fake central: unexpected %s %s", r.Method, r.URL.Path)
		http.NotFound(w, r)
	}
}

const svcToken = "the-platform-token-for-the-invites-service"

// People of the tests: ana owns alfa, rui is admin there, eva is an editor; zé lives in beta
// and has no role in alfa; root is the service's global administrator; adminsec lives in
// the administrators' organization.
func newInvitesWorld(t *testing.T) (*fakeCentral, *httptest.Server, *invites) {
	f, cts := newFakeCentral(t)
	f.user("500000001", fcAlfa, "ana@alfa.example", true)
	f.user("500000002", fcAlfa, "rui@alfa.example", true)
	f.user("500000003", fcAlfa, "eva@alfa.example", true)
	f.user("500000004", fcBeta, "ze@beta.example", true)
	f.user("500000005", fcAdmin, "adminsec@vigia.example", true)
	f.user("500000006", fcPeople, "dup@example.com", true)
	f.user("500000007", fcBeta, "DUP@example.com", true)
	f.user("500000008", fcBeta, "pend@beta.example", false) // typed in at beta, never confirmed
	f.user("500000009", fcPeople, "victim@corp.example", false)
	f.users["500000009"].password = true // mallory: invited once, then changed her own e-mail to the victim's
	f.user("500000010", fcAdmin, "ops@vigia.example", true)
	f.give("500000010", fcAlfa, "admin") // an instance administrator who also has a role in alfa
	f.give("500000001", fcAlfa, "owner")
	f.give("500000002", fcAlfa, "admin")
	f.give("500000003", fcAlfa, "editor")
	f.give("500000004", fcBeta, "owner")
	doc := invitesYAML(cts.URL) + "  global_admins: [\"500000099\"]\n  per_org_hour: 20\n  total_hour: 100\n"
	env := map[string]string{"CENTRALIZA_INVITES_TOKEN": svcToken, "CENTRALIZA_INVITES_CENTRAL_TOKEN": f.token}
	cfg, err := loadInvitesConfig([]byte(doc), func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	v := newInvites(cfg)
	h, _ := v.routes()
	ts := httptest.NewServer(h)
	t.Cleanup(ts.Close)
	return f, ts, v
}

func svcCall(t *testing.T, ts *httptest.Server, method, path, actor, body string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(method, ts.URL+path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+svcToken)
	if actor != "" {
		req.Header.Set("X-Actor", "oidc:"+actor)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var p struct {
		Error  string `json:"error"`
		Result string `json:"result"`
	}
	_ = json.NewDecoder(res.Body).Decode(&p)
	return res.StatusCode, p.Error + p.Result
}

const alfaMembers = "/api/v1/orgs/" + fcAlfa + "/members"

func TestInvitesRules(t *testing.T) {
	f, ts, _ := newInvitesWorld(t)
	const ana, rui, eva, ze, root = "500000001", "500000002", "500000003", "500000004", "500000099"
	f.user(root, fcPeople, "root@vigia.example", true) // the global administrator's own account
	betaMembers := "/api/v1/orgs/" + fcBeta + "/members"
	cases := []struct {
		name, method, path, actor, body string
		status                          int
		code                            string
	}{
		{"no token is refused", "", alfaMembers, ana, "", 401, "unauthorized"},
		{"a local account is not a central one", "GET", alfaMembers, "", "", 403, "forbidden"},
		{"an editor may not", "GET", alfaMembers, eva, "", 403, "forbidden"},
		{"someone of another organization may not", "GET", alfaMembers, ze, "", 403, "forbidden"},
		{"the administrators' organization is not a target", "GET", "/api/v1/orgs/" + fcAdmin + "/members", root, "", 404, "not_found"},
		{"the people organization is not a target", "GET", "/api/v1/orgs/" + fcPeople + "/members", root, "", 404, "not_found"},
		{"an organization without the project", "GET", "/api/v1/orgs/" + fcNone + "/members", root, "", 404, "not_found"},
		{"a path that is not an id", "GET", "/api/v1/orgs/alfa/members", root, "", 404, "not_found"},
		{"an admin may not give owner", "POST", alfaMembers, rui, `{"email":"new@x.example","role":"owner"}`, 403, "forbidden"},
		{"an admin may not change an owner", "PUT", alfaMembers + "/" + ana, rui, `{"role":"viewer"}`, 403, "forbidden"},
		{"an admin may not remove an owner", "DELETE", alfaMembers + "/" + ana, rui, "", 403, "forbidden"},
		{"nobody changes their own role", "PUT", alfaMembers + "/" + rui, rui, `{"role":"editor"}`, 403, "self"},
		{"not even the owner", "DELETE", alfaMembers + "/" + ana, ana, "", 403, "self"},
		{"a global administrator does not invite themselves", "POST", betaMembers, root, `{"email":"root@vigia.example","role":"owner"}`, 403, "self"},
		{"nor does the owner", "POST", alfaMembers, ana, `{"email":"ANA@alfa.example","role":"owner"}`, 403, "self"},
		{"nor an admin", "POST", alfaMembers, rui, `{"email":"rui@alfa.example","role":"admin"}`, 403, "self"},
		{"the last owner stays", "PUT", alfaMembers + "/" + ana, root, `{"role":"admin"}`, 409, "last_owner"},
		{"the last owner is not removed", "DELETE", alfaMembers + "/" + ana, root, "", 409, "last_owner"},
		{"a role that doesn't exist", "PUT", alfaMembers + "/" + eva, ana, `{"role":"god"}`, 422, "invalid"},
		{"unknown fields", "PUT", alfaMembers + "/" + eva, ana, `{"role":"viewer","org":"x"}`, 400, "bad_json"},
		{"not a member", "PUT", alfaMembers + "/" + ze, ana, `{"role":"viewer"}`, 404, "not_found"},
		{"an address with a name", "POST", alfaMembers, ana, `{"email":"Eve <eve@x.example>","role":"viewer"}`, 422, "invalid"},
		{"two accounts with the address", "POST", alfaMembers, ana, `{"email":"dup@example.com","role":"viewer"}`, 409, "address"},
		{"an administrator's account", "POST", alfaMembers, ana, `{"email":"adminsec@vigia.example","role":"viewer"}`, 409, "address"},
		{"an account in pessoas that took someone's address", "POST", alfaMembers, ana, `{"email":"victim@corp.example","role":"viewer"}`, 409, "address"},
		{"an administrator's role here is not touched from here", "PUT", alfaMembers + "/500000010", ana, `{"role":"viewer"}`, 403, "forbidden"},
		{"nor removed", "DELETE", alfaMembers + "/500000010", ana, "", 403, "forbidden"},
		{"someone else's unconfirmed account", "POST", alfaMembers, ana, `{"email":"pend@beta.example","role":"viewer"}`, 409, "address"},
		{"already a member", "POST", alfaMembers, ana, `{"email":"EVA@alfa.example","role":"viewer"}`, 409, "member"},
		{"the same role again is not an error", "PUT", alfaMembers + "/" + eva, ana, `{"role":"editor"}`, 200, "changed"},
		{"an admin changes an editor", "PUT", alfaMembers + "/" + eva, rui, `{"role":"viewer"}`, 200, "changed"},
		{"an admin invites someone of another organization", "POST", alfaMembers, rui, `{"email":"ze@beta.example","role":"editor"}`, 200, "invited"},
		{"the owner removes an admin", "DELETE", alfaMembers + "/" + rui, ana, "", 200, "removed"},
		{"rui no longer manages, at once", "GET", alfaMembers, rui, "", 403, "forbidden"},
		{"the owner gives owner", "PUT", alfaMembers + "/" + ze, ana, `{"role":"owner"}`, 200, "changed"},
		{"with two owners one may step down", "PUT", alfaMembers + "/" + ana, ze, `{"role":"admin"}`, 200, "changed"},
	}
	for _, c := range cases {
		var status int
		var code string
		if c.method == "" {
			res, err := http.Get(ts.URL + c.path)
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
			status, code = res.StatusCode, "unauthorized"
		} else {
			status, code = svcCall(t, ts, c.method, c.path, c.actor, c.body)
		}
		if status != c.status || code != c.code {
			t.Errorf("%s: %d %q, want %d %q", c.name, status, code, c.status, c.code)
		}
	}
	if f.roleOf(eva, fcAlfa) != "viewer" || f.roleOf(ze, fcAlfa) != "owner" || f.roleOf(ana, fcAlfa) != "admin" || f.roleOf(rui, fcAlfa) != "" {
		t.Errorf("roles after the cases: eva %s ze %s ana %s rui %s", f.roleOf(eva, fcAlfa), f.roleOf(ze, fcAlfa), f.roleOf(ana, fcAlfa), f.roleOf(rui, fcAlfa))
	}
	if f.roleOf("500000009", fcAlfa) != "" || f.roleOf("500000010", fcAlfa) != "admin" {
		t.Error("a refused person got or lost a role")
	}
	if f.roleOf(root, fcBeta) != "" || f.roleOf(root, fcAlfa) != "" {
		t.Error("the global administrator gave themselves a role")
	}
	if f.roleOf(ze, fcBeta) != "owner" {
		t.Error("an invitation changed the person's own organization")
	}
	if len(f.invited) != 0 {
		t.Errorf("people who already had an account got an invitation: %v", f.invited)
	}
}

func TestInvitesNewPerson(t *testing.T) {
	f, ts, _ := newInvitesWorld(t)
	if s, code := svcCall(t, ts, "POST", alfaMembers, "500000001", `{"email":" Nova@Example.com ","role":"editor"}`); s != 200 || code != "invited" {
		t.Fatalf("invite: %d %s", s, code)
	}
	f.mu.Lock()
	var nova *fakeUser
	for _, u := range f.users {
		if u.email == "nova@example.com" {
			nova = u
		}
	}
	f.mu.Unlock()
	if nova == nil || nova.org != fcPeople {
		t.Fatalf("the new account must live in the people organization: %+v", nova)
	}
	if f.roleOf(nova.id, fcAlfa) != "editor" {
		t.Fatal("no role for the new person")
	}
	tpl := f.invited[nova.id]
	if !strings.HasPrefix(tpl, "https://central.example/ui/v2/login/verify?") || !strings.Contains(tpl, "{{.Code}}") || !strings.Contains(tpl, "invite=true") {
		t.Fatalf("invitation link: %q", tpl)
	}
	if got := f.named[nova.id]; got != "vigia · Org "+fcAlfa {
		t.Fatalf("the invitation does not name the organization: %q", got)
	}
	// someone who never finished signing up, invited by another organization, gets it again
	delete(f.invited, nova.id)
	if s, code := svcCall(t, ts, "POST", "/api/v1/orgs/"+fcBeta+"/members", "500000004", `{"email":"nova@example.com","role":"viewer"}`); s != 200 || code != "invited" {
		t.Fatalf("second invite: %d %s", s, code)
	}
	if f.invited[nova.id] == "" || f.roleOf(nova.id, fcBeta) != "viewer" {
		t.Fatal("a pending person was not invited again")
	}
	// a lost invitation: inviting the pending member again resends it, the role stays
	delete(f.invited, nova.id)
	if s, code := svcCall(t, ts, "POST", alfaMembers, "500000001", `{"email":"nova@example.com","role":"admin"}`); s != 200 || code != "invited" {
		t.Fatalf("resend: %d %s", s, code)
	}
	if f.invited[nova.id] == "" || f.roleOf(nova.id, fcAlfa) != "editor" {
		t.Fatalf("resend: invited %q, role %s", f.invited[nova.id], f.roleOf(nova.id, fcAlfa))
	}
	// once confirmed, it's a member like any other
	f.mu.Lock()
	nova.verified = true
	f.mu.Unlock()
	if s, code := svcCall(t, ts, "POST", alfaMembers, "500000001", `{"email":"nova@example.com","role":"admin"}`); s != 409 || code != "member" {
		t.Fatalf("confirmed member: %d %s", s, code)
	}
	if len(f.users) != 11 {
		t.Fatalf("an account was made twice: %d accounts", len(f.users))
	}
}

func TestInvitesLimit(t *testing.T) {
	_, ts, v := newInvitesWorld(t)
	v.cfg.perOrgHour, v.cfg.totalHour = 5, 8
	v.now = func() time.Time { return time.Date(2026, 12, 19, 10, 5, 0, 0, time.UTC) }
	for i := range 5 {
		if s, code := svcCall(t, ts, "POST", alfaMembers, "500000001", fmt.Sprintf(`{"email":"p%d@example.com","role":"viewer"}`, i)); s != 200 {
			t.Fatalf("invite %d: %d %s", i, s, code)
		}
	}
	if s, code := svcCall(t, ts, "POST", alfaMembers, "500000001", `{"email":"p9@example.com","role":"viewer"}`); s != 429 || code != "too_many_invites" {
		t.Fatalf("over the organization's limit: %d %s", s, code)
	}
	beta := "/api/v1/orgs/" + fcBeta + "/members"
	for i := range 3 {
		if s, _ := svcCall(t, ts, "POST", beta, "500000004", fmt.Sprintf(`{"email":"b%d@example.com","role":"viewer"}`, i)); s != 200 {
			t.Fatalf("beta invite %d: %d", i, s)
		}
	}
	if s, _ := svcCall(t, ts, "POST", beta, "500000004", `{"email":"b9@example.com","role":"viewer"}`); s != 429 {
		t.Fatalf("over the service's limit: %d", s)
	}
	v.now = func() time.Time { return time.Date(2026, 12, 19, 11, 0, 0, 0, time.UTC) }
	if s, _ := svcCall(t, ts, "POST", beta, "500000004", `{"email":"b9@example.com","role":"viewer"}`); s != 200 {
		t.Fatalf("the next hour: %d", s)
	}
}

func TestInvitesSpec(t *testing.T) {
	_, _, v := newInvitesWorld(t)
	_, r := v.routes()
	if diff := api.CheckSpec(invitesOpenAPI, r.Routes()); len(diff) > 0 {
		t.Fatal(diff)
	}
}

// invitesYAML is a centraliza.yaml with the platform's invites section and the service's.
func invitesYAML(central string) string {
	return "base_url: https://vigia.example\ninvites:\n  url: http://invites:8080\ninvites_service:\n  central_url: " + central +
		"\n  project: \"" + fcProject + "\"\n  people_org: \"" + fcPeople + "\"\n  admin_org: \"" + fcAdmin +
		"\"\n  login_url: https://central.example\n"
}

// TestInvitesConfig (decision 0011): the service's settings are invites_service in the
// platform's file, its secrets the environment's; errors name the key or the variable, never a
// value; an unknown key anywhere in the file is refused, as the panel refuses it.
func TestInvitesConfig(t *testing.T) {
	secrets := map[string]string{"CENTRALIZA_INVITES_TOKEN": strings.Repeat("t", 32), "CENTRALIZA_INVITES_CENTRAL_TOKEN": "machine-token"}
	c, err := loadInvitesConfig([]byte(invitesYAML("http://central-api:8080")+"  central_host: central.example\n"), mapEnv(secrets))
	if err != nil || c.centralURL != "http://central-api:8080" || c.centralHost != "central.example" || c.token != secrets["CENTRALIZA_INVITES_TOKEN"] ||
		c.centralToken != "machine-token" || c.perOrgHour != 20 || c.totalHour != 100 || c.source != "oidc" || c.appName != "vigia" || c.listen != ":8080" {
		t.Fatalf("%v %+v", err, c)
	}
	// the panel's invites.token_env names the variable on both sides
	alias := map[string]string{"SHARED_INVITES_TOKEN": strings.Repeat("u", 32), "CENTRALIZA_INVITES_CENTRAL_TOKEN": "machine-token"}
	doc := strings.Replace(invitesYAML("http://c:8080"), "  url: http://invites:8080\n", "  url: http://invites:8080\n  token_env: SHARED_INVITES_TOKEN\n", 1)
	if c, err := loadInvitesConfig([]byte(doc), mapEnv(alias)); err != nil || c.token != alias["SHARED_INVITES_TOKEN"] {
		t.Fatalf("token_env: %v", err)
	}
	// ids pasted as bare digits from 0.14's invites.env read as the same strings
	bare := "invites_service:\n  central_url: http://c:8080\n  project: 100000000000000001\n  people_org: 100000000000000002\n" +
		"  admin_org: 100000000000000003\n  login_url: https://central.example\n  global_admins: [404518134130343938]\n"
	if c, err := loadInvitesConfig([]byte(bare), mapEnv(secrets)); err != nil || c.project != "100000000000000001" || fmt.Sprint(c.globals) != "[404518134130343938]" {
		t.Fatalf("bare ids: %v %+v", err, c)
	}
	// nothing set: every missing piece named
	_, err = loadInvitesConfig([]byte("invites_service: {}\n"), mapEnv(nil))
	for _, want := range []string{"CENTRALIZA_INVITES_TOKEN", "CENTRALIZA_INVITES_CENTRAL_TOKEN", "invites_service.central_url", "invites_service.project",
		"invites_service.people_org", "invites_service.admin_org", "invites_service.login_url"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("empty settings: %v, want a word on %s", err, want)
		}
	}
	for doc, want := range map[string]string{
		"base_url: https://x.example\n":                         "invites_service: missing",
		"invites_service: {central_urll: x}\n":                  "central_urll",
		"invites_service: {per_org_hour: 0}\n":                  "invites_service.per_org_hour must be a positive number",
		"invites_service: {global_admins: [hunter2-SECRET]}\n":  "invites_service.global_admins entry 1",
		"lang: hunter2-SECRET\ninvites_service: {project: x}\n": "",
	} {
		_, err := loadInvitesConfig([]byte(doc), mapEnv(secrets))
		if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%q: %v, want %q", doc, err, want)
		}
	}
}

func TestCleanEmail(t *testing.T) {
	for in, want := range map[string]string{"a@b.co": "a@b.co", " A.B@Ex.COM ": "a.b@ex.com"} {
		if got, ok := cleanEmail(in); !ok || got != want {
			t.Errorf("%q: %q %v", in, got, ok)
		}
	}
	for _, in := range []string{"", "a", "a@b", "a@b.", "Eve <e@x.co>", "a@b.co, c@d.co", "a@b.co\r\nBcc: x@y.co", strings.Repeat("a", 250) + "@b.co"} {
		if got, ok := cleanEmail(in); ok {
			t.Errorf("%q accepted as %q", in, got)
		}
	}
}

// The platform's client against the real service: the actor goes as "oidc:<id>", and the
// service's codes come back for the page's notices.
func TestInvitesClientRoundTrip(t *testing.T) {
	_, ts, _ := newInvitesWorld(t)
	c := newInvitesClient(ts.URL, svcToken)
	var out struct {
		Members []memberView `json:"members"`
		You     string       `json:"you"`
	}
	ans, err := c.do(context.Background(), "GET", alfaMembers, "oidc:500000001", nil, &out)
	if err != nil || ans.Status != 200 || out.You != "owner" || len(out.Members) != 4 {
		t.Fatalf("list: %v %+v %+v", err, ans, out)
	}
	ans, err = c.do(context.Background(), "PUT", alfaMembers+"/500000001", "oidc:500000001", map[string]string{"role": "viewer"}, nil)
	if err != nil || noticeFor(ans, "done_changed") != "err_self" {
		t.Fatalf("self: %v %+v", err, ans)
	}
	bad := newInvitesClient(ts.URL, "wrong")
	if ans, _ := bad.do(context.Background(), "GET", alfaMembers, "oidc:500000001", nil, nil); noticeFor(ans, "") != "err_central" || ans.Status != 401 {
		t.Fatalf("wrong token: %+v", ans)
	}
}

// Two owners demoting each other at the same moment: the organization keeps one.
func TestInvitesLastOwnerRace(t *testing.T) {
	f, ts, _ := newInvitesWorld(t)
	f.mu.Lock()
	f.give("500000004", fcAlfa, "owner") // zé is a second owner of alfa
	f.mu.Unlock()
	for round := range 20 {
		var wg sync.WaitGroup
		codes := make([]string, 2)
		for i, pair := range [][2]string{{"500000001", "500000004"}, {"500000004", "500000001"}} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, codes[i] = svcCall(t, ts, "PUT", alfaMembers+"/"+pair[1], pair[0], `{"role":"admin"}`)
			}()
		}
		wg.Wait()
		n := 0
		for _, u := range []string{"500000001", "500000004"} {
			if f.roleOf(u, fcAlfa) == "owner" {
				n++
			}
		}
		if n != 1 {
			t.Fatalf("round %d: %d owners left (%v)", round, n, codes)
		}
		// put both back as owners for the next round
		f.mu.Lock()
		for _, g := range f.grants {
			if g.org == fcAlfa && (g.user == "500000001" || g.user == "500000004") {
				g.roles = []string{"owner"}
			}
		}
		f.mu.Unlock()
	}
}

// Strix vuln-0002 (19/12): with a central whose search trails writes, two owners demoting
// each other one after the other must not leave the organization without an owner.
func TestInvitesLastOwnerStaleRead(t *testing.T) {
	f, ts, _ := newInvitesWorld(t)
	oldStep, oldFor := settleStep, settleFor
	settleStep, settleFor = 5*time.Millisecond, time.Second
	t.Cleanup(func() { settleStep, settleFor = oldStep, oldFor })
	f.mu.Lock()
	f.give("500000004", fcAlfa, "owner")
	f.lag = 3
	f.mu.Unlock()
	if s, code := svcCall(t, ts, "PUT", alfaMembers+"/500000004", "500000001", `{"role":"admin"}`); s != 200 {
		t.Fatalf("first: %d %s", s, code)
	}
	if s, code := svcCall(t, ts, "PUT", alfaMembers+"/500000001", "500000004", `{"role":"admin"}`); s == 200 {
		t.Fatalf("the demoted owner demoted the last one: %s", code)
	}
	if f.roleOf("500000001", fcAlfa) != "owner" {
		t.Fatal("alfa lost its last owner")
	}
}

// When the central still does not show a change after the wait, the organization's next
// change is refused until it does (fail closed), and a client that hangs up does not cut
// the wait short.
func TestInvitesUnsettled(t *testing.T) {
	f, ts, _ := newInvitesWorld(t)
	oldStep, oldFor := settleStep, settleFor
	settleStep, settleFor = 5*time.Millisecond, 30*time.Millisecond
	t.Cleanup(func() { settleStep, settleFor = oldStep, oldFor })
	f.mu.Lock()
	f.give("500000004", fcAlfa, "owner")
	f.lag = 1000 // the search shows nothing new for a long while
	f.mu.Unlock()
	if s, code := svcCall(t, ts, "PUT", alfaMembers+"/500000004", "500000001", `{"role":"admin"}`); s != 200 {
		t.Fatalf("first: %d %s", s, code)
	}
	if s, code := svcCall(t, ts, "PUT", alfaMembers+"/500000001", "500000004", `{"role":"admin"}`); s != 503 || code != "central" {
		t.Fatalf("a change on an unsettled organization: %d %s", s, code)
	}
	if s, code := svcCall(t, ts, "GET", alfaMembers, "500000001", ""); s != 200 {
		t.Fatalf("reads are not blocked: %d %s", s, code)
	}
	f.mu.Lock()
	f.staleLeft = 0 // the search catches up
	f.lag = 0
	f.mu.Unlock()
	if s, code := svcCall(t, ts, "PUT", alfaMembers+"/500000001", "500000004", `{"role":"admin"}`); s == 200 || code != "forbidden" {
		t.Fatalf("after the central caught up, the demoted owner acted: %d %s", s, code)
	}
	if f.roleOf("500000001", fcAlfa) != "owner" {
		t.Fatal("alfa lost its last owner")
	}
}

// Role changes and removals have their own hourly limit.
func TestInvitesChangeLimit(t *testing.T) {
	_, ts, v := newInvitesWorld(t)
	v.cfg.perOrgHour = 1 // three changes per organization and actor
	for i, role := range []string{"viewer", "editor", "viewer"} {
		if s, code := svcCall(t, ts, "PUT", alfaMembers+"/500000003", "500000001", `{"role":"`+role+`"}`); s != 200 {
			t.Fatalf("change %d: %d %s", i, s, code)
		}
	}
	if s, code := svcCall(t, ts, "DELETE", alfaMembers+"/500000003", "500000001", ""); s != 429 || code != "too_many_changes" {
		t.Fatalf("over the limit: %d %s", s, code)
	}
}

func TestInviteName(t *testing.T) {
	for in, want := range map[string]string{
		"":                      "vigia.one",
		"  gcn ":                "vigia.one · gcn",
		"a\nb\tc":               "vigia.one · abc",
		strings.Repeat("x", 50): "vigia.one · " + strings.Repeat("x", 39) + "…",
	} {
		if got := inviteName("vigia.one", in); got != want {
			t.Errorf("inviteName(%q) = %q, want %q", in, got, want)
		}
	}
}

// A role changed again at the central meanwhile shows the search has caught up: the
// organization goes on (no timer: it never decides on a list that may be stale).
func TestInvitesUnsettledChangedAtCentral(t *testing.T) {
	f, ts, _ := newInvitesWorld(t)
	oldStep, oldFor := settleStep, settleFor
	settleStep, settleFor = 5*time.Millisecond, 30*time.Millisecond
	t.Cleanup(func() { settleStep, settleFor = oldStep, oldFor })
	f.mu.Lock()
	f.give("500000004", fcAlfa, "owner")
	f.lag = 1000
	f.mu.Unlock()
	svcCall(t, ts, "PUT", alfaMembers+"/500000004", "500000001", `{"role":"admin"}`)
	if s, _ := svcCall(t, ts, "PUT", alfaMembers+"/500000004", "500000001", `{"role":"viewer"}`); s != 503 {
		t.Fatalf("while the search lags: %d", s)
	}
	// someone set zé to editor at the central; the search catches up and never shows admin
	f.mu.Lock()
	f.lag, f.staleLeft = 0, 0
	for _, g := range f.grants {
		if g.org == fcAlfa && g.user == "500000004" {
			g.roles = []string{"editor"}
			g.seq++
		}
	}
	f.mu.Unlock()
	if s, code := svcCall(t, ts, "PUT", alfaMembers+"/500000004", "500000001", `{"role":"viewer"}`); s != 200 {
		t.Fatalf("after the central caught up: %d %s", s, code)
	}
}
