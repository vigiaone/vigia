package main

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/mail"
	"os"
	"os/signal"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"

	"gitlab.gutocarvalho.net/open/gcn/goweb/api"
)

// The invitations service (decision 0003): `vigia-one invites`. No page, no sign-in: one
// token for the platform, and the only holder of the central's machine token. It checks
// everything itself, whatever the platform says.

//go:embed invites-openapi.yaml
var invitesOpenAPI []byte

// The roles of the project vigia, highest first.
var orgRoles = []string{"owner", "admin", "editor", "viewer"}

// centralIDRE: Zitadel ids are digits.
var centralIDRE = regexp.MustCompile(`^[0-9]{6,30}$`)

type invitesConfig struct {
	listen       string // VIGIA_ONE_LISTEN, as the platform: -healthcheck follows it
	token        string // what the platform sends (VIGIA_ONE_INVITES_TOKEN)
	centralURL   string
	centralHost  string
	centralToken string
	project      string
	peopleOrg    string   // the organization where new accounts live (pessoas)
	adminOrg     string   // the instance administrators' organization: never touched
	globals      []string // central user ids that act as owner everywhere
	source       string   // the sign-in source of central accounts on the platform ("oidc")
	loginURL     string   // the login's base, for the invitation link
	appName      string
	perOrgHour   int
	totalHour    int
}

func loadInvitesConfig(getenv func(string) string) (invitesConfig, error) {
	get := func(k, def string) string {
		if v := strings.TrimSpace(getenv("VIGIA_ONE_INVITES_" + k)); v != "" {
			return v
		}
		return def
	}
	c := invitesConfig{
		listen: strings.TrimSpace(getenv("VIGIA_ONE_LISTEN")), token: get("TOKEN", ""),
		centralURL: get("CENTRAL_URL", ""), centralHost: get("CENTRAL_HOST", ""), centralToken: get("CENTRAL_TOKEN", ""),
		project: get("PROJECT", ""), peopleOrg: get("PEOPLE_ORG", ""), adminOrg: get("ADMIN_ORG", ""),
		source: get("SOURCE", "oidc"), loginURL: strings.TrimRight(get("LOGIN_URL", ""), "/"), appName: get("APP_NAME", "vigia.one"),
	}
	if c.listen == "" {
		c.listen = ":8080" // its own container: the same port and healthcheck as the platform's
	}
	var errs []string
	if len(c.token) < 32 {
		errs = append(errs, "VIGIA_ONE_INVITES_TOKEN must be 32+ random characters")
	}
	if !strings.HasPrefix(c.centralURL, "http://") && !strings.HasPrefix(c.centralURL, "https://") {
		errs = append(errs, "VIGIA_ONE_INVITES_CENTRAL_URL must be the central's API base, http(s)://...")
	}
	if c.centralToken == "" {
		errs = append(errs, "VIGIA_ONE_INVITES_CENTRAL_TOKEN must be the machine user's token")
	}
	for k, v := range map[string]string{"PROJECT": c.project, "PEOPLE_ORG": c.peopleOrg, "ADMIN_ORG": c.adminOrg} {
		if !centralIDRE.MatchString(v) {
			errs = append(errs, "VIGIA_ONE_INVITES_"+k+" must be an id at the central (digits)")
		}
	}
	if !strings.HasPrefix(c.loginURL, "https://") && !strings.HasPrefix(c.loginURL, "http://") {
		errs = append(errs, "VIGIA_ONE_INVITES_LOGIN_URL must be the central's public URL, https://...")
	}
	for _, g := range strings.Split(get("GLOBAL_ADMINS", ""), ",") {
		if g = strings.TrimSpace(g); g == "" {
			continue
		}
		if !centralIDRE.MatchString(g) {
			errs = append(errs, "VIGIA_ONE_INVITES_GLOBAL_ADMINS lists central user ids (digits), comma-separated")
			break
		}
		c.globals = append(c.globals, g)
	}
	var err error
	if c.perOrgHour, err = strconv.Atoi(get("PER_ORG_HOUR", "20")); err != nil || c.perOrgHour < 1 {
		errs = append(errs, "VIGIA_ONE_INVITES_PER_ORG_HOUR must be a positive number")
	}
	if c.totalHour, err = strconv.Atoi(get("TOTAL_HOUR", "100")); err != nil || c.totalHour < 1 {
		errs = append(errs, "VIGIA_ONE_INVITES_TOTAL_HOUR must be a positive number")
	}
	if len(errs) > 0 {
		return c, errors.New(strings.Join(errs, "; "))
	}
	return c, nil
}

