package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"gitlab.gutocarvalho.net/open/base/goweb/report"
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
	"registra":   {report.KindRegistraRound: checkRegistraRound},
	"atualiza":   {report.KindAtualizaRound: checkAtualizaRound},
	"rastreia":   {report.KindRastreiaFinding: checkRastreiaFinding, report.KindRastreiaRound: checkRastreiaRound},
	"monitora":   {report.KindMonitoraStatus: checkMonitoraStatus},
	"fareja":     {report.KindFarejaForge: checkFarejaForge},
	"inspeciona": {report.KindInspecionaCluster: checkInspecionaCluster},
	"valida":     {report.KindValidaRound: checkValidaRound},
	"atende":     {report.KindAtendeRound: checkAtendeRound},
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

// Sizes of a registra round (Strix vuln-0003, 20/12). Without a cap on the item count, one
// 64 KiB item held some 21,000 empty items, each a struct of eleven strings once decoded, and
// every read decoded them all. registra itself sends at most 40 items in a round it publishes
// (its maxItems), and the busiest real round so far has 16; rounds imported from old posts
// skip registra's rules, so the caps here sit well above both: a refused item is dropped by
// registra for good. Strings are capped in bytes, generously: an imported item that did not
// parse keeps a whole line of the post as its name, and an imported round's note is every
// other line of the post (posts of up to 2,400 characters).
const (
	maxRoundItems   = 100    // items in one round
	maxRoundNote    = 10_000 // bytes of a round's note, note_en
	maxItemNote     = 4_000  // bytes of an item's note, note_en
	maxItemName     = 1_000  // bytes of an item's name
	maxItemShort    = 200    // bytes of app, component, family, from, to, level
	maxRegistraLink = 2_000  // bytes of post_url, an item's url and upstream
)

