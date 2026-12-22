# 0009. Settings in vigia.yaml, over the environment for 0.x

- Status: Superseded by [0010](0010-config-yaml-only.md) in its fallback to the environment
  ("0.x reads both"); the rest stands
- Date: 2026-12-21
- Supersedes: [0007](0007-config-from-env.md)

## Context

The template's rule 2 (goweb 0011) is YAML first: the settings in one file the pipeline writes,
decoded strictly and read again while the app runs, the environment holding only where the app
runs and its secrets. 0007 kept vigia on `VIGIA_ONE_*` alone and named this wave as the time to
move, with the variables kept as a fallback. app.vigia.one runs from
`/etc/vigia-one/vigia-one.env` (OIDC through the variables, no `VIGIA_ONE_AUTH_CONFIG`) and
must start unchanged after the upgrade. registra (its 0007) and ajuda (its 0010) made the same
move: the file goes in front of the variables.

## Decision

- `VIGIA_ONE_CONFIG` names `vigia.yaml`. Each key stands for one `VIGIA_ONE_*` variable and goes
  through the checks it always did: `loadConfigFrom` and goweb's `auth.FromEnv`, with the file
  in front of `getenv`. So the sign-in built from the file is the one built from the same
  variables, provider ids included (`oidc`, `local`: the keys of global administrators and
  token owners). Unknown keys are refused; errors name the key and never echo a value.
- **0.x reads both.** Without `VIGIA_ONE_CONFIG` nothing changes. With it, a key the file sets
  wins over its variable and the environment fills what the file leaves out; the start log
  lists the settings still read from the environment. The next major reads settings only from
  the file.
- **Only in the environment:** `VIGIA_ONE_LISTEN` (the healthcheck reads it), `VIGIA_ONE_DATA_DIR`,
  `VIGIA_ONE_DB` (the file's last good copy lives in that database), `VIGIA_ONE_CONFIG`, and the
  fixed secrets `VIGIA_ONE_SECRET` and `VIGIA_ONE_AUTH_KEY`. The client secret and the
  invitations token keep their variable, and `sign_in.client_secret_env` / `invites.token_env`
  may name another: its own default or one outside `VIGIA_ONE_*` (so a key can't send the DSN,
  `VIGIA_ONE_SECRET`, the central's machine token or another key's secret where its own goes),
  not named by a second key, and set.
- goweb's own sign-in file stays where it was: `sign_in.providers_file` is the path
  (`VIGIA_ONE_AUTH_CONFIG`); its `auth:` section is not inlined in `vigia.yaml` this minor (its
  `*_env` names don't go through the rule above, and it excludes `type` and `global_admins`).
- **The invitations service reads no file.** `vigia-one invites` has no database for a last
  good copy and holds the central's machine token (0003); it keeps `VIGIA_ONE_INVITES_*`.
- **Reload every 30 s.** `lang` changes at once. Everything else is built at start (the look,
  the sign-in, the proxies, the invitations client) and waits for a restart; the log names
  those keys. A file is accepted only when it passes every check with the environment, the
  sign-in included; a broken one is refused, the reason logged, and the last good one stays.
- **Last good copy in the platform's database** (goweb confkit: `confkit_last_good`, appended
  after the panel links on SQLite and as `goweb-confkit-1` after `vigia-one-3` on PostgreSQL):
  a restart on a broken file starts on it and says so. The copy holds no secret. The commands
  (`org`, `install`, `token`, `user`) read the same file and the copy, and never write the copy:
  they check without the sign-in, so a copy they saved could be one the server refuses.

## Consequences

- A setting is changed by a commit to the file, not by editing the env file and redeploying.
- The file must be readable by the container user (65532) and mounted as a directory, so a file
  replaced by rename is seen.
- A new setting: a key in `fileKeys` and `fileConfig` (config_file.go), checked in
  `loadConfigFrom`, in `config.example.yaml` (`TestConfigFile`) and in `vigia.env.example`.
- At the next major: drop the variables the file replaces and refuse a start without the file.
