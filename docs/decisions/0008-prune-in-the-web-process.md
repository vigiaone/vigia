# 0008. The web process prunes old batch ids itself

- Status: Accepted
- Date: 2026-12-21

## Context

The template's rule 8 (goweb 0006) puts background work in a `worker` command, scheduled in
the database by goweb's `jobs.Runner`, and the panel never runs a job itself. Vigia has one
piece of background work: forgetting batch ids older than 7 days (decision 0002), one
`DELETE FROM batches WHERE received_at < ?` every hour, from a goroutine in the web process
(main.go). It has no worker; its second process, `vigia-one invites`, is a service, not one.

## Decision

Keep the hourly prune in the web process until vigia has real jobs.

## Why it is safe

- **Idempotent.** It deletes by a cutoff; running it twice, late, or from two replicas at once
  deletes the same rows and nothing else (PostgreSQL row locks serialise the overlap). A missed
  run only leaves rows for the next one. No state, no lease needed.
- **Cheap and bounded.** One indexed statement (`batches_received`), stopped with the process
  context on shutdown; its errors are logged and the next hour tries again.
- **Harmless if it never runs.** The table only grows; ingest keeps working.
- **What it forgets is never asked again.** A client resends an unacknowledged batch within
  minutes or hours and deletes it once acknowledged (goweb `report`), so no id comes back after
  7 days. If one did, it would be accepted as new and, as the latest batch wins per key (0002),
  could put back an older state until the app's next report: the same risk as before this
  decision, unchanged by where the prune runs.

## Consequences

- Nothing to schedule or watch for operators; no worker container in the compose.
- Moves to a `vigia-one worker` with `jobs.Runner` when vigia gets work that is not idempotent,
  is slow, or must run once (the first candidates: alerts on a quiet installation, a daily
  summary, retention of old rounds). The prune then becomes one of its periodic kinds.
