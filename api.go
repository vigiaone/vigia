package main

import (
	"context"
	_ "embed"
	"errors"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"

	"gitlab.gutocarvalho.net/open/base/goweb/api"
	"gitlab.gutocarvalho.net/open/base/goweb/auth"
	"gitlab.gutocarvalho.net/open/base/goweb/metrics"
	"gitlab.gutocarvalho.net/open/base/goweb/report"
)

// The read API (decision 0004), goweb's standard: /api/v1, a token per consumer, JSON objects
// carrying version. A token reads only the organizations it names in its scopes ("org:gcn");
// any other organization, and one that doesn't exist, get the same 404. There is no session
// path: a browser reads the pages. The data is the pages' own (pages.go's loaders), so the API
// never shows what a page hides.

//go:embed openapi.yaml
var openapiDoc []byte

// orgScope is the scope that lets a token read one organization.
func orgScope(slug string) string { return "org:" + slug }

func (s *server) apiRoutes(mux *http.ServeMux) *api.Router {
	// the Auth's guard (goweb 0.26.0), not the package's: with local sign-in on, a token's
	// local owner is checked on every use (gone, disabled, re-created or demoted below the
	// level it had when it made the token: 401). Its events go to Config.OnEvent (server.go).
	guard := func(h http.Handler) http.Handler { return s.auth.RequireBearer(s.tokens, h) }
	r := api.NewRouter(mux, guard)
	if err := r.ServeSpec(openapiDoc); err != nil {
		panic(err) // the embedded document is checked by TestAPIContract
	}
	r.Handle("GET /health", guard(http.HandlerFunc(s.apiHealth)))
	r.Handle("GET /orgs", guard(http.HandlerFunc(s.apiOrgs)))
	r.Handle("GET /orgs/{org}", guard(s.apiOrg(s.apiOrgSummary)))
	r.Handle("GET /orgs/{org}/monitora", guard(s.apiOrg(s.apiMonitora)))
	r.Handle("GET /orgs/{org}/atualiza", guard(s.apiOrg(s.apiAtualiza)))
	r.Handle("GET /orgs/{org}/fareja", guard(s.apiOrg(s.apiFareja)))
	r.Handle("GET /orgs/{org}/inspeciona", guard(s.apiOrg(s.apiInspeciona)))
	r.Handle("GET /orgs/{org}/valida", guard(s.apiOrg(s.apiValida)))
	r.Handle("GET /orgs/{org}/atende", guard(s.apiOrg(s.apiAtende)))
	r.Handle("GET /orgs/{org}/rastreia", guard(s.apiOrg(s.apiRastreia)))
	r.Handle("GET /orgs/{org}/registra", guard(s.apiOrg(s.apiRegistra)))
	return r
}

func apiNoOrg(w http.ResponseWriter) {
	api.Error(w, http.StatusNotFound, api.CodeNotFound, "no such organization")
}

func apiInternal(w http.ResponseWriter, what string, err error) {
	log.Printf("api %s: %v", what, err)
	api.Error(w, http.StatusInternalServerError, api.CodeInternal, "internal error")
}

// apiOrg lets the request in only for an organization the token names and that exists. Every
// refusal is the same 404, so a token learns nothing about organizations it may not read.
func (s *server) apiOrg(h func(http.ResponseWriter, *http.Request, auth.Org)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tok, ok := auth.TokenFrom(r)
		slug := r.PathValue("org")
		if !ok || s.st.orgs.CheckSlug(slug) != nil || !s.tokens.Has(tok, orgScope(slug)) {
			apiNoOrg(w)
			return
		}
		o, err := s.st.orgs.Get(r.Context(), slug)
		switch {
		case errors.Is(err, auth.ErrOrgNotFound):
			apiNoOrg(w)
			return
		case err != nil:
			apiInternal(w, "org", err)
			return
		}
		h(w, r, o)
	})
}

type apiOrgRef struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
}

func orgRef(o auth.Org) apiOrgRef { return apiOrgRef{Slug: o.Slug, Name: o.Name} }

func (s *server) apiHealth(w http.ResponseWriter, r *http.Request) {
	api.WriteHealth(w, s.health(r.Context()))
}

// newMetrics is what /metrics shows (goweb metrics): the requests and the health's checks.
func (s *server) newMetrics() *metrics.Registry {
	m := metrics.New("centraliza", version)
	m.Health(s.health)
	return m
}

// health is the answer of /api/v1/health, read by /metrics too.
func (s *server) health(ctx context.Context) api.Health {
	h := api.Health{App: "vigia", Version: version, Checks: map[string]api.Check{}}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := s.st.db.PingContext(ctx); err != nil {
		log.Printf("api health: database: %v", err)
		h.Checks["database"] = api.Check{Status: api.StatusDown, Detail: "unreachable"}
	} else {
		h.Checks["database"] = api.Check{Status: api.StatusOK, At: api.Time(time.Now())}
	}
	return h
}

