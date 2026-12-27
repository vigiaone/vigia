package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"gitlab.gutocarvalho.net/open/base/goweb/auth"
	"gitlab.gutocarvalho.net/open/base/goweb/release"
	"gitlab.gutocarvalho.net/open/base/goweb/report"
)

// An organization's pages. Every query names the organization from the path; an unknown one
// is a 404, like one the person may not see (so nobody learns which exist).

type installView struct {
	installation
	Dropped int
	State   string // active, quiet, never, revoked
	Cadence string // hourly (atualiza), runs (monitora), every (rastreia, a round every Every hours) or news
	Every   int    // with cadence every: the schedule's hours
	Ago     string // the last report, as "3 h"
	Latest  string // the module's latest version (decision 0013), "" when unknown or revoked
	Update  bool   // Latest is later than the one that runs
}

// panelLink is one installation's own panel, linked from its module's page here: alerts and
// notifications are set up there, not on the platform.
type panelLink struct{ Name, URL string }

// loadPanels is the live installations of a component that have a panel address. Today an
// organization has at most one live installation per component, but the page takes a list.
func (s *server) loadPanels(ctx context.Context, org, component string) []panelLink {
	ins, err := s.st.installations(ctx, org)
	if err != nil {
		log.Printf("org %s panels: %v", org, err)
		return nil
	}
	var out []panelLink
	for _, in := range ins {
		if in.Component == component && in.RevokedAt.IsZero() && webLink(in.PanelURL) {
			out = append(out, panelLink{Name: in.Name, URL: in.PanelURL})
		}
	}
	return out
}

// orgStats are the tiles of the organization's page.
type orgStats struct{ Total, Active, Quiet, Dropped, Updates int }

// quietAfter: how long a component that reports on a schedule may stay silent. Components that
// report only when they have news (registra, and a rastreia before 0.23) are never "quiet":
// silence is normal. A rastreia that sends its rounds goes quiet after two missed checks
// (everyHours, from its last round).
// monitora sends after every run (every 20 minutes, in its quiet window too).
var quietAfter = map[string]time.Duration{"atualiza": 3 * time.Hour, "monitora": time.Hour}

// cadences: what the page says of a component that reports on a schedule.
var cadences = map[string]string{"atualiza": "hourly", "monitora": "runs", "atende": "runs"}

