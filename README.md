# vigia

The central dashboard of the vigia stack, live at [app.vigia.one](https://app.vigia.one). The
apps an organization runs in its own network (registra, rastreia, atualiza, monitora, fareja, inspeciona, valida and atende) send it
a summary of what they collect, outbound only, and each organization sees its own data in one
place, signed in through Zitadel. **Formerly vigia-one, then open/gcn/vigia:** since 1.0 the
repository, the command, the image and the variables are all `centraliza`
(`registry.gutocarvalho.net/images/centraliza`, `CENTRALIZA_*`, `centraliza.yaml`; decision
0011). Accounts, sessions, tokens and data keep working as they are; upgrading from 0.14:
[CHANGELOG](CHANGELOG.md) > 1.0.0 > Upgrading.

## Made for agents

> **The goal of centraliza is to be used by an agent, through the API.** The web panel is
> information for people. The API is for automation and, above all, for the agent that does the
> work with you.

1. **The agent reads** the summary of every module (`GET /api/v1/orgs/{org}`).
2. **It plans:** goes to each module's API for the details and writes the plan.
3. **You approve** the plan, or change it.
4. **It carries out** the approved plan on your machines, with its own access, and records it in
   [registra](https://gitlab.gutocarvalho.net/open/vigia/registra).

A first request: *"What needs attention today? Write the plan, most urgent first."*

The setup is ready to use in [open/vigia/agente](https://gitlab.gutocarvalho.net/open/vigia/agente): SSH keys, vault, work rules, a skill
and the [guide](https://gitlab.gutocarvalho.net/open/vigia/agente/-/blob/main/docs/guide.md) ([português](https://gitlab.gutocarvalho.net/open/vigia/agente/-/blob/main/docs/guide.pt.md)).

## Contents

- [Made for agents](#made-for-agents)
- [How it works](#how-it-works)
- [Organizations and roles](#organizations-and-roles)
- [Install](#install)
- [API](#api)
- [Pages](#pages)
- [People](#people)
- [Architecture](#architecture)
- [Testing and security](#testing-and-security)
- [Development](#development)
- [Versions](#versions)
- [Metrics and logs](#metrics-and-logs)
- [License](#license)

Guides: [Try it on your machine](examples/stack/) · [Sign-in with Zitadel](docs/zitadel.md) ·
[Connecting the apps](docs/integration.md) ·
[Working with an agent](https://gitlab.gutocarvalho.net/open/vigia/agente)

## How it works

1. You make an organization in vigia and an **installation** for each app that will report
   (`centraliza install add`), which prints the app's token.
2. Each app keeps working on its own, with its own panel. With a `vigia_central` key in its
   settings it also queues what changes and sends it to vigia, outbound only. vigia never calls
   the apps and holds no credential of the systems they watch.
3. People sign in through the central sign-in (Zitadel). Their role in an organization there
   decides which organizations they see; the header switches between them.
4. Scripts and agents read the same data through the [API](#api), with a token bound to
   organizations.

The fleet monitor that was called vigia until December 2026 is now
[monitora](https://gitlab.gutocarvalho.net/open/vigia/monitora). The four apps stay independent
open-source projects; `panel: false` in their YAML makes them report only here.

## Organizations and roles

- Each vigia organization is bound once to an organization at Zitadel (its id, `--central-id`),
  and has a slug used in addresses (`/<org>/`) and in API scopes (`org:<slug>`).
- A person's role there is `owner`, `admin`, `editor` or `viewer`, from the Zitadel project's
  roles. Any role reads the organization's pages; owners and admins also manage
  [People](#people).
- An organization where someone has no role answers like one that doesn't exist. Global
  administrators (`sign_in.global_admins` in centraliza.yaml) see every organization.
- An installation's token says which organization and app a batch belongs to; nothing in the
  batch can say otherwise.

## Install

> **Want the whole stack?** [instala](https://gitlab.gutocarvalho.net/open/vigia/instala) puts the central panel, the sign-in and the modules you
> choose on one machine with a few commands; this section installs the central panel on its own, with a Zitadel of yours.

vigia is made and tested for containers: Docker Compose, described here, or
[Kubernetes](#other-ways-to-run). Running it outside one is not recommended. It runs on any host with Docker. [`docker-compose.yml`](docker-compose.yml) brings vigia, the
invitations service (`centraliza invites`) and PostgreSQL. The sign-in, Zitadel, runs apart: one
you already have, or one you install with [docs/zitadel.md](docs/zitadel.md). Set aside an hour
if Zitadel is already running. To try everything first on one machine, Zitadel included, use
[examples/stack](examples/stack/) (`./start.sh`).

Names used below, replace them with yours: `vigia.example.org` (vigia), `id.example.org`
(Zitadel), `acme` (an organization).

### 1. What you need

- **A Zitadel instance (4.x) and an instance owner's token for it** (the "setup token" Zitadel
  writes on its first start, or a personal access token of an instance owner). vigia works with
  any OIDC provider that puts roles per organization in the ID token, but the invitations
  service and these steps are for Zitadel.
- **Two addresses behind HTTPS:** vigia (`vigia.example.org`; the sign-in cookie needs HTTPS)
  and Zitadel (`id.example.org`).
- **SMTP at Zitadel**, if you use invitations: Zitadel sends the invitation e-mails
  ([docs/zitadel.md](docs/zitadel.md#2-instance-settings-lockout-and-e-mail)).
- **Docker with compose.** PostgreSQL comes in the compose file.

```sh
git clone https://gitlab.gutocarvalho.net/open/vigia/centraliza.git && cd centraliza
cp .env.example .env                 # passwords, image, port: read by docker compose
mkdir -p config && cp config.example.yaml config/centraliza.yaml   # the platform's settings: step 2
cp panel.env.example panel.env       # the platform's secrets: filled in step 2
cp invites.env.example invites.env   # the invitations service's secrets: filled in step 2
```

Fill `.env`: each password and `INVITES_TOKEN` with `openssl rand -hex 24`. The compose file
pulls `registry.gutocarvalho.net/images/centraliza:latest`; in production set `CENTRALIZA_IMAGE`
there to the immutable `X.Y.Z-BUILD` tag of a release (see [Versions](#versions)). Without the people
page, remove `invites` from `COMPOSE_PROFILES` there and the `invites:` block from
`config/centraliza.yaml` (and `invites_service:` too). The container user (65532) must be able to read `config/centraliza.yaml`
(`chmod 0644`; it holds no secret).

### 2. Zitadel (sign-in and invitations)

Everything here can be done in Zitadel's console; the commands below do it through its API and
print the ids you need. They are the same calls [examples/stack](examples/stack/)'s
`bootstrap.py` makes. Run them where `curl` and `jq` are installed, with the setup token in `T`
(read it from your secret store, never type it on the command line):

```sh
Z=https://id.example.org
# METHOD PATH [BODY]; ORG=<org id> makes a /management call act in that organization
api() {
  curl -s -X "$1" -H "Authorization: Bearer $T" -H "Content-Type: application/json" \
    ${ORG:+-H "x-zitadel-orgid: $ORG"} --data-binary "${3:-"{}"}" "$Z$2"
}
```

`/management/v1/...` acts in the setup token's organization, the administrators' organization,
unless `ORG` says otherwise.

**a. The project and its roles.** A project `vigia`, with **role assertion** on, and the four
roles vigia knows:

```sh
pid=$(api POST /management/v1/projects '{"name":"vigia","projectRoleAssertion":true}' | jq -r .id)
api POST /management/v1/projects/$pid/roles/_bulk '{"roles":[
  {"key":"owner","displayName":"owner"},{"key":"admin","displayName":"admin"},
  {"key":"editor","displayName":"editor"},{"key":"viewer","displayName":"viewer"}]}'
echo "project id: $pid"
```

In `config/centraliza.yaml`: `sign_in.oidc.org_roles_claim: "urn:zitadel:iam:org:project:<project id>:roles"`
(the project's own claim; the generic one mixes every project), and
`invites_service.project: "<project id>"`.

**b. The OIDC app.** A web app, code flow, client secret by basic auth, roles in the ID token.
The redirect URI is vigia's `/auth/callback`; the post-logout URI, vigia's root, lets "sign out"
end Zitadel's session too (`sign_in.oidc.end_session: true`):

```sh
api POST /management/v1/projects/$pid/apps/oidc '{
  "name": "vigia",
  "redirectUris": ["https://vigia.example.org/auth/callback"],
  "postLogoutRedirectUris": ["https://vigia.example.org/"],
  "responseTypes": ["OIDC_RESPONSE_TYPE_CODE"],
  "grantTypes": ["OIDC_GRANT_TYPE_AUTHORIZATION_CODE"],
  "appType": "OIDC_APP_TYPE_WEB",
  "authMethodType": "OIDC_AUTH_METHOD_TYPE_BASIC",
  "idTokenRoleAssertion": true,
  "idTokenUserinfoAssertion": true,
  "accessTokenType": "OIDC_TOKEN_TYPE_BEARER",
  "devMode": false}' | jq '{clientId, clientSecret}'
```

The secret shows only once: put `clientId` in `config/centraliza.yaml` (`sign_in.client_id`) and
`clientSecret` in `panel.env` (`CENTRALIZA_CLIENT_SECRET`) right away. A new secret:
`POST /management/v1/projects/$pid/apps/<appId>/oidc_config/_generate_client_secret` (the old
one stops working).

**c. The administrators' organization and the global admins.** The setup token's organization
holds the instance's administrators and no client data. Its id goes in
`invites_service.admin_org` (invitations never touch it). A person's user id goes in
`sign_in.global_admins: ["oidc:<user id>"]` (and `invites_service.global_admins: ["<user id>"]`) to
let them into every organization; list exact accounts, never a group:

```sh
api POST /management/v1/users/_search '{"queries":[{"emailQuery":
  {"emailAddress":"admin@example.org","method":"TEXT_QUERY_METHOD_EQUALS"}}]}' \
  | jq -r '.result[0] | "user id: \(.id)  administrators org id: \(.details.resourceOwner)"'
```

**d. The people organization and the invitations' machine user** (skip without the people
page). New accounts the service creates go to the people organization; a person invited to
several vigia organizations has one account there. The machine user `vigia-invites` gets
**exactly** these memberships (nothing less works on Zitadel 4.22, nothing more is needed):

| Where | Role |
|---|---|
| the instance | `IAM_OWNER_VIEWER` |
| the people organization | `ORG_USER_MANAGER` |
| each client organization (step e) | `ORG_USER_PERMISSION_EDITOR` |

```sh
people=$(api POST /management/v1/orgs '{"name":"people"}' | jq -r .id)
uid=$(api POST /management/v1/users/machine '{"userName":"vigia-invites","name":"vigia invitations",
  "accessTokenType":"ACCESS_TOKEN_TYPE_BEARER"}' | jq -r .userId)
api POST /admin/v1/members "{\"userId\":\"$uid\",\"roles\":[\"IAM_OWNER_VIEWER\"]}"
ORG=$people api POST /management/v1/orgs/me/members "{\"userId\":\"$uid\",\"roles\":[\"ORG_USER_MANAGER\"]}"
api POST /management/v1/users/$uid/pats '{"expirationDate":"2027-12-31T00:00:00Z"}' | jq -r .token
echo "people org id: $people"
```

The token printed goes in `invites.env` as `CENTRALIZA_INVITES_CENTRAL_TOKEN`, and the people
organization's id in `invites_service.people_org`. Set `invites_service.central_url` and
`login_url` to `https://id.example.org`.

**e. A client organization and its grant**, once per vigia organization. The project grant of
the four roles is what lets the organization's people hold vigia roles:

```sh
oid=$(api POST /management/v1/orgs '{"name":"Acme"}' | jq -r .id)
api POST /management/v1/projects/$pid/grants "{\"grantedOrgId\":\"$oid\",\"roleKeys\":[\"owner\",\"admin\",\"editor\",\"viewer\"]}"
ORG=$oid api POST /management/v1/orgs/me/members "{\"userId\":\"$uid\",\"roles\":[\"ORG_USER_PERMISSION_EDITOR\"]}"   # with invitations
echo "Acme's id at the central: $oid"
```

Give the first person a role there (an owner, who then invites the rest on the people page), in
the console: the organization, *Authorizations*, the `vigia` project and a role.

**The credentials**, what each one is and where it lives:

| Credential | Account | For | Goes in | Required |
|---|---|---|---|---|
| setup token | Zitadel's instance owner (`setup` machine user) | the steps above only; keep it off the host afterwards | your secret store | for setup |
| OIDC client id and secret | the `vigia` OIDC app | signing people in | `sign_in.client_id` (`config/centraliza.yaml`), `CENTRALIZA_CLIENT_SECRET` (`panel.env`) | yes |
| central token | the `vigia-invites` machine user | the invitations service changes accounts and roles at Zitadel | `CENTRALIZA_INVITES_CENTRAL_TOKEN` (`invites.env` only, never the platform's) | for the people page |
| invitations token | none: a shared secret | vigia talks to the invitations service | `INVITES_TOKEN` (`.env`) | for the people page |
| installation token (`vo1_...`) | a vigia installation (step 3) | an app sends its reports | the app's `VIGIA_CENTRAL_TOKEN` | one per app |
| API token (`vigia-one_...`) | a person or a consumer (step 4) | reading the [API](#api) | your script's secret store | optional |

**Test them** before going on:

```sh
# the issuer vigia will check: https://id.example.org
curl -s $Z/.well-known/openid-configuration | jq -r .issuer
# setup token: "setup" (401: wrong or expired token)
curl -s -H "Authorization: Bearer $T" $Z/auth/v1/users/me | jq -r .user.userName
# central token: "vigia-invites", then 200 (403: IAM_OWNER_VIEWER is missing)
curl -s -H "Authorization: Bearer $CENTRAL_TOKEN" $Z/auth/v1/users/me | jq -r .user.userName
curl -s -o /dev/null -w '%{http_code}\n' -X POST -H "Authorization: Bearer $CENTRAL_TOKEN" \
  -H "Content-Type: application/json" -d '{}' $Z/admin/v1/orgs/_search
# OIDC secret: "invalid_request" (Errors.User.Code.Invalid) means the secret is right;
# "invalid_client" means a wrong id or secret
curl -s -u "$CLIENT_ID:$CLIENT_SECRET" -d grant_type=authorization_code -d code=x \
  -d redirect_uri=https://vigia.example.org/auth/callback $Z/oauth/v2/token | jq -r .error
```

Installing Zitadel itself, its lockout and SMTP settings, the invitation e-mail's text and a WAF
in front: [docs/zitadel.md](docs/zitadel.md).

### 3. Organizations and the apps

After the start (step 4), on the vigia host. Bind each organization once to its id at Zitadel
(the binding never moves), then make an installation per app:

```sh
docker compose exec centraliza /centraliza org add acme "Acme" --central-id <Acme's id at the central>
docker compose exec centraliza /centraliza install add acme atualiza "atualiza (office)"
# installation 1: atualiza at acme (atualiza (office))
# token (shown once; put it in the app's VIGIA_CENTRAL_TOKEN):
# vo1_...
```

Only the token's hash is kept: copy it into your secret store. Then point the app at vigia,
with the token in an environment variable whose name starts with `VIGIA_CENTRAL_` (rastreia's
and registra's YAML shown; atualiza and monitora in [docs/integration.md](docs/integration.md)):

```yaml
vigia_central:
  url: https://vigia.example.org
  token_env: VIGIA_CENTRAL_TOKEN
```

`install list [org]` shows each one's version and last report; `install rename <id> <name>` changes only the name; `install revoke <id>` refuses its
token at once. The first send, the tags on the organization's page and common problems:
[docs/integration.md](docs/integration.md).

### 4. Start

Fill in the rest of `config/centraliza.yaml` (`base_url`, and `trusted_proxies` below), `panel.env`
(`CENTRALIZA_SECRET` with `openssl rand -hex 32`) and `invites.env`, then:

```sh
docker compose pull                 # a `latest` cached from before would otherwise be used as is
docker compose up -d
docker compose logs centraliza invites   # "config: /config/centraliza.yaml (...), sets ...", "centraliza X listening on :8080", "centraliza invites X listening on :8080"
curl -s http://127.0.0.1:8080/healthz                                       # ok
curl -s http://127.0.0.1:8080/readyz     # "not ready" while the database is down
curl -s -o /dev/null -w '%{http_code}\n' http://127.0.0.1:8080/api-docs     # 200
```

PostgreSQL creates vigia's database and role on first boot (`contrib/initdb`), and vigia
creates its tables at start. Point your HTTPS reverse proxy at `127.0.0.1:8080`
(`CENTRALIZA_PORT` in `.env` changes the port) for `vigia.example.org`, set
`trusted_proxies` in `config/centraliza.yaml` to the proxy's address, and allow `POST /api/ingest/v1/*` with JSON
bodies up to 1 MiB through any WAF. Then:

1. Make the organizations and installations (step 3).
2. Sign in with an account that has a role in an organization: you land on its page.
3. Make an API token on `/api-docs` (the menu's **API**) if you need one.

The invitations service has no published port; only vigia reaches it, at `http://invites:8080`.

### Upgrading

Read the [CHANGELOG](CHANGELOG.md), set `CENTRALIZA_IMAGE` in `.env` to the new release
(`registry.gutocarvalho.net/images/centraliza:X.Y.Z-BUILD`, see [Versions](#versions)) and run
`docker compose up -d`. vigia migrates its own tables at start; there is nothing to apply by
hand, unless the release's **Upgrading** section says otherwise (0.14.0 does: settings only
from `centraliza.yaml`). Both services use the same image, so they move together. If you left the default
`latest`, `docker compose pull && docker compose up -d` upgrades, but you no longer choose when.

### Settings

- [`config.example.yaml`](config.example.yaml): `centraliza.yaml`, every setting of the platform
  that is not a secret, each one commented (decision 0010). `CENTRALIZA_CONFIG` points at it.
- [`panel.env.example`](panel.env.example): the platform's environment, where it runs and its
  secrets, each one commented.
- [`invites.env.example`](invites.env.example): the invitations service's environment: where
  it listens and its two secrets. Its settings are `invites_service:` in the same `centraliza.yaml`.
- [`.env.example`](.env.example): what `docker-compose.yml` reads (passwords, image, port,
  profiles); it builds `CENTRALIZA_DB` and both services' `CENTRALIZA_INVITES_TOKEN` from it.

**The file and the environment.** Every setting that is not a secret comes only from
`centraliza.yaml`, and `CENTRALIZA_CONFIG` is required by the server, by the `centraliza` commands
(`org`, `install`, `token`, `user`) and by `centraliza invites`. A key the file leaves out takes its default, never a
variable. A former setting variable (`CENTRALIZA_LANG`, `VIGIA_ONE_AUTH`, `VIGIA_ONE_INVITES_PROJECT`, ...)
still in the environment refuses the start, and the error names each one with the key it moved
to (never its value); a place or a secret under its 0.14 name (`VIGIA_ONE_SECRET`, ...) refuses
it with its new name (decision 0011). The environment holds only `CENTRALIZA_LISTEN`, `CENTRALIZA_DATA_DIR`,
`CENTRALIZA_DB`, `CENTRALIZA_CONFIG` and the secrets (`CENTRALIZA_SECRET`, `CENTRALIZA_AUTH_KEY`,
`CENTRALIZA_CLIENT_SECRET`, `CENTRALIZA_INVITES_TOKEN`; the file may name another variable for
the last two with `sign_in.client_secret_env` and `invites.token_env`). The platform reads the
file again every 30 s: `lang` changes at once, anything else waits for a restart (the log names
the keys). A file that doesn't load is refused with the reason in the log and the last good one
stays in use, across restarts too (its copy is in the database). The container user (65532)
must be able to read the file; mount its directory read-only, so a file replaced by rename is
seen. `centraliza invites` reads its `invites_service:` section of the same file at start only
(restart it after a change; a file that doesn't load stops it), and from the environment only
`CENTRALIZA_LISTEN`, `CENTRALIZA_CONFIG`, the platform's token and
`CENTRALIZA_INVITES_CENTRAL_TOKEN`.

| Variable | Default | Meaning |
|---|---|---|
| `CENTRALIZA_CONFIG` | | the `centraliza.yaml` file (required) |
| `CENTRALIZA_LISTEN` | `:8080` | address to listen on (`host:port` or `:port`); the healthcheck follows it |
| `CENTRALIZA_DATA_DIR` | `data` (`/data` in the image) | API tokens (`tokens.json`), ended sessions (`sessions.json`), local accounts, and the SQLite file when `CENTRALIZA_DB` is not set; must be writable |
| `CENTRALIZA_AUTH_DB` | | API tokens, ended sessions and local accounts in a database instead of the data directory, for [several replicas](#several-replicas) |
| `CENTRALIZA_DB` | `<DATA_DIR>/vigia-one.db` | a `postgres://` DSN, or a SQLite file; `centraliza.yaml`'s last good copy is kept there |
| `CENTRALIZA_SECRET` | | the cookie secret (32+ characters) |
| `CENTRALIZA_CLIENT_SECRET` | | the OIDC app's secret (or the variable `sign_in.client_secret_env` names) |
| `CENTRALIZA_INVITES_TOKEN` | | the invitations service's token (or the variable `invites.token_env` names) |
| `CENTRALIZA_AUTH_KEY` | | local accounts only: seals their TOTP secrets (32+ characters) |

| `centraliza.yaml` key | Up to 0.13 | Default | Meaning |
|---|---|---|---|
| `base_url` | `VIGIA_ONE_BASE_URL` | | the public URL |
| `lang` | `VIGIA_ONE_LANG` | `en` | language when the browser asks for neither pt nor en (live) |
| `family` | `VIGIA_ONE_FAMILY` | `gcn` | the accent color: `gcn` (red) or `bolha` (yellow) |
| `sonda` (a list) | | | `organization=https://address`: that organization's panel at [Sonda](https://sonda.one), linked in the modules' menu |
| `trusted_proxies` (a list) | `VIGIA_ONE_TRUSTED_PROXIES` | | the reverse proxy whose `X-Forwarded-For` to believe (sign-in and bad-token limits per real address) |
| `invites.url` | `VIGIA_ONE_INVITES_URL` | | the invitations service; unset = no people page |
| `sign_in.type` | `VIGIA_ONE_AUTH` | | `oidc` (also `local` or `mastodon`, goweb `auth`) |
| `sign_in.sessions_file` | `VIGIA_ONE_SESSIONS_FILE` | `<DATA_DIR>/sessions.json` | where ended sessions (sign out, removal or role change on the people page) are kept across restarts |
| `sign_in.global_admins` (a list) | `VIGIA_ONE_GLOBAL_ADMINS` | | `oidc:<user id>`: who enters every organization |
| `sign_in.client_id`, `sign_in.oidc.issuer` | `VIGIA_ONE_CLIENT_ID`, `VIGIA_ONE_OIDC_ISSUER` | | the OIDC app and Zitadel's URL |
| `sign_in.oidc.org_roles_claim` | `VIGIA_ONE_OIDC_ORG_ROLES_CLAIM` | | `urn:zitadel:iam:org:project:<project id>:roles` |
| `sign_in.oidc.scopes` (a list) | `VIGIA_ONE_OIDC_SCOPES` | | `[openid, profile, email]` |
| `sign_in.oidc.end_session` | `VIGIA_ONE_OIDC_END_SESSION` (`on`) | | `true`: sign out also ends Zitadel's session |
| `sign_in.oidc.prompt` | `VIGIA_ONE_OIDC_PROMPT` | | `login` (always ask) or `select_account` |
| `updates.check` | (new in 1.12) | `true` | once a day, look up the latest version of each module and of vigia at `gitlab.gutocarvalho.net` and its registry; nothing about the installation is sent |

goweb's other sign-in settings have a key too: `sign_in.providers_file` (was
`VIGIA_ONE_AUTH_CONFIG`), `sign_in.session_ttl`, `sign_in.roles`, `sign_in.oidc.roles_claim`,
`sign_in.oidc.roles_org`, `sign_in.mastodon.instance` (was `VIGIA_ONE_INSTANCE`),
`sign_in.local.users_file` and `sign_in.local.totp_level`;
[`config.example.yaml`](config.example.yaml) lists them all.

The invitations service (`centraliza invites`) reads `invites_service:` in the same
`centraliza.yaml` (decision 0011; up to 0.14 the `VIGIA_ONE_INVITES_<KEY>` variables):
`central_url` (Zitadel's API), `central_host` (its public host name when the URL is internal),
`project`, `people_org` and `admin_org` (ids at Zitadel), `login_url` (Zitadel's public URL, for
the invitation link), `global_admins` (user ids), `source` (`oidc`), `app_name` (`vigia`),
`per_org_hour` (20) and `total_hour` (100). From the environment it reads only
`CENTRALIZA_LISTEN` (default `:8080`), `CENTRALIZA_CONFIG`, the platform's token (the variable
`invites.token_env` names, `CENTRALIZA_INVITES_TOKEN` by default: the same value on both sides)
and `CENTRALIZA_INVITES_CENTRAL_TOKEN`. Its contract is
[`invites-openapi.yaml`](invites-openapi.yaml).

### Other ways to run

**On your machine, Zitadel included.** [examples/stack](examples/stack/): `./start.sh` brings up
vigia, Zitadel, the invitations service, PostgreSQL and a mail catcher on localhost, makes the
Zitadel objects of step 2 and a demo organization. For trying and developing, not production.

**Kubernetes.** [`deploy/k8s.yaml`](deploy/k8s.yaml) has the platform in two replicas, with
their probes (`/livez`, `/readyz`), limits and a `PodDisruptionBudget`. Its first lines list the ConfigMap and the
Secrets it expects; you provide PostgreSQL and the route. The accounts and sessions are in the
database ([Several replicas](#several-replicas)), so no volume is needed. The invitations
service is apart, in [`deploy/k8s-invites.yaml`](deploy/k8s-invites.yaml), with a `NetworkPolicy` that lets only
the platform reach it.

**Containers by hand.** The image runs as the platform with no command and as the
invitations service with `invites`. Give the platform a writable volume at `/data` owned by
65532, a PostgreSQL database it owns, `centraliza.yaml` in a read-only directory and the
variables above; give the service the same directory, its three variables, no published
port and only the platform as client. [docs/zitadel.md](docs/zitadel.md#5-the-invitations-service-optional)
shows the service with `docker run`.

#### Several replicas

The platform can run more than once when `CENTRALIZA_DB` is PostgreSQL and nothing it needs is in
its folder. Give the sign-in data a role and a schema of its own and set `CENTRALIZA_AUTH_DB`:

```sql
CREATE ROLE vigia_one_auth LOGIN PASSWORD '...';
GRANT CONNECT ON DATABASE vigia_one TO vigia_one_auth;
\c vigia_one
CREATE SCHEMA auth AUTHORIZATION vigia_one_auth;
ALTER ROLE vigia_one_auth SET search_path = auth;
```

`CENTRALIZA_AUTH_DB=postgres://vigia_one_auth:...@postgres:5432/vigia_one?sslmode=disable`. Start
one first, with `CENTRALIZA_DATA_DIR` still mounted and the old one stopped: it takes in the
accounts, tokens and ended sessions it finds there, and from then on uses only the database. The
files stay as they were: going back to them brings back an account disabled or a token revoked
since. An installation's limit of 120 batches a minute is counted by each replica. The invitations
service stays at one ([decision 0003](docs/decisions/0003-invitations.md)).

**Outside a container: not recommended.** centraliza is made and tested for containers, with Docker
Compose or Kubernetes. `go build -o centraliza .` gives a binary for development; as an
installation it is not tested, and the container's isolation (read-only, no privileges) is lost.

## API

A read API in the family's standard: everything the organization pages show, under `/api/v1` on
vigia's own address, in goweb's API standard (open/base/goweb `docs/api-standard.md`, decisions
[0004](docs/decisions/0004-read-api.md) and [0005](docs/decisions/0005-personal-tokens.md)).
Tokens only, never the browser session, and **a token reads only the organizations it names**,
one `org:<slug>` scope each.

### Getting a token

Open **API** in the menu (`/api-docs`). The page documents every route from the contract, signed
in or not. Signed in, the same page makes a token for the organizations where you hold a role
(you tick them), for 1, 7 or 30 days, shows it once, and lists and revokes your own tokens.
Send it as `Authorization: Bearer vigia-one_...`.

There are two kinds of token:
- **Personal**: made on `/api-docs`, owned by you, at most 10. Removing you from an organization
  on the people page revokes your tokens for it at once and signs you out everywhere; a role
  change there signs you out too, so the next sign-in brings the new role.
- **Service**: made on the server, one per consumer (a backup, a dashboard, an agent):

```sh
docker compose exec centraliza /centraliza token add reports --scope read --scope org:acme [--days 90]
docker compose exec centraliza /centraliza token list
docker compose exec centraliza /centraliza token revoke <id>
```

| Scope | Lets the token |
|---|---|
| `read` (every token) | call the API's routes |
| `org:<slug>` | read that organization; one per organization (a token with none is refused when made) |

The tokens are in `<CENTRALIZA_DATA_DIR>/tokens.json`, or in the database of `CENTRALIZA_AUTH_DB` (hashes only).

### Endpoints

| | |
|---|---|
| `GET /api/v1/openapi.json` | The contract (OpenAPI 3.1), public; `/api-docs` shows it for people |
| `GET /api/v1/health` | Health in goweb's standard format (the database); 503 when down |
| `GET /api/v1/orgs` | The organizations this token may read |
| `GET /api/v1/orgs/{org}` | Installations, their state (active, quiet, never, revoked) and the tiles |
| `GET /api/v1/orgs/{org}/monitora` | monitora's last status |
| `GET /api/v1/orgs/{org}/atualiza` | atualiza's last round |
| `GET /api/v1/orgs/{org}/fareja` | fareja's last round of each forge (counts only) |
| `GET /api/v1/orgs/{org}/inspeciona` | inspeciona's last collection of each cluster (counts only) |
| `GET /api/v1/orgs/{org}/valida` | valida's scans: each target's last one and the last 30 (counts only) |
| `GET /api/v1/orgs/{org}/atende` | atende's last round over the mirrors (counts only) |
| `GET /api/v1/orgs/{org}/rastreia?q=&kev=1&open=1&limit=&offset=` | Findings, and rastreia's last check |
| `GET /api/v1/orgs/{org}/registra?filter=bolha\|gcn\|sec&limit=&offset=` | Published rounds |

`limit` is 1 to 200 (50 by default). The data is what the pages show.

### Errors

Errors come as `{"error": "code", "message": "..."}` (goweb's standard body; programs read
`error`, the message is for people, and may be absent). Every successful answer carries
`version`. An unknown path under `/api/v1` answers a JSON 404, a wrong method a 405 with
`Allow`; both need a valid token first (401 without one).

| Status | Code | |
|---|---|---|
| 400 | `bad_parameter` | A query parameter out of range |
| 401 | `unauthorized` | No token, a malformed one, or it ended or was revoked |
| 403 | `forbidden` | The token lacks the `read` scope |
| 404 | `not_found` | No such route, or no such organization, or one the token may not read: **every refusal of another organization is the same 404** |
| 405 | `method_not_allowed` | The route exists with another method |
| 429 | `too_many_attempts` | Too many bad tokens from one address (counted per real address behind `CENTRALIZA_TRUSTED_PROXIES`) |
| 500 | `internal` | Logged on the server; the answer carries no detail |

### Examples

```sh
TOKEN=vigia-one_...         # from /api-docs, kept in your vault
API=https://vigia.example.org/api/v1

curl -s -H "Authorization: Bearer $TOKEN" $API/orgs
curl -s -H "Authorization: Bearer $TOKEN" $API/orgs/acme
curl -s -H "Authorization: Bearer $TOKEN" $API/orgs/acme/monitora

# critical findings in CISA's KEV catalog with no fix yet
curl -s -H "Authorization: Bearer $TOKEN" "$API/orgs/acme/rastreia?kev=1&open=1"

# the last security updates published
curl -s -H "Authorization: Bearer $TOKEN" "$API/orgs/acme/registra?filter=sec&limit=10"
```

## Pages

Each person lands on the first organization where Zitadel gave them a role, and the header
switches between them:

- `/<org>/` lists the installations (where each runs, its version and the latest stable one, last
  report, items lost in the app's queue);
- `/<org>/registra`, the published rounds in the registra's own look (by day, filters for
  bolha, gcn and security);
- `/<org>/rastreia`, the critical vulnerabilities rastreia found (score, signals, fix, search
  and filters) and its last check;
- `/<org>/atualiza`, what atualiza's last round says to update (counts, the lines, where each
  runs);
- `/<org>/fareja`, what fareja's last round of each forge saw: the round's state, repositories
  read, open findings by kind (serious and new apart), accounts waiting for approval; counts
  only, the details stay in fareja's own panel;
- `/<org>/inspeciona`, what inspeciona's last collection of each Kubernetes cluster saw: open
  findings by kind and severity, what appeared and was resolved, images in use and to rebuild;
  counts only, the details stay in inspeciona's own panel;
- `/<org>/valida`, the scans valida ran on each app: whether each counts, open findings by severity
  and the last executions; counts only, the details stay in valida's own panel;
- `/<org>/atende`, the issues, pull requests and security alerts open on the repositories' mirrors,
  by forge; counts only, and never one that tells a vulnerability was reported in private;
- `/<org>/monitora`, what monitora's last run found out of the ordinary (counts, alerting and
  waiting keys, acks), and what it watches: each built-in check with what it measures and when
  it alerts at the limits in use, and how many checks of each declared type (monitora 4.1+).

Pages are in Portuguese and English: the browser's language is used, and the PT/EN links switch
it (remembered in a cookie). Release notes are at `/release-notes`, and the same data as JSON at
`/release-notes.json`.

## People

Optional, decision [0003](docs/decisions/0003-invitations.md). With the invitations service
running, owners and admins get `/<org>/people`. There they invite by e-mail, change roles and
remove access. Someone without an account at Zitadel gets an e-mail to set a password; someone
with one just gains the role. Only an owner gives or touches the owner role, nobody changes
their own, and an organization always keeps an owner. A change counts at the person's next
sign-in.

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
   the project's roles on the ID token, and centraliza reads the project's own roles claim; they
   are matched on the organization's id at the central, bound once to a slug.
5. Invitations (optional) go through a second process from the same image,
   `centraliza invites`, on a private network beside the platform. It is the only holder of the
   central's machine token, and asks the central who the person acting is before each change:
   a flaw in the public platform reaches the service's rules, not the central.

**Components.**

```
apps in the client's network ──HTTPS, outbound──▶ reverse proxy ──▶ centraliza ──▶ PostgreSQL
browser ──HTTPS──────────────────────────────────▶ reverse proxy ──▶ centraliza
centraliza ──private network──▶ centraliza invites ──▶ the central's API (Zitadel)
```

**Where data lives.** In PostgreSQL (or one SQLite file): the organizations, the installations
(the token's SHA-256 only), the latest state of each reported item, the batch ids of the last
7 days and the counts of items an app dropped. What the apps send is already public data
(registra sends only published rounds, without authors). API tokens (hashes) and local
accounts, when used, are in the data directory.

## Testing and security

**Every pipeline.** GitLab CI ([`.gitlab-ci.yml`](.gitlab-ci.yml), plus the shared security
stage from `open/base/ci-templates`, file `security.yml`) runs on every push to `main` and on
merge requests. The image is built and published only from `main`.

- Blocking (the pipeline fails and no image is published):
  - `go vet`, a `gofmt` check and the test suite;
  - `govulncheck`: known vulnerabilities in Go code paths this app actually reaches;
  - `betterleaks`: secrets committed to the repository (maintained Gitleaks successor, v2),
    with the repo's `.betterleaks.toml` (expression format);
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
- the container healthcheck finds the server whatever form `CENTRALIZA_LISTEN` takes; bad settings
  are refused at start;
- the read API held against `openapi.yaml`, and a token never reading an organization it doesn't
  name;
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

**What is inside: the SBOM.** Each image carries the list of the packages and Go modules in it (SPDX), one per
platform, attached in the registry. To read it without pulling the image:

```sh
docker buildx imagetools inspect registry.gutocarvalho.net/images/centraliza:latest \
  --format '{{json (index .SBOM "linux/amd64").SPDX}}' > centraliza.spdx.json
```

`trivy sbom centraliza.spdx.json` lists the vulnerabilities known today in the Go modules. For the packages of the base
image too, scan the image itself: `trivy image registry.gutocarvalho.net/images/centraliza:latest`.

**Reporting a vulnerability.** Write to contato@gutocarvalho.net. Please don't open a public
issue for it.

## Development

```sh
go test -p 1 ./...
```

Tests use SQLite by default; `GOWEB_TEST_BACKEND=postgres` runs the server tests against
PostgreSQL (see `.gitlab-ci.yml`), only on a database whose name ends in `_test`.
[`AGENTS.md`](AGENTS.md) is the guide for changing vigia, by hand or with a coding agent: the
commands, a map of the code and the rules a change must keep, with the tests that guard each
one. [docs/decisions/](docs/decisions/) says why the expensive choices were made.

Before opening a merge request, run `scripts/pre-pr.sh`: it runs every check of the pipeline
locally, with only Docker and git. [CONTRIBUTING.md](CONTRIBUTING.md) has the rest.

## Versions

`X.Y.Z-BUILD`: `X.Y.Z` in `VERSION`, `BUILD` the pipeline number. The image is
`registry.gutocarvalho.net/images/centraliza:X.Y.Z-BUILD` (public: pulling needs no account; also
tagged `X.Y.Z` and `latest`); pin the `X.Y.Z-BUILD` tag in production. What changed in each one:
[CHANGELOG](CHANGELOG.md), also at `/release-notes`.

## Metrics and logs

The pages link to [Relata](https://relata.gutocarvalho.net), to report a problem or ask for a feature: plain links with
the app's name and version, and nothing is sent until a click. `feedback.show: false` takes them off, `feedback.url` names
another Relata.

With `metrics.listen` set in `centraliza.yaml` (`127.0.0.1:9090`; in a container `":9090"`), the server answers `GET /metrics` on that port, in the Prometheus text
format: `http_requests_total` and `http_request_duration_seconds` by route pattern,
`app_health_status` (each check of `/api/v1/health`: 0 ok, 1 degraded, 2 down),
`app_health_last_ok_timestamp_seconds`, `app_info`. It asks for no token: publish the port on
127.0.0.1 only and never forward it from the reverse proxy.

The log is one JSON object per line on stderr, plain text on a terminal.

## License

MIT. See [LICENSE](LICENSE).
