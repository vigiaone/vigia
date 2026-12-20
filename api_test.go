package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"gitlab.gutocarvalho.net/open/gcn/goweb/api"
	"gitlab.gutocarvalho.net/open/gcn/goweb/report"
)

// apiToken makes a read API token for scopes, as "vigia-one token add" does.
func (w *world) apiToken(t *testing.T, scopes ...string) string {
	t.Helper()
	v, _, err := w.s.tokens.CreateScoped("test", "", 0, scopes)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestAPIContract(t *testing.T) {
	w := newWorld(t, "gcn")
	r := w.s.apiRoutes(http.NewServeMux())
	if diff := api.CheckSpec(openapiDoc, r.Routes()); len(diff) > 0 {
		t.Fatalf("openapi.yaml and the routes differ:\n%s", strings.Join(diff, "\n"))
	}
	// every operation has an id and a summary: what a client (or an MCP server) builds on
	js, err := api.Spec(openapiDoc)
	if err != nil {
		t.Fatal(err)
	}
	var d struct {
		Paths map[string]map[string]struct {
			OperationID string `json:"operationId"`
			Summary     string `json:"summary"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(js, &d); err != nil {
		t.Fatal(err)
	}
	for p, ops := range d.Paths {
		for m, op := range ops {
			if op.OperationID == "" || op.Summary == "" {
				t.Errorf("%s %s: no operationId or summary", m, p)
			}
		}
	}
}

func TestAPIReads(t *testing.T) {
	w := newWorld(t, "gcn")
	now := time.Now().UTC().Truncate(time.Second)
	_, tm := w.install(t, "alfa", "monitora")
	_, tr := w.install(t, "alfa", "registra")
	_, tb := w.install(t, "beta", "monitora")
	w.send(t, tm, "monitora", batch("monitora", report.Item{Kind: report.KindMonitoraStatus, Key: report.MonitoraStatusKey, At: now, Data: monitoraStatus("web-1", now)}))
	w.send(t, tb, "monitora", batch("monitora", report.Item{Kind: report.KindMonitoraStatus, Key: report.MonitoraStatusKey, At: now, Data: monitoraStatus("beta-host", now)}))
	w.send(t, tr, "registra", batch("registra", item("r-1", round("published", "1.1.1-alfa")), item("r-2", round("retracted", ""))))
	tok := w.apiToken(t, "read", "org:alfa")
	bearer := []string{"Authorization", "Bearer " + tok}

	res, body := get(t, w.ts.URL+"/api/v1/orgs", bearer...)
	if res.StatusCode != 200 || !strings.Contains(body, `"slug": "alfa"`) || strings.Contains(body, "beta") || !strings.Contains(body, `"version"`) {
		t.Fatalf("orgs: %d %s", res.StatusCode, body)
	}
	res, body = get(t, w.ts.URL+"/api/v1/orgs/alfa", bearer...)
	if res.StatusCode != 200 || !strings.Contains(body, `"component": "monitora"`) || !strings.Contains(body, `"state": "active"`) || !strings.Contains(body, `"active": 2`) {
		t.Fatalf("org: %d %s", res.StatusCode, body)
	}
	res, body = get(t, w.ts.URL+"/api/v1/orgs/alfa/monitora", bearer...)
	var m struct {
		Status *report.MonitoraStatus `json:"status"`
		OK     int                    `json:"ok"`
		Recv   *string                `json:"received_at"`
	}
	if err := json.Unmarshal([]byte(body), &m); err != nil || res.StatusCode != 200 || m.Status == nil || m.Status.Problems[0].Host != "web-1" || m.OK != 17 || m.Recv == nil {
		t.Fatalf("monitora: %d %v %s", res.StatusCode, err, body)
	}
	if strings.Contains(body, "beta-host") {
		t.Fatal("monitora: another organization's status")
	}
	// the page's rules: a retracted round is left out
	res, body = get(t, w.ts.URL+"/api/v1/orgs/alfa/registra", bearer...)
	if res.StatusCode != 200 || !strings.Contains(body, "1.1.1-alfa") || strings.Contains(body, `"r-2"`) || !strings.Contains(body, `"total": 1`) {
		t.Fatalf("registra: %d %s", res.StatusCode, body)
	}
	// nothing received yet is null, not an error
	res, body = get(t, w.ts.URL+"/api/v1/orgs/alfa/atualiza", bearer...)
	if res.StatusCode != 200 || !strings.Contains(body, `"round": null`) || !strings.Contains(body, `"received_at": null`) {
		t.Fatalf("atualiza: %d %s", res.StatusCode, body)
	}
	res, body = get(t, w.ts.URL+"/api/v1/orgs/alfa/rastreia?limit=5", bearer...)
	if res.StatusCode != 200 || !strings.Contains(body, `"findings": []`) || !strings.Contains(body, `"limit": 5`) {
		t.Fatalf("rastreia: %d %s", res.StatusCode, body)
	}
	for _, q := range []string{"rastreia?limit=0", "rastreia?kev=yes", "registra?filter=x", "rastreia?q=" + strings.Repeat("a", 101)} {
		if res, body := get(t, w.ts.URL+"/api/v1/orgs/alfa/"+q, bearer...); res.StatusCode != 400 || !strings.Contains(body, `"bad_parameter"`) {
			t.Errorf("%s: %d %s", q, res.StatusCode, body)
		}
	}
	res, body = get(t, w.ts.URL+"/api/v1/health", bearer...)
	if res.StatusCode != 200 || !strings.Contains(body, `"database"`) || !strings.Contains(body, `"app": "vigia"`) {
		t.Fatalf("health: %d %s", res.StatusCode, body)
	}
	// the contract is public; everything else needs a token
	if res, _ := get(t, w.ts.URL+"/api/v1/openapi.json"); res.StatusCode != 200 {
		t.Fatalf("openapi.json: %d", res.StatusCode)
	}
	for _, p := range []string{"/api/v1/orgs", "/api/v1/orgs/alfa", "/api/v1/health", "/api/v1/nothing", "/api/v2/x"} {
		if res, body := get(t, w.ts.URL+p); res.StatusCode != 401 || !strings.Contains(body, `"unauthorized"`) {
			t.Errorf("%s without a token: %d %s", p, res.StatusCode, body)
		}
	}
	if res, body := get(t, w.ts.URL+"/api/v1/nothing", bearer...); res.StatusCode != 404 || !strings.Contains(body, `"not_found"`) {
		t.Errorf("unknown route: %d %s", res.StatusCode, body)
	}
}

// TestAPIOrgIsolation: a token reads only the organizations it names; every other answer is the
// same 404, so a token learns nothing about which organizations exist.
func TestAPIOrgIsolation(t *testing.T) {
	w := newWorld(t, "gcn")
	_, ta := w.install(t, "alfa", "monitora")
	w.install(t, "beta", "monitora")
	alfa := w.apiToken(t, "read", "org:alfa")
	noOrg := w.apiToken(t, "read")
	gone := w.apiToken(t, "read", "org:gone")
	noRead := w.apiToken(t, "org:alfa")

	var refusal string
	for name, c := range map[string]struct{ tok, path string }{
		"another org":       {alfa, "/api/v1/orgs/beta"},
		"no such org":       {alfa, "/api/v1/orgs/nada"},
		"a bad slug":        {alfa, "/api/v1/orgs/Alfa"},
		"no org scope":      {noOrg, "/api/v1/orgs/alfa"},
		"scope, org gone":   {gone, "/api/v1/orgs/gone"},
		"another org's sub": {alfa, "/api/v1/orgs/beta/monitora"},
	} {
		res, body := get(t, w.ts.URL+c.path, "Authorization", "Bearer "+c.tok)
		if res.StatusCode != 404 {
			t.Errorf("%s: %d %s", name, res.StatusCode, body)
		}
		if refusal == "" {
			refusal = body
		} else if body != refusal {
			t.Errorf("%s: a different refusal:\n%s\nvs\n%s", name, body, refusal)
		}
	}
	if res, body := get(t, w.ts.URL+"/api/v1/orgs", "Authorization", "Bearer "+noOrg); res.StatusCode != 200 || !strings.Contains(body, `"total": 0`) {
		t.Errorf("orgs without an org scope: %d %s", res.StatusCode, body)
	}
	if res, _ := get(t, w.ts.URL+"/api/v1/orgs/alfa", "Authorization", "Bearer "+noRead); res.StatusCode != 403 {
		t.Errorf("a token without read: %d", res.StatusCode)
	}
	// an installation's token is not an API token, and an API token can't report
	if res, _ := get(t, w.ts.URL+"/api/v1/orgs", "Authorization", "Bearer "+ta); res.StatusCode != 401 {
		t.Errorf("installation token on the API: %d", res.StatusCode)
	}
	if code, _ := w.send(t, alfa, "monitora", batch("monitora")); code != 401 {
		t.Errorf("API token on ingest: %d", code)
	}
}

func TestTokenCommand(t *testing.T) {
	w := newWorld(t, "gcn")
	w.install(t, "alfa", "monitora")
	for _, args := range [][]string{
		{"token", "add", "claude", "--scope", "read"},
		{"token", "add", "claude", "--scope", "read", "--scope", "org:nada"},
	} {
		if err := runCommand(args, nil, &bytes.Buffer{}); err == nil {
			t.Errorf("%v: accepted", args)
		}
	}
	var out bytes.Buffer
	if err := runCommand([]string{"token", "add", "claude", "--scope", "read", "--scope", "org:alfa"}, nil, &out); err != nil {
		t.Fatal(err)
	}
	tok := strings.TrimSpace(out.String())
	if !strings.HasPrefix(tok, "vigia-one_") {
		t.Fatalf("token %q", tok)
	}
	if res, body := get(t, w.ts.URL+"/api/v1/orgs/alfa", "Authorization", "Bearer "+tok); res.StatusCode != 200 {
		t.Fatalf("the new token: %d %s", res.StatusCode, body)
	}
}

// TestAPIDocsPage: the menu links the page; it is public and lists every route of the contract.
func TestAPIDocsPage(t *testing.T) {
	w := newWorld(t, "gcn")
	res, body := get(t, w.ts.URL+"/api-docs")
	if res.StatusCode != 200 || !strings.Contains(body, `href="/api-docs" aria-current="page"`) || !strings.Contains(body, `href="/api/v1/openapi.json"`) {
		t.Fatalf("/api-docs: %d\n%s", res.StatusCode, body)
	}
	d, err := api.ReadDocs(openapiDoc)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range d.Operations {
		if !strings.Contains(body, `id="`+o.ID+`"`) || !strings.Contains(body, "<code>"+o.Path+"</code>") {
			t.Errorf("/api-docs misses %s %s", o.Method, o.Path)
		}
	}
	if _, body := get(t, w.ts.URL+"/"); !strings.Contains(body, `href="/api-docs"`) {
		t.Error("the menu has no API link")
	}
	if err := w.st.orgs.CheckSlug("api-docs"); err == nil {
		t.Error("api-docs can name an organization")
	}
}

func TestTicks(t *testing.T) {
	for in, want := range map[string]string{
		"`status` is null":   "<code>status</code> is null",
		"<b>`x<y>`</b>":      "&lt;b&gt;<code>x&lt;y&gt;</code>&lt;/b&gt;",
		"one ` unpaired":     "one ` unpaired",
		"`a` and `b` and `c": "<code>a</code> and <code>b</code> and `c",
	} {
		if got := string(ticks(in)); got != want {
			t.Errorf("ticks(%q) = %q, want %q", in, got, want)
		}
	}
}
