package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"gitlab.gutocarvalho.net/open/base/goweb/report"
)

func monitoraStatus(host string, at time.Time) json.RawMessage {
	b, _ := json.Marshal(report.MonitoraStatus{At: at, Hosts: 3, Checks: 5, Keys: 20, Alerting: 2, Pending: 1, Acked: 1,
		Problems: []report.MonitoraProblem{
			{Host: host, Check: "disk", Subject: "/", State: "ALERTING", Since: at.Add(-5 * time.Hour), Info: "91% used"},
			{Host: "backup-1", Check: "disk", Subject: "/srv", State: "ALERTING", Since: at.Add(-72 * time.Hour), Ack: "mute"},
			{Host: "db-1", Check: "load", State: "PENDING", Since: at.Add(-20 * time.Minute), Ack: "renotify"},
		}})
	return b
}

func TestMonitoraCheck(t *testing.T) {
	now := time.Now()
	if err := checkMonitoraStatus(monitoraStatus("web-1", now)); err != nil {
		t.Fatalf("a plain status refused: %v", err)
	}
	ex, err := os.ReadFile(gowebDir(t) + "/report/testdata/monitora-status.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := checkMonitoraStatus(ex); err != nil {
		t.Fatalf("goweb's example refused: %v", err)
	}
	var s report.MonitoraStatus
	json.Unmarshal(monitoraStatus("web-1", now), &s)
	for name, change := range map[string]func(*report.MonitoraStatus){
		"no time":         func(s *report.MonitoraStatus) { s.At = time.Time{} },
		"bad > keys":      func(s *report.MonitoraStatus) { s.Keys = 2 },
		"acked > bad":     func(s *report.MonitoraStatus) { s.Acked = 4 },
		"lines > bad":     func(s *report.MonitoraStatus) { s.Alerting, s.Pending, s.Acked = 1, 1, 0 },
		"negative":        func(s *report.MonitoraStatus) { s.Hosts = -1 },
		"odd state":       func(s *report.MonitoraStatus) { s.Problems[0].State = "OK" },
		"no host":         func(s *report.MonitoraStatus) { s.Problems[0].Host = "" },
		"no since":        func(s *report.MonitoraStatus) { s.Problems[0].Since = time.Time{} },
		"control in info": func(s *report.MonitoraStatus) { s.Problems[0].Info = "a\x1b[31mb" },
		"long subject":    func(s *report.MonitoraStatus) { s.Problems[0].Subject = strings.Repeat("s", 201) },
		"odd ack":         func(s *report.MonitoraStatus) { s.Problems[0].Ack = "<b>" },
		"watch without pt": func(s *report.MonitoraStatus) {
			s.Watches = []report.MonitoraWatch{{Check: "mem", What: report.MonitoraText{En: "x"}, Alert: report.MonitoraText{En: "y", Pt: "z"}}}
		},
		"watch control": func(s *report.MonitoraStatus) {
			s.Watches = []report.MonitoraWatch{{Check: "mem", What: report.MonitoraText{En: "x", Pt: "a\nb"}, Alert: report.MonitoraText{En: "y", Pt: "z"}}}
		},
		"long watch": func(s *report.MonitoraStatus) {
			long := strings.Repeat("w", 401)
			s.Watches = []report.MonitoraWatch{{Check: "mem", What: report.MonitoraText{En: long, Pt: "x"}, Alert: report.MonitoraText{En: "y", Pt: "z"}}}
		},
		"too many watches": func(s *report.MonitoraStatus) { s.Watches = make([]report.MonitoraWatch, 51) },
		"odd type":         func(s *report.MonitoraStatus) { s.Declared = []report.MonitoraDeclared{{Type: "<b>", Count: 1}} },
		"type twice": func(s *report.MonitoraStatus) {
			s.Declared = []report.MonitoraDeclared{{Type: "http", Count: 1}, {Type: "http", Count: 2}}
		},
		"negative count": func(s *report.MonitoraStatus) { s.Declared = []report.MonitoraDeclared{{Type: "http", Count: -1}} },
	} {
		x := s
		x.Problems = append([]report.MonitoraProblem(nil), s.Problems...)
		change(&x)
		b, _ := json.Marshal(x)
		if checkMonitoraStatus(b) == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if checkMonitoraStatus(json.RawMessage(`{"at":"2026-12-19T00:00:00Z","hosts":1,"checks":1,"keys":1,"alerting":0,"pending":0,"detail":"x"}`)) == nil {
		t.Error("unknown field accepted")
	}
}

// The page shows its organization's last status only, as text, and is not public.
func TestMonitoraPage(t *testing.T) {
	w := newWorld(t, "gcn")
	_, ta := w.install(t, "alfa", "monitora")
	_, tb := w.install(t, "beta", "monitora")
	admin := w.signIn(t, "ana", "admin")
	res, err := admin.Get(w.ts.URL + "/alfa/monitora?lang=pt")
	if err != nil {
		t.Fatal(err)
	}
	if page := readAll(res); res.StatusCode != 200 || !strings.Contains(page, "Nenhuma rodada recebida") {
		t.Fatalf("empty page: %d", res.StatusCode)
	}
	now := time.Now().UTC()
	if code, _ := w.send(t, ta, "monitora", batch("monitora",
		report.Item{Kind: report.KindMonitoraStatus, Key: report.MonitoraStatusKey, At: now.Add(-time.Hour), Data: monitoraStatus("old-host", now.Add(-time.Hour))})); code != 202 {
		t.Fatalf("send alfa: %d", code)
	}
	w.send(t, ta, "monitora", batch("monitora", report.Item{Kind: report.KindMonitoraStatus, Key: report.MonitoraStatusKey, At: now, Data: monitoraStatus("<b>web-1", now)}))
	w.send(t, tb, "monitora", batch("monitora", report.Item{Kind: report.KindMonitoraStatus, Key: report.MonitoraStatusKey, At: now, Data: monitoraStatus("beta-host", now)}))
	res, err = admin.Get(w.ts.URL + "/alfa/monitora?lang=pt")
	if err != nil {
		t.Fatal(err)
	}
	page := readAll(res)
	for _, want := range []string{"&lt;b&gt;web-1", "em alerta", "esperando", "silenciado", "lembrete espaçado", "91% used", "5 h", "/srv"} {
		if !strings.Contains(page, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	for _, not := range []string{"old-host", "beta-host", "<b>web-1"} {
		if strings.Contains(page, not) {
			t.Errorf("page shows %q", not)
		}
	}
	// a status whose list was cut says so
	cut, _ := json.Marshal(report.MonitoraStatus{At: now, Hosts: 1, Checks: 1, Keys: 9, Alerting: 5})
	w.send(t, tb, "monitora", batch("monitora", report.Item{Kind: report.KindMonitoraStatus, Key: report.MonitoraStatusKey, At: now.Add(time.Minute), Data: cut}))
	res, _ = admin.Get(w.ts.URL + "/beta/monitora?lang=pt")
	if page := readAll(res); !strings.Contains(page, "cortada") {
		t.Error("a cut list is not flagged")
	}
	// what monitora watches, in the reader's language, as text
	ws, _ := json.Marshal(report.MonitoraStatus{At: now, Hosts: 1, Checks: 1, Keys: 1,
		Watches: []report.MonitoraWatch{{Check: "disk · inode", What: report.MonitoraText{En: "Space of each mount.", Pt: "Espaço de cada montagem."},
			Alert: report.MonitoraText{En: "Above 85%.", Pt: "Acima de <i>85%</i>."}}},
		Declared: []report.MonitoraDeclared{{Type: "http", Count: 4}}})
	w.send(t, tb, "monitora", batch("monitora", report.Item{Kind: report.KindMonitoraStatus, Key: report.MonitoraStatusKey, At: now.Add(2 * time.Minute), Data: ws}))
	res, _ = admin.Get(w.ts.URL + "/beta/monitora?lang=pt")
	page = readAll(res)
	for _, want := range []string{"o que o Monitora vigia", "disk · inode", "Espaço de cada montagem.", "Acima de &lt;i&gt;85%&lt;/i&gt;.", `<span class="pill info">http</span> 4`, "Uptime Kuma"} {
		if !strings.Contains(page, want) {
			t.Errorf("watches (pt) lack %q", want)
		}
	}
	res, _ = admin.Get(w.ts.URL + "/beta/monitora?lang=en")
	if page := readAll(res); !strings.Contains(page, "Space of each mount.") || strings.Contains(page, "Espaço de cada") {
		t.Error("watches not in the reader's language")
	}
	res, _ = admin.Get(w.ts.URL + "/alfa/monitora?lang=pt")
	if strings.Contains(readAll(res), "o que o Monitora vigia") {
		t.Error("a status without watches shows the box")
	}
	if res, _ := get(t, w.ts.URL+"/alfa/monitora"); res.StatusCode == 200 {
		t.Error("the page is public")
	}
	res, _ = admin.Get(w.ts.URL + "/alfa/")
	if !strings.Contains(readAll(res), `href="/alfa/monitora"`) {
		t.Error("no button on the organization's page")
	}
}
