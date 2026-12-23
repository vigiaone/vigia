# 0012. The platform can run several replicas

- Status: Accepted
- Date: 2026-12-23

## Context

What the apps report is in the database, and a batch is stored in one transaction under its id, so
it already lands once whichever replica takes it. The API tokens, ended sessions and local accounts
were files in the data directory, which held the platform to one container.

## Decision

- `CENTRALIZA_AUTH_DB` puts them in a database, with a PostgreSQL role of their own:
  [decision 0005 of go-app-template](https://gitlab.gutocarvalho.net/open/base/go-app-template/-/blob/main/docs/decisions/0005-panel-state-in-a-database.md),
  as it is. Without it nothing changes.
- The limit of batches a minute stays in memory, counted by each replica: it stops a client with a
  bug, and a few times the limit still does.
- Forgetting old batch ids (0008) runs in every replica; doing it twice does no harm.
- `centraliza invites` stays at one replica: its lock per organization is in memory (0003).

## Consequences

- The platform can be replaced without a gap.
- After going back to the files, an account disabled or a token revoked meanwhile works again.
