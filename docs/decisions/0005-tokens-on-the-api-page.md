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
  `<source>:<central id>`: the same id at another provider is someone else). Someone removed directly at the central keeps
  reading until the token ends, 30 days at most.
- The API still never reads through a session (0004): only tokens.

## Consequences

- `tokens.json` now also holds people's tokens, with their owner; the command line lists them
  all and can revoke any.
- A role changed at the central (not removed) leaves the token as it is: it only reads, and
  only organizations the person still sees on the pages in practice.
