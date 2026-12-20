# vigia


The central dashboard of the vigia family. **Formerly vigia-one:** the repository is now
`open/gcn/vigia`; the command (`vigia-one`), the image (`images/vigia-one`) and the
`VIGIA_ONE_*` settings keep their names, so installs don't change.

The central platform of the vigia family. The apps an organization runs in its own network
(registra, rastreia, atualiza and monitora) send it a summary of what they
collect, outbound only, and each organization sees its own data in one place.

vigia is the family's name and this is its dashboard. The fleet monitor that was called vigia
until December 2026 is now [monitora](https://gitlab.gutocarvalho.net/open/gcn/monitora). The four
apps stay independent open-source projects, each with its own panel and sign-in; a `vigia_central`
key in their YAML makes them report here as well (or only here, with `panel: false`). vigia-one
holds no credential of the monitored systems: those stay in the client's network.

## Contents

- [Using it](#using-it)
- [API](#api)
- [Testing and security](#testing-and-security)
- [Architecture](#architecture)
- [Install](#install)
- Guides: [Try it on your machine](examples/stack/) · [Sign-in with Zitadel](docs/zitadel.md) · [Connecting the apps](docs/integration.md)
- [Development](#development)
- [License](#license)

## Using it

To try it first, [examples/stack](examples/stack/) brings up vigia with its sign-in on your
machine with one command (`./start.sh`). Step by step: [docs/zitadel.md](docs/zitadel.md) installs the sign-in (Zitadel) and makes what
vigia needs in it; [docs/integration.md](docs/integration.md) connects each app.

1. Create the organization and an installation for each app that will report:

   ```sh
   vigia-one org add gcn "Bolha and GCN" --central-id <the organization's id at the central>
   vigia-one install add gcn registra "registra at the office"   # prints the token once
   ```

2. In that app's YAML, point it here and give it the token through an environment variable
   whose name starts with `VIGIA_CENTRAL_`:

   ```yaml
   vigia_central:
     url: https://vigia.example
     token_env: VIGIA_CENTRAL_TOKEN
   ```

3. Sign in. Each person lands on the first organization where the central sign-in gave them a
   role (owner, admin, editor or viewer), and the header switches between them. `/<org>/` lists
   the installations (version, last report, items lost in the app's queue) and
   `/<org>/registra` the published rounds, in the registra's own look (by day, filters for
   bolha, gcn and security) and `/<org>/rastreia` the critical vulnerabilities rastreia found
   (rastreia's panel table: score, signals, fix, search and filters) and `/<org>/atualiza` what
   atualiza's last round says to update (its panel: counts, the lines, where each runs) and
   `/<org>/monitora` what monitora's last run found out of the ordinary (counts, alerting and
   waiting keys, acks). An organization where someone has no role answers
   like one that doesn't exist.

`vigia-one install list [org]` and `vigia-one install revoke <id>` manage the installations;
a revoked token is refused at once.

4. People (optional, decision [0003](docs/decisions/0003-invitations.md)): with the
   invitations service running, owners and admins get `/<org>/people`. There they invite by
   e-mail, change roles and remove access. Someone without an account at the central gets an
   e-mail to set a password; someone with one just gains the role. Only an owner gives or
   touches the owner role, nobody changes their own, and an organization always keeps an
   owner. A change counts at the person's next sign-in.

Pages are in Portuguese and English: the browser's language is used, and the
PT/EN links switch it (remembered in a cookie). Release notes are at `/release-notes`, and
the same data as JSON at `/release-notes.json`.

## API

A read API in the family's standard (open/gcn/goweb `docs/api-standard.md`, decision
[0004](docs/decisions/0004-read-api.md)): `/api/v1`, JSON objects that carry `version`, the
contract at `GET /api/v1/openapi.json` (public). Tokens only, one per consumer, and a token reads
only the organizations it names:

```sh
vigia-one token add claude --scope read --scope org:gcn   # prints vigia-one_<id>_<secret> once
# or, signed in: the menu's API page makes your own (decision 0005)
vigia-one token list
vigia-one token revoke <id>
curl -H "Authorization: Bearer $VIGIA_API_TOKEN" https://vigia.example/api/v1/orgs/gcn/monitora
```

| Route | What |
|---|---|
| `GET /api/v1/orgs` | the organizations this token may read |
| `GET /api/v1/orgs/{org}` | installations, their state (active, quiet, never, revoked) and the tiles |
| `GET /api/v1/orgs/{org}/monitora` | monitora's last status |
| `GET /api/v1/orgs/{org}/atualiza` | atualiza's last round |
| `GET /api/v1/orgs/{org}/rastreia` | findings (`q`, `kev=1`, `open=1`, `limit`, `offset`) |
| `GET /api/v1/orgs/{org}/registra` | published rounds (`filter=bolha\|gcn\|sec`, `limit`, `offset`) |
| `GET /api/v1/health` | the database |

The menu's **API** link opens `/api-docs`: the documentation (built from `openapi.yaml`) and, signed in, your own tokens (decision 0005).
The data is what the pages show. An organization the token may not read answers like one that
doesn't exist (404). The token file is `<VIGIA_ONE_DATA_DIR>/tokens.json`; behind a proxy set
`VIGIA_ONE_TRUSTED_PROXIES` so bad tokens are counted per real address.

## Testing and security

**Every pipeline.** GitLab CI ([`.gitlab-ci.yml`](.gitlab-ci.yml), plus the shared security
stage from `open/gcn/ci-templates`, file `security.yml`) runs on every push to `main` and on
merge requests. The image is built and published only from `main`.

- Blocking (the pipeline fails and no image is published):
  - `go vet`, a `gofmt` check and the test suite;
  - `govulncheck`: known vulnerabilities in Go code paths this app actually reaches;
  - `betterleaks`: secrets committed to the repository (maintained Gitleaks successor, v1);
    the CI reads `.gitleaks.toml` (v1 format); the local betterleaks 2 reads `.betterleaks.toml`
    (expression format). Keep the two in step;
  - `trivy`: critical vulnerabilities that have a fix, secrets and misconfigurations.
- Informative (reported, not blocking): `gosec`, `semgrep`, `hadolint` (Dockerfile), `yamllint`,
  and `poutine` (security of the CI pipeline itself).

**The test suite** runs the real routes and templates:

- security headers on every response (CSP without inline code, `nosniff`, referrer and frame
  policies), and no inline script or style in any page, so the CSP really holds;
- pages, 404, health check, robots.txt, release notes page and JSON, and that every `VERSION`
  has its changelog entry;
- language choice (query, cookie, browser, default) and every text present in both languages;
- a panic costs one request a 500 without showing its text;
- the container healthcheck finds the server whatever form `VIGIA_ONE_LISTEN` takes; bad settings
  are refused at start;
- the invitations service against an in-memory central: who may list, invite, change and
  remove (owners, admins, global administrators; never their own role, never the last owner,
  owner only from an owner), the administrators' and people organizations out of reach, new
  accounts made in the people organization, ambiguous addresses refused, the hourly limits, and
  its OpenAPI document held against its routes. The people page needs CSRF, answers outsiders
  with a 404 and doesn't exist without the service.

**Reviews.** 2026-12-19, the invitations (0.2.0): a manual authorization review of the
service and the people page (layer 2), and the whole flow run against a local Zitadel 4.22 with
a real OIDC sign-in. It found and fixed a race on "the last owner", roles reaching accounts
whose address was never confirmed, answers that told which addresses have accounts, and
instance administrators' roles being changeable from an organization. What remains is in
decision 0003. No Strix run yet. List here what is actually done, with dates; don't claim more.

**Reporting a vulnerability.** Write to contato@gutocarvalho.net. Please don't open a public
issue for it.

## Architecture

**Why it exists.** Each app of the family has its own panel, good for one team. An
organization with several of them, or someone who looks after several organizations, needs one
place that keeps them apart. Making each app multi-organization would break them for the people
who run them alone; a separate platform keeps them simple.

**How it works.**

1. An app queues each change in its own database, in the same transaction, and a worker sends
   batches to `POST /api/ingest/v1/{component}` (goweb `report`, decision 0013 there).
2. The token says which organization and which component the batch belongs to; nothing in the
   batch can say otherwise. Each item is decoded strictly into the kind's type in goweb
   `report`; the latest batch wins for each key.
3. A batch id already taken from that installation answers 409, so a resend after a lost answer
   stores nothing twice. An item that can never be valid is listed in `bad_items` (the app drops
   it); a kind this version doesn't know yet answers 422 and the app keeps it queued.
4. The pages read only the organization in their path, and only for someone with a role there
   (goweb `auth.RequireOrg`). Roles come from the central sign-in (Zitadel): the OIDC app asserts
   the project's roles on the ID token, and vigia-one reads the project's own roles claim; they
   are matched on the organization's id at the central, bound once to a slug.

5. Invitations (optional) go through a second process from the same image,
   `vigia-one invites`, on a private network beside the platform. It is the only holder of the
   central's machine token, and asks the central who the person acting is before each change:
   a flaw in the public platform reaches the service's rules, not the central.

**Components.**

```
apps in the client's network ──HTTPS, outbound──▶ reverse proxy ──▶ vigia-one ──▶ PostgreSQL
browser ──HTTPS──────────────────────────────────▶ reverse proxy ──▶ vigia-one
vigia-one ──private network──▶ vigia-one invites ──▶ the central's API (Zitadel)
```

**Where data lives.** In PostgreSQL (or one SQLite file): the organizations, the installations
(the token's SHA-256 only), the latest state of each reported item, the batch ids of the last
7 days and the counts of items an app dropped. What the apps send is already public data
(registra sends only published rounds, without authors). Local accounts, when used, are in the
data directory.

## Install

### Docker image

Public: pulling needs no account. The image is
[`registry.gutocarvalho.net/images/vigia-one`](https://gitlab.gutocarvalho.net/images/vigia-one/container_registry).
Each build is tagged `X.Y.Z-BUILD` (immutable: pin this one), `X.Y.Z` and `latest`; the
versions are in the [CHANGELOG](CHANGELOG.md).

```sh
docker pull registry.gutocarvalho.net/images/vigia-one:latest
```

```sh
cp .env.example .env     # adjust if needed
docker compose up -d --build
```

It listens on 127.0.0.1:8080; put it behind your reverse proxy with HTTPS. Sign-in needs an
OIDC provider: [docs/zitadel.md](docs/zitadel.md). Settings:

| Variable | Default | Meaning |
|---|---|---|
| `VIGIA_ONE_LISTEN` | `:8080` | address to listen on (`host:port` or `:port`); the healthcheck follows it |
| `VIGIA_ONE_LANG` | `en` | language when the browser asks for neither pt nor en |
| `VIGIA_ONE_DATA_DIR` | `data` | local accounts, and the SQLite file when `VIGIA_ONE_DB` is not set |
| `VIGIA_ONE_DB` | `<DATA_DIR>/vigia-one.db` | a `postgres://` DSN, or a SQLite file |
| `VIGIA_ONE_BASE_URL`, `VIGIA_ONE_SECRET`, `VIGIA_ONE_AUTH`... | | sign-in, see goweb `auth` and `.env.example` |
| `VIGIA_ONE_INVITES_URL`, `VIGIA_ONE_INVITES_TOKEN` | | the invitations service and its token; unset = no people page |

**The invitations service** (`vigia-one invites`, its own container, never behind the public
proxy) reads `VIGIA_ONE_LISTEN` (default `:8080`) and `VIGIA_ONE_INVITES_*`: `TOKEN` (the same
value the platform has), `CENTRAL_URL` (the central's API, e.g. `http://central-api:8080`),
`CENTRAL_HOST` (its public host name when the URL is internal), `CENTRAL_TOKEN` (the machine
user's token), `PROJECT`, `PEOPLE_ORG` and `ADMIN_ORG` (ids at the central), `LOGIN_URL` (the
central's public URL, for the invitation link), `GLOBAL_ADMINS` (central user ids, comma
separated), `PER_ORG_HOUR` (20) and `TOTAL_HOUR` (100). Its contract is
[`invites-openapi.yaml`](invites-openapi.yaml). The machine user needs `IAM_OWNER_VIEWER` on
the instance, `ORG_USER_MANAGER` in the people organization and `ORG_USER_PERMISSION_EDITOR`
in each client organization, nothing more (decision 0003).

The published image is `registry.gutocarvalho.net/images/vigia-one:<X.Y.Z-BUILD>`.

## Development

See [AGENTS.md](AGENTS.md) for the commands, the map of the code and the rules a change must keep,
and [docs/decisions/](docs/decisions/) for why the expensive choices were made.

## License

AGPL-3.0-or-later. See [LICENSE](LICENSE).
