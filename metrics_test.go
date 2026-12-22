package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// /metrics has the health's checks and the requests by route, never a path; and the app's own
// port does not have it (only the metrics.listen listener does).
func TestMetrics(t *testing.T) {
	s := newWorld(t, "gcn").s
	m := s.newMetrics()
	h := m.HTTP(s.routes())
	for _, path := range []string{"/secret-org/registra?q=secret-q", "/no-such-page-xyz", "/metrics"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code == http.StatusOK {
			t.Errorf("%s: 200 without a sign-in", path)
		}
	}
	var b bytes.Buffer
	if err := m.Write(t.Context(), &b); err != nil {
		t.Fatal(err)
	}
	got := b.String()
	for _, want := range []string{
		`app_health_status{check="database"} `,
		`http_requests_total{method="GET",route="/{org}/registra",code="`,
		`http_requests_total{method="GET",route="/{org}/{$}",code="307"} 2`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in:\n%s", want, got)
		}
	}
	for _, no := range []string{"secret-q", "no-such-page-xyz"} {
		if strings.Contains(got, no) {
			t.Errorf("the path %q reached the metrics", no)
		}
	}
}
