package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"time"

	"gitlab.gutocarvalho.net/open/base/goweb/api"
	"gitlab.gutocarvalho.net/open/base/goweb/auth"
	"gitlab.gutocarvalho.net/open/base/goweb/report"
)

// valida: one item per finished scan of one of its targets, keyed "<target>/<round>". Counts only
// (goweb report.ValidaRound): what was found, and at which address, stays behind its own panel's
// sign-in, linked from the page.

const (
	validaEveryHours = 7 * 24             // each target is usually scanned once a week
	validaQuiet      = 8 * 24 * time.Hour // a week without any scan is one missed
	validaShown      = 45 * 24 * time.Hour
	validaMaxItems   = 500 // read: some weeks of everything
	validaMaxTargets = 200
	validaMaxRounds  = 30 // executions listed
	validaMaxCount   = 1_000_000
)

var (
	validaTargetRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,38}[a-z0-9])?$`)
	validaReasonRe = regexp.MustCompile(`^[a-z][a-z_]{1,39}$`)
	validaSeverity = []string{"critical", "high", "medium", "low"}
)

// checkValidaRound lists in bad_items what valida never sends: a shape that doesn't decode, a
// round that counts with a reason not to, or counts that don't add up. A reason it does not know
// is shown as it came: valida may learn new ones before this page does.
func checkValidaRound(data json.RawMessage) error {
	var v report.ValidaRound
	if err := strictDecode(data, &v); err != nil {
		return err
	}
	inRange := func(n int) bool { return n >= 0 && n <= validaMaxCount }
	switch {
	case !validaTargetRe.MatchString(v.Target):
		return errors.New("target")
	case v.At.IsZero():
		return errors.New("at")
	case v.Trigger != "schedule" && v.Trigger != "manual":
		return errors.New("trigger")
	case v.Valid != (v.Reason == "") || (!v.Valid && !validaReasonRe.MatchString(v.Reason)):
		return errors.New("valid or reason")
	case !inRange(v.Seconds) || v.Requests < 0 || v.Requests > 1_000_000_000:
		return errors.New("seconds or requests")
	case !inRange(v.New) || !inRange(v.Resolved) || !inRange(v.Open):
		return errors.New("new, resolved or open")
	}
	sum := 0
	for sev, n := range v.BySeverity {
		if !slices.Contains(validaSeverity, sev) || n < 0 || n > v.Open {
			return errors.New("by_severity")
		}
		sum += n
	}
	if sum != v.Open {
		return errors.New("by_severity does not add up to open")
	}
	return nil
}

type validaRow struct {
	Received time.Time
	report.ValidaRound
}

// Outcome is a text key: valid, missed, canceled or invalid.
func (r validaRow) Outcome() string {
	switch {
	case r.Valid:
		return "valid"
	case r.Reason == "outside_the_window":
		return "missed"
	case r.Reason == "canceled":
		return "canceled"
	}
	return "invalid"
}

func validaOutcomeClass(o string) string {
	return map[string]string{"valid": "ok", "missed": "warn", "invalid": "danger"}[o]
}

type validaView struct {
	Targets []validaRow // each target's last round: those that need a look first
	Rounds  []validaRow // the executions, newest first
}

func (s *server) loadValida(ctx context.Context, org string, now time.Time) (validaView, error) {
	items, err := s.st.latest(ctx, org, "valida", report.KindValidaRound, validaMaxItems)
	if err != nil {
		return validaView{}, err
	}
	var all []validaRow
	keys := map[string]bool{}
	for _, it := range items {
		var v report.ValidaRound
		if err := json.Unmarshal([]byte(it.Data), &v); err != nil {
			log.Printf("org %s valida round: %v", org, err)
			continue
		}
		if keys[it.Key] || now.Sub(v.At) > validaShown { // sent again; or a target that is gone
			continue
		}
		keys[it.Key] = true
		all = append(all, validaRow{Received: it.ReceivedAt, ValidaRound: v})
	}
	// by when they ended: the queue may deliver out of order
	sort.SliceStable(all, func(i, j int) bool { return all[i].At.After(all[j].At) })
	v := validaView{Rounds: all[:min(len(all), validaMaxRounds)]}
	seen := map[string]bool{}
	for _, r := range all {
		if !seen[r.Target] && len(v.Targets) < validaMaxTargets {
			seen[r.Target] = true
			v.Targets = append(v.Targets, r)
		}
	}
	weight := func(r validaRow) int {
		w := r.BySeverity["critical"]*1000 + r.BySeverity["high"]*100 + r.BySeverity["medium"]*10 + r.BySeverity["low"]
		if o := r.Outcome(); o == "invalid" || o == "missed" {
			w += 1_000_000_000
		}
		return w
	}
	sort.Slice(v.Targets, func(i, j int) bool {
		a, b := v.Targets[i], v.Targets[j]
		if wa, wb := weight(a), weight(b); wa != wb {
			return wa > wb
		}
		return a.Target < b.Target
	})
	return v, nil
}

func (s *server) handleValida(w http.ResponseWriter, r *http.Request) {
	p, ok := s.orgPage(w, r)
	if !ok {
		return
	}
	v, err := s.loadValida(r.Context(), p.Org.Slug, time.Now())
	if err != nil {
		log.Printf("org %s valida: %v", p.Org.Slug, err)
		s.renderError(w, r, http.StatusInternalServerError)
		return
	}
	p.Valida = &v
	p.Panels = s.loadPanels(r.Context(), p.Org.Slug, "valida")
	s.render(w, http.StatusOK, "valida.html", p)
}

type apiValidaRound struct {
	ReceivedAt *string `json:"received_at"`
	report.ValidaRound
}

func (s *server) apiValida(w http.ResponseWriter, r *http.Request, o auth.Org) {
	v, err := s.loadValida(r.Context(), o.Slug, time.Now())
	if err != nil {
		apiInternal(w, "valida", err)
		return
	}
	rows := func(in []validaRow) []apiValidaRound {
		out := []apiValidaRound{}
		for _, r := range in {
			out = append(out, apiValidaRound{ReceivedAt: api.Time(r.Received), ValidaRound: r.ValidaRound})
		}
		return out
	}
	api.JSON(w, http.StatusOK, map[string]any{"version": version, "org": orgRef(o), "targets": rows(v.Targets), "rounds": rows(v.Rounds)})
}
