# 0014. Sonda is a link in the menu before it is a module

- Status: Accepted
- Date: 2026-12-29

## Context

[Sonda](https://sonda.one) measures services from several places, keeps their incidents and publishes status pages.
It has its own panel and does not report to the platform yet. The people of an organization already have an account
at the central sign-in and a role here, and Sonda accepts the same central.

A panel link (0006) belongs to an installation, which is made to receive reports. An installation of a component that
reports nothing would show as "never sent", and there is no page of the module to put the link on.

## Decision

- `centraliza.yaml` names each organization's panel: `sonda: ["acme=https://sonda.example.org/acme/"]`. Only the
  operator sets it, and it passes the same check as a panel link (`checkPanelURL`).
- The modules' menu shows it last and apart, in the shape of the organization's badge, with the arrow of a link that leaves, only on the pages of an organization it names.
- Nothing about the person goes in the address. Who may enter, and with which role, Sonda asks the central.

## Consequences

- Removing a person's role here removes it there at their next sign-in, since both read the same claim.
- When Sonda reports to the platform it becomes a component with a page, and this key goes away.
