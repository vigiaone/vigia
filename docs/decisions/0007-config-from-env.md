# 0007. Settings stay in VIGIA_ONE_* variables for now

- Status: Superseded by [0009](0009-config-yaml-first.md)
- Date: 2026-12-21

## Context

The template (open/base/go-app-template, its decision 0002; goweb 0011) puts every setting in one
YAML file, decoded strictly and reloaded when it changes, with the environment holding only
listen, data dir, database, config path and secrets. Vigia predates that rule: every setting is
a `VIGIA_ONE_*` variable (`vigia.env.example`, `invites.env.example`), read once at start by
`loadConfig` and validated with a message that says what is expected (AGENTS.md rule 7).

## Decision

Keep the configuration in the environment in this round. No YAML file, no reload. The sign-in
may already come from a YAML file through goweb's `VIGIA_ONE_AUTH_CONFIG`, and the server and
`vigia-one user` build it the same way (`authConfig` in main.go).

## Why

- Two running installations (app.vigia.one and the localhost stack in `examples/stack/`) are
  set up entirely by env files; moving to YAML is a migration for each, with a period where both
  must be read. It is not a fix and does not belong in the round that only closes gaps.
- Almost every setting is restart-only anyway (database, sign-in, the invitations service), so a
  live reload buys little here today.
- Secrets are already only in variables, which is what the YAML rule keeps from the
  environment.

## Consequences

- The template's config tests (`TestSettingsFromFileOnly`, `TestReload`, `TestConfigFile`)
  don't apply; `loadConfig`'s checks and the world tests cover the settings.
- Revisit in the YAML-first wave of the family's apps: then the settings move to `vigia.yaml`
  with the variables kept as a fallback for one minor release, and `vigia.env.example` shrinks
  to the secrets and the four process settings.
