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
- **The ingest route is 0013's contract**, not an `/api/v1` route of goweb's API standard: its
  callers are apps, its shape is fixed in goweb `report`, and it changes by `schema` there.
- **The latest batch wins** for each `(org, component, kind, key)`, whatever its `at`: a
  correction resends a round with the same publication date.
- **Batch ids are unique per installation** (409 on a replay, stores nothing) and kept 7 days.
  Drop counts are added only when a batch is accepted.
- **Strict checks per kind**, decoding into goweb `report`'s type with unknown fields refused.
  An item that can never be valid goes in `bad_items` (the app drops it); a kind this version
  does not know answers 422 without the list, so the app keeps it queued until the platform is
  updated.
- **An organization's pages read only that organization** (`/<org>/...`), on their own router
  behind the catch-all so the app's own paths always win. Until goweb 0012 brings roles per
  organization from the central sign-in, only global administrators see them; an unknown
  organization is a 404.

## Consequences

- A leaked token writes only to its own organization and component, and is revoked with
  `vigia-one install revoke`.
- A new component is a new entry in `components` and `kinds`, with goweb's example payloads in
  the tests.
- Revisit when an app needs history (every round, not only the latest of each key) or when
  organizations come from the central sign-in.
