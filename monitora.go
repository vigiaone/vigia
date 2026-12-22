package main

import (
	"encoding/json"
	"errors"
	"regexp"
	"time"

	"gitlab.gutocarvalho.net/open/base/goweb/report"
)

// monitora: the fleet monitor's state after each run (goweb report.KindMonitoraStatus), one item
// under one key, each run replacing the one before. The page shows it as monitora's own panel:
// the counts and what is not OK.

// The limits monitora fits its status to (central.go there).
const (
	monitoraMaxProblems = 300
	monitoraMaxText     = 200
	monitoraMaxCount    = 1_000_000
	monitoraMaxWatches  = 50  // built-in checks and declared types, each
	monitoraMaxWatch    = 400 // what a check measures, when it alerts
)

var ackModeRe = regexp.MustCompile(`^[a-z]{1,16}$`)

// checkMonitoraStatus lists in bad_items what monitora never sends: a shape that doesn't decode,
// counts that don't add up, or problems past monitora's own limits.
func checkMonitoraStatus(data json.RawMessage) error {
	var s report.MonitoraStatus
	if err := strictDecode(data, &s); err != nil {
		return err
	}
	bad := s.Alerting + s.Pending
	switch {
	case s.At.IsZero():
		return errors.New("at")
	case s.Hosts < 0 || s.Hosts > monitoraMaxCount || s.Checks < 0 || s.Checks > monitoraMaxCount || s.Keys < 0 || s.Keys > monitoraMaxCount:
		return errors.New("hosts, checks or keys")
	case s.Alerting < 0 || s.Pending < 0 || bad > s.Keys:
		return errors.New("alerting or pending")
	case s.Acked < 0 || s.Acked > bad:
		return errors.New("acked")
	case len(s.Problems) > monitoraMaxProblems || len(s.Problems) > bad:
		return errors.New("problems")
	}
	if err := checkMonitoraWatches(s); err != nil {
		return err
	}
	for _, p := range s.Problems {
		switch {
		case !okText(p.Host, monitoraMaxText, true) || !okText(p.Check, monitoraMaxText, true):
			return errors.New("host or check")
		case !okText(p.Subject, monitoraMaxText, false) || !okText(p.Info, monitoraMaxText, false):
			return errors.New("subject or info")
		case p.State != "ALERTING" && p.State != "PENDING":
			return errors.New("state")
		case p.Since.IsZero():
			return errors.New("since")
		case p.Ack != "" && !ackModeRe.MatchString(p.Ack):
			return errors.New("ack")
		}
	}
	return nil
}

// checkMonitoraWatches holds what monitora says it watches (goweb 0.30.0) to its shape: texts
// in both languages, plain and short; declared types once each, as monitora names them.
func checkMonitoraWatches(s report.MonitoraStatus) error {
	if len(s.Watches) > monitoraMaxWatches || len(s.Declared) > monitoraMaxWatches {
		return errors.New("watches or declared")
	}
	for _, w := range s.Watches {
		if !okText(w.Check, monitoraMaxText, true) {
			return errors.New("watches check")
		}
		for _, x := range []string{w.What.En, w.What.Pt, w.Alert.En, w.Alert.Pt} {
			if !okText(x, monitoraMaxWatch, true) {
				return errors.New("watches text")
			}
		}
	}
	seen := map[string]bool{}
	for _, d := range s.Declared {
		if !declaredTypeRe.MatchString(d.Type) || seen[d.Type] || d.Count < 0 || d.Count > monitoraMaxCount {
			return errors.New("declared")
		}
		seen[d.Type] = true
	}
	return nil
}

var declaredTypeRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)

type monitoraView struct {
	Status   *report.MonitoraStatus // nil: nothing received yet
	Received time.Time              // when the platform got it
	Now      time.Time
}

// OK is how many keys are fine.
func (v monitoraView) OK() int {
	if v.Status == nil {
		return 0
	}
	return v.Status.Keys - v.Status.Alerting - v.Status.Pending
}

// Cut says the list is shorter than the counts (monitora cut it to fit one item).
func (v monitoraView) Cut() bool {
	return v.Status != nil && len(v.Status.Problems) < v.Status.Alerting+v.Status.Pending
}

// For is how long a problem has been failing, as "3 h".
func (v monitoraView) For(p report.MonitoraProblem) string {
	if v.Now.Before(p.Since) {
		return ago(0)
	}
	return ago(v.Now.Sub(p.Since))
}