type invites struct {
	cfg       invitesConfig
	central   *central
	tokenHash [32]byte
	limit     *hourLimit // invitations
	changes   *hourLimit // role changes and removals
	now       func() time.Time
	locks     sync.Map // per organization: one change at a time, so "last owner" holds
	// unsettled: per organization, a change the central's search did not show in time (a
	// func that says whether a grant list shows it); read and written under the org's lock
	unsettled sync.Map
}

func newInvites(cfg invitesConfig) *invites {
	return &invites{cfg: cfg, central: newCentral(cfg.centralURL, cfg.centralHost, cfg.centralToken, cfg.project),
		tokenHash: sha256.Sum256([]byte(cfg.token)), limit: newHourLimit(), changes: newHourLimit(), now: time.Now}
}

func (v *invites) lock(org string) func() {
	m, _ := v.locks.LoadOrStore(org, &sync.Mutex{})
	mu := m.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

func (v *invites) routes() (http.Handler, *api.Router) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		fmt.Fprintln(w, "ok")
	})
	r := api.NewRouter(mux, v.guard)
	if err := r.ServeSpec(invitesOpenAPI); err != nil {
		panic(err)
	}
	r.Handle("GET /orgs/{org}/members", v.guard(v.actorIn(v.handleList)))
	r.Handle("POST /orgs/{org}/members", v.guard(v.actorIn(v.handleInvite)))
	r.Handle("PUT /orgs/{org}/members/{user}", v.guard(v.actorIn(v.handleRole)))
	r.Handle("DELETE /orgs/{org}/members/{user}", v.guard(v.actorIn(v.handleRemove)))
	return recoverPanics(mux), r
}

// guard: the platform's token, compared by its hash in constant time.
func (v *invites) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		scheme, value, _ := strings.Cut(r.Header.Get("Authorization"), " ")
		got := sha256.Sum256([]byte(strings.TrimSpace(value)))
		if !strings.EqualFold(scheme, "Bearer") || subtle.ConstantTimeCompare(got[:], v.tokenHash[:]) != 1 {
			api.Error(w, http.StatusUnauthorized, "unauthorized", "a valid token is needed")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// actorCtx is who asks, and what they hold in the organization of the path, as the central
// says now.
type actorCtx struct {
	ID      string // central user id
	Global  bool
	Role    string // their role in the organization ("" for a global administrator without one)
	Org     string // central organization id
	OrgName string // its name at the central, for the invitation
	PGrant  string // the organization's grant of the project vigia
	Grants  []grant
}

func (a actorCtx) owner() bool { return a.Global || a.Role == "owner" }

// actorIn checks the organization and the actor (header X-Actor: "<source>:<central id>")
// before any handler runs: only owners, admins and the service's global administrators pass.
func (v *invites) actorIn(h func(http.ResponseWriter, *http.Request, actorCtx)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		org := r.PathValue("org")
		if !centralIDRE.MatchString(org) || org == v.cfg.adminOrg || org == v.cfg.peopleOrg {
			api.Error(w, http.StatusNotFound, "not_found", "no such organization")
			return
		}
		src, id, _ := strings.Cut(r.Header.Get("X-Actor"), ":")
		if src != v.cfg.source || !centralIDRE.MatchString(id) {
			api.Error(w, http.StatusForbidden, "forbidden", "only accounts of the central can manage people")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		r = r.WithContext(ctx)
		if r.Method != http.MethodGet {
			// one change per organization at a time, from reading the grants to writing: the
			// rules ("the last owner", "only an owner") hold on what the central has now
			defer v.lock(org)()
		}
		pg, orgName, err := v.central.projectGrant(ctx, org)
		if err != nil {
			v.fail(w, r, "project grant", err)
			return
		}
		if pg == "" {
			api.Error(w, http.StatusNotFound, "not_found", "no such organization")
			return
		}
		gs, err := v.central.grants(ctx, org, pg)
		if err != nil {
			v.fail(w, r, "grants", err)
			return
		}
		if r.Method != http.MethodGet {
			// fail closed: no change is judged on a list that may not show the last one
			if p, ok := v.unsettled.Load(org); ok {
				u := p.(unsettledChange)
				switch {
				case u.done(gs):
					v.unsettled.Delete(org)
				case v.now().Sub(u.at) > unsettledFor:
					// the central never showed it (or it was changed there since): judge on
					// what the central says now
					log.Printf("invites: org %s: a change still not visible after %s; going on with the central's current state", org, unsettledFor)
					v.unsettled.Delete(org)
				default:
					api.Error(w, http.StatusServiceUnavailable, "central", "the previous change is not visible at the central yet; try again")
					return
				}
			}
		}
		a := actorCtx{ID: id, Global: slices.Contains(v.cfg.globals, id), Org: org, OrgName: orgName, PGrant: pg, Grants: gs}
		for _, g := range gs {
			if g.UserID == id {
				a.Role = topRole(g.Roles)
			}
		}
		if !a.Global && a.Role != "owner" && a.Role != "admin" {
			api.Error(w, http.StatusForbidden, "forbidden", "owners and admins manage people")
			return
		}
		h(w, r, a)
	})
}

