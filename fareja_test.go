package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"gitlab.gutocarvalho.net/open/base/goweb/report"
)

func farejaForge(kind string, at time.Time) json.RawMessage {
	b, _ := json.Marshal(report.FarejaForge{Kind: kind, At: at, State: "complete", Repos: 10, Read: 4, Failed: 1,
		Open: 6, Serious: 2, New: 1, ByKind: map[string]int{"PAT": 2, "WF": 4}, PendingAccounts: 3, NewRepos7d: 1})
	return b
}

func TestFarejaCheck(t *testing.T) {
	now := time.Now()
	if err := checkFarejaForge(farejaForge("forgejo", now)); err != nil {
		t.Fatalf("a plain forge refused: %v", err)
	}
	data, err := os.ReadFile(gowebDir(t) + "/report/testdata/fareja-forge.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := checkFarejaForge(data); err != nil {
		t.Errorf("goweb's fareja-forge.json: %v", err)
	}
	var f report.FarejaForge
	json.Unmarshal(farejaForge("gitlab", now), &f)
	for name, change := range map[string]func(*report.FarejaForge){
		"odd forge kind":      func(f *report.FarejaForge) { f.Kind = "github" },
		"no time":             func(f *report.FarejaForge) { f.At = time.Time{} },
		"odd state":           func(f *report.FarejaForge) { f.State = "done" },
		"read > repos":        func(f *report.FarejaForge) { f.Read = 11 },
		"serious > open":      func(f *report.FarejaForge) { f.Serious = 7 },
		"new > open":          func(f *report.FarejaForge) { f.New = 7 },
		"negative":            func(f *report.FarejaForge) { f.PendingAccounts = -1 },
		"made-up kind":        func(f *report.FarejaForge) { f.ByKind = map[string]int{"<b>": 6} },
		"kinds not adding up": func(f *report.FarejaForge) { f.ByKind = map[string]int{"PAT": 1} },
		"too many kinds": func(f *report.FarejaForge) {
			f.ByKind = map[string]int{}
			for i := range 17 {
				f.ByKind["K"+string(rune('A'+i))+"X"] = 0
			}
			f.ByKind["PAT"] = 6
		},
	} {
		x := f
		x.ByKind = map[string]int{}
		for k, v := range f.ByKind {
			x.ByKind[k] = v
		}
		change(&x)
		b, _ := json.Marshal(x)
		if checkFarejaForge(b) == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if checkFarejaForge(json.RawMessage(`{"kind":"gitlab","at":"2026-12-22T00:00:00Z","state":"complete","repos":1,"read":1,"open":0,"serious":0,"new":0,"pending_accounts":0,"new_repos_7d":0,"repo":"x/y"}`)) == nil {
		t.Error("unknown field (a repository's name) accepted")
	}
}

// The page shows each forge's last round, its organization's only, as text, and is not public.
func TestFarejaPage(t *testing.T) {
	w := newWorld(t, "gcn")
	_, ta := w.install(t, "alfa", "fareja")
	_, tb := w.install(t, "beta", "fareja")
	admin := w.signIn(t, "ana", "admin")
	res, err := admin.Get(w.ts.URL + "/alfa/fareja?lang=pt")
	if err != nil {
		t.Fatal(err)
	}
	if page := readAll(res); res.StatusCode != 200 || !strings.Contains(page, "Nenhuma rodada recebida") {
		t.Fatalf("empty page: %d", res.StatusCode)
	}
	now := time.Now().UTC()
	old, _ := json.Marshal(report.FarejaForge{Kind: "forgejo", At: now.Add(-24 * time.Hour), State: "failed"})
	for _, it := range []report.Item{
		{Kind: report.KindFarejaForge, Key: "lab", At: now.Add(-24 * time.Hour), Data: old},
		{Kind: report.KindFarejaForge, Key: "lab", At: now, Data: farejaForge("forgejo", now)},
		{Kind: report.KindFarejaForge, Key: "code", At: now, Data: farejaForge("gitlab", now)},
	} {
		if code, body := w.send(t, ta, "fareja", batch("fareja", it)); code != 202 {
			t.Fatalf("send alfa %s: %d %s", it.Key, code, body)
		}
	}
	if code, _ := w.send(t, tb, "fareja", batch("fareja", report.Item{Kind: report.KindFarejaForge, Key: "beta-only", At: now, Data: farejaForge("gitlab", now)})); code != 202 {
		t.Fatalf("send beta: %d", code)
	}
	if code, _ := w.send(t, ta, "fareja", batch("fareja", report.Item{Kind: "finding", Key: "x", At: now, Data: json.RawMessage(`{}`)})); code != 422 {
		t.Errorf("an unknown kind: %d", code)
	}
	if res, _ := get(t, w.ts.URL+"/alfa/fareja"); res.StatusCode == 200 {
		t.Fatal("public")
	}
	res, err = admin.Get(w.ts.URL + "/alfa/fareja?lang=pt")
	if err != nil {
		t.Fatal(err)
	}
	page := readAll(res)
	if res.StatusCode != 200 {
		t.Fatalf("page: %d", res.StatusCode)
	}
	for _, want := range []string{">code<", ">lab<", `class="pill ok">completa`, "2 graves", "1 novos", "PAT 2", "WF 4", "3 aguardando aprovação"} {
		if !strings.Contains(page, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	for _, not := range []string{"falhou</span><br>", "beta-only"} {
		if strings.Contains(page, not) {
			t.Errorf("page has %q", not)
		}
	}
	if strings.Index(page, ">code<") > strings.Index(page, ">lab<") {
		t.Error("forges not by name")
	}
	res, _ = admin.Get(w.ts.URL + "/alfa/")
	if body := readAll(res); !strings.Contains(body, `href="/alfa/fareja"`) || !strings.Contains(body, "comp-fareja") {
		t.Error("no button or installation on the organization's page")
	}

	tok := w.apiToken(t, "read", "org:alfa")
	res, body := get(t, w.ts.URL+"/api/v1/orgs/alfa/fareja", "Authorization", "Bearer "+tok)
	var out struct {
		Forges []apiFarejaForge `json:"forges"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil || res.StatusCode != 200 {
		t.Fatalf("api: %d %v", res.StatusCode, err)
	}
	if len(out.Forges) != 2 || out.Forges[0].Name != "code" || out.Forges[1].Name != "lab" || out.Forges[1].State != "complete" ||
		out.Forges[1].ByKind["WF"] != 4 || out.Forges[1].ReceivedAt == nil {
		t.Fatalf("api forges: %+v", out.Forges)
	}
}

// fareja reports once a day per forge: quiet after two missed days, shown as "daily".
func TestFarejaCadence(t *testing.T) {
	now := time.Now()
	in := installation{Component: "fareja", LastSeenAt: now.Add(-30 * time.Hour)}
	if st, cad := installState(in, now, 0); st != "active" || cad != "every" {
		t.Fatalf("30 h: %s %s", st, cad)
	}
	in.LastSeenAt = now.Add(-50 * time.Hour)
	if st, _ := installState(in, now, 0); st != "quiet" {
		t.Fatalf("50 h: %s", st)
	}
}
