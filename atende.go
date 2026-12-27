package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"regexp"
	"time"

	"gitlab.gutocarvalho.net/open/base/goweb/api"
	"gitlab.gutocarvalho.net/open/base/goweb/auth"
	"gitlab.gutocarvalho.net/open/base/goweb/report"
)

// atende: one item with its last round over the mirrors, each round replacing the one before.
// Counts only (goweb report.AtendeRound), by the place where the mirrors live. atende leaves the
// vulnerabilities reported in private out of what it sends, so the page can't tell they exist.

var atendeSourceRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)

const (
	atendeMaxSources = 20
	atendeMaxCount   = 1_000_000
	atendeMaxMinutes = 1440 // atende's own limits between rounds: 5 minutes to a day
)

// checkAtendeRound lists in bad_items what atende never sends: a shape that doesn't decode,
// another key, a source it can't have, or counts that don't add up.
func checkAtendeRound(data json.RawMessage) error {
	var rd report.AtendeRound
	if err := strictDecode(data, &rd); err != nil {
		return err
	}
	inRange := func(ns ...int) bool {
		for _, n := range ns {
			if n < 0 || n > atendeMaxCount {
				return false
			}
		}
		return true
	}
	switch {
	case rd.At.IsZero():
		return errors.New("at")
	case rd.EveryMinutes < 1 || rd.EveryMinutes > atendeMaxMinutes:
		return errors.New("every_minutes")
	case !inRange(rd.Seconds, rd.New7d, rd.Closed7d):
		return errors.New("seconds, new_7d or closed_7d")
	case len(rd.Sources) > atendeMaxSources:
		return errors.New("sources")
	}
	seen := map[string]bool{}
	for _, s := range rd.Sources {
		switch {
		case !atendeSourceRe.MatchString(s.Name) || seen[s.Name]:
			return errors.New("source name")
		case s.Kind != "github" && s.Kind != "forgejo":
			return errors.New("source kind")
		case !inRange(s.Mirrors, s.Failed, s.Issues, s.PRs, s.Alerts, s.Serious) || s.Failed > s.Mirrors || s.Serious > s.Alerts:
			return errors.New("source counts")
		}
		seen[s.Name] = true
	}
	return nil
}

type atendeView struct {
	Round    *report.AtendeRound
	Received time.Time
	Total    report.AtendeSource // the sources added up
}

// loadAtende is the last atende round, if any.
func (s *server) loadAtende(ctx context.Context, org string) (atendeView, error) {
	items, err := s.st.latest(ctx, org, "atende", report.KindAtendeRound, 10)
	if err != nil {
		return atendeView{}, err
	}
	v := atendeView{}
	for _, it := range items {
		if it.Key != report.AtendeRoundKey {
			continue
		}
		var rd report.AtendeRound
		if err := json.Unmarshal([]byte(it.Data), &rd); err != nil {
			log.Printf("org %s atende round: %v", org, err)
			continue
		}
		v.Round, v.Received = &rd, it.ReceivedAt
		for _, src := range rd.Sources {
			v.Total.Mirrors += src.Mirrors
			v.Total.Failed += src.Failed
			v.Total.Issues += src.Issues
			v.Total.PRs += src.PRs
			v.Total.Alerts += src.Alerts
			v.Total.Serious += src.Serious
		}
		break
	}
	return v, nil
}

// everyHours is the hours between rounds, rounded up, for installState: atende runs every few
// minutes, and up to one hour of silence is not worth a warning.
func (v atendeView) everyHours() int {
	if v.Round == nil {
		return 0
	}
	return (v.Round.EveryMinutes + 59) / 60
}

func (s *server) handleAtende(w http.ResponseWriter, r *http.Request) {
	p, ok := s.orgPage(w, r)
	if !ok {
		return
	}
	v, err := s.loadAtende(r.Context(), p.Org.Slug)
	if err != nil {
		log.Printf("org %s atende: %v", p.Org.Slug, err)
		s.renderError(w, r, http.StatusInternalServerError)
		return
	}
	p.Atende = &v
	p.Panels = s.loadPanels(r.Context(), p.Org.Slug, "atende")
	s.render(w, http.StatusOK, "atende.html", p)
}

func (s *server) apiAtende(w http.ResponseWriter, r *http.Request, o auth.Org) {
	v, err := s.loadAtende(r.Context(), o.Slug)
	if err != nil {
		apiInternal(w, "atende", err)
		return
	}
	api.JSON(w, http.StatusOK, map[string]any{"version": version, "org": orgRef(o), "received_at": api.Time(v.Received), "round": v.Round})
}
