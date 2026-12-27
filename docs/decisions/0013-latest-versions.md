# 0013. The latest versions are looked up once a day; where a module runs comes in a header

- Status: Accepted
- Date: 2026-12-27

## Context

The list of installations showed the version each module reported, with no way to know that a later
one is out, nor whether the module runs in Kubernetes or Docker.

## Decision

- The platform asks, at start and then once a day, for the latest version of each module and of
  itself: the repository's `VERSION` on `main` and the tags of the public image. The latest is the
  highest `X.Y.Z-BUILD` tag that is not past `VERSION`: this leaves out a version that was taken
  back and one whose image is not ready.
- Only public pages are read, without identification. `updates.check: false` turns it off. A failure
  keeps the last known version and is tried again in an hour; no page waits for the lookup. The
  result is in memory, so each replica asks for itself.
- Everyone in the organization sees both versions; only its owners and administrators see the
  notice, and only global administrators the one about the platform.
- An installation says where it runs in the `Vigia-Runtime` header of each batch (goweb 0013), kept
  in the table `runtimes`. It is shown as it came: information, never a permission.

## Consequences

- No message is sent about a new version; the notice is on the page.
- An installation without outbound access shows a dash, and turns the lookup off to keep the log clean.
