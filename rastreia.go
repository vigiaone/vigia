package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"gitlab.gutocarvalho.net/open/base/goweb/report"
)

// rastreia: the critical findings an installation of rastreia sends (its decision 0012), one
// item per CVE or advisory, replaced whenever it is seen again.

var (
	findingIDRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,63}$`)
	sourceRe    = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,15}$`)
)

const findingsPerPage = 25

// checkRastreiaFinding lists in bad_items what rastreia never sends: a shape that doesn't
// decode, a score outside 0–10, or fields past rastreia's own limits.
func checkRastreiaFinding(data json.RawMessage) error {
	var f report.RastreiaFinding
	if err := strictDecode(data, &f); err != nil {
		return err
	}
	switch {
	case f.Product == "" || !utf8.ValidString(f.Product) || len(f.Product) > 200:
		return errors.New("product")
	case len(f.Products) > 50:
		return errors.New("products")
	case !utf8.ValidString(f.Summary) || len(f.Summary) > 4000:
		return errors.New("summary")
	case math.IsNaN(f.Score) || f.Score < 0 || f.Score > 10:
		return fmt.Errorf("score %v", f.Score)
	case len(f.Severity) > 16:
		return errors.New("severity")
	case len(f.Fixed) > 50 || len(f.URLs) > 20 || len(f.Sources) > 8:
		return errors.New("too many fixed, urls or sources")
	case f.LastSeen.IsZero():
		return errors.New("last_seen")
	}
	for _, p := range f.Products {
		if !utf8.ValidString(p) || len(p) > 200 {
			return errors.New("products")
		}
	}
	for _, v := range f.Fixed {
		if !utf8.ValidString(v) || len(v) > 100 {
			return errors.New("fixed")
		}
	}
	for _, u := range f.URLs {
		if len(u) > 2000 || !(strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "http://")) {
			return errors.New("urls: web links only")
		}
	}
	for _, s := range f.Sources {
		if !sourceRe.MatchString(s) {
			return errors.New("sources")
		}
	}
	return nil
}

type findingView struct {
	ID  string
	New bool // first seen in the last 7 days
	report.RastreiaFinding
}

// Partial: a fix exists for part of what is run, not for all (rastreia's "partial fix").
func (f findingView) Partial() bool { return len(f.Fixed) > 0 && f.Unfixed }

// Open: no fixed version at all yet.
func (f findingView) Open() bool { return len(f.Fixed) == 0 && f.Unfixed }

// rastreiaQuery is the page's filters, as rastreia's panel has them.
type rastreiaQuery struct {
	Q    string // text in the id, the products or the summary
	KEV  bool
	Open bool // no fix, or a partial one
}

func (q rastreiaQuery) Any() bool { return q.Q != "" || q.KEV || q.Open }

// values is the query for links (the pager), without the page.
func (q rastreiaQuery) values() string {
	v := url.Values{}
	if q.Q != "" {
		v.Set("q", q.Q)
	}
	if q.KEV {
		v.Set("kev", "1")
	}
	if q.Open {
		v.Set("open", "1")
	}
	return v.Encode()
}

func parseRastreiaQuery(v url.Values) rastreiaQuery {
	q := rastreiaQuery{KEV: v.Get("kev") == "1" || v.Get("f") == "kev", Open: v.Get("open") == "1"}
	q.Q = strings.TrimSpace(v.Get("q"))
	if r := []rune(q.Q); len(r) > 100 {
		q.Q = string(r[:100])
	}
	return q
}

func (q rastreiaQuery) match(f findingView) bool {
	if q.KEV && !f.KEV || q.Open && !f.Unfixed {
		return false
	}
	if q.Q == "" {
		return true
	}
	t := strings.ToLower(q.Q)
	for _, s := range append([]string{f.ID, f.Product, f.Summary}, f.Products...) {
		if strings.Contains(strings.ToLower(s), t) {
			return true
		}
	}
	return false
}

type rastreiaView struct {
	Last     rastreiaRoundView // the last check, shown under the title
	Findings []findingView
	Stats    rastreiaStats
	Query    rastreiaQuery
	QS       string // Query.values(), for the pager
	Prev     int
	Next     int
}

type rastreiaStats struct{ Total, KEV, Week int }

// rastreiaRoundView is rastreia's last check (its round), if any.
type rastreiaRoundView struct {
	Round    *report.RastreiaRound // nil: no round received yet (a rastreia before 0.23)
	Received time.Time
}

// checkRastreiaRound lists in bad_items a round rastreia never sends.
func checkRastreiaRound(data json.RawMessage) error {
	var r report.RastreiaRound
	if err := strictDecode(data, &r); err != nil {
		return err
	}
	switch {
	case r.At.IsZero():
		return errors.New("at")
	case r.EveryHours < 1 || r.EveryHours > 24:
		return errors.New("every_hours")
	case r.Errors < 0 || r.Errors > 10_000:
		return errors.New("errors")
	case r.Matched < 0 || r.Matched > 1_000_000 || r.Critical < 0 || r.Critical > 1_000_000 || r.New < 0 || r.New > r.Critical:
		return errors.New("counts")
	case len(r.Sources) > 8:
		return errors.New("sources")
	}
	for _, src := range r.Sources {
		if !fromRe.MatchString(src) {
			return errors.New("sources")
		}
	}
	return nil
}

// filterRastreia orders the findings by when they were last seen, drops malformed ids, counts
// them, marks the new ones and keeps what q matches: what the page and the API show.
func filterRastreia(fs []findingView, q rastreiaQuery, now time.Time) (shown []findingView, stats rastreiaStats) {
	v := struct{ Stats rastreiaStats }{}
	sort.SliceStable(fs, func(i, j int) bool {
		if !fs[i].LastSeen.Equal(fs[j].LastSeen) {
			return fs[i].LastSeen.After(fs[j].LastSeen)
		}
		return fs[i].ID > fs[j].ID
	})
	for _, f := range fs {
		if !findingIDRe.MatchString(f.ID) {
			continue
		}
		v.Stats.Total++
		if f.KEV {
			v.Stats.KEV++
		}
		if !f.FirstSeen.Before(now.Add(-7 * 24 * time.Hour)) {
			v.Stats.Week++
			f.New = true
		}
		if !q.match(f) {
			continue
		}
		shown = append(shown, f)
	}
	return shown, v.Stats
}

// buildRastreia orders the findings by when they were last seen, counts them, filters and
// keeps one page. Data from the app is shown as text; links only when they are web links (`link`).
func buildRastreia(fs []findingView, q rastreiaQuery, pageArg string, now time.Time) rastreiaView {
	v := rastreiaView{Query: q, QS: q.values()}
	var shown []findingView
	shown, v.Stats = filterRastreia(fs, q, now)
	pg, _ := strconv.Atoi(pageArg)
	pages := (len(shown) + findingsPerPage - 1) / findingsPerPage
	if pg < 1 || pg > pages {
		pg = 1
	}
	if pg > 1 {
		v.Prev = pg - 1
	}
	if pg < pages {
		v.Next = pg + 1
	}
	start := (pg - 1) * findingsPerPage
	v.Findings = shown[start:min(start+findingsPerPage, len(shown))]
	return v
}

// scoreClass is rastreia's score badge: red from 9, orange from 7 ("high"), grey below ("low").
func scoreClass(s float64) string {
	switch {
	case s >= 9:
		return ""
	case s >= 7:
		return "high"
	}
	return "low"
}
