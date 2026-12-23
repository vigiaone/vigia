package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"gitlab.gutocarvalho.net/open/base/goweb/report"
)

func inspecionaCluster(at time.Time) json.RawMessage {
	b, _ := json.Marshal(report.InspecionaCluster{At: at, State: "partial", NotRead: []string{"NODE"}, Images: 9, Rebuild: 2, Unscanned: 1,
		Open: 12, New: 3, Appeared: 2, Resolved: 5,
		ByKind: map[string]map[string]int{"VULN": {"critical": 4, "high": 5}, "CONFIG": {"high": 1, "medium": 1}, "ZZ": {"low": 1}}})
	return b
}

func TestInspecionaCheck(t *testing.T) {
	now := time.Now()
	if err := checkInspecionaCluster(inspecionaCluster(now)); err != nil {
		t.Fatalf("a plain cluster refused: %v", err)
	}
	data, err := os.ReadFile(gowebDir(t) + "/report/testdata/inspeciona-cluster.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := checkInspecionaCluster(data); err != nil {
		t.Errorf("goweb's inspeciona-cluster.json: %v", err)
	}
	for name, change := range map[string]func(*report.InspecionaCluster){
		"no time":             func(c *report.InspecionaCluster) { c.At = time.Time{} },
		"odd state":           func(c *report.InspecionaCluster) { c.State = "done" },
		"rebuild > images":    func(c *report.InspecionaCluster) { c.Rebuild = 10 },
		"new > open":          func(c *report.InspecionaCluster) { c.New = 13 },
		"negative":            func(c *report.InspecionaCluster) { c.Resolved = -1 },
		"too large":           func(c *report.InspecionaCluster) { c.Images = 1_000_001 },
		"made-up kind":        func(c *report.InspecionaCluster) { c.ByKind = map[string]map[string]int{"<b>": {"high": 12}} },
		"made-up severity":    func(c *report.InspecionaCluster) { c.ByKind = map[string]map[string]int{"VULN": {"<b>": 12}} },
		"kinds not adding up": func(c *report.InspecionaCluster) { c.ByKind = map[string]map[string]int{"VULN": {"high": 11}} },
		"less than nothing": func(c *report.InspecionaCluster) {
			c.ByKind = map[string]map[string]int{"VULN": {"high": 13, "low": -1}}
		},
		"odd not_read": func(c *report.InspecionaCluster) { c.NotRead = []string{"registry/image"} },
		"too many kinds": func(c *report.InspecionaCluster) {
			c.ByKind = map[string]map[string]int{"VULN": {"high": 12}}
			for i := range 16 {
				c.ByKind["K"+string(rune('A'+i))] = nil
			}
		},
	} {
		var c report.InspecionaCluster
		if err := json.Unmarshal(inspecionaCluster(now), &c); err != nil {
			t.Fatal(err)
		}
		change(&c)
		b, _ := json.Marshal(c)
		if checkInspecionaCluster(b) == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if checkInspecionaCluster(json.RawMessage(`{"at":"2026-12-22T00:00:00Z","state":"complete","images":1,"rebuild":0,"unscanned":0,"open":0,"new":0,"appeared":0,"resolved":0,"image":"x/y"}`)) == nil {
		t.Error("unknown field (an image's name) accepted")
	}
}

// The page shows each cluster's last collection, its organization's only, as text, and is not public.
func TestInspecionaPage(t *testing.T) {
	w := newWorld(t, "gcn")
	_, ta := w.install(t, "alfa", "inspeciona")
	_, tb := w.install(t, "beta", "inspeciona")
	admin := w.signIn(t, "ana", "admin")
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
	if !strings.Contains(page("/alfa/inspeciona?lang=pt"), "Nenhuma coleta recebida") {
		t.Fatal("empty page")
	}
	now := time.Now().UTC()
	old, _ := json.Marshal(report.InspecionaCluster{At: now.Add(-24 * time.Hour), State: "failed"})
	for _, it := range []report.Item{
		{Kind: report.KindInspecionaCluster, Key: "main", At: now.Add(-24 * time.Hour), Data: old},
		{Kind: report.KindInspecionaCluster, Key: "main", At: now, Data: inspecionaCluster(now)},
		{Kind: report.KindInspecionaCluster, Key: "lab", At: now, Data: inspecionaCluster(now)},
	} {
		if code, body := w.send(t, ta, "inspeciona", batch("inspeciona", it)); code != 202 {
			t.Fatalf("send alfa %s: %d %s", it.Key, code, body)
		}
	}
	if code, _ := w.send(t, tb, "inspeciona", batch("inspeciona", report.Item{Kind: report.KindInspecionaCluster, Key: "beta-only", At: now, Data: inspecionaCluster(now)})); code != 202 {
		t.Fatalf("send beta: %d", code)
	}
	if code, _ := w.send(t, ta, "inspeciona", batch("inspeciona", report.Item{Kind: "finding", Key: "x", At: now, Data: json.RawMessage(`{}`)})); code != 422 {
		t.Errorf("an unknown kind: %d", code)
	}
	if res, _ := get(t, w.ts.URL+"/alfa/inspeciona"); res.StatusCode == 200 {
		t.Fatal("public")
	}
	body := page("/alfa/inspeciona?lang=pt")
	for _, want := range []string{">main<", ">lab<", `class="pill warn">parcial`, "Não lido: Nós", "4 críticos", "6 altos", "3 novos",
		"Vulnerabilidades: 9", "Configuração: 2", "ZZ: 1", "2 apareceram", "5 resolvidos", "2 para reconstruir", "1 cargas sem relatório"} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	for _, not := range []string{"beta-only", `falhou</span><br>`} {
		if strings.Contains(body, not) {
			t.Errorf("page has %q", not)
		}
	}
	if strings.Index(body, ">lab<") > strings.Index(body, ">main<") {
		t.Error("clusters not by name")
	}
	if body := page("/alfa/"); !strings.Contains(body, `href="/alfa/inspeciona"`) || !strings.Contains(body, "comp-inspeciona") {
		t.Error("no button or installation on the organization's page")
	}

	tok := w.apiToken(t, "read", "org:alfa")
	res, raw := get(t, w.ts.URL+"/api/v1/orgs/alfa/inspeciona", "Authorization", "Bearer "+tok)
	var out struct {
		Clusters []apiInspecionaCluster `json:"clusters"`
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil || res.StatusCode != 200 {
		t.Fatalf("api: %d %v", res.StatusCode, err)
	}
	if len(out.Clusters) != 2 || out.Clusters[1].Name != "main" || out.Clusters[1].State != "partial" ||
		out.Clusters[1].ByKind["VULN"]["critical"] != 4 || out.Clusters[1].ReceivedAt == nil {
		t.Fatalf("api clusters: %+v", out.Clusters)
	}
}

// inspeciona reports once a day per cluster: quiet after two missed days, shown as "daily".
func TestInspecionaCadence(t *testing.T) {
	now := time.Now()
	in := installation{Component: "inspeciona", LastSeenAt: now.Add(-30 * time.Hour)}
	if st, cad := installState(in, now, 0); st != "active" || cad != "every" {
		t.Fatalf("30 h: %s %s", st, cad)
	}
	in.LastSeenAt = now.Add(-50 * time.Hour)
	if st, _ := installState(in, now, 0); st != "quiet" {
		t.Fatalf("50 h: %s", st)
	}
}