func topRole(roles []string) string {
	for _, r := range orgRoles {
		if slices.Contains(roles, r) {
			return r
		}
	}
	return ""
}

func (v *invites) fail(w http.ResponseWriter, r *http.Request, what string, err error) {
	log.Printf("invites %s %s: %s: %v", r.Method, r.URL.Path, what, err)
	api.Error(w, http.StatusBadGateway, "central", "the central sign-in did not answer as expected")
}

func (v *invites) audit(a actorCtx, action, target, role string) {
	log.Printf("invites %s org=%s actor=%s target=%s role=%s", action, a.Org, a.ID, target, role)
}

type member struct {
	UserID string `json:"user_id"`
	Name   string `json:"name"`
	Email  string `json:"email"`
	Role   string `json:"role"`
}

func (v *invites) handleList(w http.ResponseWriter, _ *http.Request, a actorCtx) {
	ms := []member{}
	for _, g := range a.Grants {
		name := g.Name
		if name == "" {
			name = g.Login
		}
		ms = append(ms, member{UserID: g.UserID, Name: name, Email: g.Email, Role: topRole(g.Roles)})
	}
	api.JSON(w, http.StatusOK, map[string]any{"version": version, "members": ms, "you": a.Role, "global": a.Global})
}

func readBody(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		api.Error(w, http.StatusBadRequest, "bad_json", "the body must be the documented JSON object")
		return false
	}
	return true
}

// mayGive: an admin gives admin, editor or viewer; owner only an owner.
func mayGive(a actorCtx, role string) bool {
	return slices.Contains(orgRoles, role) && (role != "owner" || a.owner())
}

