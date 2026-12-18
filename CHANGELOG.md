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
- Sign-in through goweb (local accounts, OIDC or Mastodon). Until organizations come from the
  central sign-in, an organization's pages are for global administrators only.
- PostgreSQL or SQLite.
