# AGENTS.md — vigia (formerly vigia-one; command, image and VIGIA_ONE_* keep the old name)


Before a merge request, run `scripts/pre-pr.sh` (the pipeline's gates, locally, in Docker) and follow
[CONTRIBUTING.md](CONTRIBUTING.md).

## Commands

```sh
gofmt -l .                  # must print nothing
go vet ./...
go test -p 1 ./...          # what CI runs (no -race: CI builds with CGO_ENABLED=0)
go install golang.org/x/vuln/cmd/govulncheck@v1.9.0 && "$(go env GOPATH)/bin/govulncheck" ./...
scripts/pre-pr.sh           # every CI gate, locally (Docker only); --quick while iterating
docker build --build-arg BUILD=local -t vigia-one:local .
```

Run it: `go run .` and open http://127.0.0.1:8080. Settings are VIGIA_ONE_* variables
(`vigia.env.example`; `invites.env.example` for `vigia-one invites`).

## Map

| File | What it holds |
|---|---|
| `main.go` | config from env (VIGIA_ONE_*), the commands (`org`, `install`, `token`, `user`), `-healthcheck`, the HTTP server with its timeouts, graceful shutdown, pruning old batch ids |
| `store.go` | PostgreSQL or SQLite (goweb pgkit/sqlitekit): organizations (goweb `auth.OrgStore`), installations (token hash), the latest item per key |
| `ingest.go` | `POST /api/ingest/v1/{component}`: the receiving side of goweb `report`; `kinds` checks each kind's data strictly |
| `limit.go` | batches per installation per minute |
| `pages.go` | an organization's pages: `/<org>/`, `/<org>/registra`, `/<org>/rastreia`, `/<org>/atualiza`, `/<org>/monitora`; the loaders the API shares |
| `api.go`, `openapi.yaml`, `api_test.go` | the read API (decision 0004): `/api/v1`, tokens bound to organizations (`org:<slug>`), the contract (`TestAPIContract`); `/api-docs` is goweb's `apidocs` page with people's own tokens (decision 0005: `webTokens` in `server.go`, `endAccess` and `revokeTokens` in `people.go`) |
| `registra.go`, `registra_test.go` | the registra page in the registra's own look: rounds by day, counters, filters, pages; app data passes `clean` before it reaches a class or a link |
| `rastreia.go`, `rastreia_test.go` | the rastreia kind (`finding`, strict and bounded) and the `/<org>/rastreia` page: rastreia's panel table, counters, filters (search, KEV, no fix), pages |
| `monitora.go`, `monitora_test.go` | the monitora kind (`status`, one key `last`, strict and bounded) and the `/<org>/monitora` page: monitora's panel (tiles, what is not OK, legend) |
| `atualiza.go`, `atualiza_test.go` | the atualiza kind (`round`, one key `last`, strict and bounded) and the `/<org>/atualiza` page: atualiza's panel (tiles, the lines to update, legend) |
| `people.go` | `/<org>/people` (decision 0003): the page and its client of the invitations service; `people_log` in `store.go` |
| `invites.go`, `central.go`, `invites-openapi.yaml` | `vigia-one invites`: the internal invitations service, its rules, its Zitadel client and its contract |
| `invites_test.go`, `people_test.go` | the service against an in-memory central (`fakeCentral`), the page |
| `world_test.go`, `ingest_test.go` | the real server on TLS with its own database (SQLite, or PostgreSQL with `GOWEB_TEST_BACKEND=postgres`) |
| `server.go` | routes, security headers, panic recovery, page rendering, error pages |
| `i18n.go` | every text in pt and en; language from `?lang=`, cookie, Accept-Language, VIGIA_ONE_LANG |
| `version.go` | version `X.Y.Z-BUILD` from `VERSION` + CI build number; releases from `CHANGELOG.md` |
| `internal/relnotes/` | copy of open/gcn/relnotes (update with its `sync.sh`, never by hand) |
| `templates/` | `base.html` (head/foot), one file per page, `error.html` |
| `assets/` | `style.css` (copy from open/base/ui, never edited here); app CSS/JS beside it; nothing inline |
| `VISUAL.md` | the visual standard (copy from open/base/ui) |
| `server_test.go` | tests for everything above |
| `.gitlab-ci.yml` | shared security stage + test job + image build on `main` |
| `Dockerfile`, `docker-compose.yml`, `contrib/initdb/` | how it runs: vigia, `invites` and PostgreSQL (database and role made on first boot); the install steps are the README's |
| `.env.example`, `vigia.env.example`, `invites.env.example` | the compose's values (passwords, image, port, profiles), the platform's settings, the invitations service's settings |
| `docs/zitadel.md`, `docs/integration.md` | guides: installing the sign-in, connecting the apps (example names only) |
| `examples/stack/` | the whole stack on localhost (`./start.sh`): compose, `bootstrap.py` (what vigia needs at Zitadel), demo data. Run it after changing sign-in, invitations or the env |
| `docs/decisions/` | one short file per decision that is expensive to change (data model, sign-in, grants, storage) |

## Rules a change must keep

1. **Security headers on every response**, errors and assets included: strict CSP with no
   `unsafe-inline`, `nosniff`, `Referrer-Policy`, frame denial (`TestSecurityHeadersEverywhere`).
   Pages have no inline script, style or event handler (`TestPagesHaveNothingInline`). If a page
   needs more, loosen one directive and write why next to it.
2. **No internal detail on a page.** Database, upstream or file errors are logged; the visitor
   gets the translated error page with the status (`renderError`). Panics cost one request a 500
   (`TestPanicIsContained`).
3. **The healthcheck follows VIGIA_ONE_LISTEN** in every form (`:8080`, `0.0.0.0:9000`, `[::1]:7000`)
   (`TestHealthURL`). Never hardcode the port anywhere else.
4. **Timeouts and limits.** The server has read/write/idle timeouts and a header limit. Every
   handler's own work (outbound calls included) must finish well inside `WriteTimeout`. Every
   read from the network or a client has a size limit (`http.MaxBytesReader`, `io.LimitReader`).
   Outbound HTTP clients have a timeout.
5. **Both languages.** Every text exists in pt and en (`TestTextsInBothLanguages`); e-mails and
   messages the app sends too.
6. **Tests run in CI for real.** If a test needs PostgreSQL or Redis, add the service to the CI
   test job (template in `.gitlab-ci.yml`) and make the test refuse a database whose name does
   not end in `_test`. A test skipped in CI is a gap.
7. **Config only from env**, validated at start with a message that says what is expected.
   Secrets never in the repository, the image or the logs.
8. **Container**: static binary, distroless nonroot (65532), read-only root, no capabilities.
9. **The look is [VISUAL.md](VISUAL.md)**, from `open/base/ui`: `assets/style.css` and
   `VISUAL.md` are copies made by its `sync.sh` (never edit them here; app rules go in a second
   stylesheet) and its `check.sh` must pass. Light and dark, Ubuntu (from `assets/fonts/`, CSP `font-src 'self'`), header with the
   bubble, hero, cards, pills, the fixed footer, badges explained on the page. `VIGIA_ONE_FAMILY` (`bolha` yellow, `gcn` red) sets the accent;
   `new.sh` picks it from the path (`TestFamily`).
10. **An API follows the family's standard**: open/gcn/goweb's
    [docs/api-standard.md](https://gitlab.gutocarvalho.net/open/gcn/goweb/-/blob/main/docs/api-standard.md)
    (`/api/v1`, goweb's `api` and `auth` packages, `openapi.yaml` embedded and held against the
    routes by a test, one token per consumer). Never a JSON shape of the app's own. The API
    reads through `pages.go`'s loaders, so it shows exactly what the pages show; a token reads
    an organization only with its `org:<slug>` scope, and every refusal is the same 404
    (`TestAPIOrgIsolation`). `openapi.yaml` and the routes change together.
11. **An organization's data is read only by its organization.** Every store method that reads
    reported data takes the organization; an ingest takes it from the token only, never from
    the batch or the path; an unknown organization is a 404 like one the person may not see
    (`TestOrgIsolation`). A new component gets its kinds in `kinds` with a strict decode into
    goweb `report`'s type and goweb's example payloads in `TestKindExamplesFromGoweb`.
12. **The central's machine token lives only in `vigia-one invites`** (decision 0003). The web
    platform never calls the central's API; the service checks every rule itself (actor's role
    at the central now, owner only from an owner, never one's own role, never the last owner,
    never the administrators' or people organization or their accounts, a role only to an
    account whose address is confirmed or one of ours still pending, one `address` answer for
    every refused address) and its routes change with
    `invites-openapi.yaml` (`TestInvitesSpec`). A new rule gets a row in `TestInvitesRules`.
13. **Expensive decisions are written down** in `docs/decisions/` (see its README), in the same
    commit as the change. Read them before undoing something that looks odd.

## Releasing

- `VERSION` holds `X.Y.Z`; CI adds the build number (`X.Y.Z-BUILD`, shown in the footer and in
  `/release-notes.json`). A fix is a patch, a new feature or option a minor, a breaking change a
  major; docs, tests or CI alone need no bump.
- Every version needs its `CHANGELOG.md` entry (`TestChangelogHasVersion`). It is also the public
  `/release-notes` page, so write it for the people who use the app. Unreleased work can sit
  under `## Unreleased`.
- Images go to `registry.gutocarvalho.net/images/<app>` (never the project's own registry). Pin
  the immutable `X.Y.Z-BUILD` tag in deployments.
- Code, comments, commits and the README in English; the app's pages in pt and en. Keep commits
  small with a message that says why.

## Security checks

CI runs `go vet`, the `gofmt` check, the tests and govulncheck in the test job, and the shared
security stage from open/base/ci-templates: betterleaks, govulncheck and trivy block; gosec,
semgrep, hadolint, yamllint, shellcheck and poutine inform. Fix findings at the root; for a
false positive use a narrow `#nosec G### -- reason`, never a broader exception. Before a
release that touches sign-in, permissions, outbound requests or user content, also review it
by hand (`bolha-sec` modes 1+2): scanners don't see authorization.
