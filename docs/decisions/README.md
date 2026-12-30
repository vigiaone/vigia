# Decisions

One short file per decision that would be expensive to change later: the data model, how
sign-in works, which grants the app needs, what is stored where and for how long, an
external service it depends on. Small choices that the code and its tests already explain
don't need one.

- Name: `NNNN-short-title.md`, numbered in order (`0002-...`, `0003-...`). Never renumber.
- Copy [`0000-template.md`](0000-template.md). Keep it to one screen.
- A decision is never edited to say something else: write a new one that supersedes it and
  set the old one's status to `Superseded by NNNN`.
- Write it in the same commit as the change it explains, or before it.

Small apps may never have more than [0001](0001-record-decisions.md). That is fine.

## Index

- [0001](0001-record-decisions.md) Record expensive decisions here
- [0002](0002-ingest-and-organizations.md) What the apps send, and whose it is
- [0003](0003-invitations.md) Invitations: the page here, the privileged account in a service of its own
- [0004](0004-read-api.md) A read API with tokens bound to organizations
- [0005](0005-tokens-on-the-api-page.md) People make their own read tokens on the API page
- [0006](0006-panel-links.md) Each module page links the app's own panel
- [0007](0007-config-from-env.md) Settings stay in VIGIA_ONE_* variables for now (superseded by 0009)
- [0008](0008-prune-in-the-web-process.md) The web process prunes old batch ids itself
- [0009](0009-config-yaml-first.md) Settings in vigia.yaml, over the environment for 0.x (fallback superseded by 0010)
- [0010](0010-config-yaml-only.md) Settings only in vigia.yaml; the environment holds secrets
- [0011](0011-centraliza-names.md) One name, centraliza: prefix, file, image and containers; the invitations service reads the file
- [0012](0012-several-replicas.md) The platform can run several replicas
- [0013](0013-latest-versions.md) The latest versions are looked up once a day; where a module runs comes in a header
- [0014](0014-sonda-link.md) Sonda is a link in the menu before it is a module
- [0015](0015-connections-page.md) The connections page shows the apps and the role map, and grants nothing