func installState(in installation, now time.Time, everyHours int) (state, cadence string) {
	cadence = "news"
	if c, ok := cadences[in.Component]; ok {
		cadence = c
	}
	quiet, scheduled := quietAfter[in.Component]
	if in.Component == "rastreia" && everyHours > 0 {
		cadence, quiet, scheduled = "every", time.Duration(2*everyHours+1)*time.Hour, true
	}
	if in.Component == "atende" && everyHours > 0 { // every few minutes; everyHours is rounded up
		quiet, scheduled = time.Duration(2*everyHours+1)*time.Hour, true
	}
	if in.Component == "fareja" { // a round of each forge every day: quiet after two missed
		cadence, quiet, scheduled = "every", (2*farejaEveryHours+1)*time.Hour, true
	}
	if in.Component == "inspeciona" { // a collection of each cluster every day: the same
		cadence, quiet, scheduled = "every", (2*inspecionaEveryHours+1)*time.Hour, true
	}
	if in.Component == "valida" { // each target has its day of the week
		cadence, quiet, scheduled = "every", validaQuiet, true
	}
	switch {
	case !in.RevokedAt.IsZero():
		return "revoked", cadence
	case in.LastSeenAt.IsZero():
		return "never", cadence
	}
	if scheduled && now.Sub(in.LastSeenAt) > quiet {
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
		if webLink(u) {
			return u
		}
		return ""
	},
	"longDate":             longDate,
	"weekday":              weekday,
	"clock":                func(t time.Time) string { return t.In(saoPaulo).Format("15:04") },
	"pick":                 pick,
	"dict":                 dict,
	"score":                func(s float64) string { return strconv.FormatFloat(s, 'f', 1, 64) },
	"scoreClass":           scoreClass,
	"levelClass":           levelClass,
	"farejaStateClass":     farejaStateClass,
	"inspecionaStateClass": inspecionaStateClass,
	"validaOutcomeClass":   validaOutcomeClass,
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
	p.Release = s.latest.View("centraliza", version, p.Lang, m.Role == "") // "": a global administrator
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
	every := 0 // the rastreia round's schedule, read once and only when a rastreia is installed
	for _, in := range ins {
		if in.Component == "rastreia" {
			rv, err := s.loadRastreiaRound(ctx, org)
			if err != nil {
				return nil, orgStats{}, err
			}
			if rv.Round != nil {
				every = rv.Round.EveryHours
			}
			break
		}
	}
	atendeEvery := 0 // the same for atende
	if slices.ContainsFunc(ins, func(in installation) bool { return in.Component == "atende" }) {
		av, err := s.loadAtende(ctx, org)
		if err != nil {
			return nil, orgStats{}, err
		}
		atendeEvery = av.everyHours()
	}
	var out []installView
	for _, in := range ins {
		v := installView{installation: in}
		pace := every
		if in.Component == "atende" {
			pace = atendeEvery
		}
		v.State, v.Cadence = installState(in, now, pace)
		if v.Cadence == "every" {
			v.Every = every
			if in.Component == "fareja" {
				v.Every = farejaEveryHours
			}
			if in.Component == "inspeciona" {
				v.Every = inspecionaEveryHours
			}
			if in.Component == "valida" {
				v.Every = validaEveryHours
			}
		}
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
			v.Latest = s.latest.Latest(in.Component)
			if v.Update = release.Newer(in.AppVersion, v.Latest); v.Update {
				st.Updates++
			}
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

// readWindow bounds what one read of a kind with many keys decodes (Strix vuln-0003, 20/12):
// the newest rows, at most rows of them and at most bytes of stored data, counted in the
// database before anything is read. Older items stay stored; the page, its counters and the
// API's total describe the window.
type readWindow struct{ rows, bytes int }

var (
	// registra: real rounds are 1–3 KB and come about once a day, so 1,000 rounds are years
	// of them. The row cap bounds what small rounds cost once decoded (at most maxRoundItems
	// items each): some 40 MB at worst, against more than 5 GiB measured without it.
	registraWindow = readWindow{rows: 1000, bytes: 8 << 20}
	// rastreia: findings are about 1 KB, with bounded lists (checkRastreiaFinding), so 16 MiB
	// holds every finding of a real organization; a cut means thousands of critical findings.
	rastreiaWindow = readWindow{rows: maxKeys, bytes: 16 << 20}
)

// loadRegistra is the organization's published rounds (a retracted round leaves the page, as on
// the registra itself), newest first.
func (s *server) loadRegistra(ctx context.Context, org string) ([]roundView, error) {
	return s.loadRegistraIn(ctx, org, registraWindow)
}

func (s *server) loadRegistraIn(ctx context.Context, org string, win readWindow) ([]roundView, error) {
	items, total, err := s.st.window(ctx, org, "registra", report.KindRegistraRound, win.rows, win.bytes)
	if err != nil {
		return nil, err
	}
	if len(items) < total {
		log.Printf("org %s registra: read the newest %d of %d rounds (read window)", org, len(items), total)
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
		if err := registraSizes(rd); err != nil { // stored before the caps existed
			log.Printf("org %s round %s: %v", org, it.Key, err)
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

// loadRastreiaRound is rastreia's last check, if any.
func (s *server) loadRastreiaRound(ctx context.Context, org string) (rastreiaRoundView, error) {
	items, err := s.st.latest(ctx, org, "rastreia", report.KindRastreiaRound, 10)
	if err != nil {
		return rastreiaRoundView{}, err
	}
	v := rastreiaRoundView{}
	for _, it := range items {
		if it.Key != report.RastreiaRoundKey {
			continue
		}
		var rd report.RastreiaRound
		if err := json.Unmarshal([]byte(it.Data), &rd); err != nil {
			log.Printf("org %s rastreia round: %v", org, err)
			continue
		}
		v.Round, v.Received = &rd, it.ReceivedAt
		break
	}
	return v, nil
}

// loadRastreia is the organization's findings, newest first.
func (s *server) loadRastreia(ctx context.Context, org string) ([]findingView, error) {
	return s.loadRastreiaIn(ctx, org, rastreiaWindow)
}

func (s *server) loadRastreiaIn(ctx context.Context, org string, win readWindow) ([]findingView, error) {
	items, total, err := s.st.window(ctx, org, "rastreia", report.KindRastreiaFinding, win.rows, win.bytes)
	if err != nil {
		return nil, err
	}
	if len(items) < total {
		log.Printf("org %s rastreia: read the newest %d of %d findings (read window)", org, len(items), total)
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

// handleAgent: how to work on this organization with an agent. The details are in the agent's own
// repository; the page has only the start, with this organization's address filled in.
func (s *server) handleAgent(w http.ResponseWriter, r *http.Request) {
	if p, ok := s.orgPage(w, r); ok {
		s.render(w, http.StatusOK, "agent.html", p)
	}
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
	p.Panels = s.loadPanels(r.Context(), p.Org.Slug, "registra")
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
	p.Panels = s.loadPanels(r.Context(), p.Org.Slug, "atualiza")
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
	p.Panels = s.loadPanels(r.Context(), p.Org.Slug, "monitora")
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
	if v.Last, err = s.loadRastreiaRound(r.Context(), p.Org.Slug); err != nil {
		log.Printf("org %s rastreia round: %v", p.Org.Slug, err)
		s.renderError(w, r, http.StatusInternalServerError)
		return
	}
	p.Rastreia = &v
	p.Panels = s.loadPanels(r.Context(), p.Org.Slug, "rastreia")
	s.render(w, http.StatusOK, "rastreia.html", p)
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
