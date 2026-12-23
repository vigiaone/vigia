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

	"gitlab.gutocarvalho.net/open/base/goweb/report"
)

// inspeciona: one item per Kubernetes cluster an installation of inspeciona looks at, keyed by
// the cluster's name in its config file, each collection of that cluster replacing the one before.
// Counts only (goweb report.InspecionaCluster): what is vulnerable, and where, stays behind its own
// panel's sign-in, linked from the page.

// The limits of what inspeciona sends: its cluster names, its kinds of finding.
var (
	inspecionaClusterRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
	inspecionaKindRe    = regexp.MustCompile(`^[A-Z]{2,8}$`)
)

const (
	inspecionaEveryHours  = 24        // the collector runs once a day
	inspecionaMaxKinds    = 16        // inspeciona has six today
	inspecionaMaxCount    = 1_000_000 // images, findings
	inspecionaMaxClusters = 20        // clusters shown per organization
)

var (
	inspecionaStates     = map[string]bool{"complete": true, "partial": true, "failed": true}
	inspecionaSeverities = []string{"critical", "high", "medium", "low", "unknown"}
)

// checkInspecionaCluster lists in bad_items what inspeciona never sends: a shape that doesn't
// decode, a state or severity it doesn't have, made-up kinds, or counts that don't add up.
func checkInspecionaCluster(data json.RawMessage) error {
	var c report.InspecionaCluster
	if err := strictDecode(data, &c); err != nil {
		return err
	}
	inRange := func(n int) bool { return n >= 0 && n <= inspecionaMaxCount }
	switch {
	case c.At.IsZero():
		return errors.New("at")
	case !inspecionaStates[c.State]:
		return errors.New("state")
	case !inRange(c.Images) || c.Rebuild < 0 || c.Rebuild > c.Images || !inRange(c.Unscanned):
		return errors.New("images, rebuild or unscanned")
	case !inRange(c.Open) || c.New < 0 || c.New > c.Open || !inRange(c.Appeared) || !inRange(c.Resolved):
		return errors.New("open, new, appeared or resolved")
	case len(c.NotRead) > inspecionaMaxKinds || len(c.ByKind) > inspecionaMaxKinds:
		return errors.New("not_read or by_kind")
	}
	for _, k := range c.NotRead {
		if !inspecionaKindRe.MatchString(k) {
			return errors.New("not_read")
		}
	}
	sum := 0
	for k, bySeverity := range c.ByKind {
		if !inspecionaKindRe.MatchString(k) {
			return errors.New("by_kind")
		}
		for sev, n := range bySeverity {
			if !slices.Contains(inspecionaSeverities, sev) || n < 0 || n > c.Open {
				return errors.New("by_kind")
			}
			sum += n
		}
	}
	if sum != c.Open {
		return errors.New("by_kind does not add up to open")
	}
	return nil
}

// inspecionaRow is one cluster on the page: its name (the item's key) and what inspeciona sent.
type inspecionaRow struct {
	Name     string
	Received time.Time
	report.InspecionaCluster
	Critical, High int
	Kinds          []inspecionaKindCount // ByKind, most critical first
}

type inspecionaKindCount struct {
	Kind              string
	N, Critical, High int
}

type inspecionaView struct {
	Clusters []inspecionaRow // by name; empty: nothing received yet
}

// loadInspeciona is the last summary of each cluster, if any.
func (s *server) loadInspeciona(ctx context.Context, org string) (inspecionaView, error) {
	items, err := s.st.latest(ctx, org, "inspeciona", report.KindInspecionaCluster, inspecionaMaxClusters*4)
	if err != nil {
		return inspecionaView{}, err
	}
	v := inspecionaView{}
	seen := map[string]bool{}
	for _, it := range items { // newest first: the first of each key is its last collection
		if seen[it.Key] || !inspecionaClusterRe.MatchString(it.Key) || len(v.Clusters) == inspecionaMaxClusters {
			continue
		}
		seen[it.Key] = true
		var c report.InspecionaCluster
		if err := json.Unmarshal([]byte(it.Data), &c); err != nil {
			log.Printf("org %s inspeciona cluster: %v", org, err)
			continue
		}
		row := inspecionaRow{Name: it.Key, Received: it.ReceivedAt, InspecionaCluster: c}
		for k, bySeverity := range c.ByKind {
			kc := inspecionaKindCount{Kind: k, Critical: bySeverity["critical"], High: bySeverity["high"]}
			for _, n := range bySeverity {
				kc.N += n
			}
			row.Critical += kc.Critical
			row.High += kc.High
			row.Kinds = append(row.Kinds, kc)
		}
		sort.Slice(row.Kinds, func(i, j int) bool {
			a, b := row.Kinds[i], row.Kinds[j]
			switch {
			case a.Critical != b.Critical:
				return a.Critical > b.Critical
			case a.High != b.High:
				return a.High > b.High
			}
			return a.Kind < b.Kind
		})
		v.Clusters = append(v.Clusters, row)
	}
	sort.Slice(v.Clusters, func(i, j int) bool { return v.Clusters[i].Name < v.Clusters[j].Name })
	return v, nil
}

// inspecionaStateClass is the pill of a collection's state.
func inspecionaStateClass(state string) string {
	return map[string]string{"complete": "ok", "partial": "warn", "failed": "danger"}[state]
}

func (s *server) handleInspeciona(w http.ResponseWriter, r *http.Request) {
	p, ok := s.orgPage(w, r)
	if !ok {
		return
	}
	v, err := s.loadInspeciona(r.Context(), p.Org.Slug)
	if err != nil {
		log.Printf("org %s inspeciona: %v", p.Org.Slug, err)
		s.renderError(w, r, http.StatusInternalServerError)
		return
	}
	p.Inspeciona = &v
	p.Panels = s.loadPanels(r.Context(), p.Org.Slug, "inspeciona")
	s.render(w, http.StatusOK, "inspeciona.html", p)
}
