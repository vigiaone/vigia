package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"gitlab.gutocarvalho.net/open/base/goweb/report"
)

func atualizaRound(name string, at time.Time) json.RawMessage {
	b, _ := json.Marshal(report.AtualizaRound{At: at, Total: 10, Behind: 2, Major: 1, New: 1, Updates: []report.AtualizaUpdate{
		{Name: name, Image: "docker.io/" + name, Tag: "1.0", Latest: "2.0", Level: "major", Data: true, New: true, Where: []string{"k8s:app"}, From: []string{"k8s"}},
		{Name: "example/cache", Image: "ghcr.io/example/cache", Tag: "7.2", Latest: "7.4", Level: "minor", Pin: "7.2.5", Where: []string{"host-a"}, From: []string{"ssh"}},
	}})
	return b
}

func TestAtualizaCheck(t *testing.T) {
	now := time.Now()
	if err := checkAtualizaRound(atualizaRound("example/app", now)); err != nil {
		t.Fatalf("a plain round refused: %v", err)
	}
	var r report.AtualizaRound
	json.Unmarshal(atualizaRound("example/app", now), &r)
	for name, change := range map[string]func(*report.AtualizaRound){
		"no time":         func(r *report.AtualizaRound) { r.At = time.Time{} },
		"behind > total":  func(r *report.AtualizaRound) { r.Behind = 11 },
		"major > behind":  func(r *report.AtualizaRound) { r.Major = 3 },
		"lines > behind":  func(r *report.AtualizaRound) { r.Behind, r.Major, r.New = 1, 1, 1 },
		"odd level":       func(r *report.AtualizaRound) { r.Updates[0].Level = "huge" },
		"no latest":       func(r *report.AtualizaRound) { r.Updates[0].Latest = "" },
		"control in name": func(r *report.AtualizaRound) { r.Updates[0].Name = "a\nb" },
		"long where":      func(r *report.AtualizaRound) { r.Updates[0].Where = []string{strings.Repeat("w", 201)} },
		"odd source":      func(r *report.AtualizaRound) { r.Updates[0].From = []string{"<b>"} },
	} {
		x := r
		x.Updates = append([]report.AtualizaUpdate(nil), r.Updates...)
		change(&x)
		b, _ := json.Marshal(x)
		if checkAtualizaRound(b) == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if checkAtualizaRound(json.RawMessage(`{"at":"2026-12-19T00:00:00Z","total":1,"extra":1}`)) == nil {
		t.Error("unknown field accepted")
	}
}

// The page shows its organization's last round only, as text, and is not public.
func TestAtualizaPage(t *testing.T) {
	w := newWorld(t, "gcn")
	_, ta := w.install(t, "alfa", "atualiza")
	_, tb := w.install(t, "beta", "atualiza")
	admin := w.signIn(t, "ana", "admin")
	res, err := admin.Get(w.ts.URL + "/alfa/atualiza?lang=pt")
	if err != nil {
		t.Fatal(err)
	}
	if page := readAll(res); res.StatusCode != 200 || !strings.Contains(page, "Nenhuma rodada recebida") {
		t.Fatalf("empty page: %d", res.StatusCode)
	}
	now := time.Now().UTC()
	if code, _ := w.send(t, ta, "atualiza", batch("atualiza",
		report.Item{Kind: "round", Key: report.AtualizaRoundKey, At: now.Add(-time.Hour), Data: atualizaRound("old/app", now.Add(-time.Hour))})); code != 202 {
		t.Fatalf("send alfa: %d", code)
	}
	w.send(t, ta, "atualiza", batch("atualiza", report.Item{Kind: "round", Key: report.AtualizaRoundKey, At: now, Data: atualizaRound("acme/<b>web", now)}))
	w.send(t, ta, "atualiza", batch("atualiza", report.Item{Kind: "round", Key: "other", At: now.Add(time.Hour), Data: atualizaRound("not-the-key", now.Add(time.Hour))}))
	w.send(t, tb, "atualiza", batch("atualiza", report.Item{Kind: "round", Key: report.AtualizaRoundKey, At: now, Data: atualizaRound("beta-only", now)}))
	if res, _ := get(t, w.ts.URL+"/alfa/atualiza"); res.StatusCode == 200 {
		t.Fatal("public")
	}
	res, err = admin.Get(w.ts.URL + "/alfa/atualiza?lang=pt")
	if err != nil {
		t.Fatal(err)
	}
	page := readAll(res)
	if res.StatusCode != 200 {
		t.Fatalf("page: %d", res.StatusCode)
	}
	for _, want := range []string{"acme/&lt;b&gt;web", `class="pill danger">major`, `class="pill warn">minor`, "fixar 7.2.5", `class="pill src src-ssh">SSH`, "k8s:app", "Para atualizar"} {
		if !strings.Contains(page, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	for _, not := range []string{"old/app", "not-the-key", "beta-only", "<b>"} {
		if strings.Contains(page, not) {
			t.Errorf("page has %q", not)
		}
	}
	res, _ = admin.Get(w.ts.URL + "/alfa/")
	if !strings.Contains(readAll(res), `href="/alfa/atualiza"`) {
		t.Error("no button on the organization's page")
	}
}
