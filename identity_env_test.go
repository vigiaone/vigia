package main

import (
	"os"
	"strings"
	"testing"
)

// identity_test.go never names a variable the platform's environment prefix decides: it asks
// idVar, here. A rename of the prefix edits this file (and the fixtures the identity test
// borrows: world, newInvitesWorld), never identity_test.go, which stays byte for byte.

// idVar is the platform's variable for suffix: LISTEN, DATA_DIR, DB, CONFIG, SECRET...
func idVar(suffix string) string { return "CENTRALIZA_" + suffix }

// clearAppEnv empties every variable of the platform's in the test's environment, so the
// developer's own never leak in; 0.14's VIGIA_ONE_* too, which 1.0 refuses.
func clearAppEnv(t *testing.T) {
	t.Helper()
	for _, kv := range os.Environ() {
		if k, _, _ := strings.Cut(kv, "="); strings.HasPrefix(k, "CENTRALIZA_") || strings.HasPrefix(k, "VIGIA_ONE_") {
			t.Setenv(k, "")
		}
	}
}
