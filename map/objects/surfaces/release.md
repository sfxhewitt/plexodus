---
type: object
cluster: surfaces
universe: live
status: verified
verified: 2026-12-06 @ ed61339 (build.yml lines include the paths-ignore added with this map)
entity: .github/workflows/build.yml
description: The rolling "latest" GitHub release that every push to main publishes and every installed server and APK pulls from
---

# Release

The `latest` release on GitHub, rebuilt on every push to `main`, plus versioned releases on `v*` tags.

## Why this shape

Servers update themselves: a systemd timer checks `latest` every 2 minutes and installs any new binary straight away, even mid-film, because the restart takes seconds and players resume. That makes a merge to `main` a deploy to Danny's seedbox and every friend's server.

## Shape

- Trigger: push to `main` (except `**.md` and `map/**`), `v*` tags, pull requests (`.github/workflows/build.yml:3`)
- Binaries `plexodus-linux-amd64` / `-arm64`, version `<ref>-<sha>` baked in (`build.yml:38`); deploy scripts copied alongside
- APKs and the Play bundle (`build.yml:124`); `SHA256SUMS` (`build.yml:173`); upload to `latest` (`build.yml:178`, `:195`); `android-version.json` (`build.yml:205`)
- Publish guard: an older build doesn't overwrite a newer one, unless the newer commits only touch `*.md` or `map/` (they start no run of their own) (`build.yml:183`)
- Server updater: timer every 2 min (`deploy/plexodus-update.timer:7`), compares `SHA256SUMS` (`deploy/update.sh:99`), then installs and restarts through `install.sh` (`deploy/update.sh:148`), or `start.sh` on no-sudo installs (`:138`); off with `PLEXODUS_AUTO_UPDATE=off` (`deploy/update.sh:83`)
- Status shown in Settings → Updates: `update-status.json` (`internal/api/autoupdate.go:18`)

## Connected to

- **owns:** none
- **owned-by:** none
- **joins:** [Android app](android-app.md) (its updater), every installed server
- **looks-like-but-is-not:** the Play Store / Appstore listing (`docs/store/`), which updates separately

## If you change this

- **Hits:** asset names are a contract with software already installed: `update.sh` looks for `plexodus-linux-$ARCH` in `SHA256SUMS`, `Updater.kt` for `android-version.json` and the APKs, README's one-liners for `install.sh` and `setup.sh`. Rename one and existing servers or phones silently stop updating. If you widen `paths-ignore`, widen the publish guard's exclude list to match, or a code push followed by an ignored push never reaches `latest`. The publish job needs only `server` (Go vet, Go tests, build) and `android` (`build.yml:155`): a failing Go test stops it, but the TV focus tests (`tv-ui` job) do **not**. Run them yourself before merging a TV change.
- **Does not hit:** tagged releases' contents when `latest` changes.

## Surfaces

| Surface | Role |
|---|---|
| GitHub Actions | builds, publishes |
| installed servers (`update.sh`), installed APKs | pull |
| `install.sh`, `setup.sh` | first install |

## See

- Source: `.github/workflows/build.yml`, `deploy/update.sh`
