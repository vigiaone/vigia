package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"gitlab.gutocarvalho.net/open/base/goweb/auth"
	"gitlab.gutocarvalho.net/open/base/goweb/confkit"
	"gitlab.gutocarvalho.net/open/base/goweb/dbkit"
	"gitlab.gutocarvalho.net/open/base/goweb/pgkit"
	"gitlab.gutocarvalho.net/open/base/goweb/report"
	"gitlab.gutocarvalho.net/open/base/goweb/sqlitekit"
)

// The platform's data, in PostgreSQL or one SQLite file. Every method that touches an
// organization's data takes the organization as an argument: nothing reads across them by
// accident (TestOrgIsolation).

var schema = []string{`
CREATE TABLE IF NOT EXISTS installations (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  org TEXT NOT NULL REFERENCES auth_orgs(slug),
  component TEXT NOT NULL,
  name TEXT NOT NULL,
  token_hash TEXT NOT NULL UNIQUE,
  created_at TEXT NOT NULL,
  last_seen_at TEXT,
  app_version TEXT NOT NULL DEFAULT '',
  instance TEXT NOT NULL DEFAULT '',
  revoked_at TEXT
);
CREATE UNIQUE INDEX IF NOT EXISTS installations_live ON installations (org, component) WHERE revoked_at IS NULL;
CREATE TABLE IF NOT EXISTS batches (
  installation_id INTEGER NOT NULL,
  batch_id TEXT NOT NULL,
  received_at TEXT NOT NULL,
  PRIMARY KEY (installation_id, batch_id)
);
CREATE INDEX IF NOT EXISTS batches_received ON batches (received_at);
CREATE TABLE IF NOT EXISTS items (
  org TEXT NOT NULL,
  component TEXT NOT NULL,
  kind TEXT NOT NULL,
  key TEXT NOT NULL,
  at TEXT NOT NULL,
  data TEXT NOT NULL,
  installation_id INTEGER NOT NULL,
  received_at TEXT NOT NULL,
  PRIMARY KEY (org, component, kind, key)
);
CREATE TABLE IF NOT EXISTS dropped (
  installation_id INTEGER NOT NULL,
  kind TEXT NOT NULL,
  n INTEGER NOT NULL,
  PRIMARY KEY (installation_id, kind)
);
`,
	`CREATE TABLE IF NOT EXISTS people_log (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  org TEXT NOT NULL,
  actor TEXT NOT NULL,
  action TEXT NOT NULL,
  target TEXT NOT NULL,
  role TEXT NOT NULL,
  at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS people_log_org ON people_log (org, id);
`,
	panelLinksSchema,
	runtimesSchema,
	// centraliza.yaml's last good copy (decision 0009): one row, settings only, never a secret
	confkit.Schema}

// panel_links: the web address of an installation's own panel, set by the operator
// (centraliza install url, decision 0006). A table of its own, not a column: the SQLite schema
// runs on every start, and CREATE TABLE IF NOT EXISTS is the statement that can.
const panelLinksSchema = `CREATE TABLE IF NOT EXISTS panel_links (
  installation_id BIGINT PRIMARY KEY REFERENCES installations(id),
  url TEXT NOT NULL
);
`

// runtimes: where each installation said it runs in its last report (report.RuntimeHeader,
// decision 0013), a table of its own for the same reason as panel_links.
const runtimesSchema = `CREATE TABLE IF NOT EXISTS runtimes (
  installation_id BIGINT PRIMARY KEY REFERENCES installations(id),
  runtime TEXT NOT NULL
);
`