// apiOrgs lists the organizations this token may read (only those that exist), paged like
// every list of the standard (limit, offset, total).
func (s *server) apiOrgs(w http.ResponseWriter, r *http.Request) {
	p, err := api.ParsePage(r)
	if err != nil {
		api.Error(w, http.StatusBadRequest, api.CodeBadParameter, err.Error())
		return
	}
	tok, _ := auth.TokenFrom(r)
	all, err := s.st.orgs.List(r.Context())
	if err != nil {
		apiInternal(w, "orgs", err)
		return
	}
	items := []apiOrgRef{}
	for _, o := range all {
		if s.tokens.Has(tok, orgScope(o.Slug)) {
			items = append(items, orgRef(o))
		}
	}
	slices.SortFunc(items, func(a, b apiOrgRef) int { return strings.Compare(a.Slug, b.Slug) })
	page, l := api.Window(items, p)
	api.JSON(w, http.StatusOK, struct {
		Version string `json:"version"`
		api.List
		Items []apiOrgRef `json:"items"`
	}{version, l, page})
}

type apiInstall struct {
	ID         int64   `json:"id"`
	Component  string  `json:"component"`
	Name       string  `json:"name"`
	Instance   string  `json:"instance"`
	AppVersion string  `json:"app_version"`
	Latest     string  `json:"latest_version"` // decision 0013: "" when not looked up
	Update     bool    `json:"update_available"`
	Runtime    string  `json:"runtime"` // "" when the app didn't say
	State      string  `json:"state"`
	Cadence    string  `json:"cadence"`
	EveryHours int     `json:"every_hours,omitempty"` // with cadence every
	Dropped    int     `json:"dropped"`
	CreatedAt  *string `json:"created_at"`
	LastSeenAt *string `json:"last_seen_at"`
	RevokedAt  *string `json:"revoked_at"`
	PanelURL   string  `json:"panel_url"` // the app's own panel (decision 0006), "" when none
}

func (s *server) apiOrgSummary(w http.ResponseWriter, r *http.Request, o auth.Org) {
	ins, st, err := s.loadInstalls(r.Context(), o.Slug, time.Now())
	if err != nil {
		apiInternal(w, "installations", err)
		return
	}
	items := []apiInstall{}
	for _, in := range ins {
		items = append(items, apiInstall{ID: in.ID, Component: in.Component, Name: in.Name, Instance: in.Instance,
			AppVersion: in.AppVersion, Latest: in.Latest, Update: in.Update, Runtime: in.Runtime, State: in.State, Cadence: in.Cadence, EveryHours: in.Every, Dropped: in.Dropped,
			CreatedAt: api.Time(in.CreatedAt), LastSeenAt: api.Time(in.LastSeenAt), RevokedAt: api.Time(in.RevokedAt), PanelURL: panelURLOf(in)})
	}
	api.JSON(w, http.StatusOK, map[string]any{
		"version": version, "org": orgRef(o),
		"stats":         map[string]int{"total": st.Total, "active": st.Active, "quiet": st.Quiet, "dropped": st.Dropped, "updates": st.Updates},
		"installations": items,
	})
}

func (s *server) apiMonitora(w http.ResponseWriter, r *http.Request, o auth.Org) {
	v, err := s.loadMonitora(r.Context(), o.Slug, time.Now())
	if err != nil {
		apiInternal(w, "monitora", err)
		return
	}
	api.JSON(w, http.StatusOK, map[string]any{
		"version": version, "org": orgRef(o), "received_at": api.Time(v.Received),
		"status": v.Status, "ok": v.OK(), "cut": v.Cut(),
	})
}

func (s *server) apiAtualiza(w http.ResponseWriter, r *http.Request, o auth.Org) {
	v, err := s.loadAtualiza(r.Context(), o.Slug)
	if err != nil {
		apiInternal(w, "atualiza", err)
		return
	}
	api.JSON(w, http.StatusOK, map[string]any{
		"version": version, "org": orgRef(o), "received_at": api.Time(v.Received), "round": v.Round,
	})
}

type apiFarejaForge struct {
	Name       string  `json:"name"`
	ReceivedAt *string `json:"received_at"`
	report.FarejaForge
}

func (s *server) apiFareja(w http.ResponseWriter, r *http.Request, o auth.Org) {
	v, err := s.loadFareja(r.Context(), o.Slug)
	if err != nil {
		apiInternal(w, "fareja", err)
		return
	}
	out := []apiFarejaForge{}
	for _, f := range v.Forges {
		out = append(out, apiFarejaForge{Name: f.Name, ReceivedAt: api.Time(f.Received), FarejaForge: f.FarejaForge})
	}
	api.JSON(w, http.StatusOK, map[string]any{"version": version, "org": orgRef(o), "forges": out})
}

