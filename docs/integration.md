# Connecting the apps

Each app of the family keeps working on its own, with its own panel. Connected to vigia, it also
sends a summary of what it collects, **outbound only**: vigia never calls the app and holds no
credential of the systems it watches.

| App | What it sends | When |
|---|---|---|
| [registra](https://gitlab.gutocarvalho.net/open/vigia/registra) | published rounds (no authors) | when a round is published |
| [rastreia](https://gitlab.gutocarvalho.net/open/vigia/rastreia) | critical findings | when it stores a new one |
| [atualiza](https://gitlab.gutocarvalho.net/open/vigia/atualiza) | the last round: what is behind, where it runs | every round |
| [monitora](https://gitlab.gutocarvalho.net/open/vigia/monitora) | the state after each run: counts and what is not OK (never command output) | every run (every 20 minutes, the quiet window too) |

`vigia.example.org` below stands for your platform.

## 1. Make the organization and an installation

On the platform's host (the `centraliza` binary in the container):

```sh
docker compose exec centraliza /centraliza org add acme "Acme" --central-id <the org id at the central>
docker compose exec centraliza /centraliza install add acme atualiza "atualiza (office)"
```

`install add` prints the installation's token **once**: copy it into your secret store. Only its
hash is kept. One installation per app per place; the name tells two of the same app apart on
the organization's page.

```sh
centraliza install list [org]        # id, app, name, version, last report
centraliza install rename <id> <name> # only the name changes: the token and what was sent stay
centraliza install revoke <id>       # refused at once; make a new one to replace it
```

The organization's id at the central comes from [Sign-in with Zitadel](zitadel.md#client-organizations).

## 2. Configure the app

The token never goes in a file: the app reads the *name* of an environment variable, which
must start with `VIGIA_CENTRAL_`, and the token comes in that variable. The URL must be
`https` (plain `http` only to a loopback address).

### rastreia

`rastreia.yaml`:

```yaml
vigia_central:
  url: https://vigia.example.org
  token_env: VIGIA_CENTRAL_TOKEN
```

Environment of the worker: `VIGIA_CENTRAL_TOKEN=<token>`. Restart the worker.

### registra

`registra.yaml`:

```yaml
vigia_central:
  url: https://vigia.example.org
  token_env: VIGIA_CENTRAL_TOKEN
```

or the variables `UPDATES_VIGIA_CENTRAL_URL` and `UPDATES_VIGIA_CENTRAL_TOKEN_ENV`. Environment:
`VIGIA_CENTRAL_TOKEN=<token>`. Restart.

### atualiza

Environment of the worker (the panel doesn't need it):

```sh
ATUALIZA_VIGIA_CENTRAL_URL=https://vigia.example.org
ATUALIZA_VIGIA_CENTRAL_TOKEN_ENV=VIGIA_CENTRAL_TOKEN
VIGIA_CENTRAL_TOKEN=<token>
```

Restart the worker. Its log says `reporting to https://vigia.example.org`.

### monitora

monitora 2.7.0 or later. In `centraliza.yaml`:

```yaml
settings:
  vigia_central:
    url: https://vigia.example.org
    token_env: VIGIA_CENTRAL_TOKEN
  instance: monitora (office)
```

and in `watch.env`, next to the other secrets: `VIGIA_CENTRAL_TOKEN=<token>`. Nothing to
restart: monitora runs from a timer, and the next run sends (and creates the queue's table in
its database). An error only goes to monitora's log (`vigia central: ...`).

### fareja

fareja 0.5.0 or later. In `fareja.yaml`:

```yaml
vigia_central:
  url: https://vigia.example.org
  token_env: VIGIA_CENTRAL_TOKEN
instance: fareja (office)
```

and in the worker's `worker.env` (only the worker sends): `VIGIA_CENTRAL_TOKEN=<token>`.
Restart the worker; its log says `report: sending to https://vigia.example.org`. Each forge's
next round sends its summary: counts only, never a repository, an account or a finding's text.

### inspeciona

inspeciona 0.3.0 or later. In `inspeciona.yaml`:

```yaml
vigia_central:
  url: https://vigia.example.org
  token_env: VIGIA_CENTRAL_TOKEN
instance: inspeciona (office)
```

and in the worker's `worker.env` (only the worker sends): `VIGIA_CENTRAL_TOKEN=<token>`.
Restart the worker; its log says `report: sending to https://vigia.example.org`. Each cluster's
next collection sends its summary: counts only, never an image, a workload or a CVE.

### valida

valida 0.1.0 or later. In `valida.yaml`:

```yaml
vigia_central:
  url: https://vigia.example.org
  token_env: VIGIA_CENTRAL_TOKEN
instance: valida (office)
```

and in the worker's `worker.env` (only the worker sends): `VIGIA_CENTRAL_TOKEN=<token>`.
Restart the worker; its log says `report: sending to https://vigia.example.org`. Each scan that
ends sends its summary: counts only, never an address, a test or a path.

### atende

atende 0.4.0 or later. In `atende.yaml`:

```yaml
vigia_central:
  url: https://vigia.example.org
  token_env: VIGIA_CENTRAL_TOKEN
instance: atende (office)
```

and in the worker's `worker.env` (only the worker sends): `VIGIA_CENTRAL_TOKEN=<token>`.
Restart the worker; its log says `report: sending to https://vigia.example.org`. Each round sends
its summary: counts only, never a repository, a title or an author, and vulnerabilities reported
in private are left out of every number.

### The panel link

Each module page in vigia can link the app's own panel, where alerts and notifications are
set up (decision 0006). Set it after the installation exists:

```sh
centraliza install url <id> https://monitora.example.org/
centraliza install url <id> --clear
```

The address may be on the client's internal network (`http://10.0.0.5:8080/`): the link then
opens only from there or over the VPN.

## 3. The first send

From then on each app sends what changes. To send what it already has:

```sh
rastreia report-all -c rastreia.yaml   # every finding already stored
registra report-all                    # every published round
atualiza report-all                    # the last round
```

monitora needs none of this: every run sends its whole state.

Run it inside the app's container. It only queues; the worker sends within seconds.

## 4. See that it arrived

Open `https://vigia.example.org/acme/`. The **Installations** table shows each one with its
version, the last report and tags:

| Tag | Meaning |
|---|---|
| **active** | reported at the expected pace |
| **no signal** | an app that reports every round has sent nothing for longer than expected: 3 hours for atualiza, 1 hour for monitora |
| **never reported** | the installation exists, nothing arrived yet |
| **every hour** / **on news** | the app's pace. rastreia and registra only send on news: days without a report are normal for them |
| **N lost** | items the app dropped because its queue filled up |

The buttons on top open each app's page: Audit (registra), Vulnerabilities (rastreia),
Pending updates (atualiza).

## How the sending works

- The app queues each change in its own database, in the same transaction that stores it, and a
  worker sends batches (`POST /api/ingest/v1/<app>`, Bearer token, up to 1 MiB).
- If vigia is away, the app keeps the queue and retries with a growing wait (from 30 s). Nothing
  in the app depends on vigia: its own alerts and panel go on.
- The queue has a cap per kind. Past it, the oldest items are dropped and counted, and the count
  shows as **N lost**. Run `report-all` after a long outage to send the current state again.
- The token alone says which organization and app a batch belongs to. A resent batch is
  recognized and stored once. The latest item wins for each key.

## Common problems

| Symptom | Look at |
|---|---|
| **never reported** | the app's log: wrong URL, the variable named in `token_env` unset, or a token from another installation (`401`) |
| `401` in the app's log | the token was revoked or mistyped: make a new installation |
| `422` in the app's log | the app is newer than the platform (an unknown kind): update vigia; the app keeps the items queued |
| **no signal** on atualiza | its worker stopped, or cannot reach vigia (proxy, firewall, DNS) |
| **N lost** | vigia was away for long; run `report-all` |
| a reverse proxy or WAF answers `403`/`413` | allow `POST /api/ingest/v1/*` with JSON bodies up to 1 MiB |
