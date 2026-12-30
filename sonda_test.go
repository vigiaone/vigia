package main

import (
	"strings"
	"testing"
)

// The link to Sonda is in the menu of the organizations the file names, and nowhere else.
func TestSondaLink(t *testing.T) {
	const at = "https://sonda.example.org/login?provider=vigia&next=/alfa/"
	w := newWorldEnv(t, "gcn", func(string) map[string]string {
		return map[string]string{"CENTRALIZA_SONDA": "alfa=" + at}
	})
	w.install(t, "alfa", "rastreia")
	w.install(t, "beta", "rastreia")
	admin := w.signIn(t, "ana", "admin")
	page := func(path string) string {
		res, err := admin.Get(w.ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		return readAll(res)
	}
	link := `<a class="sondanow" href="` + strings.ReplaceAll(at, "&", "&amp;") + `"`
	for path, want := range map[string]int{"/alfa/": 1, "/alfa/rastreia": 1, "/beta/": 0, "/release-notes": 0} {
		if body := page(path); strings.Count(body, link) != want || strings.Contains(body, "sonda.example.org") != (want > 0) {
			t.Errorf("%s: want %d link(s)", path, want)
		}
	}
}

func TestParseSonda(t *testing.T) {
	got, err := parseSonda("alfa=https://a.example.org/?x=1&y=2,beta=http://10.0.0.1:8080/")
	if err != nil || len(got) != 2 || got["alfa"] != "https://a.example.org/?x=1&y=2" {
		t.Errorf("%v, %v", got, err)
	}
	if got, err := parseSonda(""); err != nil || len(got) != 0 {
		t.Errorf("none: %v, %v", got, err)
	}
	for _, bad := range []string{"alfa", "=https://a.example.org", "alfa=", "alfa=javascript:alert(1)", "alfa=ftp://a.example.org",
		"alfa=https://ana:pw@a.example.org", "alfa=//a.example.org", "alfa=https://a.example.org,alfa=https://b.example.org"} {
		if _, err := parseSonda(bad); err == nil {
			t.Errorf("%q passed", bad)
		} else if strings.Contains(err.Error(), "pw") {
			t.Errorf("%q: the value is in the error", bad)
		}
	}
}
