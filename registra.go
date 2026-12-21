package main

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"time"

	"gitlab.gutocarvalho.net/open/base/goweb/report"
)

// The registra page in the registra's own look (open/vigia/registra): rounds grouped by day,
// each item with its family stripe, the counters on top, filters and the legend. Everything
// is computed here from the rounds the platform keeps; the data came from the app (public,
// not trusted), so families, levels and hosts pass a fixed check before they reach a class
// name or a link.

const roundsPerPage = 15

type registraView struct {
	Days       []dayView
	Stats      registraStats
	Filter     string // "", bolha, gcn or sec
	Prev, Next int    // pages, 0 = none
}

type registraStats struct{ Week, Security, Rounds int }

type dayView struct {
	Day    time.Time
	Rounds []roundView
}

var (
	families = map[string]bool{"bolha": true, "gcn": true, "both": true}
	levels   = map[string]bool{"patch": true, "minor": true, "major": true, "rebuild": true}
	hostRe   = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)
)

// clean keeps only values the page knows how to show.
func clean(it report.RegistraItem) report.RegistraItem {
	if !families[it.Family] {
		it.Family = "bolha"
	}
	if !levels[it.Level] {
		it.Level = ""
	}
	if !hostRe.MatchString(it.URL) || len(it.URL) > 253 {
		it.URL = ""
	}
	if !webLink(it.Upstream) { // the API shows what the page links (Strix vuln-0004, 20/12)
		it.Upstream = ""
	}
	return it
}

func keep(it report.RegistraItem, filter string) bool {
	switch filter {
	case "bolha":
		return it.Family == "bolha" || it.Family == "both"
	case "gcn":
		return it.Family == "gcn" || it.Family == "both"
	case "sec":
		return it.Security
	}
	return true
}

// filterRegistra orders the published rounds newest first, cleans their items, counts them and
// keeps what filter ("bolha", "gcn", "sec" or "" for all) asks for: what the page and the API show.
func filterRegistra(rounds []roundView, filter string, now time.Time) (shown []roundView, stats registraStats, f string) {
	v := struct {
		Filter string
		Stats  registraStats
	}{}
	switch filter {
	case "bolha", "gcn", "sec":
		v.Filter = filter
	}
	sort.SliceStable(rounds, func(i, j int) bool {
		if !rounds[i].PublishedAt.Equal(rounds[j].PublishedAt) {
			return rounds[i].PublishedAt.After(rounds[j].PublishedAt)
		}
		return rounds[i].ID > rounds[j].ID
	})
	for _, rd := range rounds {
		v.Stats.Rounds++
		var items []report.RegistraItem
		for _, it := range rd.Items {
			it = clean(it)
			if !rd.PublishedAt.Before(now.Add(-7 * 24 * time.Hour)) {
				v.Stats.Week++
			}
			if it.Security && !rd.PublishedAt.Before(now.Add(-30*24*time.Hour)) {
				v.Stats.Security++
			}
			if keep(it, v.Filter) {
				items = append(items, it)
			}
		}
		if len(items) == 0 && v.Filter != "" { // without a filter a round with only a note stays
			continue
		}
		rd.Items = items
		shown = append(shown, rd)
	}
	return shown, v.Stats, v.Filter
}

// buildRegistra turns the published rounds (any order) into the page for filter and page.
func buildRegistra(rounds []roundView, filter, pageArg string, now time.Time) registraView {
	v := registraView{}
	var shown []roundView
	shown, v.Stats, v.Filter = filterRegistra(rounds, filter, now)
	pg, _ := strconv.Atoi(pageArg)
	pages := (len(shown) + roundsPerPage - 1) / roundsPerPage
	if pg < 1 || pg > pages {
		pg = 1
	}
	if pg > 1 {
		v.Prev = pg - 1
	}
	if pg < pages {
		v.Next = pg + 1
	}
	start := (pg - 1) * roundsPerPage
	end := min(start+roundsPerPage, len(shown))
	for _, rd := range shown[start:end] {
		t := rd.PublishedAt.In(saoPaulo)
		day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, saoPaulo)
		if n := len(v.Days); n > 0 && v.Days[n-1].Day.Equal(day) {
			v.Days[n-1].Rounds = append(v.Days[n-1].Rounds, rd)
		} else {
			v.Days = append(v.Days, dayView{Day: day, Rounds: []roundView{rd}})
		}
	}
	return v
}

var monthsPT = [12]string{"jan", "fev", "mar", "abr", "mai", "jun", "jul", "ago", "set", "out", "nov", "dez"}
var weekdaysPT = [7]string{"domingo", "segunda", "terça", "quarta", "quinta", "sexta", "sábado"}

func longDate(t time.Time, lang string) string {
	if t.IsZero() {
		return ""
	}
	t = t.In(saoPaulo)
	if lang == "pt" {
		return fmt.Sprintf("%d %s %d", t.Day(), monthsPT[t.Month()-1], t.Year())
	}
	return t.Format("Jan 2, 2006")
}

func weekday(t time.Time, lang string) string {
	t = t.In(saoPaulo)
	if lang == "pt" {
		return weekdaysPT[t.Weekday()]
	}
	return t.Weekday().String()
}

func pick(pt, en, lang string) string {
	if lang == "en" && en != "" {
		return en
	}
	return pt
}

func dict(kv ...any) (map[string]any, error) {
	if len(kv)%2 != 0 {
		return nil, fmt.Errorf("dict: odd number of arguments")
	}
	m := make(map[string]any, len(kv)/2)
	for i := 0; i < len(kv); i += 2 {
		k, ok := kv[i].(string)
		if !ok {
			return nil, fmt.Errorf("dict: key %v is not a string", kv[i])
		}
		m[k] = kv[i+1]
	}
	return m, nil
}
