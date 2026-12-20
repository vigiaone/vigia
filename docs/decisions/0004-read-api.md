# 0004. A read API with tokens bound to organizations

- Status: Accepted
- Date: 2026-12-20

## Context

The family's apps (monitora, rastreia, atualiza, registra) each have a read API in goweb's
standard (`/api/v1`, tokens per consumer, `openapi.yaml` held against the routes). vigia only
had pages behind the central sign-in, so nothing could read it without a person's account:
not scripts, not Claude checking a deploy, not the MCP server planned over every app. vigia is
also the only app with several organizations, and goweb's tokens know nothing about them.

## Decision

- `/api/v1` read routes, the pages' data through the same loaders: `orgs`, `orgs/{org}` and
  one route per component. No writes yet; when they come, each gets its own scope
  (`RequireScope`), never a session.
- Tokens are goweb's (`vigia-one token add`, the file `<data dir>/tokens.json`, prefix
  `vigia-one_`). A token reads an organization only when it holds the scope `org:<slug>`
  besides `read`. A token with no `org:` scope reads nothing; the command refuses to make one,
  and refuses an organization that doesn't exist.
- Any organization a token may not read, one that doesn't exist and a malformed slug get the
  same 404 body (`TestAPIOrgIsolation`), as the pages do (rule 11).
- No session path: a browser reads the pages. goweb's `RequireToken` session branch checks the
  account's level, which organization roles never raise, and `RequireOrg` takes the
  organization from the first path segment and answers with the HTML error page.
- `VIGIA_ONE_TRUSTED_PROXIES` also feeds the tokens' failure limit, so bad tokens are counted per
  real address and not for everyone behind the proxy.

## Consequences

- A consumer (a script, Claude, the MCP server) gets one token per organization set, in the vault.
- No cross-organization token: the platform's administrators read with one scope per
  organization. Revisit if there are many organizations, with a scope such as `orgs:all` given
  only on the command line.
- Session reads (a signed-in person's browser calling the API) would need a guard built on
  `Memberships`: a new decision if a page ever needs it.
