# 0006. Each module page links the app's own panel

- Status: Accepted
- Date: 2026-12-21

## Context

vigia shows the executive view of each app (registra, rastreia, atualiza, monitora). New
alerts and notification settings are set up on the app's own panel. A person on a module
page needs the way there. The panel may be public or only on the client's internal network.

## Decision

- The operator sets the address per installation on the platform:
  `vigia-one install url <id> <address>`, `--clear` to remove it. It is kept in its own table
  `panel_links` (installation id, url). The app does not report it: an installation token
  must not be able to put a link on members' pages.
- The address is http or https with a host, without user or password, one line of at most
  300 characters (`checkPanelURL`). http is accepted for panels on an internal network.
- The module page shows one button per live installation of that component that has an
  address, with a line saying the panel has its own sign-in and may need the internal
  network or the VPN. The organization page links it beside the installation, and the API
  returns it as `panel_url`. A revoked installation shows no link.
- Today there is one live installation per organization and component (0002). The page
  already takes a list, so a second installation would need no change here.

## Consequences

- The link opens the panel's own sign-in; reusing the vigia sign-in there is a later step
  (the panels as clients of the same central sign-in).
- A panel on an internal network opens only from there or over the VPN. The dashboard stays
  outside.
