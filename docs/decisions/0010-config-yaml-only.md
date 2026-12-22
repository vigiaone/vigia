# 0010. Settings only in vigia.yaml; the environment holds secrets

- Status: Accepted
- Date: 2026-12-21
- Supersedes: [0009](0009-config-yaml-first.md) in its fallback to the environment ("0.x reads
  both"); the rest of 0009 stands

## Context

0009 put the settings in `vigia.yaml` and kept the `VIGIA_ONE_*` variables as a fallback for
0.x, to go at "the next major". app.vigia.one already runs on the file: its environment is
`VIGIA_ONE_LISTEN`, `VIGIA_ONE_DATA_DIR`, `VIGIA_ONE_CONFIG`, `VIGIA_ONE_DB` and the secrets
`VIGIA_ONE_SECRET`, `VIGIA_ONE_CLIENT_SECRET`, `VIGIA_ONE_INVITES_TOKEN`. The owner decided the
environment holds only secrets (and where the process runs). In 0.x a minor may break, so the
fallback goes now (0.14.0) instead of waiting for 1.0. Two sources for one setting make "which
value is in force?" a question with two answers; a variable that silently stops counting is
worse.

## Decision

- **Settings come only from the file.** `VIGIA_ONE_CONFIG` is required by the server and by the
  commands (`org`, `install`, `token`, `user`); without it they refuse with a message that says
  where the settings went. Each key is still read under its old variable name by
  `loadConfigFrom` and goweb's `auth.FromEnv`, so the checks and the sign-in are unchanged, but
  the getter they read through (`fileSettings.over`) returns the file's value or nothing for a
  setting, a secret from its variable (or the one a `*_env` key names), the few
  environment-only names (`envVars`) from the environment, "" for any other `VIGIA_ONE_*` name,
  and the environment for names outside `VIGIA_ONE_*` (the secrets goweb's providers file names
  with its own `client_id_env` / `client_secret_env`).
- **The environment** holds `VIGIA_ONE_LISTEN`, `VIGIA_ONE_DATA_DIR`, `VIGIA_ONE_DB`,
  `VIGIA_ONE_CONFIG`, the secrets `VIGIA_ONE_SECRET`, `VIGIA_ONE_AUTH_KEY`,
  `VIGIA_ONE_CLIENT_SECRET`, `VIGIA_ONE_INVITES_TOKEN`, and any variable a `*_env` key names
  (in `vigia.yaml` or in the providers file).
- **A former setting variable refuses the start**, and the commands: every one still set is
  named with the key it moved to, never with its value. Checked before the database or the file
  opens, so a refusal never falls back to the last good copy and starts anyway.
- **The invitations service stays on its variables** for now. Moving its own settings
  (`VIGIA_ONE_INVITES_CENTRAL_URL`, `_CENTRAL_HOST`, `_PROJECT`, `_PEOPLE_ORG`, `_ADMIN_ORG`,
  `_LOGIN_URL`, `_GLOBAL_ADMINS`, ...) needs a file format of its own, a mount in the
  deployment, and a reload story without a database for a last good copy (it has none); that is
  more than this change, and its env file mixes them with its central token. Open: a later
  decision.

## Consequences

- An operator upgrading from 0.13 with settings still in the environment gets a refusal that
  lists what to move; with the file complete and the variables gone (app.vigia.one today) the
  upgrade changes nothing.
- A setting left out of the file takes its default, never a value from the environment: the
  file is the whole answer to "what runs".
- A new setting is a key (`fileKeys`, `fileConfig`, `config.example.yaml`), never a variable; a
  new variable only for a secret or where the process runs.
- The local stack and the compose mount `vigia.yaml`; tests write one (`settingsYAML`) and start
  through `startConfig`.
