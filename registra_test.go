package main

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"gitlab.gutocarvalho.net/open/gcn/goweb/report"
)

func rv(id string, at time.Time, items ...report.RegistraItem) roundView {
	return roundView{ID: id, RegistraRound: report.RegistraRound{Status: "published", PublishedAt: at, Items: items}}
}

func TestBuildRegistra(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	bolha := report.RegistraItem{App: "a", Name: "A", Family: "bolha", From: "1", To: "2"}
	gcn := report.RegistraItem{App: "b", Name: "B", Family: "gcn", From: "1", To: "2", Security: true}
	both := report.RegistraItem{App: "c", Name: "C", Family: "both", Level: "major"}
	rounds := []roundView{
		rv("2026-12-01-01", now.Add(-18*24*time.Hour), gcn),  // security, inside 30 days, outside 7
		rv("2026-12-19-01", now.Add(-time.Hour), bolha, gcn), // today
		rv("2026-12-19-02", now.Add(-30*time.Minute), both),  // today, newer
		rv("2026-12-18-01", now.Add(-26*time.Hour), bolha),   // yesterday
		rv("2026-10-01-01", now.Add(-80*24*time.Hour), gcn),  // old security
		{ID: "2026-12-19-00", RegistraRound: report.RegistraRound{Status: "published", PublishedAt: now.Add(-2 * time.Hour), Note: "only a note"}},
	}
	v := buildRegistra(rounds, "", "", now)
	if v.Stats != (registraStats{Week: 4, Security: 2, Rounds: 6}) {
		t.Fatalf("stats %+v", v.Stats)
	}
	if len(v.Days) != 4 || len(v.Days[0].Rounds) != 3 || v.Days[0].Rounds[0].ID != "2026-12-19-02" || v.Days[0].Rounds[2].ID != "2026-12-19-00" {
		t.Fatalf("days %+v", v.Days)
	}
	if v.Prev != 0 || v.Next != 0 {
		t.Fatalf("pages %d %d", v.Prev, v.Next)
	}
	for f, want := range map[string]int{"bolha": 3, "gcn": 4, "sec": 3, "nonsense": 6} {
		v := buildRegistra(rounds, f, "", now)
		n := 0
		for _, d := range v.Days {
			n += len(d.Rounds)
		}
		if n != want {
			t.Errorf("filter %s: %d rounds, want %d", f, n, want)
		}
		if f == "nonsense" && v.Filter != "" {
			t.Errorf("unknown filter kept: %q", v.Filter)
		}
	}
	// the sec filter keeps only the security items of a mixed round
	for _, d := range buildRegistra(rounds, "sec", "", now).Days {
		for _, rd := range d.Rounds {
			for _, it := range rd.Items {
				if !it.Security {
					t.Errorf("sec filter kept %s in %s", it.App, rd.ID)
				}
			}
		}
	}
	// paging
	var many []roundView
	for i := range 40 {
		many = append(many, rv(fmt.Sprintf("r%02d", i), now.Add(-time.Duration(i)*time.Hour), bolha))
	}
	p2 := buildRegistra(many, "", "2", now)
	if p2.Prev != 1 || p2.Next != 3 || p2.Days[0].Rounds[0].ID != "r15" {
		t.Fatalf("page 2: prev %d next %d first %s", p2.Prev, p2.Next, p2.Days[0].Rounds[0].ID)
	}
	if p := buildRegistra(many, "", "99", now); p.Prev != 0 || p.Next != 2 {
		t.Fatalf("out of range page: %d %d", p.Prev, p.Next)
	}
}

func TestRegistraClean(t *testing.T) {
	it := clean(report.RegistraItem{Family: `x" onmouseover="alert(1)`, Level: "huge", URL: "javascript:alert(1)"})
	if it.Family != "bolha" || it.Level != "" || it.URL != "" {
		t.Fatalf("not cleaned: %+v", it)
	}
	if it := clean(report.RegistraItem{Family: "gcn", Level: "minor", URL: "cofre.bolha.us"}); it.Family != "gcn" || it.Level != "minor" || it.URL != "cofre.bolha.us" {
		t.Fatalf("cleaned too much: %+v", it)
	}
	for _, bad := range []string{"cofre.bolha.us/x", "user@host.com", "a..b", "-a.com", "localhost", "Cofre.Bolha.us "} {
		if clean(report.RegistraItem{URL: bad}).URL != "" {
			t.Errorf("host %q kept", bad)
		}
	}
}

func TestRegistraPage(t *testing.T) {
	w := newWorld(t, "gcn")
	_, token := w.install(t, "alfa", "registra")
	rd := report.RegistraRound{Status: "published", PublishedAt: time.Now().Add(-time.Hour), Note: "nota", NoteEN: "note",
		PostURL: "javascript:alert(1)",
		Items: []report.RegistraItem{
			{App: "cofre", Name: "Cofre <b>x</b>", Family: `gcn"><script>`, From: "1.0", To: "1.1", Level: "minor", Security: true, URL: "cofre.bolha.us", Upstream: "https://example.org/notes"},
			{App: "zonas", Name: "Zonas", Family: "both", From: "2", To: "3"},
		}}
	b, _ := json.Marshal(rd)
	if code, _ := w.send(t, token, "registra", batch("registra", item("2026-12-19-01", b))); code != 202 {
		t.Fatalf("send: %d", code)
	}
	admin := w.signIn(t, "ana", "admin")
	res, err := admin.Get(w.ts.URL + "/alfa/registra?lang=pt")
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("page: %v %v", err, res)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	page := string(body)
	for _, want := range []string{`class="day"`, `class="item fam-bolha"`, `class="item fam-both"`, `<s>1.0</s> → <b>1.1</b>`,
		`href="https://cofre.bolha.us"`, `href="https://example.org/notes"`, "Cofre &lt;b&gt;x&lt;/b&gt;", "nota", "itens em 7 dias", `class="pill danger"`} {
		if !strings.Contains(page, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	for _, bad := range []string{"<script>", "javascript:", `class="item fam-gcn"`, `gcn&#34;`} {
		if strings.Contains(page, bad) {
			t.Errorf("page has %q", bad)
		}
	}
	res, _ = admin.Get(w.ts.URL + "/alfa/registra?f=gcn&lang=en")
	body, _ = io.ReadAll(res.Body)
	res.Body.Close()
	if s := string(body); !strings.Contains(s, "Zonas") || strings.Contains(s, "Cofre") || !strings.Contains(s, "note") {
		t.Errorf("gcn filter: wrong items or language")
	}
}
