package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"gitlab.gutocarvalho.net/open/base/goweb/auth"
)

// The platform's side of the invitations (decision 0003): the page /<org>/people for owners,
// admins and global administrators. Every change goes to the invitations service, which
// decides; this side only shows, asks and keeps its own record.

// invitesClient calls the invitations service. nil when centraliza.yaml has no invites.url.
type invitesClient struct {
	base   string
	token  string
	client *http.Client
}

func newInvitesClient(base, token string) *invitesClient {
	if base == "" {
		return nil
	}
	return &invitesClient{base: strings.TrimRight(base, "/"), token: token, client: &http.Client{
		Timeout:       25 * time.Second, // inside the server's WriteTimeout
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// invitesAnswer is the service's answer: its status and error code (never shown as is).
type invitesAnswer struct {
	Status int
	Code   string
}

func (c *invitesClient) do(ctx context.Context, method, path, actor string, in, out any) (invitesAnswer, error) {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return invitesAnswer{}, err
		}
		body = bytes.NewReader(b)
	}
	// #nosec G704 -- base is centraliza.yaml's invites.url; path is built here from ids checked by the caller
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return invitesAnswer{}, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("X-Actor", actor)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.client.Do(req) // #nosec G704 -- the configured internal service, redirects not followed
	if err != nil {
		return invitesAnswer{}, errors.New("invites service: " + strings.ReplaceAll(err.Error(), c.token, "[token]"))
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return invitesAnswer{}, err
	}
	a := invitesAnswer{Status: res.StatusCode}
	if res.StatusCode != http.StatusOK {
		var p struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(data, &p)
		a.Code = p.Error
		return a, nil
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			return a, err
		}
	}
	return a, nil
}

type memberView struct {
	UserID string `json:"user_id"`
	Name   string `json:"name"`
	Email  string `json:"email"`
	Role   string `json:"role"`
}

type peopleView struct {
	Members []memberView
	You     string // the actor's own central id: their row has no forms
	Owner   bool   // may give the owner role
	Notice  string // key of the text after a change (done_*, err_*)
	Roles   []string
	Log     []peopleLog
}

// peopleActor is what the service gets in X-Actor: only central accounts act.
func peopleActor(u auth.User) (string, bool) {
	if u.Provider != "oidc" {
		return "", false
	}
	return u.Key(), true
}

func (s *server) peoplePage(w http.ResponseWriter, r *http.Request) (page, string, bool) {
	p, ok := s.orgPage(w, r)
	if !ok {
		return p, "", false
	}
	if s.invites == nil || p.Org.ProviderID == "" || p.User == nil {
		s.renderError(w, r, http.StatusNotFound)
		return p, "", false
	}
	actor, ok := peopleActor(*p.User)
	if !ok {
		p.People = &peopleView{Notice: "err_not_central"}
		s.render(w, http.StatusOK, "people.html", p)
		return p, "", false
	}
	return p, actor, true
}

func (s *server) handlePeople(w http.ResponseWriter, r *http.Request) {
	p, actor, ok := s.peoplePage(w, r)
	if !ok {
		return
	}
	var out struct {
		Members []memberView `json:"members"`
		You     string       `json:"you"`
		Global  bool         `json:"global"`
	}
	ans, err := s.invites.do(r.Context(), "GET", "/api/v1/orgs/"+url.PathEscape(p.Org.ProviderID)+"/members", actor, nil, &out)
	if err != nil || (ans.Status != 200 && ans.Status != 403) {
		log.Printf("people %s: %v %d %s", p.Org.Slug, err, ans.Status, ans.Code)
		s.renderError(w, r, http.StatusBadGateway)
		return
	}
	_, id, _ := strings.Cut(actor, ":")
	v := &peopleView{Members: out.Members, You: id, Owner: out.Global || out.You == "owner", Roles: orgRoles}
	if ans.Status == 403 { // the session says admin, the central says no longer
		p.People = &peopleView{Notice: "err_forbidden"}
		s.render(w, http.StatusOK, "people.html", p)
		return
	}
	if n := r.URL.Query().Get("done"); validNotice(n) {
		v.Notice = n
	}
	if !v.Owner {
		v.Roles = orgRoles[1:]
	}
	if v.Log, err = s.st.peopleLog(r.Context(), p.Org.Slug, 20); err != nil {
		log.Printf("people %s log: %v", p.Org.Slug, err)
	}
	p.People = v
	s.render(w, http.StatusOK, "people.html", p)
}

