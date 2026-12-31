# Changelog

All notable changes to centraliza (vigia-one up to 0.14). Versions follow
[SemVer](https://semver.org/); images are published as
`registry.gutocarvalho.net/images/centraliza:<version>-<build>` (`images/vigia-one` up to 0.14).


## 1.18.1 — 2026-12-31

### Changed
- "Report a problem" is quieter: a line of text with two links above the footer, no longer a box, and a plain button at
  the top. ui 0.9.0.

## 1.18.0 — 2026-12-30

### Added
- "Report a problem" in the header, and a block above the footer to report a problem or ask for a feature on
  [Relata](https://relata.gutocarvalho.net), where an e-mail address is enough. The sign-in page has them too.
  They are links with the app's name and version, and nothing is sent until a click. `feedback.show: false` takes them
  off and `feedback.url` names another Relata.

### Changed
- "Report a problem" is at the end of the modules' line.
- goweb 0.56.0 and the family's ui 0.8.0.

## 1.17.1 — 2026-12-30

### Changed
- The Rastreia page no longer calls every flaw critical: from rastreia 1.7.0, a product can also ask for the
  high ones. The score still tells them apart.

## 1.17.0 — 2026-12-30

### Added
- A read-only **Connections** page in each organization's menu (`/<org>/connections`): the apps the
  organization reaches with the same sign-in — this platform, and **Sonda** when `centraliza.yaml` names
  it — each showing your own role, and the role map (owner / admin / editor / viewer), which is the same
  across them. It only shows; who enters and with which role is still set at the central, and admins get a
  link to the People page from here (decision 0015).

## 1.16.2 — 2026-12-29

### Changed
- The link to **Sonda** is again a plain one, beside the modules.

## 1.16.1 — 2026-12-29

### Changed
- The link to **Sonda** has the shape of the organization's badge, at the far end of the modules.

## 1.16.0 — 2026-12-29

### Added
- **Sonda** in the modules' menu, for the organizations `centraliza.yaml` names in the new key `sonda`: a link
  to the organization's panel there. When Sonda uses the same central sign-in, the person and the role are the same.

## 1.15.1 — 2026-12-27

### Changed
- Registra's rounds are labelled community, internal or both; the labels were the names of the services of
  Vigia's authors.

## 1.15.0 — 2026-12-27

### Added
- **Agent**, next to People in an organization's menu: how to work on it with an agent, for everyone
  with a role there. The start is on the page; the guide, the vault, the keys and the skill are in
  [open/vigia/agente](https://gitlab.gutocarvalho.net/open/vigia/agente).

### Changed
- The README says first that Vigia's goal is to be used by an agent, through the API.

## 1.14.2 — 2026-12-27

### Fixed
- The two lines of the organization's menu and the page's title start at the same place.

## 1.14.1 — 2026-12-27

### Changed
- The running version sits under the name at the top, aligned to its right end (open/base/ui 0.6.2).

## 1.14.0 — 2026-12-27

### Changed
- The menu of an organization's pages is on two lines: its overview and its people above, only the
  modules below, with room for more of them. While the page scrolls the modules stay at the top.

### Fixed
- In the modules' tables a name is no longer cut in the middle of a word ("forgej-o"), and a date stays on
  one line.

## 1.13.1 — 2026-12-27

### Changed
- An installation outside a container shows as "Host" in the list ("Directly on the machine" before).

## 1.13.0 — 2026-12-27

### Added
- The footer says where vigia runs (Kubernetes, Docker, Podman or directly on the machine).

### Changed
- A new version of vigia itself shows at the top of every organization page, for global
  administrators, as in the modules. The lookup is goweb's `release` (0.41), the same one they use.

## 1.12.0 — 2026-12-27

### Added
- The list of installations shows the version each module runs beside the latest stable one, and
  where it runs (Kubernetes, Docker, Podman or directly on the machine), which the modules detect
  and send from goweb 0.40 on. A module with a new version is marked, and the organization's owners
  and administrators see a notice. The API has `latest_version`, `update_available` and `runtime`.
- Once a day the platform looks up the latest versions in the public repositories and registry
  ([decision 0013](docs/decisions/0013-latest-versions.md)). It sends nothing about the
  installation; `updates.check: false` turns it off.
- The version that runs, beside the name at the top of every page.

### Changed
- The README says it: vigia is made and tested for containers, and running the binary directly on a
  machine is not recommended.

## 1.11.4 — 2026-12-27

### Changed
- Every module's page is titled with the question it answers, as the registra and rastreia ones.

## 1.11.3 — 2026-12-27

### Changed
- The rastreia page is titled "Is anything vulnerable?" (it was "Vulnerabilities").

## 1.11.2 — 2026-12-27

### Changed
- The registra page is titled "What was updated?" (it was "Audit").

## 1.11.1 — 2026-12-27

### Changed
- The brand is the lookout tower, in the header and on the browser's tab (which had no icon).

## 1.11.0 — 2026-12-27

### Added
- A lookout tower, the picture of vigia.one's new home, behind the entrance and the error pages: at
  dusk in the dark theme, at dawn in the light one. Pages with data don't have it.
- The entrance has a button to sign in, beside the one in the menu.
- An organization with no module yet says so on a card of its own, with a link to the modules.

## 1.10.0 — 2026-12-27

### Added
- atende reports here: the component `atende` (installations with `centraliza install add <org>
  atende ...`), its kind `round` (goweb 0.39.0, checked strictly), the `/<org>/atende` page and
  `GET /api/v1/orgs/{org}/atende`: issues, pull requests and security alerts open on the
  repositories' mirrors, by forge. Counts only.

## 1.9.0 — 2026-12-27

### Added
- A bar with the organization's pages at the top of every one of them, the current one marked:
  going from a module to another no longer passes through the organization's page. It stays in
  view while the page scrolls (on a narrow screen it doesn't, to leave room for the page).

### Changed
- The organization's page no longer has the modules' buttons: the bar has them.

## 1.8.1 — 2026-12-25

### Added
- The pages of the modules that build on other projects or public sources say which, with links.

## 1.8.0 — 2026-12-24

### Added
- `centraliza install rename <id> <name>`: an installation's name can change, for example when the
  app moves to another machine. Its token and everything it has sent stay.

## 1.7.0 — 2026-12-23

### Added
- valida reports here: the component `valida` (installations with `centraliza install add <org>
  valida ...`), its kind `round` (goweb 0.38.0, one item per finished scan, checked strictly) and
  the `/<org>/valida` page: each target's last scan, whether it counts and why not, open findings by
  severity, and the last executions. Counts only: no address, test or path. Also
  `GET /api/v1/orgs/{org}/valida`. A valida that has not sent for eight days shows as quiet.

## 1.6.0 — 2026-12-23

### Added
- The platform can run more than one replica: with `CENTRALIZA_AUTH_DB` the API tokens, ended
  sessions, local accounts and failed sign-ins are in a database instead of files. What the files
  hold is taken in at the first start. Without the variable nothing changes. The invitations
  service still runs as one.

## 1.5.0 — 2026-12-22

### Added
- inspeciona reports here: the component `inspeciona` (installations with `centraliza install add
  <org> inspeciona ...`), its kind `cluster` (goweb 0.37.0, one item per Kubernetes cluster, each
  collection replacing the one before, checked strictly) and the `/<org>/inspeciona` page: open
  findings by kind and severity, what appeared and was resolved, images to rebuild, and the link
  to inspeciona's own panel. Counts only: no image, workload or CVE. Also
  `GET /api/v1/orgs/{org}/inspeciona`. An inspeciona that has not sent for two days shows as quiet.

## 1.4.0 — 2026-12-22

### Added
- `/livez` and `/readyz`, for Kubernetes: the first says the process answers, the second that it
  can take requests (its database answers and it is not stopping). `/healthz` stays as it was.

### Fixed
- Stopping or updating the app no longer cuts the requests it was still answering.

## 1.3.0 — 2026-12-22

### Added
- **`/metrics` for Prometheus**, on a port of its own: `metrics.listen` in `centraliza.yaml` (e.g. `":9090"`), off
  when left out. It has the requests by route and the checks of `/api/v1/health`
  (`app_health_status`: 0 ok, 1 degraded, 2 down). It asks for no token, so publish it on
  127.0.0.1 only; the app's own port never has it.

### Changed
- The server logs one JSON object per line (`time`, `level`, `msg`, `app`, `version`) when the
  output is not a terminal; a panic and a failed start are level ERROR. The commands keep plain text.
- The invitations service (`centraliza invites`) logs JSON too; it has no `/metrics`.
- goweb 0.32.1 (its decision 0018), Go 1.27.

## 1.2.0 — 2026-12-22

### Added
- fareja reports here: the component `fareja` (installations with `centraliza install add <org>
  fareja ...`), its kind `forge` (goweb 0.31.0, one item per forge, each round replacing the one
  before, checked strictly: counts that add up, known states, at most 16 kinds) and the
  `/<org>/fareja` page with the last round of each forge, its open findings by kind and the
  link to fareja's own panel. Counts only: the details stay behind fareja's sign-in. Also
  `GET /api/v1/orgs/{org}/fareja`. A fareja that has not sent for two days shows as quiet.

## 1.1.0 — 2026-12-22

### Added
- The Monitora page says what monitora watches: each built-in check with what it measures and
  when it alerts at the limits in use (in the reader's language), how many checks of each
  declared type, and what stays with Uptime Kuma. monitora 4.1 sends it (goweb 0.30.0's
  `watches` and `declared`); an older monitora's status shows the page as before. The ingest
  checks the new fields (both languages, plain text, at most 50 of each, a declared type once).

## 1.0.0 — 2026-12-22

**Breaking.** Everything is named centraliza now: the variables (`CENTRALIZA_*`), the settings
file (`centraliza.yaml`), the command and the image (`registry.gutocarvalho.net/images/centraliza`).
The invitations service takes its settings from the same file. Anything still under a 0.14 name
stops the start and says exactly what to rename. Accounts, sessions, API tokens, the apps'
installation tokens and the data are untouched.

### Breaking
- **The variables are `CENTRALIZA_*`** (decision 0011): `CENTRALIZA_LISTEN`, `CENTRALIZA_DATA_DIR`,
  `CENTRALIZA_DB`, `CENTRALIZA_CONFIG`, `CENTRALIZA_SECRET`, `CENTRALIZA_AUTH_KEY`,
  `CENTRALIZA_CLIENT_SECRET`, `CENTRALIZA_INVITES_TOKEN` and, for the invitations service,
  `CENTRALIZA_INVITES_CENTRAL_TOKEN`. Each `VIGIA_ONE_<X>` still set stops the server, the
  commands and `centraliza invites` (not the container healthcheck) with
  `VIGIA_ONE_<X> is no longer read: rename it to CENTRALIZA_<X>`; a former setting under either
  name points to its key. All are listed at once, never with their values.
- **The settings file is `centraliza.yaml`** (was `vigia.yaml`). Only the name changes, and only
  in the examples and docs: the server reads whatever file `CENTRALIZA_CONFIG` names. A `*_env`
  key that names a `VIGIA_ONE_*` variable (for example
  `invites.token_env: VIGIA_ONE_INVITES_TOKEN`) is refused when the file loads.
- **The invitations service's settings move to `invites_service:`** in that same file:
  `central_url`, `central_host`, `project`, `people_org`, `admin_org`, `login_url`,
  `global_admins` (a list of user ids), `source`, `app_name`, `per_org_hour`, `total_hour`. The
  service now needs `CENTRALIZA_CONFIG` and the config directory mounted. It reads the file at
  start (restart it after a change) and refuses to start on a file that doesn't load. Its
  environment keeps only `CENTRALIZA_LISTEN`, `CENTRALIZA_CONFIG`, `CENTRALIZA_INVITES_TOKEN` (or
  the variable `invites.token_env` names, the same on both sides) and
  `CENTRALIZA_INVITES_CENTRAL_TOKEN`. `VIGIA_ONE_INVITES_PROJECT` and the other former settings,
  under either prefix, stop it and name their key.
- **The binary and the image are `centraliza`**: `/centraliza` in the image, so
  `docker exec <container> /centraliza org list`, and
  `registry.gutocarvalho.net/images/centraliza:1.0.0-<build>`. The container command for the
  invitations service is still `invites`.

### Changed
- The examples follow the standard's names: `panel.env.example` (was `vigia.env.example`),
  `invites.env.example` (secrets only), `config.example.yaml` with `invites_service:`,
  compose services `centraliza` and `invites` both mounting `./config:/config:ro`,
  `CENTRALIZA_IMAGE` and `CENTRALIZA_PORT` in `.env`. The example stack's `bootstrap.py` writes
  `state/config/centraliza.yaml`, `state/panel.env` and `state/invites.env`.
- `/release-notes.json` names the app `centraliza`.

### Kept
- The sign-in cookies `__Host-vigia-one*` (and the label they are signed with), `vigia-one-lang`,
  the session secret, `sessions.json`, `users.json` and the TOTP sealing key: nobody is signed
  out and second factors keep working.
- API tokens `vigia-one_...` (`tokens.json`) and the apps' installation tokens `vo1_...`: the
  apps keep sending to `POST /api/ingest/v1/{component}` with their `VIGIA_CENTRAL_TOKEN`,
  unchanged.
- The default SQLite file `vigia-one.db`, the tables and the PostgreSQL migrations
  (`vigia-one-1..3`); the database role and name are yours and don't change.
- The OIDC callback (`<base_url>/auth/callback`), the invitations service's routes and token.
  `identity_test.go` pins all of this; it was written on 0.14 and passes unchanged.

### Upgrading

From 0.14 (settings already in the file). Take a copy first, then on the host:

1. Rename the variables in place, never making a new secret (a new `CENTRALIZA_SECRET` signs
   everyone out; a new `CENTRALIZA_AUTH_KEY` makes second factors unreadable):

   ```sh
   sed -i 's/^VIGIA_ONE_/CENTRALIZA_/' panel.env      # was vigia.env (mv vigia.env panel.env)
   ```

   and point `CENTRALIZA_CONFIG` at the renamed file (`/config/centraliza.yaml`).
2. Rename the file: `mv config/vigia.yaml config/centraliza.yaml`. If `invites.token_env` or
   `sign_in.client_secret_env` names a `VIGIA_ONE_*` variable, name the `CENTRALIZA_*` one (or
   drop the key for the default).
3. The invitations service: move each `VIGIA_ONE_INVITES_<KEY>` setting of `invites.env` to
   `invites_service.<key>` in `centraliza.yaml` (lower case; `GLOBAL_ADMINS=a,b` becomes
   `global_admins: ["a", "b"]`; quotes around the ids are optional), then keep only these in
   `invites.env`:

   ```sh
   CENTRALIZA_LISTEN=:8080
   CENTRALIZA_CONFIG=/config/centraliza.yaml
   CENTRALIZA_INVITES_TOKEN=...            # was VIGIA_ONE_INVITES_TOKEN, same value
   CENTRALIZA_INVITES_CENTRAL_TOKEN=...    # was VIGIA_ONE_INVITES_CENTRAL_TOKEN, same value
   ```

   and mount the config directory in its container too (`-v <config dir>:/config:ro`).
4. If you renamed the invitations container, update `invites.url` to its new name.
5. Pull `images/centraliza:1.0.0-<build>`, recreate both containers, and check: nothing
   from the environment is refused, and the log says
   `config: /config/centraliza.yaml (<digest>), sets ...`, not "running on the last good copy"
   (that copy is the old file). `centraliza invites` logs `listening on :8080`.
6. Check first, names only (prints nothing when ready):

   ```sh
   cut -d= -f1 panel.env invites.env | grep '^VIGIA_ONE_'
   grep -nE '_env: *"?VIGIA_ONE_' config/centraliza.yaml
   ```

Rolling back: the old files and the 0.14 image together (1.0 changes nothing in the database).
With compose: `docker compose down` first, on the old `docker-compose.yml` (its service was
`vigia`; left running, it keeps the port and the new `centraliza` service cannot start; or
`docker compose up -d --remove-orphans` after). Then take the new `docker-compose.yml`, `mv vigia.env panel.env`, rename its variables
as in step 1, rename `config/vigia.yaml` and move `invites.env`'s settings as in step 3;
`VIGIA_ONE_IMAGE`/`VIGIA_ONE_PORT` in `.env` become `CENTRALIZA_IMAGE`/`CENTRALIZA_PORT`.


## 0.14.0 — 2026-12-21

**Breaking:** settings come only from `vigia.yaml`. If your environment already holds only
`VIGIA_ONE_LISTEN`, `VIGIA_ONE_DATA_DIR`, `VIGIA_ONE_DB`, `VIGIA_ONE_CONFIG` and the secrets,
nothing changes for you. The invitations service (`vigia-one invites`) doesn't change.

### Breaking
- **`VIGIA_ONE_CONFIG` is required** by the server and by the `vigia-one` commands (`org`,
  `install`, `token`, `user`). Without it they stop and say where the settings went.
- **The environment no longer fills in settings** (decision 0010, superseding 0009's fallback).
  A key `vigia.yaml` leaves out takes its default, never a `VIGIA_ONE_*` variable. The
  environment holds only `VIGIA_ONE_LISTEN`, `VIGIA_ONE_DATA_DIR`, `VIGIA_ONE_DB`,
  `VIGIA_ONE_CONFIG` and the secrets: `VIGIA_ONE_SECRET`, `VIGIA_ONE_AUTH_KEY`,
  `VIGIA_ONE_CLIENT_SECRET`, `VIGIA_ONE_INVITES_TOKEN` (or the variables
  `sign_in.client_secret_env` and `invites.token_env` name).
- **A former setting variable refuses the start.** If `VIGIA_ONE_LANG`, `VIGIA_ONE_AUTH`,
  `VIGIA_ONE_BASE_URL` or any other variable that 0.13 still read is set, vigia and its
  commands stop. The message names each one with its `vigia.yaml` key, never its value. An
  ignored variable would only look like it counts.

### Changed
- `vigia.env.example` lists only the environment: where vigia runs and its secrets.
  `docker-compose.yml` mounts `./config` read-only and sets `VIGIA_ONE_CONFIG=/config/vigia.yaml`.
  The local stack (`examples/stack`) writes its settings to `state/config/vigia.yaml`.
- Errors about the settings name the `vigia.yaml` key (`base_url`, `sign_in.type`, ...), even for
  a key the file leaves out.

### Upgrading
1. Before you upgrade, on 0.13, read the start log. A line
   `config: still from the environment, not in the file: ...` lists the settings to move. Put
   each one in `vigia.yaml` (`config.example.yaml` has every key, and the README's table maps
   the old variables to keys). No line means nothing to move.
2. Remove those variables from the env file. Keep only `VIGIA_ONE_LISTEN`,
   `VIGIA_ONE_DATA_DIR`, `VIGIA_ONE_DB`, `VIGIA_ONE_CONFIG` and the secrets.
3. Still without `VIGIA_ONE_CONFIG`? Write `vigia.yaml` first ("Adopting the file" under
   0.13.0), then upgrade.
4. Upgrade and read the log: `config: <path> (<digest>), sets ...`. On a refusal, the message
   names what is left in the environment and the key it goes to.
5. With compose: `mkdir -p config && cp config.example.yaml config/vigia.yaml`, move the
   settings from `vigia.env` into it (`chmod 0644`, no secret in it), and take the new
   `docker-compose.yml`.

## 0.13.0 — 2026-12-21

No setting to change: without `VIGIA_ONE_CONFIG` vigia starts exactly as 0.12.0, from the
environment, and so does `vigia-one invites`. One table more in the platform's database
(`confkit_last_good`), made at start.

### Added
- **Settings in one file, `vigia.yaml`** (decision 0009). `VIGIA_ONE_CONFIG` names it;
  `config.example.yaml` has every key, commented, sign-in included (`sign_in:` with the same
  settings as the `VIGIA_ONE_*` sign-in variables). Unknown keys are refused, and an error names
  the key, never the value. Secrets stay in the environment; `sign_in.client_secret_env` and
  `invites.token_env` can read one from another variable.
- **Reload.** vigia reads the file again every 30 s. `lang` changes at once; any other change
  waits for a restart, and the log says which keys. A file that doesn't load is refused, the log
  says why, and the last good one stays in use. Its copy is kept in the database, so a restart
  on a broken file starts on it.

### Changed
- With a file, a key it sets wins over its `VIGIA_ONE_*` variable, and the variables still fill
  in what it leaves out. The start log lists them (`config: still from the environment, ...`).
  **Reading settings from the environment goes away in the next major:** by then every setting
  marked `[vigia.yaml: key]` in `vigia.env.example` must be in the file.
- The `vigia-one` commands (`org`, `install`, `token`, `user`) read the same file as the
  server, so `vigia-one user` manages the accounts of the sign-in the file describes.
- Decision 0007 (settings only from the environment) is superseded by 0009.

### Adopting the file
- Write `vigia.yaml` from `config.example.yaml` with your current values: one key for each
  variable marked `[vigia.yaml: ...]` in `vigia.env.example`. Leave the secrets out.
- Put it in a directory the container user (65532) can read, mount the directory read-only
  (e.g. `/etc/vigia-one/config:/config:ro`) and set `VIGIA_ONE_CONFIG=/config/vigia.yaml`.
  Replace the file by writing a new one and renaming it over the old.
- Restart and read the log: `config: <path> (<digest>), sets ...`, and no
  `still from the environment` line once every setting is in the file.
- Then delete those variables from the env file, keeping `VIGIA_ONE_LISTEN`,
  `VIGIA_ONE_DATA_DIR`, `VIGIA_ONE_DB`, `VIGIA_ONE_CONFIG`, `VIGIA_ONE_SECRET`,
  `VIGIA_ONE_CLIENT_SECRET` and `VIGIA_ONE_INVITES_TOKEN`. The invitations service's env file
  doesn't change.

## 0.12.0 — 2026-12-21

### Added
- The API's list of organizations (`GET /api/v1/orgs`) is paged like the other lists: it
  takes `limit` (1–200, default 50) and `offset`, and answers them beside `items` and `total`.
  A client that reads `items` and `total` works as before.

### Fixed
- `vigia-one user` manages the accounts the server signs in. It read only
  `VIGIA_ONE_AUTH_KEY`, so with the sign-in in a file (`VIGIA_ONE_AUTH_CONFIG`) whose local
  provider has its own id, deleting or disabling an account left the tokens it made on the API
  page in place. It now reads the same sign-in settings as the server (so it needs
  `VIGIA_ONE_SECRET` like the server does) and says so when there are no local accounts to
  manage, as with sign-in only through the central.

### Changed
- Built on goweb 0.28.0, at its new address `open/base/goweb`. No change in behaviour.

## 0.11.2 — 2026-12-21

### Changed
- The repository is now `open/vigia/centraliza`, in the vigia family's group, and the Go module
  path follows. The address app.vigia.one, the image `images/vigia-one`, the command and the
  `VIGIA_ONE_*` variables stay as they were. No change in behaviour; the old addresses redirect.
## 0.11.1 — 2026-12-21

### Changed
- The product and module names are written with a capital letter in every visible text, as on
  vigia.one: Vigia, Monitora, Rastreia, Atualiza and Registra (title, header, footer, page
  introductions, legends and the API page). URLs, commands and the API stay lowercase.

## 0.11.0 — 2026-12-21

### Added
- Each module page (registra, rastreia, atualiza, monitora) links the app's own panel, where
  new alerts and notifications are set up, with a note that the panel has its own sign-in
  and may need the internal network or the VPN. The organization page links it beside the
  installation, and the API returns `panel_url` with each installation. The operator sets it
  with `vigia-one install url <id> <address>` (http or https; `--clear` removes it), and
  `install list` shows it (decision 0006).

## 0.10.1 — 2026-12-20

### Security
- A registra round carries at most 100 items, and each of its texts a bounded size; a bigger
  round is refused (`bad_items`). Before, one round could hold some 21,000 empty items, and a
  registra token could make each read of the organization's registra page or API take
  gigabytes of memory, for every organization on the platform. Real rounds have up to 16.
- The registra and rastreia pages and their API routes read a bounded window of the newest
  data: the newest 1,000 rounds (at most 8 MiB of them) and up to 16 MiB of findings. The
  counters and `total` describe that window; older rounds stay stored.
- An item's `upstream` in the API is a web link (http or https) or empty, as on the page.
  Before, the API returned any value registra sent, `javascript:` included.
- A local global administrator who is demoted loses the API tokens they made on the API page
  (goweb 0.26.0). Before, a demoted administrator kept tokens for every organization for up
  to 30 days. The API now checks the owner of a local account's token on every use: an
  account deleted, disabled, re-created or demoted below the level it had when it made the
  token gets 401. Tokens made before this version are checked only against the viewer level,
  so an administrator demoted earlier should have their tokens revoked
  (`vigia-one token revoke <id>`).

### Fixed
- Removing a person on the people page signs them out and revokes their tokens for the
  organization even when the invitations service's answer is lost after the removal was
  done: the page checks the member list again. Before, the removal looked failed, and a retry
  found no member, so the removed person kept their session and tokens.

## 0.10.0 — 2026-12-20

### Security
- Removing a person from an organization on the people page now also signs them out, on every
  device. Before, their session kept the roles it had at sign-in, and they could still make a
  new 30-day API token for the organization until the session ended. Changing someone's role
  there signs them out too, so a demoted admin no longer keeps admin until the session ends;
  the next sign-in brings the role the central has now.
- Signing out ends the session on the server (goweb 0.25.0): a copied cookie stops working.
  Ended sessions are kept in `<data dir>/sessions.json` (`VIGIA_ONE_SESSIONS_FILE`), so a
  restart doesn't bring them back.
- Deleting or disabling a local account (`vigia-one user ...` or the accounts page) revokes
  the API tokens it made on the API page.
- Nobody gives themselves a role by invitation: inviting one's own address is refused (403
  `self`), as changing or removing one's own role already was. Before, a global administrator
  of the invitations service with no role in an organization could invite their own address
  and become its owner.
- Removing a person from an organization revokes only the API tokens of that exact account.
  Before, an account with the same id at another sign-in provider lost its tokens too.

## 0.9.0 — 2026-12-20

### Added
- rastreia's rounds (goweb 0.24.0, kind `round`): a rastreia from 0.23 on sends its last check
  after every check, with or without news. The organization's page shows its schedule ("a cada
  6 h", "uma vez por dia") instead of "quando há novidade", and it goes quiet after two missed
  checks, so a rastreia that stopped no longer looks active. The rastreia page shows the last
  check under the title.
- API: `GET /api/v1/orgs/{org}/rastreia` returns `round` and `received_at` (null until the first
  round); installations have the cadence `every` with `every_hours`.

## 0.8.1 — 2026-12-20

### Changed
- The API page's look: the routes legend in its own card (it now explains "public" too),
  scopes and errors in color, and the examples colored like an editor. Copy still copies the
  plain text.

## 0.8.0 — 2026-12-20

### Added
- **Make your own token on the API page.** Signed in, open **API** in the menu: give the token
  a name, pick 1, 7 or 30 days and the organizations it reads, and copy it (it shows only
  once). Your tokens are listed there with when they were last used, and you revoke them
  there. Being removed from an organization revokes your tokens for it (decision 0005).
- **The API page looks the same in every app of the family**: how to call, the routes with the
  scope each needs, scopes and errors, examples you copy, parameters. The documentation shows
  to everyone, signed in or not.

## 0.7.0 — 2026-12-20

### Added
- **A read API** (decision 0004), in the family's standard: `/api/v1/orgs`,
  `/api/v1/orgs/{org}` (installations and their state) and one route per app (monitora,
  atualiza, rastreia, registra), plus `/api/v1/health` and the contract at
  `/api/v1/openapi.json`. It returns what the pages show, for scripts, automation and an MCP
  server, without anyone's password. Tokens are made on the server with
  `vigia-one token add <name> --scope read --scope org:<slug>` and read only the organizations
  they name; any other answers like one that doesn't exist.
- **API** in the menu: `/api-docs` says how to get a token and lists every route with its
  parameters, built from the same contract the tests hold against the routes. goweb 0.21.0.

## 0.6.0 — 2026-12-19

### Added
- **monitora** (the fleet monitor, formerly vigia): a new component. Its installations send
  their state after every run (goweb 0.20 `report`, kind `status`, one key `last`): the
  counts and the keys that are not OK. `/<org>/monitora` shows it in monitora's panel look:
  servers, alerting, waiting and measured items, the table of what is out of the ordinary (server,
  check and subject, state, for how long, what it measured, ack) and a legend; a list monitora
  cut to fit says so. The organization's page has the button, the pill and the cadence "every
  run"; a monitora installation silent for over an hour shows as "no signal".

### Changed
- The repository is now `open/gcn/vigia` (formerly vigia-one); the command, the image and the
  `VIGIA_ONE_*` settings keep their names. goweb 0.17.0 → 0.20.1.

## 0.5.3 — 2026-12-19

### Fixed
- The pages named our own sign-in (central.vigia.one) and family (gcn) on every installation:
  the people page and its messages now name the host of `VIGIA_ONE_OIDC_ISSUER`, and the
  page's top line says only "vigia".

### Added
- `examples/stack/`: vigia, its sign-in (Zitadel), the invitations service and a mail catcher
  on your machine with one command (`./start.sh`), with a demo organization and installation.
- Guides: `docs/zitadel.md` (installing the sign-in) and `docs/integration.md` (connecting the apps).

## 0.5.2 — 2026-12-19

### Changed
- The organization's installations in the look of the apps' panels: tiles (installations,
  active, no signal, items lost; the last two light up only when not zero), a section with the
  table (name linking to the app's page with the app's tag, version, "3 h ago" with the date,
  state tags) and a legend. "No signal": an app that reports every round (atualiza) silent for
  over 3 hours, or an installation that never reported; apps that report only on news
  (rastreia, registra) are never marked, and say so.

## 0.5.1 — 2026-12-19

### Changed
- The product is called vigia (vigia.one is only the development domain): the header, the
  title, the footer, the sign-in page and the invitation's name say "vigia"
  (`VIGIA_ONE_INVITES_APP_NAME` defaults to `vigia`).
- The organization's buttons no longer repeat a name: registra is "Auditoria" / "Audit",
  atualiza "Atualizações pendentes" / "Pending updates".

## 0.5.0 — 2026-12-19

### Added
- atualiza as a component: kind `round` (goweb 0.17 `report.AtualizaRound`, one key `last`,
  each round replacing the one before), checked strictly against atualiza's own limits, and the
  page `/<org>/atualiza` in atualiza's panel look: last round, tiles, the lines to update (jump,
  new, stateful, pin, where it runs and how it was found), legend. A button on the
  organization's page.

## 0.4.3 — 2026-12-19

### Changed
- The Vulnerabilities page looks like rastreia's own panel: one table (CVE and summary,
  product, severity, signals, published, seen, fix), rastreia's score badges, "partial fix" and
  "no fix yet" signals, "new" for the last 7 days, and its filters (search, KEV only, no fix
  only), kept across pages. `?f=kev` still works.

## 0.4.2 — 2026-12-19

### Fixed
- Signing in shows which account to use, with another account as a choice
  (`VIGIA_ONE_OIDC_PROMPT=select_account`): the central kept going straight into the last
  account, even after "Sair".

## 0.4.1 — 2026-12-19

### Fixed
- "Sair" also ends the session at the central sign-in (with `VIGIA_ONE_OIDC_END_SESSION=on`):
  before, the next sign-in went straight back into the same account, with no way to choose
  another one.

## 0.4.0 — 2026-12-19

### Added
- Vulnerabilities page (`/<org>/rastreia`): the critical flaws the organization's rastreia
  found, newest first, with the score, whether it is already exploited (CISA KEV), the fixed
  version and a link to the advisory; counters for new in 7 days, exploited and total; a
  filter for the exploited ones; 25 per page. A button on the organization's page leads there.
- Installations for rastreia (`vigia-one install add <org> rastreia <name>`). Its data is
  checked strictly: web links only, a score from 0 to 10, bounded lengths.

### Changed
- The updates page reads every round the organization has (up to the per-kind limit), not
  only the latest 200.
- A batch with more than 64 kinds of drop counts is refused as a whole (goweb 0.14).

## 0.3.5 — 2026-12-19

### Fixed
- Invitations: a role change counts as visible on positive evidence, the grant's sequence at
  the central (returned by the write; a search showing that sequence or a later one has it),
  not on "anything but the old roles". Measured on Zitadel 4.22: the write returns the
  grant's new sequence and the search shows it.

## 0.3.4 — 2026-12-19

### Fixed
- Invitations: no timer on a change the central has not shown (0.3.3's 2 minutes judged on a
  list that could still be stale). A role change counts as visible once the search no longer
  shows the roles from before it (the new role, a later change at the central, or the grant
  gone); a removal once the grant is gone. Until then the organization's changes are refused;
  a restart clears it.

## 0.3.3 — 2026-12-19

### Fixed
- Invitations: a change the central never shows (it was changed there meanwhile) blocks the
  organization's changes for at most 2 minutes; a role change whose grant was removed counts
  as done. Reads are never blocked.

## 0.3.2 — 2026-12-19

### Security
- Invitations: the wait after a role change or removal no longer ends when the caller hangs
  up, and a change the central still does not show after it blocks the organization's next
  change (503, try again) until it does, instead of letting it be judged on old data.

## 0.3.1 — 2026-12-19

### Security
- Ingest: drop counts are kept only for the component's own kinds and are bounded, and each
  organization keeps at most 20,000 keys per component and kind; a new key past that is
  refused on its own (the app drops and counts it), updates of known keys still pass. Before,
  an installation token could fill the database (Strix, medium).
- Invitations: after a role change or a removal the service waits until the central's search
  shows it before taking the next change, so two owners demoting each other cannot leave an
  organization without an owner when the search lags (Strix, low).

## 0.3.0 — 2026-12-19

### Changed
- The updates page (`/<org>/registra`) has the registra's own look: rounds grouped by day,
  each item with its family as a coloured stripe and its version jump, counters on top
  (items in 7 days, security fixes in 30 days, rounds), filters (bolha, gcn, security), pages
  of 15 rounds and the legend. Families, levels and hosts sent by the app pass a fixed check
  before they become a class name or a link.
- The invitation names the organization: its subject reads "vigia.one · <organization>".

## 0.2.0 — 2026-12-19

### Added
- People: owners and admins of an organization invite people by e-mail at `/<org>/people`,
  change their role and remove their access, and see the latest changes. Someone without an
  account at central.vigia.one gets an e-mail to set a password; someone with one just gains
  the role. Only an owner gives or touches the owner role, nobody changes their own role, and
  an organization always keeps an owner. A change counts at the person's next sign-in.
  Inviting again someone who never accepted sends the invitation again.
- `vigia-one invites`: the internal service that does it, the only holder of the central's
  machine token (decision 0003). Optional: without `VIGIA_ONE_INVITES_URL` nothing changes.

## 0.1.2 — 2026-12-19

### Changed
- The header shows the account's short name (before the @, at most 24 characters); the full
  name is in its title. A long domain no longer stretches the bar.

## 0.1.1 — 2026-12-19

### Changed
- The header says which organization the page is about and your role in it ("global admin" for
  someone who enters every organization); the other organizations are links beside it.
- Signed in through the central, your name is shown with a sign-out button: the account itself
  is managed at the central, so there is no /account page for it (the link led to a 404).

### Fixed
- Headings and rounds no longer touch the edge of their cards (vigia-one.css, beside the
  shared style.css).

## 0.1.0 — 2026-12-18

- First version of the vigia central platform. The family's apps report to it outbound only
  (goweb `report`, decision 0013 there): `POST /api/ingest/v1/{component}` with a token per
  installation, bound to one organization and one component.
- registra is the first component: each organization's published rounds at `/<org>/registra`,
  and its installations (version, last report, items lost in the queue) at `/<org>/`.
- `vigia-one org add|list` and `vigia-one install add|list|revoke` on the command line; the
  token is shown once and only its hash is kept.
- Sign-in through the central (OIDC, goweb 0.13 organizations): each person sees the
  organizations where the central gave them a role, with a switcher in the header, and lands
  on the first one. Anyone else gets the same 404 as an organization that doesn't exist.
  Global administrators are named accounts (`VIGIA_ONE_GLOBAL_ADMINS`) or local accounts.
  `vigia-one org add <slug> <name> --central-id <id>` binds an organization to its id at the
  central, once.
- PostgreSQL or SQLite.
