package main

import (
	"os/exec"
	"strings"
	"testing"
)

// gowebDir is where the goweb module this build uses lives (the module cache, or a replace).
func gowebDir(t *testing.T) string {
	t.Helper()
	out, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "gitlab.gutocarvalho.net/open/base/goweb").Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}