var pgSchema = []pgkit.Migration{{Name: "vigia-one-1", SQL: `
CREATE TABLE IF NOT EXISTS installations (
  id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  org TEXT NOT NULL REFERENCES auth_orgs(slug),
  component TEXT NOT NULL,
  name TEXT NOT NULL,
  token_hash TEXT NOT NULL UNIQUE,
  created_at TIMESTAMPTZ NOT NULL,
  last_seen_at TIMESTAMPTZ,
  app_version TEXT NOT NULL DEFAULT '',
  instance TEXT NOT NULL DEFAULT '',
  revoked_at TIMESTAMPTZ
);
CREATE UNIQUE INDEX IF NOT EXISTS installations_live ON installations (org, component) WHERE revoked_at IS NULL;
CREATE TABLE IF NOT EXISTS batches (
  installation_id BIGINT NOT NULL,
  batch_id TEXT NOT NULL,
  received_at TIMESTAMPTZ NOT NULL,
  PRIMARY KEY (installation_id, batch_id)
);
CREATE INDEX IF NOT EXISTS batches_received ON batches (received_at);
CREATE TABLE IF NOT EXISTS items (
  org TEXT NOT NULL,
  component TEXT NOT NULL,
  kind TEXT NOT NULL,
  key TEXT NOT NULL,
  at TIMESTAMPTZ NOT NULL,
  data TEXT NOT NULL,
  installation_id BIGINT NOT NULL,
  received_at TIMESTAMPTZ NOT NULL,
  PRIMARY KEY (org, component, kind, key)
);
CREATE TABLE IF NOT EXISTS dropped (
  installation_id BIGINT NOT NULL,
  kind TEXT NOT NULL,
  n BIGINT NOT NULL,
  PRIMARY KEY (installation_id, kind)
);
`}, {Name: "vigia-one-2", SQL: `
CREATE TABLE IF NOT EXISTS people_log (
  id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  org TEXT NOT NULL,
  actor TEXT NOT NULL,
  action TEXT NOT NULL,
  target TEXT NOT NULL,
  role TEXT NOT NULL,
  at TIMESTAMPTZ NOT NULL
);
CREATE INDEX IF NOT EXISTS people_log_org ON people_log (org, id);
`}, {Name: "vigia-one-3", SQL: panelLinksSchema},
	// centraliza.yaml's last good copy (decision 0009), appended after vigia-one-3
	confkit.PostgresMigrations[0],
	{Name: "vigia-one-4", SQL: runtimesSchema}}

type store struct {
	db   *sql.DB
	orgs *auth.OrgStore // the organizations: goweb's table (decision 0012 there)
}

func (s *store) q(query string) string { return dbkit.Rebind(s.db, query) }

func isDSN(target string) bool {
	return strings.HasPrefix(target, "postgres://") || strings.HasPrefix(target, "postgresql://")
}

func openStore(target string) (*store, error) {
	if isDSN(target) {
		db, err := pgkit.Open(target, pgkit.Options{}, append(slices.Clone(auth.OrgMigrations), pgSchema...)...)
		if err != nil {
			return nil, err
		}
		return newStore(db), nil
	}
	db, err := sqlitekit.Open(target, false, append([]string{auth.OrgSchema}, schema...)...)
	if err != nil {
		return nil, err
	}
	return newStore(db), nil
}

func newStore(db *sql.DB) *store {
	return &store{db: db, orgs: &auth.OrgStore{DB: db}}
}

func (s *store) Close() error { return s.db.Close() }

func ts(t time.Time) string { return t.UTC().Format(dbkit.TimeLayout) }

// ---- organizations: auth.OrgStore (slug, name, the central's organization id)

var errNotFound = errors.New("not found")

// ---- installations: one app installed at a client, with the token it reports with

// components the platform receives. A new one also needs its kinds in ingest.go.
var components = map[string]bool{"registra": true, "rastreia": true, "atualiza": true, "monitora": true, "fareja": true, "inspeciona": true, "valida": true, "atende": true}

const tokenPrefix = "vo1_"

func hashToken(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

type installation struct {
	ID         int64
	Org        string
	Component  string
	Name       string
	CreatedAt  time.Time
	LastSeenAt time.Time
	AppVersion string
	Instance   string
	RevokedAt  time.Time
	PanelURL   string // the app's own panel (panel_links), "" when none was set
	Runtime    string // where it runs (report.Runtime*), "" when its last report didn't say
}

// installName is an installation's name, trimmed and checked: one short line.
func installName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 100 || strings.ContainsAny(name, "\r\n\t") {
		return "", errors.New("a name of 1 to 100 characters, one line")
	}
	return name, nil
}

