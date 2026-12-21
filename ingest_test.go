package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"gitlab.gutocarvalho.net/open/base/goweb/report"
)

func TestIngestAnswers(t *testing.T) {
	w := newWorld(t, "gcn")
	_, token := w.install(t, "gcn", "registra")
	ok := batch("registra", item("2026-12-18-01", round("published", "6.2.0")))
	if code, _ := w.send(t, "", "registra", ok); code != 401 {
		t.Errorf("no token: %d", code)
	}
	if code, _ := w.send(t, "vo1_made-up", "registra", ok); code != 401 {
		t.Errorf("unknown token: %d", code)
	}
	if code, _ := w.send(t, token, "rastreia", batch("rastreia")); code != 403 {
		t.Errorf("token of another component: %d", code)
	}
	if code, _ := w.send(t, token, "registra", batch("rastreia")); code != 400 {
		t.Errorf("batch of another component: %d", code)
	}
	if code, _ := w.send(t, token, "registra", []byte(`{"schema":1}`)); code != 400 {
		t.Errorf("not a batch: %d", code)
	}
	if code, _ := w.send(t, token, "registra", ok); code != 202 {
		t.Fatalf("good batch: %d", code)
	}
	if code, _ := w.send(t, token, "registra", ok); code != 409 {
		t.Errorf("same batch again: %d", code)
	}
	// unknown kind: kept queued at the client (422 without bad_items)
	unk := batch("registra", report.Item{Kind: "future", Key: "k", At: time.Now(), Data: json.RawMessage(`{}`)})
	if code, body := w.send(t, token, "registra", unk); code != 422 || strings.Contains(body, "bad_items") {
		t.Errorf("unknown kind: %d %s", code, body)
	}
	// a bad round is listed; nothing of that batch is stored
	mixed := batch("registra", item("2026-12-18-02", round("published", "7.0.0")),
		item("2026-12-18-03", json.RawMessage(`{"status":"published","extra":1}`)),
		item("2026-12-18-04", json.RawMessage(`{"status":"draft"}`)))
	code, body := w.send(t, token, "registra", mixed)
	var bad struct {
		BadItems []int `json:"bad_items"`
	}
	json.Unmarshal([]byte(body), &bad)
	if code != 422 || len(bad.BadItems) != 2 || bad.BadItems[0] != 1 || bad.BadItems[1] != 2 {
		t.Errorf("bad items: %d %s", code, body)
	}
	got, _ := w.st.latest(context.Background(), "gcn", "registra", report.KindRegistraRound, 10)
	if len(got) != 1 {
		t.Errorf("stored %d rounds", len(got))
	}
}

// The latest batch wins, whatever its "at"; a revoked token stops the installation.
func TestIngestLatestAndRevoke(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t, "gcn")
	in, token := w.install(t, "gcn", "registra")
	w.send(t, token, "registra", batch("registra", item("r1", round("published", "6.2.0"))))
	again := item("r1", round("published", "6.2.1"))
	again.At = time.Now().Add(-time.Hour) // a correction keeps published_at
	if code, _ := w.send(t, token, "registra", batch("registra", again)); code != 202 {
		t.Fatal(code)
	}
	got, _ := w.st.latest(ctx, "gcn", "registra", report.KindRegistraRound, 10)
	if len(got) != 1 || !strings.Contains(got[0].Data, "6.2.1") {
		t.Fatalf("%+v", got)
	}
	ins, _ := w.st.installations(ctx, "gcn")
	if ins[0].LastSeenAt.IsZero() || ins[0].AppVersion != "0.8.0" {
		t.Fatalf("%+v", ins[0])
	}
	if err := w.st.revokeInstallation(ctx, in.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	if code, _ := w.send(t, token, "registra", batch("registra", item("r2", round("published", "1")))); code != 401 {
		t.Fatalf("revoked token: %d", code)
	}
}

