package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"gitlab.gutocarvalho.net/open/gcn/goweb/report"
)

// The receiving side of goweb/report (its decision 0013). An installation's token says which
// organization and which component the batch belongs to; nothing in the batch can say
// otherwise.
//
// Answers, as the client reads them:
//
//	202  taken (stored, or nothing new)
//	409  this batch id was already taken from this installation: the client deletes it
//	401  unknown or revoked token; 403  the token is for another component
//	400  not a batch of this contract (the client keeps it queued)
//	422  {"bad_items":[i,...]}: those items can never be valid; the client drops them and
//	     sends the rest again. 422 without the list: a kind this version doesn't know yet; the
//	     client keeps everything queued until the platform is updated.

// kinds: what each component sends and how its data is checked. A check returns an error
// when the item can never be valid (it goes in bad_items).
var kinds = map[string]map[string]func(json.RawMessage) error{
	"registra": {report.KindRegistraRound: checkRegistraRound},
}

func strictDecode(data json.RawMessage, into any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		return err
	}
	if dec.More() {
		return errors.New("data after the object")
	}
	return nil
}

func checkRegistraRound(data json.RawMessage) error {
	var r report.RegistraRound
	if err := strictDecode(data, &r); err != nil {
		return err
	}
	switch r.Status {
	case "published":
		if r.PublishedAt.IsZero() || len(r.Items) == 0 || len(r.Items) > 500 {
			return errors.New("a published round needs published_at and 1 to 500 items")
		}
		if r.PostURL != "" && !strings.HasPrefix(r.PostURL, "https://") {
			return errors.New("post_url must be https")
		}
		for _, it := range r.Items {
			if it.App == "" || it.Name == "" || it.To == "" {
				return errors.New("an item needs app, name and to")
			}
			if it.Upstream != "" && !strings.HasPrefix(it.Upstream, "https://") {
				return errors.New("upstream must be https")
			}
		}
	case "retracted":
		if r.RetractedAt.IsZero() || len(r.Items) > 0 {
			return errors.New("a retracted round carries retracted_at only")
		}
	default:
		return fmt.Errorf("status %q", r.Status)
	}
	return nil
}

func bearer(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if len(h) > 7 && strings.EqualFold(h[:7], "Bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}

func jsonError(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"error": code})
}

func (s *server) handleIngest(w http.ResponseWriter, r *http.Request) {
	component := r.PathValue("component")
	in, err := s.st.installationByToken(r.Context(), bearer(r))
	if err != nil {
		if !errors.Is(err, errNotFound) {
			log.Printf("ingest: %v", err)
			jsonError(w, http.StatusInternalServerError, "internal")
			return
		}
		jsonError(w, http.StatusUnauthorized, "token")
		return
	}
	if in.Component != component {
		jsonError(w, http.StatusForbidden, "component")
		return
	}
	if !s.ingestLimit.allow(in.ID, s.now()) {
		w.Header().Set("Retry-After", "60")
		jsonError(w, http.StatusTooManyRequests, "rate")
		return
	}
	b, err := report.ReadBatch(http.MaxBytesReader(w, r.Body, report.MaxBatchBody))
	if err != nil || b.Component != component {
		jsonError(w, http.StatusBadRequest, "batch")
		return
	}
	known := kinds[component]
	var bad []int
	for i, it := range b.Items {
		check, ok := known[it.Kind]
		if !ok {
			// a newer app: keep it queued there until this platform knows the kind
			jsonError(w, http.StatusUnprocessableEntity, "unknown_kind")
			return
		}
		if err := check(it.Data); err != nil {
			bad = append(bad, i)
		}
	}
	if len(bad) > 0 {
		log.Printf("ingest: installation %d (%s/%s) sent %d invalid item(s)", in.ID, in.Org, component, len(bad))
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		json.NewEncoder(w).Encode(map[string][]int{"bad_items": bad})
		return
	}
	switch err := s.st.ingest(r.Context(), in, b, s.now()); {
	case errors.Is(err, errDuplicateBatch):
		jsonError(w, http.StatusConflict, "duplicate_batch")
	case err != nil:
		log.Printf("ingest: installation %d: %v", in.ID, err)
		jsonError(w, http.StatusInternalServerError, "internal")
	default:
		w.WriteHeader(http.StatusAccepted)
	}
}

var errDuplicateBatch = errors.New("batch already taken")

// ingest stores a checked batch in one transaction: the batch id (per installation), each
// item as the latest of its key (by arrival: a later batch wins, whatever its "at"), the drop
// counts, and when the installation was last seen.
func (s *store) ingest(ctx context.Context, in installation, b report.Batch, now time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, s.q(`INSERT INTO batches (installation_id, batch_id, received_at) VALUES (?, ?, ?)
  ON CONFLICT (installation_id, batch_id) DO NOTHING`), in.ID, b.BatchID, ts(now))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errDuplicateBatch
	}
	for _, it := range b.Items {
		if _, err := tx.ExecContext(ctx, s.q(`INSERT INTO items (org, component, kind, key, at, data, installation_id, received_at)
  VALUES (?, ?, ?, ?, ?, ?, ?, ?)
  ON CONFLICT (org, component, kind, key) DO UPDATE SET at = excluded.at, data = excluded.data,
    installation_id = excluded.installation_id, received_at = excluded.received_at`),
			in.Org, in.Component, it.Kind, it.Key, ts(it.At), string(it.Data), in.ID, ts(now)); err != nil {
			return err
		}
	}
	for kind, n := range b.Dropped {
		if n == 0 {
			continue
		}
		if _, err := tx.ExecContext(ctx, s.q(`INSERT INTO dropped (installation_id, kind, n) VALUES (?, ?, ?)
  ON CONFLICT (installation_id, kind) DO UPDATE SET n = dropped.n + excluded.n`), in.ID, kind, n); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, s.q(`UPDATE installations SET last_seen_at = ?, app_version = ?, instance = ? WHERE id = ?`),
		ts(now), b.AppVersion, b.Instance, in.ID); err != nil {
		return err
	}
	return tx.Commit()
}

// droppedCount is how many items an installation lost to its queue's cap, per kind.
func (s *store) droppedCount(ctx context.Context, id int64) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx, s.q(`SELECT kind, n FROM dropped WHERE installation_id = ?`), id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var k string
		var n int
		if err := rows.Scan(&k, &n); err != nil {
			return nil, err
		}
		out[k] = n
	}
	return out, rows.Err()
}
