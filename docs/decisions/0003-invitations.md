# 0003. Invitations: the page here, the privileged account in a service of its own

- Status: Accepted
- Date: 2026-12-19

## Context

People enter an organization with a role the central sign-in (Zitadel) gives them in the
project `vigia` (goweb decision 0012). Until now only the instance's administrators could give
one, by hand. The owners and admins of an organization must be able to invite people, change
their role and take it away, from this platform.

That needs an account at the central with more power than any visitor: it looks people up by
e-mail across organizations, creates accounts, sends the invitation and writes the role. The
platform faces the internet; a flaw in it must not hand that account over.

Measured on Zitadel 4.22 (instance roles and organization roles, 2026-12-19):

- finding a person by e-mail in another organization needs `IAM_OWNER_VIEWER` (read-only,
  the whole instance); with organization roles alone the search sees only those organizations;
- `ORG_USER_PERMISSION_EDITOR` in an organization gives, changes and removes roles there and
  nothing else: no new accounts, no password, no e-mail;
- `ORG_USER_MANAGER` in an organization also creates accounts there, and changes their e-mail
  and password: holding it in the client organizations would mean taking over their people.

## Decision

- **Two processes from one image.** `vigia-one` is the web platform. `vigia-one invites` is an
  internal service with no page: no public name, no route through the WAF, only a private
  network beside the platform. Only it holds the central's token (`VIGIA_ONE_INVITES_*`); the
  platform holds a token that only opens this service: one value in both environments,
  compared by its hash in constant time (one caller, so no tokens file). Its API follows the
  family's shape (`/api/v1`, goweb `api`, `invites-openapi.yaml` held against the routes).
- **The central account is a machine user with the least that works:** `IAM_OWNER_VIEWER` on the
  instance, `ORG_USER_PERMISSION_EDITOR` in each client organization, and `ORG_USER_MANAGER`
  only in one organization made for it, `pessoas`, where the accounts it creates live. It has
  nothing in the organization of the instance's administrators.
- **A new person's account lives in `pessoas`**, not in the organization that invited them
  first: the account is the person's, the roles are the organizations'. Taking an organization
  away never takes the person's account with it.
- **The service does not trust the platform.** Every request names the actor (their id at the
  central), and the service asks the central what that actor holds in that organization now: a
  session's roles can be hours old. It enforces, whatever the platform says:
  - only the four roles of `vigia`, only organizations with a grant of `vigia`, never the
    administrators' organization or `pessoas` itself as the target;
  - owner and admin may invite; only an owner (or a global administrator, named in the
    service's own settings) may give, change or take away the owner role;
  - nobody gives themselves a role (an invitation of their own address included), changes or
    removes their own, and an organization never loses its last owner;
  - one role per person per organization;
  - hourly limits per organization and per actor, and one for the whole service: for
    invitations (refused attempts count too), and three times that for role changes and
    removals;
  - the instance administrators' accounts are neither invited nor changed from here;
  - one log line per change (actor, organization, person, role), never a token.
- **E-mail rules:** no account with that address: create it in `pessoas` and send the
  invitation, with the login's own link (`/ui/v2/login/verify?…&invite=true`). One account with
  the address confirmed: give the role. One account in `pessoas` that is still pending (made
  here, address not confirmed, no password ever): send the invitation again first, then give
  the role (also when it is already a member: a lost mail); if the central answers that it is
  no longer pending, refuse. Any other account with the address not confirmed: refuse, since
  the role would go to whoever typed it in or changed their own address to it. More than one
  account, or an administrator's: refuse. Every refusal of an address is one answer
  (`address`), so the form tells nobody which accounts exist; the reason is logged. Accepting
  the invitation is what confirms the address (measured). Invitations of one address are made
  one at a time across organizations, so two can't make two accounts.
- **The platform's side:** `/{org}/people` for owners, admins and global administrators
  (`RequireOrg(Admin)`), POST forms with CSRF only (the WAF block allows GET, POST and HEAD),
  and its own record of each change. Without `VIGIA_ONE_INVITES_URL` and `_TOKEN` there is no
  page and no link: the feature is optional.

## Consequences

- A flaw in the platform reaches the service's rules, not the central: at worst roles of
  `vigia` in organizations that already exist, given or taken by someone who really is an owner
  or admin there (the service asks the central), all logged.
- The actor is asserted, not proven: the platform names them (`X-Actor`) and the service checks
  what that person holds at the central now. A compromised platform can name any person whose
  id it knows, a global administrator of the service included, and act as them, within the
  hourly limits. Proving the actor (forwarding the person's central token for the service to
  check) is the next step if the platform's exposure grows.
- Not covered: the per-organization lock lives in memory (one replica of the service). The
  central's searches may lag a write by a moment, so after a role change or a removal the
  service waits, still holding the lock, until the search shows it (at most 3 s, whether or
  not the caller is still connected; Strix 19/12). If it still does not show, the
  organization's next change is refused (503) until a search does: a role change shows once
  the search has the grant at the sequence the write returned or later (the central's
  per-object change counter, measured), a removal once the grant is gone. No
  timer (it would judge on a list that may be stale); the pending change lives in memory and
  a restart clears it. Changes made directly at the central don't go through these rules. A deactivated person keeps their grants until removed.
- What remains if the service's own token leaks: it reads every account's profile, writes roles
  of `vigia`, and can take over the accounts in `pessoas` (it may reset their password and
  e-mail). The token lives only in the service's environment, expires, and is rotated with the
  central's other machine tokens. Whether a second factor resists that account was not
  measured: count on it only after a test.
- Each new client organization needs the machine user as `ORG_USER_PERMISSION_EDITOR` there:
  the same step that adds the organization and its grant.
- A role given or taken away counts at the person's next sign-in (goweb 0012: the session
  keeps what the sign-in brought, for at most the session's lifetime, 4 h by default). The
  session is a signed cookie with no server-side state, so signing out ends it in that
  browser only: a copy taken before keeps working until it expires (Strix 19/12, accepted
  as goweb's design). Removing someone in a hurry is also ending their session at the
  central; the 4 h is goweb's default, not a setting of vigia-one yet.
- People who already have an account at the central (in an organization of their own, or the
  bolha's sign-in later) keep it; they only gain a role.
