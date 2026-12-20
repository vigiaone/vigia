package main

import (
	"context"
	"encoding/json"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"gitlab.gutocarvalho.net/open/gcn/goweb/auth"
	"gitlab.gutocarvalho.net/open/gcn/goweb/report"
)

// An organization's pages. Every query names the organization from the path; an unknown one
// is a 404, like one the person may not see (so nobody learns which exist).

type installView struct {
	installation
	Dropped int
	State   string // active, quiet, never, revoked
	Cadence string // hourly (atualiza), runs (monitora) or news (sends only when there is something new)
	Ago     string // the last report, as "3 h"
}

// orgStats are the tiles of the organization's page.
type orgStats struct{ Total, Active, Quiet, Dropped int }

// quietAfter: how long a component that reports on a schedule may stay silent. Components that
// report only when they have news (rastreia, registra) are never "quiet": silence is normal.
// monitora sends after every run (every 20 minutes, in its quiet window too).
var quietAfter = map[string]time.Duration{"atualiza": 3 * time.Hour, "monitora": time.Hour}

// cadences: what the page says of a component that reports on a schedule.
var cadences = map[string]string{"atualiza": "hourly", "monitora": "runs"}

func installState(in installation, now time.Time) (state, cadence string) {
	cadence = "news"
	if c, ok := cadences[in.Component]; ok {
		cadence = c
	}
	switch {
	case !in.RevokedAt.IsZero():
		return "revoked", cadence
	case in.LastSeenAt.IsZero():
		return "never", cadence
	}
	if d, ok := quietAfter[in.Component]; ok && now.Sub(in.LastSeenAt) > d {
		return "quiet", cadence
	}
	return "active", cadence
}

// ago is a duration for people: "12 min", "3 h", "5 d".
func ago(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "1 min"
	case d < time.Hour:
		return fmt.Sprintf("%d min", int(d/time.Minute))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d h", int(d/time.Hour))
	}
	return fmt.Sprintf("%d d", int(d/(24*time.Hour)))
}

type roundView struct {
	ID string
	report.RegistraRound
}

var funcs = map[string]any{
	// short: the name for the header, "adminsec@vigia.central.vigia.one" -> "adminsec" (a
	// long domain would break the bar); the full name goes in the title
	"short":     shortName,
	"hasPrefix": strings.HasPrefix,
	// link: only web links become hrefs (data from the apps is public, not trusted)
	"link": func(u string) string {
		if strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "http://") {
			return u
		}
		return ""
	},
	"longDate": longDate,
	// ticks: text from openapi.yaml with its `code` spans as <code> (everything else escaped)
	"ticks":      ticks,
	"weekday":    weekday,
	"clock":      func(t time.Time) string { return t.In(saoPaulo).Format("15:04") },
	"pick":       pick,
	"dict":       dict,
	"score":      func(s float64) string { return strconv.FormatFloat(s, 'f', 1, 64) },
	"scoreClass": scoreClass,
	"levelClass": levelClass,
	"date": func(t time.Time) string {
		if t.IsZero() {
			return ""
		}
		return t.In(saoPaulo).Format("2006-01-02 15:04")
	},
}

var saoPaulo = func() *time.Location {
	l, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		return time.UTC
	}
	return l
}()

// orgPage is the page of the organization RequireOrg let the request into.
func (s *server) orgPage(w http.ResponseWriter, r *http.Request) (page, bool) {
	m, ok := auth.OrgOf(r.Context())
	if !ok { // a route without RequireOrg: never show anything
		s.renderError(w, r, http.StatusNotFound)
		return page{}, false
	}
	p := s.newPage(w, r)
	p.Org, p.Role = m.Org, m.Role
	return p, true
}

// The loaders below read an organization's data the way its pages show it (retracted rounds
// out, app data cleaned, the same filters): the pages and the API (api.go) both call them, so
// the API never shows what a page hides.

// loadInstalls is the organization's installations with their state, and the page's tiles.
func (s *server) loadInstalls(ctx context.Context, org string, now time.Time) ([]installView, orgStats, error) {
	ins, err := s.st.installations(ctx, org)
	if err != nil {
		return nil, orgStats{}, err
	}
	st := orgStats{}
	var out []installView
	for _, in := range ins {
		v := installView{installation: in}
		v.State, v.Cadence = installState(in, now)
		if !in.LastSeenAt.IsZero() {
			v.Ago = ago(now.Sub(in.LastSeenAt))
		}
		d, err := s.st.droppedCount(ctx, org, in.ID)
		if err != nil {
			log.Printf("org %s dropped: %v", org, err)
		}
		for _, n := range d {
			v.Dropped += n
		}
		if v.State != "revoked" {
			st.Total++
			switch v.State {
			case "active":
				st.Active++
			default:
				st.Quiet++
			}
			st.Dropped += v.Dropped
		}
		out = append(out, v)
	}
	return out, st, nil
}

// loadRegistra is the organization's published rounds (a retracted round leaves the page, as on
// the registra itself), newest first.
func (s *server) loadRegistra(ctx context.Context, org string) ([]roundView, error) {
	items, err := s.st.latest(ctx, org, "registra", report.KindRegistraRound, maxKeys)
	if err != nil {
		return nil, err
	}
	var rounds []roundView
	for _, it := range items {
		var rd report.RegistraRound
		if err := json.Unmarshal([]byte(it.Data), &rd); err != nil {
			log.Printf("org %s round %s: %v", org, it.Key, err)
			continue
		}
		if rd.Status != "published" {
			continue
		}
		rounds = append(rounds, roundView{ID: it.Key, RegistraRound: rd})
	}
	return rounds, nil
}

