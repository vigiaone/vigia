package main

import (
	"bytes"
	"cmp"
	"fmt"
	"gitlab.gutocarvalho.net/open/base/goweb/apidocs"
	"gitlab.gutocarvalho.net/open/base/goweb/feedback"
	"html/template"
	"io/fs"
	"log"
	"log/slog"
	"maps"
	"net/http"
	"runtime/debug"
	"slices"
	"time"

	"gitlab.gutocarvalho.net/open/base/goweb/auth"
	"gitlab.gutocarvalho.net/open/base/goweb/probe"
	"gitlab.gutocarvalho.net/open/base/goweb/release"
	"gitlab.gutocarvalho.net/open/vigia/centraliza/internal/relnotes"
)

type server struct {
	probes      *probe.Probes // /livez, /readyz and the stop
	cfg         config
	tmpl        *template.Template
	st          *store
	auth        *auth.Auth
	now         func() time.Time
	ingestLimit *rateLimit
	latest      *release.Checker // the latest versions; nil with updates.check: false (decision 0013)
	invites     *invitesClient   // nil: no invitations (decision 0003)
	close       func()           // closes the sign-in database, if there is one (signInDB)
	tokens      *auth.Tokens     // the read API's tokens (decision 0004)
	texts       map[string]map[string]string
	localID     string // the local accounts provider's id; "" without local accounts

	// centraliza.yaml's lang once a new file changes it (liveLang)
	lang liveString
}

func newServer(cfg config, st *store, tmpl *template.Template) (*server, error) {
	s := &server{cfg: cfg, tmpl: tmpl, st: st, now: time.Now, ingestLimit: newRateLimit(120),
		invites: newInvitesClient(cfg.invitesURL, cfg.invitesToken), texts: withCentral(cmp.Or(cfg.central, "central")),
		tokens: cfg.apiTokens()}
	if cfg.updatesCheck {
		s.latest = release.New("open/vigia", append(slices.Sorted(maps.Keys(components)), "centraliza")...)
	}
	s.probes = probe.New()
	s.probes.Check("database", st.db.PingContext)
	ac := cfg.auth
	var err error
	if s.close, err = signInDB(cfg.authDB, &ac, s.tokens); err != nil {
		return nil, err
	}
	if ac.DB != nil { // without it nobody is signed in
		s.probes.Check("sign-in database", ac.DB.SQL.PingContext)
	}
	ac.Orgs = st.orgs
	ac.Title, ac.Family, ac.Version = "vigia", cfg.family, version
	ac.Lang = s.language
	ac.Feedback = func(lang string) feedback.View { return s.cfg.feedback.View("centraliza", version, lang) }
	ac.OnError = func(w http.ResponseWriter, r *http.Request, status int, _ string) {
		s.renderError(w, r, status)
	}
	ac.OnEvent = func(_ *http.Request, e auth.Event) {
		log.Printf("auth %s %s:%s level=%v %s", e.Kind, e.Source, e.Account, e.Level, e.Detail)
	}
	if s.auth, err = auth.New(ac); err != nil {
		s.close()
		return nil, err
	}
	if l, ok := s.auth.Local(); ok {
		// the accounts page revokes the web tokens of an account it disables or deletes
		l.Tokens = s.tokens
		s.localID = localID(l)
	}
	return s, nil
}

