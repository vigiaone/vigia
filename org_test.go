package main

import (
	"strings"
	"testing"
	"time"
)

func TestInstallState(t *testing.T) {
	now := time.Now()
	for _, c := range []struct {
		in             installation
		every          int
		state, cadence string
	}{
		{installation{Component: "atualiza", LastSeenAt: now.Add(-time.Hour)}, 0, "active", "hourly"},
		{installation{Component: "atualiza", LastSeenAt: now.Add(-4 * time.Hour)}, 0, "quiet", "hourly"},
		{installation{Component: "rastreia", LastSeenAt: now.Add(-30 * 24 * time.Hour)}, 0, "active", "news"},
		{installation{Component: "registra"}, 0, "never", "news"},
		{installation{Component: "atualiza", LastSeenAt: now, RevokedAt: now}, 0, "revoked", "hourly"},
		{installation{Component: "monitora", LastSeenAt: now.Add(-30 * time.Minute)}, 0, "active", "runs"},
		{installation{Component: "monitora", LastSeenAt: now.Add(-2 * time.Hour)}, 0, "quiet", "runs"},
		// a rastreia that sends its rounds: quiet after two missed checks
		{installation{Component: "rastreia", LastSeenAt: now.Add(-12 * time.Hour)}, 6, "active", "every"},
		{installation{Component: "rastreia", LastSeenAt: now.Add(-14 * time.Hour)}, 6, "quiet", "every"},
		{installation{Component: "rastreia", LastSeenAt: now.Add(-40 * time.Hour)}, 24, "active", "every"},
	} {
		if s, c2 := installState(c.in, now, c.every); s != c.state || c2 != c.cadence {
			t.Errorf("%+v: %s %s, want %s %s", c.in, s, c2, c.state, c.cadence)
		}
	}
	for d, want := range map[time.Duration]string{10 * time.Second: "1 min", 14 * time.Minute: "14 min", 5 * time.Hour: "5 h", 72 * time.Hour: "3 d"} {
		if got := ago(d); got != want {
			t.Errorf("ago(%v) = %q", d, got)
		}
	}
}

// The organization's page counts its installations and marks one gone silent.
func TestOrgPageInstallations(t *testing.T) {
	w := newWorld(t, "gcn")
	in, _ := w.install(t, "alfa", "atualiza")
	w.st.db.Exec(w.st.q(`UPDATE installations SET last_seen_at = ? WHERE id = ?`), ts(time.Now().Add(-5*time.Hour)), in.ID)
	w.install(t, "alfa", "rastreia")
	admin := w.signIn(t, "ana", "admin")
	res, err := admin.Get(w.ts.URL + "/alfa/?lang=pt")
	if err != nil {
		t.Fatal(err)
	}
	page := readAll(res)
	for _, want := range []string{`class="pill warn">sem sinal`, `class="pill warn">nunca enviou`, "de hora em hora", "quando há novidade", "há 5 h", `href="/alfa/atualiza"`} {
		if !strings.Contains(page, want) {
			t.Errorf("page lacks %q", want)
		}
	}
}

// The central sign-in is named after the configured issuer, never after one installation.
func TestCentralName(t *testing.T) {
	for in, want := range map[string]string{"https://id.example.org": "id.example.org", "http://localhost:18181/": "localhost:18181", "": "central", "::bad": "central"} {
		if got := centralName(in); got != want {
			t.Errorf("centralName(%q) = %q, want %q", in, got, want)
		}
	}
	tx := withCentral("id.example.org")
	for _, lang := range []string{"pt", "en"} {
		for k, v := range tx[lang] {
			if strings.Contains(v, "{central}") || strings.Contains(v, "vigia.one") {
				t.Errorf("%s %s: %q", lang, k, v)
			}
		}
		if !strings.Contains(tx[lang]["people_lede"], "id.example.org") {
			t.Errorf("%s people_lede: %q", lang, tx[lang]["people_lede"])
		}
	}
}
