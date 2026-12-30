# 0015. The connections page shows, and never grants

- Status: Accepted
- Date: 2026-12-30

## Context

People asked where, in the platform, they connect an organization here to the same organization in another app
of the family (Sonda, 0014), and where they grant a role. It looked like a page that would write to the central
sign-in (Zitadel).

But the family shares one central project: a role is a single claim the central issues, and every app reads it.
There is nothing to map and nothing to connect: whoever has a role in an organization here has the same role in
Sonda already. Granting and revoking happen at the central (and, for members of an organization, on the people
page, 0003); a second place to write them would be a second source of truth and a privileged write from a page
anyone with a role can open.

## Decision

- `/<org>/connections` is a viewer page. It shows the apps an organization reaches with the same sign-in — this
  platform, always, and Sonda when `centraliza.yaml` names it (0014) — and the role map (owner, admin, editor,
  viewer), the same across every app, with the viewer's own role marked.
- It is read only: no form, no central call, no new privilege. The lede says who sets roles and where.
- The people page (0003), for those who may manage members, is linked from it; the link shows only to them
  (`CanPeople`).

## Consequences

- No screen in the platform writes a grant to the central; the page cannot drift from what the central issues.
- When an app stops sharing the central project, or a role stops being one-to-one, this page is where that is said.
