package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"gitlab.gutocarvalho.net/open/base/goweb/report"
)

func atendeRound(at time.Time, issues int) report.Item {
	b, _ := json.Marshal(report.AtendeRound{At: at, EveryMinutes: 10, Seconds: 40, New7d: 5, Closed7d: 2, Sources: []report.AtendeSource{
		{Name: "code.example", Kind: "forgejo", Mirrors: 12, Failed: 1},
		{Name: "github", Kind: "github", Mirrors: 12, Issues: issues, PRs: 2, Alerts: 3, Serious: 1}}})
	return report.Item{Kind: report.KindAtendeRound, Key: report.AtendeRoundKey, At: at, Data: b}
}

func TestAtendeCheck(t *testing.T) {
	data, err := os.ReadFile(gowebDir(t) + "/report/testdata/atende-round.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := checkAtendeRound(data); err != nil {
		t.Errorf("goweb's atende-round.json: %v", err)
	}
	if err := checkAtendeRound(atendeRound(time.Now(), 4).Data); err != nil {
		t.Errorf("a plain round refused: %v", err)
	}
	for name, change := range map[string]func(*report.AtendeRound){
		"no time":          func(r *report.AtendeRound) { r.At = time.Time{} },
		"no pace":          func(r *report.AtendeRound) { r.EveryMinutes = 0 },
		"slow pace":        func(r *report.AtendeRound) { r.EveryMinutes = 1441 },
		"negative":         func(r *report.AtendeRound) { r.New7d = -1 },
		"source twice":     func(r *report.AtendeRound) { r.Sources[0].Name = "github" },
		"odd name":         func(r *report.AtendeRound) { r.Sources[0].Name = "<b>" },
		"odd kind":         func(r *report.AtendeRound) { r.Sources[0].Kind = "gitlab" },
		"failed > mirrors": func(r *report.AtendeRound) { r.Sources[0].Failed = 13 },
		"serious > alerts": func(r *report.AtendeRound) { r.Sources[1].Serious = 4 },
		"too many":         func(r *report.AtendeRound) { r.Sources = make([]report.AtendeSource, 21) },
	} {
		var x report.AtendeRound
		json.Unmarshal(atendeRound(time.Now(), 4).Data, &x)
		change(&x)
		b, _ := json.Marshal(x)
		if checkAtendeRound(b) == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	// what would say more than counts, a private report above all, is no field of ours
	for _, extra := range []string{`"private_reports":1`, `"repo":"x/y"`} {
		if checkAtendeRound(json.RawMessage(`{"at":"2026-12-27T00:00:00Z","every_minutes":10,"seconds":1,"new_7d":0,"closed_7d":0,"sources":[],`+extra+`}`)) == nil {
			t.Errorf("%s accepted", extra)
		}
	}
}

// The page shows the last round of its organization only, and is not public.
func TestAtendePage(t *testing.T) {
	w := newWorld(t, "gcn")
	_, ta := w.install(t, "alfa", "atende")
	_, tb := w.install(t, "beta", "atende")
	admin := w.signIn(t, "ana", "admin")
	page := func(path string) string {
		t.Helper()
		res, err := admin.Get(w.ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != 200 {
			t.Fatalf("%s: %d", path, res.StatusCode)
		}
		return readAll(res)
	}
	if !strings.Contains(page("/alfa/atende?lang=pt"), "Nenhuma rodada recebida") {
		t.Fatal("empty page")
	}
	tok := w.apiToken(t, "read", "org:alfa")
	if _, body := get(t, w.ts.URL+"/api/v1/orgs/alfa/atende", "Authorization", "Bearer "+tok); !strings.Contains(body, `"round": null`) {
		t.Errorf("api before the first round: %s", body)
	}
	now := time.Now().UTC()
	for _, it := range []report.Item{atendeRound(now.Add(-10*time.Minute), 9), atendeRound(now, 4)} {
		if code, body := w.send(t, ta, "atende", batch("atende", it)); code != 202 {
			t.Fatalf("send: %d %s", code, body)
		}
	}
	if code, _ := w.send(t, tb, "atende", batch("atende", atendeRound(now, 77))); code != 202 {
		t.Fatalf("send beta: %d", code)
	}
	body := page("/alfa/atende?lang=pt")
	for _, want := range []string{`<div class="val">4</div>`, `<div class="val">24</div>`, "code.example", "1 graves", "1 sem leitura completa", "5 novos e 2 fechados"} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	if strings.Contains(body, ">77<") || strings.Contains(body, ">9<") {
		t.Error("another organization's round, or an old one")
	}
	if res, _ := get(t, w.ts.URL+"/alfa/atende"); res.StatusCode == 200 {
		t.Fatal("public")
	}
	if home := page("/alfa/?lang=pt"); !strings.Contains(home, "comp-atende") || !strings.Contains(home, "a cada rodada") {
		t.Error("the installation is not on the organization's page")
	}
	_, raw := get(t, w.ts.URL+"/api/v1/orgs/alfa/atende", "Authorization", "Bearer "+tok)
	var out struct {
		Round *report.AtendeRound `json:"round"`
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil || out.Round == nil || len(out.Round.Sources) != 2 || out.Round.Sources[1].Issues != 4 {
		t.Errorf("api: %v %s", err, raw)
	}
}

// atende is quiet after a few missed rounds, whatever its pace.
func TestAtendeCadence(t *testing.T) {
	now := time.Now()
	for _, c := range []struct {
		silent time.Duration
		every  int // hours, rounded up
		want   string
	}{{2 * time.Hour, 1, "active"}, {4 * time.Hour, 1, "quiet"}, {40 * time.Hour, 24, "active"}, {50 * time.Hour, 24, "quiet"}} {
		if st, cad := installState(installation{Component: "atende", LastSeenAt: now.Add(-c.silent)}, now, c.every); st != c.want || cad != "runs" {
			t.Errorf("%v at %d h: %s %s", c.silent, c.every, st, cad)
		}
	}
}
