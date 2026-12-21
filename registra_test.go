package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"gitlab.gutocarvalho.net/open/base/goweb/report"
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
	// upstream: web links only, as the page's link (Strix vuln-0004, 20/12)
	for _, bad := range []string{"javascript:alert(document.domain)", "JavaScript:alert(1)", "data:text/html,x", "//evil.example", "ftp://x.org", " https://x.org"} {
		if u := clean(report.RegistraItem{Upstream: bad}).Upstream; u != "" {
			t.Errorf("upstream %q kept as %q", bad, u)
		}
	}
	for _, good := range []string{"https://example.org/releases/1.2", "http://example.org/notes"} {
		if u := clean(report.RegistraItem{Upstream: good}).Upstream; u != good {
			t.Errorf("upstream %q became %q", good, u)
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

// Strix vuln-0003 (20/12): a round's size is bounded at ingest. One 64 KiB item held some
// 21,000 empty items, and every read decoded them all.
func TestRegistraRoundSizes(t *testing.T) {
	w := newWorld(t, "gcn")
	_, token := w.install(t, "gcn", "registra")
	at := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	rd := func(n int, edit func(*report.RegistraRound)) json.RawMessage {
		r := report.RegistraRound{Status: "published", PublishedAt: at}
		for i := range n {
			r.Items = append(r.Items, report.RegistraItem{App: fmt.Sprintf("app-%d", i), Name: "App", Family: "gcn", From: "1.0", To: "1.1",
				Upstream: "https://example.org/notes"})
		}
		if edit != nil {
			edit(&r)
		}
		b, _ := json.Marshal(r)
		return b
	}
	empty := json.RawMessage(`{"status":"published","published_at":"2026-12-20T12:00:00Z","items":[` + strings.Repeat("{},", 20999) + `{}]}`)
	if len(empty) > report.MaxItemData {
		t.Fatalf("the test round is %d bytes, over goweb's item limit", len(empty))
	}
	for name, data := range map[string]json.RawMessage{
		"21,000 empty items": empty,
		"101 items":          rd(maxRoundItems+1, nil),
		"a long name":        rd(1, func(r *report.RegistraRound) { r.Items[0].Name = strings.Repeat("n", maxItemName+1) }),
		"a long version":     rd(1, func(r *report.RegistraRound) { r.Items[0].To = strings.Repeat("9", maxItemShort+1) }),
		"a long item note":   rd(1, func(r *report.RegistraRound) { r.Items[0].NoteEN = strings.Repeat("x", maxItemNote+1) }),
		"a long upstream": rd(1, func(r *report.RegistraRound) {
			r.Items[0].Upstream = "https://x.org/" + strings.Repeat("u", maxRegistraLink)
		}),
		"a long round note": rd(1, func(r *report.RegistraRound) { r.Note = strings.Repeat("x", maxRoundNote+1) }),
		"a long post_url":   rd(1, func(r *report.RegistraRound) { r.PostURL = "https://x.org/" + strings.Repeat("p", maxRegistraLink) }),
	} {
		if checkRegistraRound(data) == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	// over the wire: the bad round is listed, as registra expects, and nothing is stored
	code, body := w.send(t, token, "registra", batch("registra", item("ok", rd(maxRoundItems, nil)), item("bad", empty)))
	if code != 422 || strings.TrimSpace(body) != `{"bad_items":[1]}` {
		t.Fatalf("a batch with the empty-items round: %d %s", code, body)
	}
	if code, body := w.send(t, token, "registra", batch("registra", item("ok", rd(maxRoundItems, nil)))); code != 202 {
		t.Fatalf("a round of %d items: %d %s", maxRoundItems, code, body)
	}
}

// putItems stores n items of one kind straight in the database (the ingest takes 200 per
// batch), at i minutes after base: the last one is the newest.
func putItems(t *testing.T, w *world, org, component, kind string, n int, base time.Time, data func(i int) string) {
	t.Helper()
	ctx := context.Background()
	tx, err := w.st.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	for i := range n {
		at := base.Add(time.Duration(i) * time.Minute)
		if _, err := tx.ExecContext(ctx, w.st.q(`INSERT INTO items (org, component, kind, key, at, data, installation_id, received_at)
  VALUES (?, ?, ?, ?, ?, ?, 1, ?)`), org, component, kind, fmt.Sprintf("k-%05d", i), ts(at), data(i), ts(at)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

// Strix vuln-0003 (20/12): one read decodes a bounded window of the newest items, whatever is
// stored (400 crafted rounds took the process past 5 GiB in one request).
func TestReadWindow(t *testing.T) {
	w := newWorld(t, "gcn")
	w.install(t, "alfa", "registra")
	ctx := context.Background()
	base := time.Now().UTC().Add(-48 * time.Hour).Truncate(time.Second)
	small := func(i int) string {
		b, _ := json.Marshal(rv("", base.Add(time.Duration(i)*time.Minute), report.RegistraItem{App: "a", Name: "A", From: "1", To: "2"}).RegistraRound)
		return string(b)
	}
	n := registraWindow.rows + 100
	putItems(t, w, "alfa", "registra", report.KindRegistraRound, n, base, small)
	// a round stored before the caps existed, the newest of all: read, then left out
	if _, err := w.st.db.ExecContext(ctx, w.st.q(`INSERT INTO items (org, component, kind, key, at, data, installation_id, received_at)
  VALUES ('alfa', 'registra', 'round', 'z-crafted', ?, ?, 1, ?)`), ts(base.Add(48*time.Hour)),
		`{"status":"published","published_at":"`+base.Add(47*time.Hour).Format(time.RFC3339)+`","items":[`+strings.Repeat("{},", 20999)+`{}]}`, ts(base)); err != nil {
		t.Fatal(err)
	}
	rounds, err := w.s.loadRegistra(ctx, "alfa")
	if err != nil {
		t.Fatal(err)
	}
	if len(rounds) != registraWindow.rows-1 || rounds[0].ID != fmt.Sprintf("k-%05d", n-1) {
		t.Fatalf("decoded %d rounds (window %d), first %s", len(rounds), registraWindow.rows, rounds[0].ID)
	}
	for _, rd := range rounds {
		if rd.ID == "z-crafted" || rd.ID == "k-00000" {
			t.Fatalf("%s read", rd.ID)
		}
	}
	// the byte budget, counted in the database: five rounds' worth reads five
	putItems(t, w, "gamma", "registra", report.KindRegistraRound, 20, base, small)
	if rounds, err := w.s.loadRegistraIn(ctx, "gamma", readWindow{rows: 1000, bytes: 5 * len(small(19))}); err != nil || len(rounds) != 5 || rounds[0].ID != "k-00019" {
		t.Fatalf("byte budget: %d rounds, %v", len(rounds), err)
	}
	// the API reads the same window: total is the window, not what is stored
	tok := w.apiToken(t, "read", "org:alfa")
	res, body := get(t, w.ts.URL+"/api/v1/orgs/alfa/registra?limit=1", "Authorization", "Bearer "+tok)
	if res.StatusCode != 200 || !strings.Contains(body, fmt.Sprintf(`"total": %d`, registraWindow.rows-1)) {
		t.Fatalf("API: %d %s", res.StatusCode, body[:min(len(body), 400)])
	}
	// rastreia's findings have their window too
	finding := func(i int) string {
		b, _ := json.Marshal(report.RastreiaFinding{Product: "nginx", Score: 9.8, Summary: strings.Repeat("s", 500),
			LastSeen: base.Add(time.Duration(i) * time.Minute)})
		return string(b)
	}
	putItems(t, w, "alfa", "rastreia", report.KindRastreiaFinding, 50, base, finding)
	fs, err := w.s.loadRastreiaIn(ctx, "alfa", readWindow{rows: maxKeys, bytes: 10 * len(finding(49))})
	if err != nil || len(fs) != 10 || fs[0].ID != "k-00049" {
		t.Fatalf("rastreia window: %d findings, %v", len(fs), err)
	}
	if fs, err := w.s.loadRastreia(ctx, "alfa"); err != nil || len(fs) != 50 {
		t.Fatalf("rastreia default window: %d, %v", len(fs), err)
	}
}