func (v *invites) handleInvite(w http.ResponseWriter, r *http.Request, a actorCtx) {
	var in struct {
		Email string `json:"email"`
		Role  string `json:"role"`
	}
	if !readBody(w, r, &in) {
		return
	}
	email, ok := cleanEmail(in.Email)
	var fields []api.FieldError
	if !ok {
		fields = append(fields, api.FieldError{Field: "email", Code: "email"})
	}
	if !slices.Contains(orgRoles, in.Role) {
		fields = append(fields, api.FieldError{Field: "role", Code: "role"})
	}
	if len(fields) > 0 {
		api.Fail(w, http.StatusUnprocessableEntity, api.Problem{Error: "invalid", Message: "check the fields", Fields: fields})
		return
	}
	if !mayGive(a, in.Role) {
		api.Error(w, http.StatusForbidden, "forbidden", "only an owner gives the owner role")
		return
	}
	if !v.limit.allow([]string{"org:" + a.Org, "actor:" + a.ID}, v.cfg.perOrgHour, v.cfg.totalHour, v.now()) {
		api.Error(w, http.StatusTooManyRequests, "too_many_invites", "too many invitations this hour")
		return
	}
	ctx := r.Context()
	// one invitation of an address at a time, across organizations: two would make two accounts
	defer v.lock("email:" + email)()
	found, err := v.central.byEmail(ctx, email)
	if err != nil {
		v.fail(w, r, "search", err)
		return
	}
	var p person
	switch len(found) {
	case 0:
		id, err := v.central.createPerson(ctx, v.cfg.peopleOrg, email)
		if err != nil {
			v.fail(w, r, "create", err)
			return
		}
		p = person{ID: id, Org: v.cfg.peopleOrg, Email: email}
	case 1:
		p = found[0]
	default:
		v.refuseAddress(w, a, "more than one account")
		return
	}
	if p.Org == v.cfg.adminOrg {
		v.refuseAddress(w, a, "an administrators' account")
		return
	}
	// one of ours that never finished signing up: made here, no password ever, address not
	// confirmed. Anything else unconfirmed is refused: an account that typed the address in
	// (or changed its own to it) would get the role meant for the address's owner.
	pending := p.Org == v.cfg.peopleOrg && !p.Verified && !p.Password
	if !p.Verified && !pending {
		v.refuseAddress(w, a, "an unconfirmed address")
		return
	}
	for _, g := range a.Grants {
		if g.UserID != p.ID {
			continue
		}
		if !pending {
			api.Error(w, http.StatusConflict, "member", "this person already has a role here; change it instead")
			return
		}
		// a lost or expired invitation: send it again, the role stays as it is
		if err := v.sendInvite(ctx, p.ID, a.OrgName); err != nil {
			if isStatus(err, http.StatusBadRequest) {
				v.refuseAddress(w, a, "not pending after all: "+err.Error())
				return
			}
			v.fail(w, r, "invite", err)
			return
		}
		v.audit(a, "resend", p.ID, topRole(g.Roles))
		api.JSON(w, http.StatusOK, map[string]any{"version": version, "result": "invited", "email": email})
		return
	}
	// someone who never finished signing up gets the invitation (again) first: if the
	// central says the account is no longer pending, nobody gets the role
	if pending {
		if err := v.sendInvite(ctx, p.ID, a.OrgName); err != nil {
			if isStatus(err, http.StatusBadRequest) {
				v.refuseAddress(w, a, "not pending after all: "+err.Error())
				return
			}
			v.fail(w, r, "invite", err)
			return
		}
	}
	if err := v.central.addGrant(ctx, a.Org, a.PGrant, p.ID, in.Role); err != nil {
		v.fail(w, r, "grant", err)
		return
	}
	v.audit(a, "invite", p.ID, in.Role)
	api.JSON(w, http.StatusOK, map[string]any{"version": version, "result": "invited", "email": email})
}

// settle waits, still holding the organization's lock, until the central's search shows the
// change just made (done), at most settleFor: the next change then judges the rules ("the
// last owner", "only an owner") on state that includes this one (Strix vuln-0002: the
// search may lag a write). It does not end with the request (a client that hangs up cannot
// cut it short). A change that does not show in time is logged and left pending: the
// organization's next change waits for it (503) until a search shows it. The answer is still
// the write's.
func (v *invites) settle(rctx context.Context, a actorCtx, done func([]grant) bool) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(rctx), settleFor+5*time.Second)
	defer cancel()
	deadline := time.Now().Add(settleFor)
	for {
		gs, err := v.central.grants(ctx, a.Org, a.PGrant)
		if err == nil && done(gs) {
			return
		}
		if time.Now().After(deadline) || ctx.Err() != nil {
			log.Printf("invites: org %s: the change did not show at the central within %s (%v); its next change waits for it", a.Org, settleFor, err)
			v.unsettled.Store(a.Org, unsettledChange{done: done, at: v.now()})
			return
		}
		select {
		case <-ctx.Done():
		case <-time.After(settleStep):
		}
	}
}

