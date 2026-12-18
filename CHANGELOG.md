# Changelog

All notable changes to vigia-one. Versions follow [SemVer](https://semver.org/); images are
published as `registry.gutocarvalho.net/images/vigia-one:<version>-<build>`.

## 0.1.0 — 2026-12-18

- First version of the vigia central platform. The family's apps report to it outbound only
  (goweb `report`, decision 0013 there): `POST /api/ingest/v1/{component}` with a token per
  installation, bound to one organization and one component.
- registra is the first component: each organization's published rounds at `/<org>/registra`,
  and its installations (version, last report, items lost in the queue) at `/<org>/`.
- `vigia-one org add|list` and `vigia-one install add|list|revoke` on the command line; the
  token is shown once and only its hash is kept.
- Sign-in through the central (OIDC, goweb 0.13 organizations): each person sees the
  organizations where the central gave them a role, with a switcher in the header, and lands
  on the first one. Anyone else gets the same 404 as an organization that doesn't exist.
  Global administrators are named accounts (`VIGIA_ONE_GLOBAL_ADMINS`) or local accounts.
  `vigia-one org add <slug> <name> --central-id <id>` binds an organization to its id at the
  central, once.
- PostgreSQL or SQLite.