// The notices a redirect may carry: fixed keys, never text from the request.
var peopleNotices = []string{"done_invited", "done_changed", "done_removed", "err_forbidden", "err_self",
	"err_last_owner", "err_member", "err_address", "err_invalid", "err_too_many", "err_central", "err_not_central"}

func validNotice(n string) bool {
	for _, k := range peopleNotices {
		if n == k {
			return true
		}
	}
	return false
}

func noticeFor(a invitesAnswer, done string) string {
	if a.Status == 200 {
		return done
	}
	switch a.Code {
	case "forbidden", "self", "last_owner", "member", "address", "invalid":
		return "err_" + a.Code
	case "too_many_invites", "too_many_changes":
		return "err_too_many"
	}
	return "err_central"
}

// change runs one POST of the page and comes back to it with the notice.
func (s *server) change(w http.ResponseWriter, r *http.Request, action string) {
	p, actor, ok := s.peoplePage(w, r)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	if err := r.ParseForm(); err != nil {
		s.renderError(w, r, http.StatusBadRequest)
		return
	}
	base := "/api/v1/orgs/" + url.PathEscape(p.Org.ProviderID) + "/members"
	role, user := r.PostFormValue("role"), r.PathValue("user")
	if action != "invite" && !centralIDRE.MatchString(user) { // only an id goes into the service's path
		s.renderError(w, r, http.StatusNotFound)
		return
	}
	var (
		ans  invitesAnswer
		err  error
		done string
		out  struct {
			Email string `json:"email"`
		}
	)
	switch action {
	case "invite":
		ans, err = s.invites.do(r.Context(), "POST", base, actor, map[string]string{"email": r.PostFormValue("email"), "role": role}, &out)
		done = "done_invited"
	case "role":
		ans, err = s.invites.do(r.Context(), "PUT", base+"/"+url.PathEscape(user), actor, map[string]string{"role": role}, &out)
		done = "done_changed"
	case "remove":
		role = ""
		ans, out.Email, err = s.removeMember(r.Context(), p.Org.Slug, base, actor, user)
		done = "done_removed"
	}
	if err != nil {
		log.Printf("people %s %s: %v", p.Org.Slug, action, err)
		ans = invitesAnswer{Status: http.StatusBadGateway, Code: "central"}
	}
	if ans.Status == 200 && action != "invite" {
		s.endAccess(memberKey(*p.User, user), p.Org.Slug, action == "remove")
	}
	if ans.Status == 200 {
		if err := s.st.addPeopleLog(r.Context(), peopleLog{Org: p.Org.Slug, Actor: p.User.Name, Action: action,
			Target: out.Email, Role: role, At: s.now()}); err != nil {
			log.Printf("people %s log: %v", p.Org.Slug, err)
		}
	} else {
		log.Printf("people %s %s refused: %d %s", p.Org.Slug, action, ans.Status, ans.Code)
	}
	http.Redirect(w, r, p.Org.URL("/people")+"?done="+noticeFor(ans, done), http.StatusSeeOther)
}

// Time budgets of a removal, about the server's WriteTimeout (30 s): the list before, the
// removal itself and the list after a failed answer. The removal gets what the service may
// take: its own 20 s, then its wait for the central's search (settleFor), and a second. Cut
// shorter, a slow removal would look failed while the service still settles, and the list
// after it would still show the person; overrunning the WriteTimeout costs only the redirect.
const (
	memberCheckTimeout = 2 * time.Second
	recheckTimeout     = 3 * time.Second
)

func removeTimeout() time.Duration { return 20*time.Second + settleFor + time.Second }