// loadAtualiza is the last atualiza round, if any.
func (s *server) loadAtualiza(ctx context.Context, org string) (atualizaView, error) {
	items, err := s.st.latest(ctx, org, "atualiza", report.KindAtualizaRound, 10)
	if err != nil {
		return atualizaView{}, err
	}
	v := atualizaView{}
	for _, it := range items {
		if it.Key != report.AtualizaRoundKey {
			continue
		}
		var rd report.AtualizaRound
		if err := json.Unmarshal([]byte(it.Data), &rd); err != nil {
			log.Printf("org %s atualiza round: %v", org, err)
			continue
		}
		v.Round, v.Received = &rd, it.ReceivedAt
		break
	}
	return v, nil
}

// loadMonitora is the last monitora status, if any.
func (s *server) loadMonitora(ctx context.Context, org string, now time.Time) (monitoraView, error) {
	items, err := s.st.latest(ctx, org, "monitora", report.KindMonitoraStatus, 10)
	if err != nil {
		return monitoraView{}, err
	}
	v := monitoraView{Now: now}
	for _, it := range items {
		if it.Key != report.MonitoraStatusKey {
			continue
		}
		var st report.MonitoraStatus
		if err := json.Unmarshal([]byte(it.Data), &st); err != nil {
			log.Printf("org %s monitora status: %v", org, err)
			continue
		}
		v.Status, v.Received = &st, it.ReceivedAt
		break
	}
	return v, nil
}

// loadRastreia is the organization's findings, newest first.
func (s *server) loadRastreia(ctx context.Context, org string) ([]findingView, error) {
	items, err := s.st.latest(ctx, org, "rastreia", report.KindRastreiaFinding, maxKeys)
	if err != nil {
		return nil, err
	}
	var fs []findingView
	for _, it := range items {
		var f report.RastreiaFinding
		if err := json.Unmarshal([]byte(it.Data), &f); err != nil {
			log.Printf("org %s finding %s: %v", org, it.Key, err)
			continue
		}
		fs = append(fs, findingView{ID: it.Key, RastreiaFinding: f})
	}
	return fs, nil
}

func (s *server) handleOrg(w http.ResponseWriter, r *http.Request) {
	p, ok := s.orgPage(w, r)
	if !ok {
		return
	}
	ins, st, err := s.loadInstalls(r.Context(), p.Org.Slug, time.Now())
	if err != nil {
		log.Printf("org %s installations: %v", p.Org.Slug, err)
		s.renderError(w, r, http.StatusInternalServerError)
		return
	}
	p.Installs, p.OrgStats = ins, st
	s.render(w, http.StatusOK, "org.html", p)
}

func (s *server) handleRegistra(w http.ResponseWriter, r *http.Request) {
	p, ok := s.orgPage(w, r)
	if !ok {
		return
	}
	rounds, err := s.loadRegistra(r.Context(), p.Org.Slug)
	if err != nil {
		log.Printf("org %s registra: %v", p.Org.Slug, err)
		s.renderError(w, r, http.StatusInternalServerError)
		return
	}
	v := buildRegistra(rounds, r.URL.Query().Get("f"), r.URL.Query().Get("page"), time.Now())
	p.Registra = &v
	s.render(w, http.StatusOK, "registra.html", p)
}

func (s *server) handleAtualiza(w http.ResponseWriter, r *http.Request) {
	p, ok := s.orgPage(w, r)
	if !ok {
		return
	}
	v, err := s.loadAtualiza(r.Context(), p.Org.Slug)
	if err != nil {
		log.Printf("org %s atualiza: %v", p.Org.Slug, err)
		s.renderError(w, r, http.StatusInternalServerError)
		return
	}
	p.Atualiza = &v
	s.render(w, http.StatusOK, "atualiza.html", p)
}

func (s *server) handleMonitora(w http.ResponseWriter, r *http.Request) {
	p, ok := s.orgPage(w, r)
	if !ok {
		return
	}
	v, err := s.loadMonitora(r.Context(), p.Org.Slug, time.Now())
	if err != nil {
		log.Printf("org %s monitora: %v", p.Org.Slug, err)
		s.renderError(w, r, http.StatusInternalServerError)
		return
	}
	p.Monitora = &v
	s.render(w, http.StatusOK, "monitora.html", p)
}

func (s *server) handleRastreia(w http.ResponseWriter, r *http.Request) {
	p, ok := s.orgPage(w, r)
	if !ok {
		return
	}
	fs, err := s.loadRastreia(r.Context(), p.Org.Slug)
	if err != nil {
		log.Printf("org %s rastreia: %v", p.Org.Slug, err)
		s.renderError(w, r, http.StatusInternalServerError)
		return
	}
	v := buildRastreia(fs, parseRastreiaQuery(r.URL.Query()), r.URL.Query().Get("page"), time.Now())
	p.Rastreia = &v
	s.render(w, http.StatusOK, "rastreia.html", p)
}

// ticks escapes s and turns `spans` into <code>: the API page shows openapi.yaml's texts.
func ticks(s string) template.HTML {
	parts := strings.Split(s, "`")
	var b strings.Builder
	for i, p := range parts {
		if i%2 == 1 && i < len(parts)-1 {
			b.WriteString("<code>" + template.HTMLEscapeString(p) + "</code>")
			continue
		}
		if i%2 == 1 { // an unpaired tick stays as it was
			b.WriteString("`")
		}
		b.WriteString(template.HTMLEscapeString(p))
	}
	return template.HTML(b.String()) // #nosec G203 -- every part above is escaped
}

func shortName(name string) string {
	if i := strings.IndexByte(name, '@'); i > 0 {
		name = name[:i]
	}
	if r := []rune(name); len(r) > 24 {
		name = string(r[:23]) + "…"
	}
	return name
}
