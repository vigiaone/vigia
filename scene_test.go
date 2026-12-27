package main

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"gitlab.gutocarvalho.net/open/base/goweb/auth"
)

// The tower is behind the entrance and the error pages, and never behind an organization's data.
func TestSceneOnlyWhereThereIsNoData(t *testing.T) {
	w := newWorld(t, "gcn")
	const scene = `<body class="scene">`
	for path, want := range map[string][]string{
		"/":      {scene, `href="/login">Entrar no painel</a>`},
		"/a/b/c": {scene, "Nada à vista"},
	} {
		if _, body := get(t, w.ts.URL+path, "Accept-Language", "pt-BR"); !strings.Contains(body, want[0]) || !strings.Contains(body, want[1]) {
			t.Errorf("%s: missing one of %q", path, want)
		}
	}
	if res, _ := get(t, w.ts.URL+"/assets/icon.svg"); res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/svg+xml" {
		t.Errorf("icon.svg: %d %s", res.StatusCode, res.Header.Get("Content-Type"))
	}
	for _, f := range []string{"tower-night.webp", "tower-dawn.webp"} {
		res, _ := get(t, w.ts.URL+"/assets/"+f)
		if res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/webp" {
			t.Errorf("%s: %d %s", f, res.StatusCode, res.Header.Get("Content-Type"))
		}
	}

	if err := w.st.orgs.Ensure(context.Background(), auth.Org{Slug: "gcn", Name: "GCN"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	member := w.signIn(t, "ana", "admin")
	empty := pageAs(t, member, w.ts.URL+"/gcn/")
	if strings.Contains(empty, scene) || !strings.Contains(empty, `class="card nobody"`) {
		t.Error("an organization with no installation: want its own card, not the scene")
	}
	w.install(t, "gcn", "registra")
	full := pageAs(t, member, w.ts.URL+"/gcn/")
	if strings.Contains(full, scene) || strings.Contains(full, "nobody") || !strings.Contains(full, `class="card ins"`) {
		t.Error("an organization with an installation: want the table and no picture")
	}
}

func pageAs(t *testing.T, c *http.Client, url string) string {
	t.Helper()
	res, err := c.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return string(body)
}
