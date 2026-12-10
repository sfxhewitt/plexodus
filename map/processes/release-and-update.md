---
type: process
status: verified
verified: 2026-12-06 @ ed61339 (build.yml lines include the paths-ignore added with this map)
description: A push to main builds, tests and publishes the latest release; every installed server installs it within about 2 minutes and restarts
consumes: []
produces: [../objects/surfaces/release.md]
---

# release and update

How a merged change reaches Danny's TV, and everyone else's.

## Input → Movement → Output

A push to `main` (not only `*.md` / `map/`) goes in. CI vets, tests and builds the binaries and APKs, then replaces the assets of the rolling `latest` release. On every installed server a timer compares checksums and, if the binary changed, installs it and restarts Plexodus. The Android app checks `android-version.json` and offers its own update.

## Why this shape

Danny wanted fixes to land without SSHing into a seedbox. The cost is that `main` is production: there is no staging step.

## Steps

1. CI jobs `server` (vet, test, binaries) and `android` (APKs) (`.github/workflows/build.yml:16`, `:89`); `tv-ui` runs alongside but isn't required.
2. `release` needs `server` and `android`, push only (`build.yml:154`); uploads to `latest` (`build.yml:178`).
3. The publish guard skips an older build unless every newer commit on `main` only touches `*.md` or `map/` (`build.yml:183`).
4. Server: `plexodus-update.timer` every 2 minutes (`deploy/plexodus-update.timer:7`) runs `update.sh`: checksum compare (`deploy/update.sh:99`), then `install.sh` installs and restarts (`deploy/update.sh:148`).
5. Running server reports updater status in Settings → Updates (`internal/api/autoupdate.go:107`).

## If you change this

- **Hits:** every installed server within minutes, including during a film. Before merging: `make test`, and the TV focus tests for TV changes. A database migration ships to every server at once and can't be rolled back by reverting (`migrate` only adds columns, `internal/db/db.go:122`).
- **Does not hit:** servers with `PLEXODUS_AUTO_UPDATE=off`, and Play Store installs.

## Surfaces

| Surface | Role |
|---|---|
| GitHub Actions | build and publish |
| installed servers and APKs | pull |

## See

- Objects: [release](../objects/surfaces/release.md)
- Source: `.github/workflows/build.yml`, `deploy/update.sh`
