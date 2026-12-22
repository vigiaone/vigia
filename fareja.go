package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"regexp"
	"sort"
	"time"

	"gitlab.gutocarvalho.net/open/base/goweb/report"
)

// fareja: one item per forge an installation of fareja looks at, keyed by the forge's name in
// its config file, each round of that forge replacing the one before. Counts only (goweb
// report.FarejaForge): what fareja finds is about other people's repositories, so the details
// stay behind its own panel's sign-in, linked from the page.

// The limits of what fareja sends: its forge names, its kinds of finding.
var (
	farejaForgeRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)
	farejaKindRe  = regexp.MustCompile(`^[A-Z]{2,8}$`)
)

const (
	farejaEveryHours = 24        // fareja looks at each forge once a day
	farejaMaxKinds   = 16        // fareja has nine today
	farejaMaxCount   = 1_000_000 // repositories, findings, accounts
	farejaMaxForges  = 20        // forges shown per organization
)

var farejaStates = map[string]bool{"complete": true, "interrupted": true, "failed": true}

// checkFarejaForge lists in bad_items what fareja never sends: a shape that doesn't decode, a
// forge kind or round state it doesn't have, counts that don't add up, or made-up kinds.
func checkFarejaForge(data json.RawMessage) error {
	var f report.FarejaForge
	if err := strictDecode(data, &f); err != nil {
		return err
	}
	inRange := func(n int) bool { return n >= 0 && n <= farejaMaxCount }
	switch {
	case f.Kind != "gitlab" && f.Kind != "forgejo":
		return errors.New("kind")
	case f.At.IsZero():
		return errors.New("at")
	case !farejaStates[f.State]:
		return errors.New("state")
	case !inRange(f.Repos) || !inRange(f.Read) || !inRange(f.Failed) || f.Read+f.Failed > f.Repos:
		return errors.New("repos, read or failed")
	case !inRange(f.Open) || f.Serious < 0 || f.Serious > f.Open || f.New < 0 || f.New > f.Open:
		return errors.New("open, serious or new")
	case !inRange(f.PendingAccounts) || !inRange(f.NewRepos7d):
		return errors.New("pending_accounts or new_repos_7d")
	case len(f.ByKind) > farejaMaxKinds:
		return errors.New("by_kind")
	}
	sum := 0
	for k, n := range f.ByKind {
		if !farejaKindRe.MatchString(k) || n < 0 || n > f.Open {
			return errors.New("by_kind")
		}
		sum += n
	}
	if sum != f.Open {
		return errors.New("by_kind does not add up to open")
	}
	return nil
}

// farejaRow is one forge on the page: its name (the item's key) and what fareja sent.
type farejaRow struct {
	Name     string
	Received time.Time
	report.FarejaForge
	Kinds []farejaKindCount // ByKind, largest first
}

type farejaKindCount struct {
	Kind string
	N    int
}

type farejaView struct {
	Forges []farejaRow // by name; empty: nothing received yet
}

// loadFareja is the last summary of each forge, if any.
func (s *server) loadFareja(ctx context.Context, org string) (farejaView, error) {
	items, err := s.st.latest(ctx, org, "fareja", report.KindFarejaForge, farejaMaxForges*4)
	if err != nil {
		return farejaView{}, err
	}
	v := farejaView{}
	seen := map[string]bool{}
	for _, it := range items { // newest first: the first of each key is its last round
		if seen[it.Key] || !farejaForgeRe.MatchString(it.Key) || len(v.Forges) == farejaMaxForges {
			continue
		}
		seen[it.Key] = true
		var f report.FarejaForge
		if err := json.Unmarshal([]byte(it.Data), &f); err != nil {
			log.Printf("org %s fareja forge: %v", org, err)
			continue
		}
		row := farejaRow{Name: it.Key, Received: it.ReceivedAt, FarejaForge: f}
		for k, n := range f.ByKind {
			row.Kinds = append(row.Kinds, farejaKindCount{k, n})
		}
		sort.Slice(row.Kinds, func(i, j int) bool {
			if row.Kinds[i].N != row.Kinds[j].N {
				return row.Kinds[i].N > row.Kinds[j].N
			}
			return row.Kinds[i].Kind < row.Kinds[j].Kind
		})
		v.Forges = append(v.Forges, row)
	}
	sort.Slice(v.Forges, func(i, j int) bool { return v.Forges[i].Name < v.Forges[j].Name })
	return v, nil
}

// farejaStateClass is the pill of a round's state.
func farejaStateClass(state string) string {
	return map[string]string{"complete": "ok", "interrupted": "warn", "failed": "danger"}[state]
}

func (s *server) handleFareja(w http.ResponseWriter, r *http.Request) {
	p, ok := s.orgPage(w, r)
	if !ok {
		return
	}
	v, err := s.loadFareja(r.Context(), p.Org.Slug)
	if err != nil {
		log.Printf("org %s fareja: %v", p.Org.Slug, err)
		s.renderError(w, r, http.StatusInternalServerError)
		return
	}
	p.Fareja = &v
	p.Panels = s.loadPanels(r.Context(), p.Org.Slug, "fareja")
	s.render(w, http.StatusOK, "fareja.html", p)
}