// One organization never sees another's data, and its pages are not public.
func TestOrgIsolation(t *testing.T) {
	w := newWorld(t, "gcn")
	_, ta := w.install(t, "alfa", "registra")
	_, tb := w.install(t, "beta", "registra")
	w.send(t, ta, "registra", batch("registra", item("a-1", round("published", "1.1.1-alfa"))))
	w.send(t, tb, "registra", batch("registra", item("b-1", round("published", "2.2.2-beta"))))
	// the same key from two organizations stays two rows
	w.send(t, tb, "registra", batch("registra", item("a-1", round("published", "3.3.3-beta"))))

	if res, _ := get(t, w.ts.URL+"/alfa/registra"); res.StatusCode == 200 {
		t.Fatal("an organization's page is public")
	}
	admin := w.signIn(t, "ana", "admin")
	res, err := admin.Get(w.ts.URL + "/alfa/registra")
	if err != nil {
		t.Fatal(err)
	}
	body := readAll(res)
	if res.StatusCode != 200 || !strings.Contains(body, "1.1.1-alfa") || strings.Contains(body, "2.2.2-beta") || strings.Contains(body, "3.3.3-beta") {
		t.Fatalf("alfa page: %d\n%s", res.StatusCode, body)
	}
	// the header says which organization this is and in what role; the other is a switch
	if !strings.Contains(body, `class="orgnow"`) || !strings.Contains(body, "global admin") ||
		!strings.Contains(body, `href="/beta/" title="Switch to this organization"`) || strings.Contains(body, `href="/alfa/" title="Switch`) {
		t.Fatalf("organization badge:\n%s", body)
	}
	// a local account links to /account; everyone signed in gets the sign-out form
	if !strings.Contains(body, `href="/account" title="Account">ana</a>`) || !strings.Contains(body, `action="/logout"`) {
		t.Fatalf("account and sign-out:\n%s", body)
	}
	res, _ = admin.Get(w.ts.URL + "/nada/registra")
	if res.StatusCode != 404 {
		t.Fatalf("unknown org: %d", res.StatusCode)
	}
	res.Body.Close()
	// an editor (not a global admin) sees no organization until 0012
	ed := w.signIn(t, "bia", "editor")
	res, _ = ed.Get(w.ts.URL + "/alfa/registra")
	if res.StatusCode == 200 {
		t.Fatal("an editor saw an organization")
	}
	res.Body.Close()
}

// A retracted round leaves the page.
func TestRetractedRoundHidden(t *testing.T) {
	w := newWorld(t, "gcn")
	_, token := w.install(t, "gcn", "registra")
	w.send(t, token, "registra", batch("registra", item("r1", round("published", "9.9.9")), item("r2", round("published", "8.8.8"))))
	w.send(t, token, "registra", batch("registra", item("r2", round("retracted", ""))))
	admin := w.signIn(t, "ana", "admin")
	res, _ := admin.Get(w.ts.URL + "/gcn/registra")
	body := readAll(res)
	if !strings.Contains(body, "9.9.9") || strings.Contains(body, "8.8.8") {
		t.Fatalf("%s", body)
	}
	res, _ = admin.Get(w.ts.URL + "/gcn/")
	if body := readAll(res); res.StatusCode != 200 || !strings.Contains(body, "0.8.0") {
		t.Fatalf("org page: %d", res.StatusCode)
	}
}

