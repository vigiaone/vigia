# 0011. One name, centraliza: prefix, file, image and containers; the invitations service reads the file

- Status: Accepted
- Date: 2026-12-22
- Settles: what [0010](0010-config-yaml-only.md) left open (the invitations service's settings)
- Follows: go-app-template's decisions 0003 (file only) and 0004 (names and files)

## Context

The repository is `open/vigia/centraliza`, but up to 0.14 everything else still carried an older
name: the variables `VIGIA_ONE_*`, the settings file `vigia.yaml` (the product's name, not the
app's), the binary and image `vigia-one`, the containers `vigia-one` and `vigia-one-invites`.
go-app-template 0004 derives every name from the repository's. The invitations service still
read about nine settings from `invites.env`, mixed with the central's machine token, which 0010
left as an open question (no file format, no mount, no reload story without a database).

## Decision

- **Prefix `CENTRALIZA_`.** The environment holds `CENTRALIZA_LISTEN`, `_DATA_DIR`, `_DB`,
  `_CONFIG`, the secrets `_SECRET`, `_AUTH_KEY`, `_CLIENT_SECRET`, `_INVITES_TOKEN`,
  `_INVITES_CENTRAL_TOKEN`, and whatever a `*_env` key names. goweb's sign-in is read with the
  prefix `CENTRALIZA` through `fileSettings.over`, as before.
- **Every 0.14 name refuses the start**, of the server, every command and `centraliza invites`
  (not `-healthcheck`), before anything opens, all at once and never with a value: a place or
  a secret says "VIGIA_ONE_X is no longer read: rename it to CENTRALIZA_X"; a setting names its
  key (`set lang in centraliza.yaml`, `set invites_service.project in centraliza.yaml`). A
  `*_env` key that names a `VIGIA_ONE_*` variable is refused when the file loads. The list is
  explicit (`renamedEnv`, `fileKeys`, `invitesKeys`), not a prefix scan; `over` hands no
  `VIGIA_ONE_*` name to goweb either.
- **The settings file is `centraliza.yaml`**, in `/etc/centraliza/config/`, mounted read-only at
  `/config` in both containers.
- **The invitations service reads `invites_service:` of the same file.** One file per app (0004),
  so no second format. The panel decodes the section strictly and ignores it; the service
  decodes the whole file strictly (a file one process takes, the other takes too) and checks
  only its section. It has no database, hence no last good copy and no reload: it reads the
  file at start and refuses to start on one that does not load, naming the key. A change needs
  its restart. Its environment keeps only `CENTRALIZA_LISTEN`, `CENTRALIZA_CONFIG`, the
  platform's token (the variable the panel's `invites.token_env` names, so both sides read the
  same one) and `CENTRALIZA_INVITES_CENTRAL_TOKEN`. Its former variables, under either prefix,
  refuse the start with their key.
- **Binary and image `centraliza`** (`registry.gutocarvalho.net/images/centraliza`; the CI's
  `IMAGE` is the one line that changes); containers `centraliza` and `centraliza-invites`,
  networks `centraliza` and `centraliza-invites`; `panel.env` (and `db.env` for the DSN) and
  `invites.env`, one per process.
- **The identity stays.** goweb's app name `vigia-one` (the cookies `__Host-vigia-one*` and the
  label they are signed with), `vigia-one-lang`, the API token prefix `vigia-one_`, the
  installation tokens `vo1_` and their sha256, `tokens.json`, `sessions.json`, `users.json`,
  the TOTP sealing key (sha256 of `CENTRALIZA_AUTH_KEY`, the same bytes as before), the
  default SQLite file `vigia-one.db`, the tables, the PostgreSQL migrations `vigia-one-1..3`,
  the ingest path and its Bearer token (`VIGIA_CENTRAL_TOKEN` on the apps' side, a name they
  share and centraliza never reads), the callback the central has registered, the invitations
  service's routes and actor form. `identity_test.go` pins them, was written on 0.14 and passes
  unchanged on 1.0; it names variables only through `idVar` (`identity_env_test.go`), the one
  test file a rename edits.

## Consequences

- One breaking release, 1.0.0. The upgrade is moving files and renaming variables in place,
  never regenerating a secret (CHANGELOG > 1.0.0 > Upgrading).
- A forgotten old variable is loud on the next start; the message says the exact fix.
- The invitations service now needs the config mount; its settings sit next to the panel's,
  and only its two secrets stay in its env file.
- `/release-notes.json` names the app `centraliza` (nothing reads that field).
