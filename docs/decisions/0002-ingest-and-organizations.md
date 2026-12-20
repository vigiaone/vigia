# 0002. What the apps send, and whose it is

- Status: Accepted
- Date: 2026-12-18

## Context

The family's apps (registra, rastreia, atualiza, the vigia monitor) stay independent and run in
each client's network. goweb's decision 0013 gives them one way to report outbound: batches of
`{kind, key, at, data}` items to `POST /api/ingest/v1/{component}`, resent with the same id
until acknowledged. This platform is the other end, and it holds several organizations' data.

## Decision

- **The token decides whose data it is.** An installation is one app at one organization: its
  token (shown once, SHA-256 kept) is bound to that organization and component. The batch and
  the path can only agree with it (403 for another component, 400 for a batch that says
  another); they never pick the organization.
- **One live installation per organization and component.** Items are keyed by
  `(org, component, kind, key)`; two registras of one organization would overwrite each other's
  rounds. Rotating a token is revoke, then add. If an organization ever needs two, the key
  gains the installation.
- **The ingest route is 0013's contract**, not an `/api/v1` route of goweb's API standard: its
  callers are apps, its shape is fixed in goweb `report`, and it changes by `schema` there.
- **The latest batch wins** for each `(org, component, kind, key)`, whatever its `at`: a
  correction resends a round with the same publication date.
- **Batch ids are unique per installation** (409 on a replay, stores nothing) and kept 7 days.
  Drop counts are added only when a batch is accepted.
- **Strict shape, the app's own content rules.** Each kind decodes into goweb `report`'s type
  with unknown fields refused. `bad_items` (the app drops them for good) lists only what the app
  itself never sends: a shape that doesn't decode, an unknown status, a missing date. Content
  rules stay the app's (registra's imported rounds have items with no app or version); the pages
  guard what they show (only web links become links). A kind this version does not know answers
  422 without the list, so the app keeps it queued until the platform is updated. A batch too
  large (body, item count, one item) answers 413, so the app sends less.
- **Sizes inside an item are bounded too** (Strix 20/12): a registra round carries at most
  100 items and each string a fixed number of bytes (`registraSizes`), far above what registra
  sends (40 items in a round it publishes, 16 in the busiest real one); past them the round is
  in `bad_items`. Every kind's lists are capped the same way.
- **A read decodes a window, not everything stored** (Strix 20/12): the newest rows, at most a
  number of rows and of bytes counted in the database (`readWindow`: registra 1,000 rounds and
  8 MiB, rastreia 16 MiB of findings). Older items stay stored; the pages, their counters and
  the API's `total` describe the window.
- **An organization's pages read only that organization** (`/<org>/...`), on their own router
  behind the catch-all so the app's own paths always win, behind goweb's `RequireOrg` (its
  decision 0012): a role there from the central sign-in, or a global administrator. The
  organizations live in goweb's `auth_orgs` table, each bound once to its id at the central.

## Consequences

- A leaked token writes only to its own organization and component, and is revoked with
  `vigia-one install revoke`.
- A new component is a new entry in `components` and `kinds`, with goweb's example payloads in
  the tests.
- Revisit when an app needs history (every round, not only the latest of each key).