// goweb's examples of each kind pass this platform's checks.
func TestKindExamplesFromGoweb(t *testing.T) {
	dir := gowebDir(t)
	for _, f := range []string{"registra-round.json", "registra-round-retracted.json"} {
		data, err := os.ReadFile(dir + "/report/testdata/" + f)
		if err != nil {
			t.Fatal(err)
		}
		if err := checkRegistraRound(data); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
	data, err := os.ReadFile(dir + "/report/testdata/rastreia-finding.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := checkRastreiaFinding(data); err != nil {
		t.Errorf("rastreia-finding.json: %v", err)
	}
	data, err = os.ReadFile(dir + "/report/testdata/atualiza-round.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := checkAtualizaRound(data); err != nil {
		t.Errorf("atualiza-round.json: %v", err)
	}
}

func TestRateLimit(t *testing.T) {
	l := newRateLimit(2)
	now := time.Date(2026, 1, 1, 0, 0, 10, 0, time.UTC)
	if !l.allow(1, now) || !l.allow(1, now) || l.allow(1, now) || !l.allow(2, now) || !l.allow(1, now.Add(time.Minute)) {
		t.Fatal("rate limit")
	}
}

func readAll(res *http.Response) string {
	defer res.Body.Close()
	var b strings.Builder
	buf := make([]byte, 4096)
	for {
		n, err := res.Body.Read(buf)
		b.Write(buf[:n])
		if err != nil {
			return b.String()
		}
	}
}

// The 35 rounds registra imported from the first "Updates" posts (registra's testdata, as its
// reportRound sends them): some items have no app or version. None may be dropped.
func TestRealRegistraRoundsAccepted(t *testing.T) {
	b, err := os.ReadFile("testdata/registra-rounds-real.json")
	if err != nil {
		t.Fatal(err)
	}
	var rounds []json.RawMessage
	if err := json.Unmarshal(b, &rounds); err != nil || len(rounds) != 35 {
		t.Fatalf("%d rounds, %v", len(rounds), err)
	}
	for i, r := range rounds {
		if err := checkRegistraRound(r); err != nil {
			t.Errorf("round %d: %v", i, err)
		}
	}
	w := newWorld(t, "gcn")
	_, token := w.install(t, "gcn", "registra")
	var items []report.Item
	for i, r := range rounds {
		items = append(items, item("real-"+strings.Repeat("x", i%3)+string(rune('a'+i%26))+string(rune('a'+i/26)), r))
	}
	if code, body := w.send(t, token, "registra", batch("registra", items...)); code != 202 {
		t.Fatalf("%d %s", code, body)
	}
	admin := w.signIn(t, "ana", "admin")
	res, _ := admin.Get(w.ts.URL + "/gcn/registra")
	if body := readAll(res); res.StatusCode != 200 {
		t.Fatalf("%d\n%s", res.StatusCode, body)
	}
}

// One live installation per organization and component; revoke, then add.
func TestOneLiveInstallation(t *testing.T) {
	w := newWorld(t, "gcn")
	in, _ := w.install(t, "gcn", "registra")
	ctx := context.Background()
	if _, _, err := w.st.addInstallation(ctx, "gcn", "registra", "second", time.Now()); err == nil {
		t.Fatal("a second live registra was accepted")
	}
	if err := w.st.revokeInstallation(ctx, in.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.st.addInstallation(ctx, "gcn", "registra", "second", time.Now()); err != nil {
		t.Fatalf("after revoke: %v", err)
	}
	if _, _, err := w.st.addInstallation(ctx, "nada", "registra", "x", time.Now()); err == nil {
		t.Fatal("installation for an unknown organization")
	}
	if _, _, err := w.st.addInstallation(ctx, "gcn", "outro", "x", time.Now()); err == nil {
		t.Fatal("installation of an unknown component")
	}
}

// Too many items or an item too large: 413, which the client answers by sending less.
func TestIngestTooLarge(t *testing.T) {
	w := newWorld(t, "gcn")
	_, token := w.install(t, "gcn", "registra")
	var many []report.Item
	for i := 0; i <= report.MaxItems; i++ {
		many = append(many, item(strings.Repeat("k", 1+i%5)+string(rune('a'+i%26)), round("published", "1")))
	}
	if code, _ := w.send(t, token, "registra", batch("registra", many...)); code != 413 {
		t.Errorf("too many items: %d", code)
	}
	big := `{"status":"published","note":"` + strings.Repeat("a", report.MaxItemData) + `"}`
	if code, _ := w.send(t, token, "registra", batch("registra", item("big", json.RawMessage(big)))); code != 413 {
		t.Errorf("item too large: %d", code)
	}
}

// Links from the apps become hrefs only when they are web links.
func TestLinksGuarded(t *testing.T) {
	w := newWorld(t, "gcn")
	_, token := w.install(t, "gcn", "registra")
	r := report.RegistraRound{Status: "published", PublishedAt: time.Now(), PostURL: "javascript:alert(1)",
		Items: []report.RegistraItem{{App: "a", Name: "A", Upstream: "data:text/html,x"}}}
	data, _ := json.Marshal(r)
	if code, _ := w.send(t, token, "registra", batch("registra", item("r", data))); code != 202 {
		t.Fatal(code)
	}
	admin := w.signIn(t, "ana", "admin")
	res, _ := admin.Get(w.ts.URL + "/gcn/registra")
	body := readAll(res)
	if strings.Contains(body, "javascript:") || strings.Contains(body, "data:text") || strings.Contains(body, "ZgotmplZ") {
		t.Fatalf("unsafe link on the page:\n%s", body)
	}
	// the API shows what the page shows: no post_url, no upstream (Strix vuln-0004, 20/12)
	tok := w.apiToken(t, "read", "org:gcn")
	res, body = get(t, w.ts.URL+"/api/v1/orgs/gcn/registra", "Authorization", "Bearer "+tok)
	if res.StatusCode != 200 || !strings.Contains(body, `"app": "a"`) || strings.Contains(body, "javascript:") ||
		strings.Contains(body, "data:text") || strings.Contains(body, `"upstream"`) || strings.Contains(body, `"post_url"`) {
		t.Fatalf("unsafe link in the API: %d\n%s", res.StatusCode, body)
	}
}

func TestShortName(t *testing.T) {
	for in, want := range map[string]string{"adminsec@vigia.central.vigia.one": "adminsec", "ana": "ana",
		"@x": "@x", "a-very-long-local-account-name": "a-very-long-local-accou…"} {
		if got := shortName(in); got != want {
			t.Errorf("shortName(%q) = %q, want %q", in, got, want)
		}
	}
}

// Strix vuln-0001 (19/12): a token holder could fill the database through made-up drop kinds
// and an unbounded number of keys.
func TestIngestBounds(t *testing.T) {
	w := newWorld(t, "gcn")
	in, token := w.install(t, "gcn", "registra")
	var b report.Batch
	json.Unmarshal(batch("registra"), &b)
	b.Dropped = map[string]int{"round": 1}
	for i := range 5000 { // past goweb's MaxDropped kinds: the whole batch is refused
		b.Dropped[fmt.Sprintf("k%d", i)] = 1
	}
	body, _ := json.Marshal(b)
	if code, _ := w.send(t, token, "registra", body); code != 400 {
		t.Fatalf("5000 drop kinds: %d", code)
	}
	b.Dropped = map[string]int{"round": 3_000_000, "made-up": 5}
	for i := range 40 {
		b.Dropped[fmt.Sprintf("k%d", i)] = 1
	}
	b.BatchID = "b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b2"
	body, _ = json.Marshal(b)
	if code, _ := w.send(t, token, "registra", body); code != 202 {
		t.Fatalf("send: %d", code)
	}
	got, err := w.st.droppedCount(context.Background(), "gcn", in.ID)
	if err != nil || len(got) != 1 || got["round"] != maxDroppedPerBatch {
		t.Fatalf("dropped: %v %v", got, err)
	}
	// keys: past the cap only new keys are refused, one by one; known keys still update
	ctx := context.Background()
	items := []report.Item{item("a", round("published", "1")), item("b", round("published", "1"))}
	if over, err := w.st.overQuota(ctx, in, items, 2); err != nil || len(over) != 0 {
		t.Fatalf("under the cap: %v %v", over, err)
	}
	w.send(t, token, "registra", batch("registra", items...))
	more := []report.Item{item("a", round("published", "2")), item("c", round("published", "1")), item("c", round("published", "1"))}
	if over, err := w.st.overQuota(ctx, in, more, 2); err != nil || len(over) != 1 || over[0] != 1 {
		t.Fatalf("past the cap: %v %v", over, err)
	}
}
