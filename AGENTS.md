# AGENTS.md — centraliza (formerly vigia-one; command, image and CENTRALIZA_* since 1.0)

vigia (this repository, `open/vigia/centraliza`; app.vigia.one) is the central platform of the
vigia family, one Go binary on [goweb](https://gitlab.gutocarvalho.net/open/base/goweb): the
family's apps report to it outbound (`POST /api/ingest/v1/{component}`), each organization sees
its own data on its pages (`/<org>/`, pt and en, signed in through the central, Zitadel) and
through a read API, and a second process from the same image, `centraliza invites`, manages who
belongs to which organization. PostgreSQL or SQLite. The standard it follows is
[open/base/go-app-template](https://gitlab.gutocarvalho.net/open/base/go-app-template); where vigia
differs, the rule below says so and names the decision.

Before a merge request, run `scripts/pre-pr.sh` (the pipeline's gates, locally, in Docker) and follow
[CONTRIBUTING.md](CONTRIBUTING.md).

## Commands

```sh
gofmt -l .                  # must print nothing
go vet ./...
go test -p 1 ./...          # SQLite, what CI runs first
CGO_ENABLED=1 go test -p 1 -race -shuffle=on ./...   # what CI's go:race job runs (ci-templates go-test.yml)
# the same on PostgreSQL (CI runs both); locally, a throwaway server:
#   docker run -d --rm --name pg -e POSTGRES_HOST_AUTH_METHOD=trust -p 127.0.0.1:55432:5432 postgres:17-alpine
GOWEB_TEST_BACKEND=postgres GOWEB_TEST_POSTGRES='postgres://postgres@127.0.0.1:55432/postgres?sslmode=disable' go test -p 1 ./...
go install golang.org/x/vuln/cmd/govulncheck@v1.11.0 && "$(go env GOPATH)/bin/govulncheck" ./...
scripts/pre-pr.sh           # every CI gate, locally (Docker only); --quick while iterating
docker build --build-arg BUILD=local -t centraliza:local .
```

Run it: `CENTRALIZA_CONFIG=<your centraliza.yaml> go run .` and open http://127.0.0.1:8080. Settings
are only `centraliza.yaml` (`CENTRALIZA_CONFIG`, required; `config.example.yaml`); the environment holds
where it runs and the secrets (`panel.env.example`; `invites.env.example` for `centraliza invites`,
whose settings are `invites_service:` in the same file). The whole stack with a local Zitadel: `examples/stack/start.sh`.

## Map

| File | What it holds |
|---|---|
| `main.go` | the settings' checks (`loadConfigFrom`, by CENTRALIZA_* name, fed by `centraliza.yaml`), the sign-in built once for the server and `user` (`authConfig`, `localProvider`), the commands (`org`, `install`, `token`, `user`), `-healthcheck`, the HTTP server with its timeouts, graceful shutdown, pruning old batch ids (decision 0008) |
| `releases_test.go` | the latest versions beside the ones that run (decision 0013); the lookup is goweb's `release` |
| `sonda_test.go` | the link to Sonda in the modules' menu (decision 0014); `parseSonda` is in `nav.go` |
| `config_file.go`, `config.example.yaml`, `config_file_test.go` | `centraliza.yaml` (decisions 0009, 0010): its keys and the variable names they are read by, the strict parse, `*_env` names, the refusal of former setting variables (`strayEnv`), reload and the last good copy, `startConfig` and `commandConfig` |
| `store.go` | PostgreSQL or SQLite (goweb pgkit/sqlitekit): organizations (goweb `auth.OrgStore`), installations (token hash), the latest item per key |
| `ingest.go` | `POST /api/ingest/v1/{component}`: the receiving side of goweb `report`; `kinds` checks each kind's data strictly |
| `limit.go` | batches per installation per minute |
| `pages.go` | an organization's pages: `/<org>/`, `/<org>/registra`, `/<org>/rastreia`, `/<org>/atualiza`, `/<org>/monitora`, `/<org>/fareja`, `/<org>/inspeciona`; the loaders the API shares |
| `api.go`, `openapi.yaml`, `api_test.go` | the read API (decision 0004): `/api/v1`, tokens bound to organizations (`org:<slug>`), the contract (`TestAPIContract`); `/api-docs` is goweb's `apidocs` page with people's own tokens (decision 0005: `webTokens` in `server.go`, `endAccess` and `revokeTokens` in `people.go`) |
| `metrics_test.go` | `/metrics` (goweb `metrics`, its decision 0018): only on the `metrics.listen` listener, never on the app's port; labels are route patterns and check names, never a path. `newMetrics` and `health` are beside the health route; `logkit.Init` in the server modes makes the log JSON |
| `registra.go`, `registra_test.go` | the registra page in the registra's own look: rounds by day, counters, filters, pages; app data passes `clean` before it reaches a class or a link |
| `rastreia.go`, `rastreia_test.go` | the rastreia kind (`finding`, strict and bounded) and the `/<org>/rastreia` page: rastreia's panel table, counters, filters (search, KEV, no fix), pages |
| `monitora.go`, `monitora_test.go` | the monitora kind (`status`, one key `last`, strict and bounded) and the `/<org>/monitora` page: monitora's panel (tiles, what is not OK, legend) |
| `fareja.go`, `fareja_test.go` | the fareja kind (`forge`, one key per forge, counts only, strict and bounded: by_kind adds up to open) and the `/<org>/fareja` page; cadence every 24 h |
| `atualiza.go`, `atualiza_test.go` | the atualiza kind (`round`, one key `last`, strict and bounded) and the `/<org>/atualiza` page: atualiza's panel (tiles, the lines to update, legend) |
| `people.go` | `/<org>/people` (decision 0003): the page and its client of the invitations service; `people_log` in `store.go` |
| `connections.go`, `connections_test.go` | `/<org>/connections` (decision 0015): the read-only page of the apps an organization reaches with the same sign-in (this platform, and Sonda when named, 0014) and the role map, the same across them; it grants nothing (`roleRows`) |
| `invites.go`, `central.go`, `invites-openapi.yaml` | `centraliza invites`: the internal invitations service, its rules, its Zitadel client and its contract |
| `invites_file.go` | the service's settings: `invites_service:` of `centraliza.yaml` (decision 0011), read at start, strict, refused whole |
| `identity_test.go`, `identity_env_test.go` | what accounts, sessions, tokens, databases and the apps already hold, pinned as literals (decision 0011); `identity_test.go` is never edited by a rename, only `identity_env_test.go` |
| `invites_test.go`, `people_test.go` | the service against an in-memory central (`fakeCentral`), the page |
| `world_test.go`, `ingest_test.go` | the real server on TLS with its own database (SQLite, or PostgreSQL with `GOWEB_TEST_BACKEND=postgres`); `newWorldEnv` changes its settings (written as its `centraliza.yaml`, `settingsYAML`) and variables |
| `server.go` | routes, security headers, panic recovery, page rendering, error pages, `/api-docs` |
| `i18n.go` | every text in pt and en; language from `?lang=`, cookie, Accept-Language, centraliza.yaml's `lang` |
| `version.go` | version `X.Y.Z-BUILD` from `VERSION` + CI build number; releases from `CHANGELOG.md` |
| `internal/relnotes/` | copy of open/gcn/relnotes (update with its `sync.sh`, never by hand) |
| `templates/` | `base.html` (head/foot), one file per page, `error.html`; the API page is goweb's |
| `assets/` | `style.css` and `fonts/` (copies from open/base/ui, never edited here); `vigia-one.css` (ours) and app JS beside it; nothing inline |
| `VISUAL.md` | the visual standard (copy from open/base/ui) |
| `server_test.go` | headers, pages, release notes, languages, panics, healthcheck, family |
| `.gitlab-ci.yml` | shared security stage + tests on both databases + image build on `main` |
| `Dockerfile`, `docker-compose.yml`, `contrib/initdb/` | how it runs: vigia, `invites` and PostgreSQL (database and role made on first boot); the install steps are the README's |
| `deploy/k8s.yaml` | the example for Kubernetes, to copy into the repository that deploys; change it with the README; `k8s-invites.yaml`: the invitations service |
| `.env.example`, `panel.env.example`, `invites.env.example` | the compose's values (passwords, image, port, profiles), the panel's environment and the invitations service's (where each runs and its secrets) |
| `docs/zitadel.md`, `docs/integration.md` | guides: installing the sign-in, connecting the apps (example names only) |
| `examples/stack/` | the whole stack on localhost (`./start.sh`): compose, `bootstrap.py` (what vigia needs at Zitadel), demo data. Run it after changing sign-in, invitations or the env |
| `docs/decisions/` | one short file per decision that is expensive to change (data model, sign-in, grants, storage); read them before undoing something that looks odd |

## Rules a change must keep

Rules 1–19 are the template's, in its order: what each means here, and where vigia differs, the
decision that says why. Rules 20–22 are vigia's own.

1. **Shared code comes from goweb, never copied** (goweb 0002, 0006). Sign-in, organizations,
   API shape, tokens, the report types, database helpers: `go get
   gitlab.gutocarvalho.net/open/base/goweb@vX`. A fix goes to goweb first, then `go get` here.
   The look is the exception: copied from open/base/ui (rule 17).
2. **Config is YAML only; the environment holds secrets** (goweb 0011; here 0010, which
   superseded 0009's fallback). Every setting that is not a secret is a key of `centraliza.yaml`
   (`CENTRALIZA_CONFIG`, required by the server and the commands), decoded strictly, each key
   read under its old `CENTRALIZA_*` name by the same `loadConfigFrom` and goweb `auth.FromEnv`
   through `fileSettings.over`, which never reads a setting from the environment (only the
   secrets and `envVars`; any other `CENTRALIZA_*` name is "", names outside it pass through for
   goweb's providers file's own `*_env` secrets: `TestProvidersFileSecrets`). The environment holds only listen, data dir, DB,
   config path, `CENTRALIZA_SECRET`, `CENTRALIZA_AUTH_KEY`, and the other two secrets by their own
   variable or one a `*_env` key names (its own default or a fresh variable outside
   `CENTRALIZA_*`, one key each: `TestEnvAliasRefused`). A former setting variable in the
   environment refuses the start and the commands, before anything opens, naming the variable
   and its key, never a value (`strayEnv`, `TestFileOnly`, `TestStartConfig`); errors name the
   key, never a value (`TestConfigFile`). app.vigia.one's environment must keep starting
   (`TestProductionShape`). A changed file is reloaded (`lang` live, the rest restart-only,
   logged); a broken one is refused and the last good one stays, across restarts (confkit's
   copy in the database, `TestReload`). The server and `centraliza user` build the sign-in the
   same way (`authConfig`, through the file), and the commands never write the last good copy.
   `centraliza invites` reads `invites_service:` of the same file at start (no database, so no
   last good copy: a bad file stops it), and from the environment only listen, config, the
   token `invites.token_env` names and `CENTRALIZA_INVITES_CENTRAL_TOKEN` (decision 0011). Every
   name 0.14 read (`VIGIA_ONE_*`) refuses every process but `-healthcheck` before anything
   opens (`checkEnv`, `TestRetiredEnv`); the identity those names never carried (cookies
   `__Host-vigia-one*` and `vigia-one-lang`, token prefixes `vigia-one_` and `vo1_`, the files,
   `vigia-one.db`, the tables, the migrations `vigia-one-N`) stays, pinned by
   `identity_test.go`, which a rename never edits.
   New keys: in `fileKeys`/`fileConfig`, in `config.example.yaml`; live only if nothing is
   built from them at start. A new environment variable only if it is a secret or where the
   process runs (`envVars`), in `panel.env.example`.
3. **Both databases** (goweb 0010). `CENTRALIZA_DB` is a postgres:// DSN or a SQLite file. SQL
   once with `?` (`s.q`), times as UTC text. Migrations only append: a released step is never
   edited or reordered. The world tests run on both (`GOWEB_TEST_BACKEND=postgres`); CI runs
   both. A test that needs PostgreSQL gets the service in the CI test job, and refuses a
   database whose name does not end in `_test` (goweb's `pgtest` makes throwaway ones).
4. **Sign-in is goweb's** (goweb 0003, 0004, 0007, 0012). Here: OIDC at the central (Zitadel)
   with roles per organization, local accounts optional. Who enters `/<org>/` is goweb's
   `RequireOrg` (a role in that organization, or a global administrator); a form that changes
   something also goes through `CSRF`. Never write sign-in code here. goweb's `roles_org`
   (0017, for the panels of one organization) is not used: vigia reads roles per organization.
5. **Accounts end with their tokens** (goweb 0015). The local provider's `Tokens` is the read
   API's file, so `/admin/users` and `centraliza user` (built from the same sign-in config as the
   server, `TestUserCLI` with a provider id that isn't `local`) revoke the tokens an account made
   on the web. Removing someone from an organization on the people page ends their access there
   (`endAccess`). Revoked sessions persist in `CENTRALIZA_SESSIONS_FILE`.
6. **The API follows goweb's standard** (goweb 0008, 0009,
   [api-standard.md](https://gitlab.gutocarvalho.net/open/base/goweb/-/blob/main/docs/api-standard.md);
   decision 0004). `/api/v1` on `api.Router` with the Auth's `RequireBearer`; read only, so
   there is no write scope; objects with `version`, lists with `total/limit/offset`
   (`api.ParsePage`, `api.Window`), errors from `api.Error`, `GET /health`. Never a JSON shape of
   the app's own. `openapi.yaml` and the routes change together (`TestAPIContract`). How
   organizations bound it is rule 22. The ingest route is not part of it (decision 0002).
7. **People make their own read tokens on `/api-docs`** (goweb 0014; decision 0005). goweb's
   `apidocs` page with `auth.WebTokens`: 1, 7 or 30 days, owned, read only, for the
   organizations where the person holds a role (`webTokens`, `TestAPIDocsPage`). Other tokens
   only from `centraliza token add`, which refuses one that names no existing organization.
8. **Background work — differs: no worker yet** (decision 0008; the template's is goweb 0006).
   The only background work is the hourly, idempotent prune of batch ids, a goroutine in the web
   process. Anything that is not idempotent, is slow or must run once goes to a `centraliza
   worker` on goweb `jobs`, and the prune moves with it. Nothing in cron.
9. **Notifications are not here.** Alerts and notifications are set up on each app's own panel
   (decision 0006). When vigia needs its own, use goweb's `notify` the way rastreia does.
10. **Security headers on every response**, errors, assets, sign-in, the API and the ingest
    included: strict CSP without `unsafe-inline`, `nosniff`, `Referrer-Policy`, frame denial
    (`TestSecurityHeadersEverywhere`); no inline script, style or event handler in any page
    (`TestPagesHaveNothingInline`). If a page needs more, loosen one directive and write why
    next to it.
11. **No internal detail on a page or in an API answer.** Database, upstream or file errors are
    logged; the visitor gets the translated error page with the status (`renderError`), the API
    `internal` (`apiInternal`). Panics cost one request a 500 (`TestPanicIsContained`).
12. **Reporting to vigia — differs: vigia is the other end.** It has no `report.go` and never
    reports; it receives goweb 0013's batches in `ingest.go` (decision 0002). A new kind is
    defined in goweb `report` first, then gets its strict decode in `kinds` and goweb's example
    payloads in `TestKindExamplesFromGoweb`.
13. **The healthcheck follows CENTRALIZA_LISTEN** in every form (`:8080`, `0.0.0.0:9000`,
    `[::1]:7000`) (`TestHealthURL`). Never hardcode the port anywhere else.
14. **Timeouts and limits.** The server (and the invitations service) has read/write/idle
    timeouts and a header limit. Every handler's own work (outbound calls included) must finish
    well inside `WriteTimeout`. Every read from the network or a client has a size limit (the
    ingest's `MaxBytesReader` at goweb's batch size, forms through goweb's `CSRF`, the
    central's answers through `io.LimitReader`). Outbound HTTP clients have a timeout. Batches
    per installation per minute are limited (`limit.go`).
15. **Both languages.** Every text exists in pt and en (`TestTextsInBothLanguages`); e-mails and
    messages the app sends too.
16. **Container**: static binary, distroless nonroot (65532), read-only root, no capabilities,
    `no-new-privileges`, a memory limit for vigia and `invites` (docker-compose.yml).
17. **The look is [VISUAL.md](VISUAL.md)**, from `open/base/ui`: `assets/style.css`,
    `assets/fonts/` and `VISUAL.md` are copies made by its `sync.sh` (never edit them here; app
    rules go in `assets/vigia-one.css`) and its `check.sh` must pass. Light and dark, Ubuntu
    (CSP `font-src 'self'`), header with the bubble, hero, cards, pills, the fixed footer,
    badges explained on the page. `CENTRALIZA_FAMILY` (`bolha` yellow, `gcn` red) sets the
    accent (`TestFamily`).
18. **Tests run in CI for real**, offline (fake upstreams with httptest, `fakeCentral` for
    Zitadel), on both databases. A test skipped in CI is a gap. A behaviour change comes with
    its test.
19. **Expensive decisions are written down** in `docs/decisions/` (see its README), in the same
    commit as the change. Read them before undoing something that looks odd.
20. **An organization's data is read only by its organization.** Every store method that reads
    reported data takes the organization; an ingest takes it from the token only, never from
    the batch or the path; an unknown organization is a 404 like one the person may not see
    (`TestOrgIsolation`). A new component gets its kinds in `kinds` with a strict decode into
    goweb `report`'s type and goweb's example payloads in `TestKindExamplesFromGoweb`.
21. **The central's machine token lives only in `centraliza invites`** (decision 0003). The web
    platform never calls the central's API; the service checks every rule itself (actor's role
    at the central now, owner only from an owner, never one's own role, never the last owner,
    never the administrators' or people organization or their accounts, a role only to an
    account whose address is confirmed or one of ours still pending, one `address` answer for
    every refused address) and its routes change with
    `invites-openapi.yaml` (`TestInvitesSpec`). A new rule gets a row in `TestInvitesRules`.
22. **The API reads by organization.** It reads through `pages.go`'s loaders, so it shows
    exactly what the pages show; a token reads an organization only with its `org:<slug>`
    scope, and every refusal is the same 404 (`TestAPIOrgIsolation`).
23. **The platform can run several replicas** (decision 0012). Accounts, tokens and ended sessions go
    through `signInDB`, in the server and in the `user` and `token` commands; nothing two replicas
    would disagree on stays in memory (`TestReplicas`). The invitations service stays at one.
24. **What goes out is one daily lookup** (decision 0013): goweb's `release` reads public pages, sends
    nothing about the installation, never follows an address an answer gives, and a failure only
    leaves the last known version. Tests never reach the network: only `main` starts it.

## Releasing

- `VERSION` holds `X.Y.Z`; CI adds the build number (`X.Y.Z-BUILD`, shown in the footer and in
  `/release-notes.json`). A fix is a patch, a new feature or option a minor, a breaking change a
  major (in 0.x a minor, marked **Breaking** in the CHANGELOG with its upgrading steps); docs,
  tests or CI alone need no bump.
- Every version needs its `CHANGELOG.md` entry (`TestChangelogHasVersion`). It is also the public
  `/release-notes` page, so write it for the people who use the app. Unreleased work can sit
  under `## Unreleased`.
- Images go to `registry.gutocarvalho.net/images/centraliza` (never the project's own registry).
  Pin the immutable `X.Y.Z-BUILD` tag in deployments.
- Upgrading goweb: read its CHANGELOG, `go get ...@vX.Y.Z`, run both test rounds.
- Code, comments, commits and the README in English; the app's pages in pt and en. Keep commits
  small with a message that says why.

## Security checks

CI runs `go vet`, the `gofmt` check, the tests on both databases and govulncheck in the test
job, and the shared security stage from open/base/ci-templates: betterleaks, govulncheck and
trivy block; gosec, semgrep, hadolint, yamllint, shellcheck and poutine inform.
`scripts/pre-pr.sh` (or `~/storage/bin/sec-check .`) runs the same gates locally. Fix findings at
the root; for a false positive use a narrow `#nosec G### -- reason`, never a broader exception.
Before a release that touches sign-in, permissions, outbound requests or user content, also
review it by hand (`bolha-sec` modes 1+2): scanners don't see authorization.