var settleFor, settleStep = 3 * time.Second, 150 * time.Millisecond

// unsettledFor: how long an organization waits for a change the central did not show; after
// it, changes go on (whatever the reason: a lag that long, or the grant changed at the
// central meanwhile).
var unsettledFor = 2 * time.Minute

type unsettledChange struct {
	done func([]grant) bool
	at   time.Time
}

// sendInvite sends the invitation. An account that already has a password answers 400
// "already initialized".
func (v *invites) sendInvite(ctx context.Context, userID, orgName string) error {
	tpl := v.cfg.loginURL + "/ui/v2/login/verify?code={{.Code}}&userId={{.UserID}}&organization={{.OrgID}}&invite=true"
	return v.central.invite(ctx, userID, tpl, inviteName(v.cfg.appName, orgName))
}

// inviteName is what the invitation calls the place: "vigia.one · gcn", so the person sees
// which organization invited them (the central's text says "an invitation to <name>"). The
// organization's name is set by the instance's administrators; it is still cut short and
// kept to one line of printable text.
func inviteName(app, org string) string {
	org = strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return -1
	}, strings.TrimSpace(org))
	if r := []rune(org); len(r) > 40 {
		org = string(r[:39]) + "…"
	}
	if org == "" {
		return app
	}
	return app + " · " + org
}

// refuseAddress: one answer for every address that can't be invited from here (several
// accounts, an administrator's, an unconfirmed one), so the form tells nobody which accounts
// exist. The reason goes to the log.
func (v *invites) refuseAddress(w http.ResponseWriter, a actorCtx, why string) {
	log.Printf("invites refused org=%s actor=%s: %s", a.Org, a.ID, why)
	api.Error(w, http.StatusConflict, "address", "this address can't be invited from here")
}

// target is the member of the path, and guards common to changing and removing.
func (v *invites) target(w http.ResponseWriter, r *http.Request, a actorCtx) (grant, bool) {
	uid := r.PathValue("user")
	if uid == a.ID {
		api.Error(w, http.StatusForbidden, "self", "nobody changes their own role")
		return grant{}, false
	}
	for _, g := range a.Grants {
		if g.UserID == uid {
			if topRole(g.Roles) == "owner" && !a.owner() {
				api.Error(w, http.StatusForbidden, "forbidden", "only an owner changes an owner")
				return grant{}, false
			}
			// the instance's administrators are managed there: ask the central where the
			// account lives (the grant only says which organization gave the role)
			p, err := v.central.user(r.Context(), uid)
			if err != nil {
				v.fail(w, r, "user", err)
				return grant{}, false
			}
			if p.Org == v.cfg.adminOrg {
				api.Error(w, http.StatusForbidden, "forbidden", "this account is managed by the instance's administrators")
				return grant{}, false
			}
			return g, true
		}
	}
	api.Error(w, http.StatusNotFound, "not_found", "no such member")
	return grant{}, false
}

// changeAllowed: role changes and removals have their own hourly limit, three times the
// invitations': a misused platform token can't sweep the organizations' roles at once.
func (v *invites) changeAllowed(w http.ResponseWriter, a actorCtx) bool {
	if v.changes.allow([]string{"org:" + a.Org, "actor:" + a.ID}, 3*v.cfg.perOrgHour, 3*v.cfg.totalHour, v.now()) {
		return true
	}
	api.Error(w, http.StatusTooManyRequests, "too_many_changes", "too many changes this hour")
	return false
}

func owners(gs []grant) int {
	n := 0
	for _, g := range gs {
		if topRole(g.Roles) == "owner" {
			n++
		}
	}
	return n
}

