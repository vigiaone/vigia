package main

import (
	"io"
	"strings"
	"testing"
)

// saysWhereToReport: the link in the header and the block above the footer, once each, for this app.
func saysWhereToReport(t *testing.T, where, body string) {
	t.Helper()
	link := `href="https://relata.gutocarvalho.net/new/centraliza?lang=`
	if strings.Count(body, "report-top") != 1 || strings.Count(body, `<section class="report"`) != 1 || strings.Count(body, link) != 2 || strings.Count(body, `target="_blank" rel="noopener noreferrer"`) < 3 {
		t.Errorf("%s: link %d, block %d", where, strings.Count(body, "report-top"), strings.Count(body, `<section class="report"`))
	}
}

// Every page says where to report a problem: signed out, signed in, on goweb's own pages and where nothing was found.
func TestReportLinks(t *testing.T) {
	w := newWorld(t, "gcn")
	for _, p := range []string{"/", "/login", "/release-notes"} {
		_, body := get(t, w.ts.URL+p)
		saysWhereToReport(t, "signed out "+p, body)
	}
	admin := w.signIn(t, "root", "admin")
	for _, p := range []string{"/", "/alfa/", "/alfa/monitora", "/alfa/people", "/release-notes", "/api-docs"} {
		res, err := admin.Get(w.ts.URL + p)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		saysWhereToReport(t, p, string(b))
	}
}
