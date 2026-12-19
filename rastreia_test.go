package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"gitlab.gutocarvalho.net/open/gcn/goweb/report"
)

func finding(product string, score float64, kev bool, seen time.Time) json.RawMessage {
	b, _ := json.Marshal(report.RastreiaFinding{Product: product, Summary: "Heap overflow in " + product, Score: score, KEV: kev,
		Fixed: []string{"1.2.3"}, URLs: []string{"https://nvd.nist.gov/x"}, Sources: []string{"nvd"}, FirstSeen: seen, LastSeen: seen})
	return b
}

func TestRastreiaCheck(t *testing.T) {
	now := time.Now()
	ok := report.RastreiaFinding{Product: "nginx", Score: 9.8, LastSeen: now}
	if b, _ := json.Marshal(ok); checkRastreiaFinding(b) != nil {
		t.Fatal("a plain finding refused")
	}
	for name, mod := range map[string]func(*report.RastreiaFinding){
		"no product":     func(f *report.RastreiaFinding) { f.Product = "" },
		"long product":   func(f *report.RastreiaFinding) { f.Product = strings.Repeat("x", 201) },
		"score above 10": func(f *report.RastreiaFinding) { f.Score = 11 },
		"negative score": func(f *report.RastreiaFinding) { f.Score = -1 },
		"script link":    func(f *report.RastreiaFinding) { f.URLs = []string{"javascript:alert(1)"} },
		"many links":     func(f *report.RastreiaFinding) { f.URLs = make([]string, 21) },
		"odd source":     func(f *report.RastreiaFinding) { f.Sources = []string{"<b>"} },
		"long summary":   func(f *report.RastreiaFinding) { f.Summary = strings.Repeat("x", 4001) },
		"no last_seen":   func(f *report.RastreiaFinding) { f.LastSeen = time.Time{} },
	} {
		f := ok
		mod(&f)
		b, _ := json.Marshal(f)
		if checkRastreiaFinding(b) == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if checkRastreiaFinding(json.RawMessage(`{"product":"x","last_seen":"2026-12-19T00:00:00Z","extra":1}`)) == nil {
		t.Error("unknown field accepted")
	}
}

func TestBuildRastreia(t *testing.T) {
	now := time.Now()
	var fs []findingView
	for i := range 30 {
		var f report.RastreiaFinding
		json.Unmarshal(finding("p", 9, i%3 == 0, now.Add(-time.Duration(i)*24*time.Hour)), &f)
		fs = append(fs, findingView{ID: fmt.Sprintf("CVE-2026-%04d", i), RastreiaFinding: f})
	}
	fs = append(fs, findingView{ID: "bad id <x>"})
	v := buildRastreia(fs, rastreiaQuery{}, "", now)
	if v.Stats.Total != 30 || v.Stats.KEV != 10 || v.Stats.Week != 8 || len(v.Findings) != findingsPerPage || v.Next != 2 || v.Prev != 0 {
		t.Fatalf("page 1: %+v (%d shown)", v.Stats, len(v.Findings))
	}
	if v.Findings[0].ID != "CVE-2026-0000" {
		t.Fatalf("order: %s first", v.Findings[0].ID)
	}
	if v := buildRastreia(fs, rastreiaQuery{}, "2", now); len(v.Findings) != 5 || v.Prev != 1 || v.Next != 0 {
		t.Fatalf("page 2: %d %d %d", len(v.Findings), v.Prev, v.Next)
	}
	if v := buildRastreia(fs, rastreiaQuery{KEV: true}, "99", now); len(v.Findings) != 10 || v.QS != "kev=1" {
		t.Fatalf("kev: %d %q", len(v.Findings), v.QS)
	}
	if v := buildRastreia(fs, rastreiaQuery{Q: "cve-2026-0012"}, "", now); len(v.Findings) != 1 || v.Findings[0].ID != "CVE-2026-0012" {
		t.Fatalf("search: %d", len(v.Findings))
	}
	if v := buildRastreia(fs, rastreiaQuery{Q: "nothing like it"}, "", now); len(v.Findings) != 0 {
		t.Fatal("search matched nothing and still showed")
	}
	fs[0].Unfixed, fs[0].Fixed = true, nil
	fs[1].Unfixed, fs[1].Fixed = true, []string{"1.2"}
	v = buildRastreia(fs, rastreiaQuery{Open: true}, "", now)
	if len(v.Findings) != 2 || !v.Findings[0].Open() || !v.Findings[1].Partial() || v.Findings[1].Open() {
		t.Fatalf("no fix only: %d", len(v.Findings))
	}
	if !v.Findings[0].New {
		t.Error("a finding of today not new")
	}
	q := parseRastreiaQuery(url.Values{"q": {" " + strings.Repeat("é", 150) + " "}, "f": {"kev"}, "open": {"yes"}})
	if len([]rune(q.Q)) != 100 || !q.KEV || q.Open {
		t.Fatalf("query: %d %v %v", len([]rune(q.Q)), q.KEV, q.Open)
	}
}

// The page shows only its organization's findings, as text, and is not public.
func TestRastreiaPage(t *testing.T) {
	w := newWorld(t, "gcn")
	_, ta := w.install(t, "alfa", "rastreia")
	_, tb := w.install(t, "beta", "rastreia")
	now := time.Now().UTC()
	if code, _ := w.send(t, ta, "rastreia", batch("rastreia",
		report.Item{Kind: "finding", Key: "CVE-2026-1111", At: now, Data: finding("nginx <b>", 9.8, true, now)})); code != 202 {
		t.Fatalf("send alfa: %d", code)
	}
	w.send(t, tb, "rastreia", batch("rastreia", report.Item{Kind: "finding", Key: "CVE-2026-2222", At: now, Data: finding("beta-only", 9.1, false, now)}))
	if res, _ := get(t, w.ts.URL+"/alfa/rastreia"); res.StatusCode == 200 {
		t.Fatal("public")
	}
	admin := w.signIn(t, "ana", "admin")
	res, err := admin.Get(w.ts.URL + "/alfa/rastreia?lang=pt")
	if err != nil {
		t.Fatal(err)
	}
	page := readAll(res)
	if res.StatusCode != 200 {
		t.Fatalf("page: %d", res.StatusCode)
	}
	for _, want := range []string{"CVE-2026-1111", "nginx &lt;b&gt;", `class="score">9.8`, "Explorada", `class="pill new">nova`, `name="q"`, `href="https://nvd.nist.gov/x"`} {
		if !strings.Contains(page, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	if strings.Contains(page, "beta-only") || strings.Contains(page, "CVE-2026-2222") || strings.Contains(page, "<b>") {
		t.Error("another organization's finding, or markup, on the page")
	}
	res, err = admin.Get(w.ts.URL + "/alfa/")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(readAll(res), `href="/alfa/rastreia"`) {
		t.Error("no button on the organization's page")
	}
}