func (s *server) routes() http.Handler {
	mux := http.NewServeMux()
	s.probes.Register(mux)                      // /livez and /readyz
	mux.Handle("GET /healthz", s.probes.Live()) // docker's healthcheck and Uptime Kuma
	mux.HandleFunc("GET /robots.txt", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		fmt.Fprint(w, "User-agent: *\nDisallow: /\n")
	})
	assets, err := fs.Sub(assetFS, "assets")
	if err != nil {
		panic(err)
	}
	mux.Handle("GET /assets/", http.StripPrefix("/assets/", http.FileServerFS(assets)))
	mux.HandleFunc("GET /{$}", s.handleIndex)
	s.auth.Register(mux)
	mux.HandleFunc("POST /api/ingest/v1/{component}", s.handleIngest)
	s.apiRoutes(mux)
	mux.HandleFunc("GET /release-notes", s.handleNotes)
	mux.HandleFunc("GET /api-docs", s.handleAPIDocs)
	mux.Handle("POST /api-docs", s.auth.CSRF(http.HandlerFunc(s.handleAPIDocs)))
	apidocs.Register(mux)
	mux.Handle("GET /release-notes.json", relnotes.JSONHandler("centraliza", version, releases))
	// An organization's pages live at /<org>/: on their own router behind the catch-all, so
	// the app's own top-level paths (assets, api, login...) always win. Who enters is goweb's
	// RequireOrg (decision 0012 there): a role in that organization from the central sign-in,
	// or a global administrator; anyone else gets the 404 of an organization that doesn't exist.
	orgs := http.NewServeMux()
	orgs.Handle("GET /{org}/{$}", s.auth.RequireOrg(auth.Viewer, http.HandlerFunc(s.handleOrg)))
	orgs.Handle("GET /{org}/registra", s.auth.RequireOrg(auth.Viewer, http.HandlerFunc(s.handleRegistra)))
	orgs.Handle("GET /{org}/rastreia", s.auth.RequireOrg(auth.Viewer, http.HandlerFunc(s.handleRastreia)))
	orgs.Handle("GET /{org}/atualiza", s.auth.RequireOrg(auth.Viewer, http.HandlerFunc(s.handleAtualiza)))
	orgs.Handle("GET /{org}/monitora", s.auth.RequireOrg(auth.Viewer, http.HandlerFunc(s.handleMonitora)))
	orgs.Handle("GET /{org}/fareja", s.auth.RequireOrg(auth.Viewer, http.HandlerFunc(s.handleFareja)))
	orgs.Handle("GET /{org}/inspeciona", s.auth.RequireOrg(auth.Viewer, http.HandlerFunc(s.handleInspeciona)))
	orgs.Handle("GET /{org}/valida", s.auth.RequireOrg(auth.Viewer, http.HandlerFunc(s.handleValida)))
	orgs.Handle("GET /{org}/atende", s.auth.RequireOrg(auth.Viewer, http.HandlerFunc(s.handleAtende)))
	orgs.Handle("GET /{org}/agent", s.auth.RequireOrg(auth.Viewer, http.HandlerFunc(s.handleAgent)))
	orgs.Handle("GET /{org}/connections", s.auth.RequireOrg(auth.Viewer, http.HandlerFunc(s.handleConnections)))
	if s.invites != nil { // owners, admins and global administrators; the service decides the rest
		admin := func(h http.HandlerFunc) http.Handler { return s.auth.RequireOrg(auth.Admin, h) }
		orgs.Handle("GET /{org}/people", admin(s.handlePeople))
		orgs.Handle("POST /{org}/people/invite", s.auth.CSRF(admin(func(w http.ResponseWriter, r *http.Request) { s.change(w, r, "invite") })))
		orgs.Handle("POST /{org}/people/{user}/role", s.auth.CSRF(admin(func(w http.ResponseWriter, r *http.Request) { s.change(w, r, "role") })))
		orgs.Handle("POST /{org}/people/{user}/remove", s.auth.CSRF(admin(func(w http.ResponseWriter, r *http.Request) { s.change(w, r, "remove") })))
	}
	orgs.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		s.renderError(w, r, http.StatusNotFound)
	})
	mux.Handle("/", orgs)
	return recoverPanics(securityHeaders(mux))
}

// securityHeaders go on every response. The CSP allows only the app's own files: no
// inline script or style, no third party. Loosen it per directive, with a comment
// saying why, when a page really needs more.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; img-src 'self'; font-src 'self'; script-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		h.Set("X-Robots-Tag", "noindex, nofollow")
		next.ServeHTTP(w, r)
	})
}

// recoverPanics turns a panic in one request into a 500 for that request only, and
// logs the stack. The visitor never sees the panic text.
func recoverPanics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				if v == http.ErrAbortHandler {
					panic(v)
				}
				slog.Error("panic", "method", r.Method, "path", r.URL.Path, "panic", fmt.Sprint(v), "stack", string(debug.Stack()))
				http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// page is what every template gets.
type page struct {
	Lang        string
	Family      string // bolha | gcn: picks the accent and the "part of" link (VISUAL.md)
	T           map[string]string
	Version     string
	Feedback    feedback.View // where to report a problem
	Release     release.View  // the version, the notice of a new one, where it runs
	Path        string
	Notes       bool
	Releases    template.HTML
	Status      int
	User        *auth.User
	Org         auth.Org
	Role        auth.OrgRole
	Orgs        []auth.Membership // the person's organizations, for the switcher
	Local       bool              // a local account: its name links to /account (central accounts are managed there)
	CSRF        template.HTML     // hidden field for the sign-out form
	Installs    []installView
	Registra    *registraView
	Rastreia    *rastreiaView
	Atualiza    *atualizaView
	Monitora    *monitoraView
	Fareja      *farejaView
	Inspeciona  *inspecionaView
	Valida      *validaView
	Atende      *atendeView
	Panels      []panelLink // the module page's links to the app's own panels (decision 0006)
	OrgStats    orgStats
	People      *peopleView
	Connections *connectionsView  // the connections page (decision 0015): apps reached with the same sign-in, and the role map
	Sondas      map[string]string // centraliza.yaml's sonda: organization → its panel there
	Invites     bool              // the people page exists (centraliza.yaml's invites.url)
	APIPage     *apidocs.Page     // /api-docs: goweb's page
	APIDocsP    bool              // the menu marks API as the current page
	Scene       bool              // the lookout tower behind the page: the entrance and the error pages, never a page with data
}