// addInstallation creates an installation and returns its token, shown once: only its hash
// is kept (a 256-bit random token needs no slow hash).
func (s *store) addInstallation(ctx context.Context, orgSlug, component, name string, now time.Time) (installation, string, error) {
	if _, err := s.orgs.Get(ctx, orgSlug); err != nil {
		return installation{}, "", fmt.Errorf("organization %q: %w", orgSlug, err)
	}
	if !components[component] {
		return installation{}, "", fmt.Errorf("component %q: not one the platform receives", component)
	}
	name, err := installName(name)
	if err != nil {
		return installation{}, "", err
	}
	// One live installation per organization and component: the items are keyed by both, and
	// two registras of one organization would overwrite each other's rounds. Rotating a token
	// is revoke, then add.
	var live int
	if err := s.db.QueryRowContext(ctx, s.q(`SELECT COUNT(*) FROM installations WHERE org = ? AND component = ? AND revoked_at IS NULL`),
		orgSlug, component).Scan(&live); err != nil {
		return installation{}, "", err
	}
	if live > 0 {
		return installation{}, "", fmt.Errorf("%s already has a live %s installation: revoke it first (centraliza install revoke <id>)", orgSlug, component)
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return installation{}, "", err
	}
	token := tokenPrefix + base64.RawURLEncoding.EncodeToString(b)
	in := installation{Org: orgSlug, Component: component, Name: name, CreatedAt: now}
	q := `INSERT INTO installations (org, component, name, token_hash, created_at) VALUES (?, ?, ?, ?, ?)`
	if dbkit.IsPostgres(s.db) {
		err := s.db.QueryRowContext(ctx, s.q(q+` RETURNING id`), orgSlug, component, name, hashToken(token), ts(now)).Scan(&in.ID)
		return in, token, err
	}
	res, err := s.db.ExecContext(ctx, s.q(q), orgSlug, component, name, hashToken(token), ts(now))
	if err != nil {
		return in, "", err
	}
	in.ID, err = res.LastInsertId()
	return in, token, err
}

const installationCols = `i.id, i.org, i.component, i.name, i.created_at, i.last_seen_at, i.app_version, i.instance, i.revoked_at, COALESCE(l.url, ''), COALESCE(r.runtime, '')`

// installationsFrom joins each installation to its panel link and its runtime, if it has them.
const installationsFrom = ` FROM installations i LEFT JOIN panel_links l ON l.installation_id = i.id
  LEFT JOIN runtimes r ON r.installation_id = i.id`

func scanInstallation(sc interface{ Scan(...any) error }) (installation, error) {
	var in installation
	var created, seen, revoked sql.NullString
	err := sc.Scan(&in.ID, &in.Org, &in.Component, &in.Name, &created, &seen, &in.AppVersion, &in.Instance, &revoked, &in.PanelURL, &in.Runtime)
	in.CreatedAt, in.LastSeenAt, in.RevokedAt = dbkit.ParseTime(created), dbkit.ParseTime(seen), dbkit.ParseTime(revoked)
	return in, err
}

// installationByToken finds the live installation a token belongs to.
func (s *store) installationByToken(ctx context.Context, token string) (installation, error) {
	if !strings.HasPrefix(token, tokenPrefix) || len(token) > 100 {
		return installation{}, errNotFound
	}
	in, err := scanInstallation(s.db.QueryRowContext(ctx, s.q(`SELECT `+installationCols+installationsFrom+`
  WHERE i.token_hash = ? AND i.revoked_at IS NULL`), hashToken(token)))
	if errors.Is(err, sql.ErrNoRows) {
		return in, errNotFound
	}
	return in, err
}

// installations lists them; org "" lists every organization's (the command line, a global admin).
func (s *store) installations(ctx context.Context, orgSlug string) ([]installation, error) {
	q, args := `SELECT `+installationCols+installationsFrom+` ORDER BY i.org, i.id`, []any{}
	if orgSlug != "" {
		q, args = `SELECT `+installationCols+installationsFrom+` WHERE i.org = ? ORDER BY i.id`, []any{orgSlug}
	}
	rows, err := s.db.QueryContext(ctx, s.q(q), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []installation
	for rows.Next() {
		in, err := scanInstallation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, in)
	}
	return out, rows.Err()
}

func (s *store) revokeInstallation(ctx context.Context, id int64, now time.Time) error {
	res, err := s.db.ExecContext(ctx, s.q(`UPDATE installations SET revoked_at = ? WHERE id = ? AND revoked_at IS NULL`), ts(now), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errNotFound
	}
	return nil
}

// renameInstallation changes a live installation's name and nothing else: the token and what the
// app sent stay (items are keyed by organization and component).
func (s *store) renameInstallation(ctx context.Context, id int64, name string) (string, error) {
	name, err := installName(name)
	if err != nil {
		return "", err
	}
	res, err := s.db.ExecContext(ctx, s.q(`UPDATE installations SET name = ? WHERE id = ? AND revoked_at IS NULL`), name, id)
	if err != nil {
		return "", err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return "", errNotFound
	}
	return name, nil
}