func (v *invites) handleRole(w http.ResponseWriter, r *http.Request, a actorCtx) {
	var in struct {
		Role string `json:"role"`
	}
	if !readBody(w, r, &in) {
		return
	}
	if !slices.Contains(orgRoles, in.Role) {
		api.Fail(w, http.StatusUnprocessableEntity, api.Problem{Error: "invalid", Message: "check the fields (role: owner, admin, editor or viewer)",
			Fields: []api.FieldError{{Field: "role", Code: "role"}}})
		return
	}
	if !mayGive(a, in.Role) {
		api.Error(w, http.StatusForbidden, "forbidden", "only an owner gives the owner role")
		return
	}
	g, ok := v.target(w, r, a)
	if !ok || !v.changeAllowed(w, a) {
		return
	}
	if topRole(g.Roles) == "owner" && in.Role != "owner" && owners(a.Grants) < 2 {
		api.Error(w, http.StatusConflict, "last_owner", "an organization keeps at least one owner")
		return
	}
	if slices.Equal(g.Roles, []string{in.Role}) { // the central refuses a change that changes nothing
		api.JSON(w, http.StatusOK, map[string]any{"version": version, "result": "changed", "email": g.Email})
		return
	}
	if err := v.central.setGrant(r.Context(), a.Org, g.UserID, g.ID, in.Role); err != nil {
		v.fail(w, r, "set grant", err)
		return
	}
	v.settle(r.Context(), a, func(gs []grant) bool {
		for _, x := range gs {
			if x.ID == g.ID {
				return slices.Equal(x.Roles, []string{in.Role})
			}
		}
		return true // the grant is gone (removed at the central meanwhile): nothing to wait for
	})
	v.audit(a, "role", g.UserID, in.Role)
	api.JSON(w, http.StatusOK, map[string]any{"version": version, "result": "changed", "email": g.Email})
}

func (v *invites) handleRemove(w http.ResponseWriter, r *http.Request, a actorCtx) {
	g, ok := v.target(w, r, a)
	if !ok || !v.changeAllowed(w, a) {
		return
	}
	if topRole(g.Roles) == "owner" && owners(a.Grants) < 2 {
		api.Error(w, http.StatusConflict, "last_owner", "an organization keeps at least one owner")
		return
	}
	if err := v.central.removeGrant(r.Context(), a.Org, g.UserID, g.ID); err != nil {
		v.fail(w, r, "remove grant", err)
		return
	}
	v.settle(r.Context(), a, func(gs []grant) bool {
		return !slices.ContainsFunc(gs, func(x grant) bool { return x.ID == g.ID })
	})
	v.audit(a, "remove", g.UserID, "")
	api.JSON(w, http.StatusOK, map[string]any{"version": version, "result": "removed", "email": g.Email})
}

// cleanEmail accepts one plain address (no name, no angle brackets), lowercased.
func cleanEmail(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if len(s) < 3 || len(s) > 254 || strings.ContainsAny(s, " <>,;\"'\r\n\t") {
		return "", false
	}
	a, err := mail.ParseAddress(s)
	if err != nil || a.Address != s || a.Name != "" {
		return "", false
	}
	local, domain, ok := strings.Cut(s, "@")
	if !ok || local == "" || !strings.Contains(domain, ".") || strings.HasSuffix(domain, ".") {
		return "", false
	}
	return strings.ToLower(s), true
}

// hourLimit counts per key (an organization, an actor) and in all, in a fixed hour window.
type hourLimit struct {
	mu     sync.Mutex
	window time.Time
	total  int
	seen   map[string]int
}

func newHourLimit() *hourLimit { return &hourLimit{seen: map[string]int{}} }

// allow counts one event for every key, if none of them nor the total is at its limit.
func (l *hourLimit) allow(keys []string, perKey, total int, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if w := now.Truncate(time.Hour); !w.Equal(l.window) {
		l.window, l.total, l.seen = w, 0, map[string]int{}
	}
	if l.total >= total {
		return false
	}
	for _, k := range keys {
		if l.seen[k] >= perKey {
			return false
		}
	}
	l.total++
	for _, k := range keys {
		l.seen[k]++
	}
	return true
}

func runInvites() error {
	cfg, err := loadInvitesConfig(os.Getenv)
	if err != nil {
		return err
	}
	h, _ := newInvites(cfg).routes()
	srv := &http.Server{Addr: cfg.listen, Handler: h, ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 << 10}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		sd, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(sd)
	}()
	log.Printf("vigia-one invites %s listening on %s", version, cfg.listen)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