func (s *server) newPage(w http.ResponseWriter, r *http.Request) page {
	lang := s.language(w, r)
	p := page{Lang: lang, Family: s.cfg.family, T: s.texts[lang], Version: version, Release: s.latest.View("centraliza", version, lang, false), Feedback: s.cfg.feedback.View("centraliza", version, lang), Path: r.URL.Path, Invites: s.invites != nil, Sondas: s.cfg.sonda}
	if s.auth != nil {
		if u, ok := s.auth.User(r); ok {
			p.User = &u
			p.Local = s.localID != "" && u.Source == s.localID
			p.CSRF = s.auth.CSRFInput(w, r)
			if ms, err := s.auth.Memberships(r); err == nil {
				p.Orgs = ms
			} else {
				log.Printf("memberships: %v", err)
			}
		}
	}
	return p
}

// handleIndex: the public page; someone signed in lands on their first organization.
func (s *server) handleIndex(w http.ResponseWriter, r *http.Request) {
	p := s.newPage(w, r)
	if p.User != nil && len(p.Orgs) > 0 {
		http.Redirect(w, r, p.Orgs[0].Org.URL("/"), http.StatusFound)
		return
	}
	p.Scene = true
	s.render(w, http.StatusOK, "index.html", p)
}

func (s *server) handleNotes(w http.ResponseWriter, r *http.Request) {
	p := s.newPage(w, r)
	p.Notes, p.Releases = true, relnotes.HTML(releases)
	s.render(w, http.StatusOK, "notes.html", p)
}

// handleAPIDocs is the API page (goweb apidocs, decision 0005): the documentation for
// everyone, and a signed-in person's own read tokens, one organization or more each.
func (s *server) handleAPIDocs(w http.ResponseWriter, r *http.Request) {
	p := s.newPage(w, r)
	o := apidocs.Options{App: "Vigia", Kicker: "vigia.one", BaseURL: s.cfg.auth.BaseURL, Lang: p.Lang,
		Lede: p.T["api_lede"], Rule: p.T["api_rule"], Warn: p.T["api_warn"],
		Scopes:   []apidocs.Def{{Name: "read", What: p.T["api_scope_read"]}, {Name: "org:<slug>", What: p.T["api_scope_org"]}},
		Examples: []apidocs.Example{{Title: p.T["api_ex_orgs"], Code: "TOKEN=vigia-one_…   # " + p.T["api_from_vault"] + "\nAPI=" + s.cfg.auth.BaseURL + "/api/v1\ncurl -s -H \"Authorization: Bearer $TOKEN\" $API/orgs"}, {Title: p.T["api_ex_monitora"], Code: "curl -s -H \"Authorization: Bearer $TOKEN\" $API/orgs/<slug>/monitora"}}}
	ap, err := apidocs.New(w, r, s.auth, s.webTokens(), openapiDoc, o)
	if err != nil {
		log.Printf("api docs: %v", err)
		s.renderError(w, r, http.StatusInternalServerError)
		return
	}
	p.APIPage, p.APIDocsP = &ap, true
	s.render(w, http.StatusOK, "apidocs.html", p)
}

// webTokens: a person makes tokens for the organizations where they hold a role (or all, a
// global administrator); the choices come from the session on every request.
func (s *server) webTokens() *auth.WebTokens {
	return &auth.WebTokens{Tokens: s.tokens, RequireOrg: true,
		Allow: func(r *http.Request, _ auth.User) bool {
			ms, err := s.auth.Memberships(r)
			return err == nil && len(ms) > 0
		},
		Choices: func(r *http.Request, _ auth.User) ([]auth.ScopeChoice, error) {
			ms, err := s.auth.Memberships(r)
			if err != nil {
				return nil, err
			}
			out := make([]auth.ScopeChoice, 0, len(ms))
			for _, m := range ms {
				out = append(out, auth.ScopeChoice{Scope: "org:" + m.Org.Slug, Label: cmp.Or(m.Org.Name, m.Org.Slug), Note: string(m.Role)})
			}
			return out, nil
		}}
}

// renderError shows a translated error page. Never put an internal error's text
// (database, upstream API, file paths) on a page: log it and show the status.
func (s *server) renderError(w http.ResponseWriter, r *http.Request, status int) {
	p := s.newPage(w, r)
	p.Status, p.Scene = status, true
	s.render(w, status, "error.html", p)
}

// render executes into a buffer first, so a template error becomes a clean 500
// instead of half a page.
func (s *server) render(w http.ResponseWriter, status int, name string, data page) {
	var buf bytes.Buffer
	if err := s.tmpl.ExecuteTemplate(&buf, name, data); err != nil {
		log.Printf("template %s: %v", name, err)
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	w.Write(buf.Bytes()) // #nosec G104 -- the client went away; nothing to do
}