// checkPanelURL: an http(s) address with a host, no credentials, one short line. The link is
// set by the operator, but it lands on every member's pages, so it is held to what a link
// there may be. http is allowed: a panel on an internal network often has no TLS, and the
// person reaches it from there or over the VPN.
func checkPanelURL(raw string) error {
	if len(raw) > 300 || strings.ContainsAny(raw, " \r\n\t\"'<>\\") {
		return errors.New("a panel address of at most 300 characters, with no spaces or quotes")
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil || u.Opaque != "" {
		return errors.New("a panel address like https://panel.example.org/ (http or https, a host, no user or password)")
	}
	return nil
}

// setPanelURL sets the panel address of a live installation; "" removes it.
func (s *store) setPanelURL(ctx context.Context, id int64, raw string) error {
	var live int
	if err := s.db.QueryRowContext(ctx, s.q(`SELECT COUNT(*) FROM installations WHERE id = ? AND revoked_at IS NULL`), id).Scan(&live); err != nil {
		return err
	}
	if live == 0 {
		return errNotFound
	}
	if raw == "" {
		_, err := s.db.ExecContext(ctx, s.q(`DELETE FROM panel_links WHERE installation_id = ?`), id)
		return err
	}
	if err := checkPanelURL(raw); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, s.q(`INSERT INTO panel_links (installation_id, url) VALUES (?, ?)
  ON CONFLICT (installation_id) DO UPDATE SET url = excluded.url`), id, raw)
	return err
}

// ---- what the installations report

// storedItem is the latest state of one key, as an installation sent it.
type storedItem struct {
	Kind       string
	Key        string
	At         time.Time
	Data       string
	ReceivedAt time.Time
}

// latest lists an organization's items of one component and kind, newest first, at most limit.
func (s *store) latest(ctx context.Context, orgSlug, component, kind string, limit int) ([]storedItem, error) {
	items, _, err := s.window(ctx, orgSlug, component, kind, limit, limit*report.MaxItemData)
	return items, err
}

// window lists an organization's items of one component and kind, newest first: at most limit
// items and, counted in the database, at most budget bytes of their data (Strix vuln-0003,
// 20/12: a read must not decode everything 20,000 keys may hold). The older items stay stored
// but are not read. total is how many items the kind has.
func (s *store) window(ctx context.Context, orgSlug, component, kind string, limit, budget int) (items []storedItem, total int, err error) {
	rows, err := s.db.QueryContext(ctx, s.q(`SELECT kind, key, at, data, received_at, total FROM (
  SELECT kind, key, at, data, received_at, COUNT(*) OVER () AS total,
    SUM(OCTET_LENGTH(data)) OVER (ORDER BY at DESC, key DESC ROWS UNBOUNDED PRECEDING) AS upto
  FROM items WHERE org = ? AND component = ? AND kind = ?) t
  WHERE upto <= ? ORDER BY at DESC, key DESC LIMIT ?`), orgSlug, component, kind, budget, limit)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var it storedItem
		var at, rec sql.NullString
		if err := rows.Scan(&it.Kind, &it.Key, &at, &it.Data, &rec, &total); err != nil {
			return nil, 0, err
		}
		it.At, it.ReceivedAt = dbkit.ParseTime(at), dbkit.ParseTime(rec)
		items = append(items, it)
	}
	return items, total, rows.Err()
}

// pruneBatches forgets batch ids older than keep: a client resends an unacknowledged batch
// within minutes or hours, never weeks later.
func (s *store) pruneBatches(ctx context.Context, before time.Time) error {
	_, err := s.db.ExecContext(ctx, s.q(`DELETE FROM batches WHERE received_at < ?`), ts(before))
	return err
}

// ---- people_log: the platform's own record of who invited, changed or removed whom
// (decision 0003). The central only sees the invitations service's machine user.

type peopleLog struct {
	Org, Actor, Action, Target, Role string
	At                               time.Time
}

func (s *store) addPeopleLog(ctx context.Context, l peopleLog) error {
	_, err := s.db.ExecContext(ctx, s.q(`INSERT INTO people_log (org, actor, action, target, role, at) VALUES (?, ?, ?, ?, ?, ?)`),
		l.Org, l.Actor, l.Action, l.Target, l.Role, ts(l.At))
	return err
}

// peopleLog is the organization's latest changes, newest first.
func (s *store) peopleLog(ctx context.Context, orgSlug string, limit int) ([]peopleLog, error) {
	rows, err := s.db.QueryContext(ctx, s.q(`SELECT org, actor, action, target, role, at FROM people_log WHERE org = ? ORDER BY id DESC LIMIT ?`), orgSlug, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []peopleLog
	for rows.Next() {
		var l peopleLog
		var at sql.NullString
		if err := rows.Scan(&l.Org, &l.Actor, &l.Action, &l.Target, &l.Role, &at); err != nil {
			return nil, err
		}
		l.At = dbkit.ParseTime(at)
		out = append(out, l)
	}
	return out, rows.Err()
}
