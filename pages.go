package main

import (
	"encoding/json"
	"fmt"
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
	"longDate":   longDate,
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

func (s *server) handleOrg(w http.ResponseWriter, r *http.Request) {
	p, ok := s.orgPage(w, r)
	if !ok {
		return
	}
	ins, err := s.st.installations(r.Context(), p.Org.Slug)
	if err != nil {
		log.Printf("org %s installations: %v", p.Org.Slug, err)
		s.renderError(w, r, http.StatusInternalServerError)
		return
	}
	now := time.Now()
	st := orgStats{}
	for _, in := range ins {
		v := installView{installation: in}
		v.State, v.Cadence = installState(in, now)
		if !in.LastSeenAt.IsZero() {
			v.Ago = ago(now.Sub(in.LastSeenAt))
		}
		d, err := s.st.droppedCount(r.Context(), p.Org.Slug, in.ID)
		if err != nil {
			log.Printf("org %s dropped: %v", p.Org.Slug, err)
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
		p.Installs = append(p.Installs, v)
	}
	p.OrgStats = st
	s.render(w, http.StatusOK, "org.html", p)
}

func (s *server) handleRegistra(w http.ResponseWriter, r *http.Request) {
	p, ok := s.orgPage(w, r)
	if !ok {
		return
	}
	items, err := s.st.latest(r.Context(), p.Org.Slug, "registra", report.KindRegistraRound, maxKeys)
	if err != nil {
		log.Printf("org %s registra: %v", p.Org.Slug, err)
		s.renderError(w, r, http.StatusInternalServerError)
		return
	}
	var rounds []roundView
	for _, it := range items {
		var rd report.RegistraRound
		if err := json.Unmarshal([]byte(it.Data), &rd); err != nil {
			log.Printf("org %s round %s: %v", p.Org.Slug, it.Key, err)
			continue
		}
		if rd.Status != "published" { // a retracted round leaves the page, as on the registra itself
			continue
		}
		rounds = append(rounds, roundView{ID: it.Key, RegistraRound: rd})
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
	items, err := s.st.latest(r.Context(), p.Org.Slug, "atualiza", report.KindAtualizaRound, 10)
	if err != nil {
		log.Printf("org %s atualiza: %v", p.Org.Slug, err)
		s.renderError(w, r, http.StatusInternalServerError)
		return
	}
	v := atualizaView{}
	for _, it := range items {
		if it.Key != report.AtualizaRoundKey {
			continue
		}
		var rd report.AtualizaRound
		if err := json.Unmarshal([]byte(it.Data), &rd); err != nil {
			log.Printf("org %s atualiza round: %v", p.Org.Slug, err)
			continue
		}
		v.Round, v.Received = &rd, it.ReceivedAt
		break
	}
	p.Atualiza = &v
	s.render(w, http.StatusOK, "atualiza.html", p)
}

func (s *server) handleMonitora(w http.ResponseWriter, r *http.Request) {
	p, ok := s.orgPage(w, r)
	if !ok {
		return
	}
	items, err := s.st.latest(r.Context(), p.Org.Slug, "monitora", report.KindMonitoraStatus, 10)
	if err != nil {
		log.Printf("org %s monitora: %v", p.Org.Slug, err)
		s.renderError(w, r, http.StatusInternalServerError)
		return
	}
	v := monitoraView{Now: time.Now()}
	for _, it := range items {
		if it.Key != report.MonitoraStatusKey {
			continue
		}
		var st report.MonitoraStatus
		if err := json.Unmarshal([]byte(it.Data), &st); err != nil {
			log.Printf("org %s monitora status: %v", p.Org.Slug, err)
			continue
		}
		v.Status, v.Received = &st, it.ReceivedAt
		break
	}
	p.Monitora = &v
	s.render(w, http.StatusOK, "monitora.html", p)
}

func (s *server) handleRastreia(w http.ResponseWriter, r *http.Request) {
	p, ok := s.orgPage(w, r)
	if !ok {
		return
	}
	items, err := s.st.latest(r.Context(), p.Org.Slug, "rastreia", report.KindRastreiaFinding, maxKeys)
	if err != nil {
		log.Printf("org %s rastreia: %v", p.Org.Slug, err)
		s.renderError(w, r, http.StatusInternalServerError)
		return
	}
	var fs []findingView
	for _, it := range items {
		var f report.RastreiaFinding
		if err := json.Unmarshal([]byte(it.Data), &f); err != nil {
			log.Printf("org %s finding %s: %v", p.Org.Slug, it.Key, err)
			continue
		}
		fs = append(fs, findingView{ID: it.Key, RastreiaFinding: f})
	}
	v := buildRastreia(fs, parseRastreiaQuery(r.URL.Query()), r.URL.Query().Get("page"), time.Now())
	p.Rastreia = &v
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