type apiInspecionaCluster struct {
	Name       string  `json:"name"`
	ReceivedAt *string `json:"received_at"`
	report.InspecionaCluster
}

func (s *server) apiInspeciona(w http.ResponseWriter, r *http.Request, o auth.Org) {
	v, err := s.loadInspeciona(r.Context(), o.Slug)
	if err != nil {
		apiInternal(w, "inspeciona", err)
		return
	}
	out := []apiInspecionaCluster{}
	for _, c := range v.Clusters {
		out = append(out, apiInspecionaCluster{Name: c.Name, ReceivedAt: api.Time(c.Received), InspecionaCluster: c.InspecionaCluster})
	}
	api.JSON(w, http.StatusOK, map[string]any{"version": version, "org": orgRef(o), "clusters": out})
}

type apiFinding struct {
	ID  string `json:"id"`
	New bool   `json:"new"`
	report.RastreiaFinding
}

func (s *server) apiRastreia(w http.ResponseWriter, r *http.Request, o auth.Org) {
	p, err := api.ParsePage(r)
	if err != nil {
		api.Error(w, http.StatusBadRequest, api.CodeBadParameter, err.Error())
		return
	}
	q := r.URL.Query()
	for _, k := range []string{"kev", "open"} {
		if v := q.Get(k); v != "" && v != "0" && v != "1" {
			api.Error(w, http.StatusBadRequest, api.CodeBadParameter, k+" is 0 or 1")
			return
		}
	}
	if len([]rune(q.Get("q"))) > 100 {
		api.Error(w, http.StatusBadRequest, api.CodeBadParameter, "q is at most 100 characters")
		return
	}
	fs, err := s.loadRastreia(r.Context(), o.Slug)
	if err != nil {
		apiInternal(w, "rastreia", err)
		return
	}
	last, err := s.loadRastreiaRound(r.Context(), o.Slug)
	if err != nil {
		apiInternal(w, "rastreia", err)
		return
	}
	query := rastreiaQuery{Q: strings.TrimSpace(q.Get("q")), KEV: q.Get("kev") == "1", Open: q.Get("open") == "1"}
	shown, st := filterRastreia(fs, query, time.Now())
	all := make([]apiFinding, 0, len(shown))
	for _, f := range shown {
		f.URLs = webLinks(f.URLs) // the page links only web links; the API returns no other
		all = append(all, apiFinding{ID: f.ID, New: f.New, RastreiaFinding: f.RastreiaFinding})
	}
	page, l := api.Window(all, p)
	api.JSON(w, http.StatusOK, map[string]any{
		"version": version, "org": orgRef(o),
		"stats":    map[string]int{"total": st.Total, "kev": st.KEV, "week": st.Week},
		"findings": page, "total": l.Total, "limit": l.Limit, "offset": l.Offset,
		"received_at": api.Time(last.Received), "round": last.Round,
	})
}

// webLink: only http(s) links become links, on the pages (link), in the API (webLinks) and in
// the items clean keeps.
func webLink(u string) bool {
	return strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "http://")
}

// panelURLOf is an installation's panel as its page links it: live and a web link, else "".
func panelURLOf(in installView) string {
	if !in.RevokedAt.IsZero() || !webLink(in.PanelURL) {
		return ""
	}
	return in.PanelURL
}

// webLinks keeps the http(s) links, as the pages' link function does.
func webLinks(us []string) []string {
	var out []string
	for _, u := range us {
		if webLink(u) {
			out = append(out, u)
		}
	}
	return out
}

type apiRound struct {
	ID string `json:"id"`
	report.RegistraRound
}

func (s *server) apiRegistra(w http.ResponseWriter, r *http.Request, o auth.Org) {
	p, err := api.ParsePage(r)
	if err != nil {
		api.Error(w, http.StatusBadRequest, api.CodeBadParameter, err.Error())
		return
	}
	f := r.URL.Query().Get("filter")
	switch f {
	case "", "bolha", "gcn", "sec":
	default:
		api.Error(w, http.StatusBadRequest, api.CodeBadParameter, "filter is bolha, gcn or sec")
		return
	}
	rounds, err := s.loadRegistra(r.Context(), o.Slug)
	if err != nil {
		apiInternal(w, "registra", err)
		return
	}
	shown, st, _ := filterRegistra(rounds, f, time.Now())
	all := make([]apiRound, 0, len(shown))
	for _, rd := range shown {
		if !webLink(rd.PostURL) {
			rd.PostURL = ""
		}
		all = append(all, apiRound{ID: rd.ID, RegistraRound: rd.RegistraRound})
	}
	page, l := api.Window(all, p)
	api.JSON(w, http.StatusOK, map[string]any{
		"version": version, "org": orgRef(o),
		"stats":  map[string]int{"week": st.Week, "security": st.Security, "rounds": st.Rounds},
		"rounds": page, "total": l.Total, "limit": l.Limit, "offset": l.Offset,
	})
}
