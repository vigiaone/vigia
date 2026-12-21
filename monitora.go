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