// checkRegistraRound lists in bad_items only what registra itself never sends: a shape that
// doesn't decode, a status other than the two public ones, the dates they need, or a round
// past the sizes above. Content rules (versions, links) stay registra's: rounds imported from
// old posts carry items with no app or version, and the pages here guard what they show.
func checkRegistraRound(data json.RawMessage) error {
	var r report.RegistraRound
	if err := strictDecode(data, &r); err != nil {
		return err
	}
	if err := registraSizes(r); err != nil {
		return err
	}
	switch r.Status {
	case "published":
		if r.PublishedAt.IsZero() {
			return errors.New("a published round needs published_at")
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

// registraSizes refuses a round past the caps above.
func registraSizes(r report.RegistraRound) error {
	if len(r.Items) > maxRoundItems {
		return fmt.Errorf("%d items, at most %d", len(r.Items), maxRoundItems)
	}
	if len(r.Note) > maxRoundNote || len(r.NoteEN) > maxRoundNote || len(r.PostURL) > maxRegistraLink {
		return errors.New("round note or post_url too long")
	}
	for i, it := range r.Items {
		short := len(it.App) > maxItemShort || len(it.Component) > maxItemShort || len(it.Family) > maxItemShort ||
			len(it.From) > maxItemShort || len(it.To) > maxItemShort || len(it.Level) > maxItemShort
		if short || len(it.Name) > maxItemName || len(it.Note) > maxItemNote || len(it.NoteEN) > maxItemNote ||
			len(it.URL) > maxRegistraLink || len(it.Upstream) > maxRegistraLink {
			return fmt.Errorf("item %d: a field too long", i)
		}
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
	// one byte over the limit, so ReadBatch's own limit is what trips
	b, err := report.ReadBatch(http.MaxBytesReader(w, r.Body, report.MaxBatchBody+1))
	if err != nil && tooLarge(b, err) {
		// the client halves the batch, down to dropping a single item that is too large
		jsonError(w, http.StatusRequestEntityTooLarge, "too_large")
		return
	}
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
	if len(bad) == 0 {
		// a cap on keys per organization and kind: new keys past it are refused one by one
		// (the client drops and counts them), updates of known keys always pass
		over, err := s.st.overQuota(r.Context(), in, b.Items, maxKeys)
		if err != nil {
			log.Printf("ingest: installation %d: %v", in.ID, err)
			jsonError(w, http.StatusInternalServerError, "internal")
			return
		}
		if len(over) > 0 {
			log.Printf("ingest: installation %d (%s/%s): %d new key(s) past the cap of %d", in.ID, in.Org, component, len(over), maxKeys)
		}
		bad = over
	}
	// drop counts only for this component's kinds, each bounded: the map is the client's
	for k, n := range b.Dropped {
		if _, ok := known[k]; !ok || n <= 0 {
			delete(b.Dropped, k)
		} else if n > maxDroppedPerBatch {
			b.Dropped[k] = maxDroppedPerBatch
		}
	}
	if len(bad) > 0 {
		log.Printf("ingest: installation %d (%s/%s) sent %d invalid item(s)", in.ID, in.Org, component, len(bad))
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		json.NewEncoder(w).Encode(map[string][]int{"bad_items": bad})
		return
	}
	in.Runtime = report.ReadRuntime(r.Header)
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

// tooLarge: the batch was refused for its size (body, item count or one item's data), which
// the client answers by sending less; anything else is a contract error it keeps queued.
func tooLarge(b report.Batch, err error) bool {
	if len(b.Items) > report.MaxItems || strings.Contains(err.Error(), "too large") {
		return true
	}
	for _, it := range b.Items {
		if len(it.Data) > report.MaxItemData {
			return true
		}
	}
	return false
}

var errDuplicateBatch = errors.New("batch already taken")

const (
	maxKeys            = 20000         // keys kept per organization, component and kind
	maxDroppedPerBatch = 1_000_000     // one batch's drop count, per kind
	maxDropped         = 1_000_000_000 // the stored total, per installation and kind
)

// overQuota lists the items (indexes in items) whose key is new and would take their kind
// past max keys for the installation's organization and component.
func (s *store) overQuota(ctx context.Context, in installation, items []report.Item, max int) ([]int, error) {
	counts := map[string]int{}
	seen := map[[2]string]bool{}
	var over []int
	for i, it := range items {
		if _, ok := counts[it.Kind]; !ok {
			var n int
			if err := s.db.QueryRowContext(ctx, s.q(`SELECT COUNT(*) FROM items WHERE org = ? AND component = ? AND kind = ?`),
				in.Org, in.Component, it.Kind).Scan(&n); err != nil {
				return nil, err
			}
			counts[it.Kind] = n
		}
		k := [2]string{it.Kind, it.Key}
		if seen[k] {
			continue
		}
		seen[k] = true
		var one int
		err := s.db.QueryRowContext(ctx, s.q(`SELECT 1 FROM items WHERE org = ? AND component = ? AND kind = ? AND key = ?`),
			in.Org, in.Component, it.Kind, it.Key).Scan(&one)
		switch {
		case err == nil: // an update of a key it already has
		case errors.Is(err, sql.ErrNoRows):
			if counts[it.Kind] >= max {
				over = append(over, i)
			} else {
				counts[it.Kind]++
			}
		default:
			return nil, err
		}
	}
	return over, nil
}

// ingest stores a checked batch in one transaction: the batch id (per installation), each
// item as the latest of its key (by arrival: a later batch wins, whatever its "at"), the drop
// counts, and when the installation was last seen, with its version and where it runs (in.Runtime).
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
  ON CONFLICT (installation_id, kind) DO UPDATE SET n = CASE WHEN dropped.n + excluded.n > ? THEN ? ELSE dropped.n + excluded.n END`),
			in.ID, kind, n, maxDropped, maxDropped); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, s.q(`UPDATE installations SET last_seen_at = ?, app_version = ?, instance = ? WHERE id = ?`),
		ts(now), b.AppVersion, b.Instance, in.ID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, s.q(`INSERT INTO runtimes (installation_id, runtime) VALUES (?, ?)
  ON CONFLICT (installation_id) DO UPDATE SET runtime = excluded.runtime`), in.ID, in.Runtime); err != nil {
		return err
	}
	return tx.Commit()
}

// droppedCount is how many items an organization's installation lost to its queue's cap, per kind.
func (s *store) droppedCount(ctx context.Context, orgSlug string, id int64) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx, s.q(`SELECT d.kind, d.n FROM dropped d JOIN installations i ON i.id = d.installation_id
  WHERE i.org = ? AND d.installation_id = ?`), orgSlug, id)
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
