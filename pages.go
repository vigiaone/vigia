package main

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"gitlab.gutocarvalho.net/open/gcn/goweb/report"
)

// An organization's pages. Every query names the organization from the path; an unknown one
// is a 404, like one the person may not see (so nobody learns which exist).

type installView struct {
	installation
	Dropped int
}

type roundView struct {
	ID string
	report.RegistraRound
}

var funcs = map[string]any{
	// link: only web links become hrefs (data from the apps is public, not trusted)
	"link": func(u string) string {
		if strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "http://") {
			return u
		}
		return ""
	},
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

// orgPage loads the request's organization, or answers 404.
func (s *server) orgPage(w http.ResponseWriter, r *http.Request) (page, bool) {
	slug := r.PathValue("org")
	if checkOrgSlug(slug) != nil {
		s.renderError(w, r, http.StatusNotFound)
		return page{}, false
	}
	o, err := s.st.org(r.Context(), slug)
	if errors.Is(err, errNotFound) {
		s.renderError(w, r, http.StatusNotFound)
		return page{}, false
	}
	if err != nil {
		log.Printf("org %s: %v", slug, err)
		s.renderError(w, r, http.StatusInternalServerError)
		return page{}, false
	}
	p := s.newPage(w, r)
	p.Org = o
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
	for _, in := range ins {
		v := installView{installation: in}
		d, err := s.st.droppedCount(r.Context(), p.Org.Slug, in.ID)
		if err != nil {
			log.Printf("org %s dropped: %v", p.Org.Slug, err)
		}
		for _, n := range d {
			v.Dropped += n
		}
		p.Installs = append(p.Installs, v)
	}
	s.render(w, http.StatusOK, "org.html", p)
}

func (s *server) handleRegistra(w http.ResponseWriter, r *http.Request) {
	p, ok := s.orgPage(w, r)
	if !ok {
		return
	}
	items, err := s.st.latest(r.Context(), p.Org.Slug, "registra", report.KindRegistraRound, 200)
	if err != nil {
		log.Printf("org %s registra: %v", p.Org.Slug, err)
		s.renderError(w, r, http.StatusInternalServerError)
		return
	}
	for _, it := range items {
		var rd report.RegistraRound
		if err := json.Unmarshal([]byte(it.Data), &rd); err != nil {
			log.Printf("org %s round %s: %v", p.Org.Slug, it.Key, err)
			continue
		}
		if rd.Status != "published" { // a retracted round leaves the page, as on the registra itself
			continue
		}
		p.Rounds = append(p.Rounds, roundView{ID: it.Key, RegistraRound: rd})
	}
	s.render(w, http.StatusOK, "registra.html", p)
}
