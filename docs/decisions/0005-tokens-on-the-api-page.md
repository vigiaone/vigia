# 0005. People make their own read tokens on the API page

- Status: Accepted (extends 0004)
- Date: 2026-12-20

## Context

0004 made the read API with tokens made only on the server (`vigia-one token add`), and no
reads through a browser session. People who use vigia need tokens for their own scripts and
agents without a shell; goweb 0.22.0 brought the family's API page with that (goweb 0014).

## Decision

- `/api-docs` is goweb's page (`apidocs`): the documentation for everyone, and above it the
  signed-in person's own tokens (`auth.WebTokens`).
- **Who may make one**: a person who holds a role in at least one organization, or a global
  administrator. **What it reads**: the organizations the person ticks, offered from
  `Memberships` on every request (never from the form), as `org:<slug>` scopes, plus `read`.
  Never a write scope.
- Owned, 1, 7 or 30 days, at most 10 per person; the value shows once (goweb 0014).
- **Removal**: when a person is removed from an organization on the people page, their tokens
  for it are revoked at once (`revokeTokens`, matching the exact owner key
  `<source>:<central id>`: the same id at another provider is someone else), and so are all
  their sessions (goweb 0.25.0 `Auth.RevokeSessions` with the same key, `endAccess`). A
  session carries the roles from sign-in: without this, the removed person could make a new
  30-day token for the organization until the session ended. They sign in again with the
  roles the central has now. A removal whose answer was lost (a timeout or a gateway error
  after the central applied it) counts when the members, listed before and again after the
  failed answer, show the person before and not after (Strix 20/12, `removeMember`); someone
  who was not a member of this organization before never counts. If either list fails, or
  the second still shows them, a retry finds no member and ends nothing: as a removal made at
  the central. Someone removed directly at the central keeps reading until the
  token ends, 30 days at most, and keeps their session until it ends (VIGIA_ONE_SESSION_TTL).
- **Role change** on the people page ends the person's sessions too (the same reason: a
  demoted admin would keep admin until the session ended); their tokens stay.
- Ended sessions are kept in `<data dir>/sessions.json` (`VIGIA_ONE_SESSIONS_FILE`), so a
  restart doesn't bring them back; only the server process (the people page) writes it.
- The API still never reads through a session (0004): only tokens. Its guard is the Auth's
  (goweb 0.26.0 `Auth.RequireBearer`): a token of a local account is refused once the
  account is gone, disabled, re-created or below the level it had when it made the token, and
  a demotion on the accounts page or with `vigia-one user` revokes it (Strix 20/12).

## Consequences

- `tokens.json` now also holds people's tokens, with their owner; the command line lists them
  all and can revoke any.
- A role changed (not removed) leaves the token as it is: it only reads, and only
  organizations the person still sees on the pages in practice.
- Ending sessions ends them on every device and for every organization, not only the one
  that removed or changed the person: one more sign-in, for the price of no stale roles.
  Any 200 from the service counts, the same role again included.