// removeMember asks the service to remove user from the organization (members is its path)
// and answers as the service did, with the person's e-mail. A removal whose answer was lost
// (Strix vuln-0002, 20/12: a timeout or a gateway error after the central applied it) would
// otherwise never end the person's access: a retry finds no member and answers 404. So the
// members are listed before; after any answer but 200 they are listed again, and when the
// person was a member of this organization before and is not after, the removal happened and
// counts as a 200. Someone who was not a member before never counts: an admin of one
// organization can't end the sessions of another organization's people by naming their id.
// Not covered: when either list fails, or the second still shows the person (the central's
// search may trail the write), the retry finds no member and nothing is ended; they keep
// their session and tokens as after a removal made at the central (decision 0005).
func (s *server) removeMember(ctx context.Context, slug, members, actor, user string) (invitesAnswer, string, error) {
	before, _ := s.memberOf(ctx, members, actor, user, memberCheckTimeout)
	dctx, cancel := context.WithTimeout(ctx, removeTimeout())
	defer cancel()
	var out struct {
		Email string `json:"email"`
	}
	ans, err := s.invites.do(dctx, "DELETE", members+"/"+url.PathEscape(user), actor, nil, &out)
	if (err == nil && ans.Status == http.StatusOK) || before == nil {
		return ans, out.Email, err
	}
	// detached: the removal may have failed because the request's own context ended
	after, known := s.memberOf(context.WithoutCancel(ctx), members, actor, user, recheckTimeout)
	if !known || after != nil {
		return ans, out.Email, err
	}
	log.Printf("people %s remove: the answer was lost (%d %s %v), but the member is gone at the central", slug, ans.Status, ans.Code, err)
	return invitesAnswer{Status: http.StatusOK}, before.Email, nil
}

// memberOf is user's row in the organization's members as the service lists them now (nil:
// not a member). known is false when the service gave no list.
func (s *server) memberOf(ctx context.Context, members, actor, user string, timeout time.Duration) (m *memberView, known bool) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var out struct {
		Members []memberView `json:"members"`
	}
	ans, err := s.invites.do(ctx, "GET", members, actor, nil, &out)
	if err != nil || ans.Status != http.StatusOK {
		return nil, false
	}
	for i := range out.Members {
		if out.Members[i].UserID == user {
			return &out.Members[i], true
		}
	}
	return nil, true
}

// memberKey is a member's key, goweb's User.Key() "<source>:<central id>". The member signs
// in at the same central as the actor (the service takes only its accounts), so the source
// is the actor's.
func memberKey(actor auth.User, centralID string) string { return actor.Source + ":" + centralID }

// endAccess follows a removal or a role change at the central (decision 0005). The person's
// sessions end at once, on every device: a session carries the roles from sign-in, so a
// removed or demoted person would otherwise keep them until it expires (and could make a
// new token with them). The next sign-in brings the roles the central has now. A removal
// also drops their tokens for the organization.
func (s *server) endAccess(key, slug string, removed bool) {
	// sessions first: a live session could otherwise make a token after the tokens went
	if err := s.auth.RevokeSessions(key); err != nil {
		// in force in this process anyway; only keeping it across a restart failed
		log.Printf("people %s: sessions of %s: %v", slug, key, err)
	}
	if removed {
		s.revokeTokens(key, slug)
	}
}

// revokeTokens drops the tokens a removed person made on the API page for this organization
// (decision 0005). owner is the person's exact key, goweb's User.Key() "<source>:<id>": a
// person with the same id at another provider is someone else and keeps their tokens.
func (s *server) revokeTokens(owner, slug string) {
	toks, err := s.tokens.List()
	if err != nil {
		log.Printf("people %s: tokens: %v", slug, err)
		return
	}
	for _, tok := range toks {
		if owner != "" && tok.Owner == owner && s.tokens.Has(tok, "org:"+slug) {
			if err := s.tokens.RevokeOwned(tok.Owner, tok.ID); err == nil {
				log.Printf("people %s: revoked token %s of the removed person", slug, tok.ID)
			}
		}
	}
}
