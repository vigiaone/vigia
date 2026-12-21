package main

import (
	"encoding/json"
	"errors"
	"regexp"
	"time"
	"unicode/utf8"

	"gitlab.gutocarvalho.net/open/base/goweb/report"
)

// atualiza: the last round an installation of atualiza sends (its decision 0005), one item
// under one key, each round replacing the one before. The page shows it as atualiza's own panel.

var fromRe = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,15}$`)

// The limits atualiza fits its round to (vigia.go there).
const (
	atualizaMaxUpdates = 300
	atualizaMaxWhere   = 30
	atualizaMaxText    = 200
	atualizaMaxVersion = 128
)

func okText(s string, n int, required bool) bool {
	if required && s == "" {
		return false
	}
	if len(s) > n || !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

// checkAtualizaRound lists in bad_items what atualiza never sends: a shape that doesn't decode,
// counts that don't add up, or lines past atualiza's own limits.
func checkAtualizaRound(data json.RawMessage) error {
	var r report.AtualizaRound
	if err := strictDecode(data, &r); err != nil {
		return err
	}
	switch {
	case r.At.IsZero():
		return errors.New("at")
	case r.Total < 0 || r.Total > 1_000_000 || r.Behind < 0 || r.Behind > r.Total:
		return errors.New("total or behind")
	case r.Major < 0 || r.Major > r.Behind || r.New < 0 || r.New > r.Behind:
		return errors.New("major or new")
	case len(r.Updates) > atualizaMaxUpdates || len(r.Updates) > r.Behind:
		return errors.New("updates")
	}
	for _, u := range r.Updates {
		switch {
		case !okText(u.Name, atualizaMaxText, true) || !okText(u.Image, atualizaMaxText, true):
			return errors.New("name or image")
		case !okText(u.Tag, atualizaMaxVersion, false) || !okText(u.Latest, atualizaMaxVersion, true) || !okText(u.Pin, atualizaMaxVersion, false):
			return errors.New("tag, latest or pin")
		case u.Level != "" && u.Level != "major" && u.Level != "minor" && u.Level != "patch":
			return errors.New("level")
		case len(u.Where) > atualizaMaxWhere || len(u.From) > 8:
			return errors.New("where or from")
		}
		for _, w := range u.Where {
			if !okText(w, atualizaMaxText, true) {
				return errors.New("where")
			}
		}
		for _, f := range u.From {
			if !fromRe.MatchString(f) {
				return errors.New("from")
			}
		}
	}
	return nil
}

type atualizaView struct {
	Round    *report.AtualizaRound // nil: nothing received yet
	Received time.Time             // when the platform got it
}

// levelClass is atualiza's pill for a jump: major danger, minor warn, patch ok.
func levelClass(level string) string {
	return map[string]string{"major": "danger", "minor": "warn", "patch": "ok"}[level]
}
