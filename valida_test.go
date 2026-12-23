package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"gitlab.gutocarvalho.net/open/base/goweb/report"
)

func validaRound(target string, at time.Time, reason string, high int) report.Item {
	next := at.Add(7 * 24 * time.Hour)
	b, _ := json.Marshal(report.ValidaRound{Target: target, At: at, Trigger: "schedule", Valid: reason == "", Reason: reason, Seconds: 60, Requests: 900, New: high, Open: high,
		BySeverity: map[string]int{"high": high}, Next: &next})
	return report.Item{Kind: report.KindValidaRound, Key: target + "/" + at.Format(time.RFC3339), At: at, Data: b}
}

func TestValidaCheck(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	data, err := os.ReadFile(gowebDir(t) + "/report/testdata/valida-round.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := checkValidaRound(data); err != nil {
		t.Errorf("goweb's valida-round.json: %v", err)
	}
	for _, sent := range []string{ // as valida 0.1.0 queued them
		`{"target":"x","at":"2026-12-23T02:00:00Z","trigger":"manual","valid":true,"seconds":0,"requests":1000,"new":2,"resolved":0,"open":2,"by_severity":{"critical":0,"high":2,"low":0,"medium":0},"next":"2026-12-30T02:00:00Z"}`,
		`{"target":"x","at":"2026-12-23T02:00:00Z","trigger":"schedule","valid":false,"reason":"outside_the_window","seconds":0,"requests":0,"new":0,"resolved":0,"open":2,"by_severity":{"critical":0,"high":2,"low":0,"medium":0}}`,
	} {
		if err := checkValidaRound(json.RawMessage(sent)); err != nil {
			t.Errorf("%s: %v", sent, err)
		}
	}
	for name, change := range map[string]func(*report.ValidaRound){
		"no time":                 func(v *report.ValidaRound) { v.At = time.Time{} },
		"markup as a target":      func(v *report.ValidaRound) { v.Target = "<b>" },
		"an address as a target":  func(v *report.ValidaRound) { v.Target = "https://x.example.org" },
		"odd trigger":             func(v *report.ValidaRound) { v.Trigger = "cron" },
		"counts, with a reason":   func(v *report.ValidaRound) { v.Reason = "brake_slow" },
		"does not count, no word": func(v *report.ValidaRound) { v.Valid = false },
		"free text as a reason":   func(v *report.ValidaRound) { v.Valid, v.Reason = false, "it was slow" },
		"negative":                func(v *report.ValidaRound) { v.Resolved = -1 },
		"not adding up":           func(v *report.ValidaRound) { v.Open = 5 },
		"made-up severity":        func(v *report.ValidaRound) { v.BySeverity = map[string]int{"<b>": 2} },
	} {
		var v report.ValidaRound
		if err := json.Unmarshal(validaRound("app", now, "", 2).Data, &v); err != nil {
			t.Fatal(err)
		}
		change(&v)
		b, _ := json.Marshal(v)
		if checkValidaRound(b) == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if checkValidaRound(json.RawMessage(`{"target":"app","at":"2026-12-23T00:00:00Z","trigger":"manual","valid":true,"seconds":1,"requests":1,"new":0,"resolved":0,"open":0,"path":"/.git"}`)) == nil {
		t.Error("an unknown field was accepted")
	}
}

func TestValidaPage(t *testing.T) {
	w := newWorld(t, "gcn")
	admin := w.signIn(t, "ana", "admin")
	_, ta := w.install(t, "alfa", "valida")
	page := func(path string) string {
		t.Helper()
		res, err := admin.Get(w.ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		body := readAll(res)
		if res.StatusCode != 200 {
			t.Fatalf("%s: %d", path, res.StatusCode)
		}
		return body
	}
	if !strings.Contains(page("/alfa/valida?lang=pt"), "Nenhuma varredura recebida") {
		t.Error("the empty page")
	}
	now := time.Now().UTC().Truncate(time.Second)
	for _, it := range []report.Item{
		validaRound("gone", now.Add(-60*24*time.Hour), "", 1), // deleted since: no longer shown
		validaRound("wiki", now.Add(-time.Hour), "", 3),
		validaRound("wiki", now.Add(-8*24*time.Hour), "", 0), // an older one that arrives later
		validaRound("blog", now.Add(-2*time.Hour), "brake_slow", 0),
	} {
		if code, body := w.send(t, ta, "valida", batch("valida", it)); code != 202 {
			t.Fatalf("send: %d %s", code, body)
		}
	}
	body := page("/alfa/valida?lang=pt")
	for _, want := range []string{"Freio: o app ficou lento", "3 altos", "wiki", "blog"} {
		if !strings.Contains(body, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	if strings.Contains(body, "gone") {
		t.Error("a target from two months ago is shown")
	}
	if strings.Index(body, "blog") > strings.Index(body, "wiki") {
		t.Error("the scan that does not count comes first")
	}
	if res, _ := get(t, w.ts.URL+"/alfa/valida"); res.StatusCode == 200 {
		t.Error("public")
	}
	_, raw := get(t, w.ts.URL+"/api/v1/orgs/alfa/valida", "Authorization", "Bearer "+w.apiToken(t, "read", "org:alfa"))
	var out struct{ Targets, Rounds []apiValidaRound }
	if err := json.Unmarshal([]byte(raw), &out); err != nil || len(out.Targets) != 2 || len(out.Rounds) != 3 || out.Targets[0].Target != "blog" || out.Rounds[0].Target != "wiki" {
		t.Errorf("api: %v %s", err, raw)
	}
	if body := page("/alfa/?lang=pt"); !strings.Contains(body, `href="/alfa/valida"`) || !strings.Contains(body, "comp-valida") || !strings.Contains(body, "toda semana") {
		t.Error("the organization's page")
	}
}

func TestValidaCadence(t *testing.T) {
	now := time.Now()
	for days, want := range map[int]string{7: "active", 9: "quiet"} {
		if st, c := installState(installation{Component: "valida", LastSeenAt: now.AddDate(0, 0, -days)}, now, 0); st != want || c != "every" {
			t.Errorf("%d days: %s %s", days, st, c)
		}
	}
}
