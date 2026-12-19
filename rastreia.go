package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"gitlab.gutocarvalho.net/open/gcn/goweb/report"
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
	ID string
	report.RastreiaFinding
}

type rastreiaView struct {
	Findings []findingView
	Stats    struct{ Total, KEV, Week int }
	Filter   string // "" or "kev"
	Prev     int
	Next     int
}

// buildRastreia orders the findings by when they were last seen, counts them and keeps one
// page. Data from the app is shown as text; links only when they are web links (`link`).
func buildRastreia(fs []findingView, filter, pageArg string, now time.Time) rastreiaView {
	v := rastreiaView{}
	if filter == "kev" {
		v.Filter = filter
	}
	sort.SliceStable(fs, func(i, j int) bool {
		if !fs[i].LastSeen.Equal(fs[j].LastSeen) {
			return fs[i].LastSeen.After(fs[j].LastSeen)
		}
		return fs[i].ID > fs[j].ID
	})
	var shown []findingView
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
		}
		if v.Filter == "kev" && !f.KEV {
			continue
		}
		shown = append(shown, f)
	}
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

// scoreClass is the pill for a CVSS score: 9 and up danger, 7 up warn.
func scoreClass(s float64) string {
	switch {
	case s >= 9:
		return "danger"
	case s >= 7:
		return "warn"
	}
	return "info"
}
