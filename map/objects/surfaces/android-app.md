---
type: object
cluster: surfaces
universe: live
status: verified
verified: 2026-12-06 @ ed61339
entity: android/app/src/main/java/app/plexodus/MainActivity.kt
description: Android, Android TV and Fire TV app (app.plexodus) - a WebView of the server's UI plus a native player, deep links and a self-updater
---

# Android app

`android/`: package `app.plexodus`. The TV app on Danny's Fire TV Cube and the kids' TV.

## Why this shape

The UI comes from the server, so most changes ship without a new APK. The native part covers what a WebView can't: direct-playing MKV, HEVC, AC3 and DTS (ExoPlayer or VLC engines), lip sync, and being opened by other apps.

## Shape

- WebView loads the server URL, with an optional start path (`MainActivity.kt:120`, `:125`); bridge registered as `PlexodusNative` (`MainActivity.kt:80`), methods in `inner class Bridge` (`MainActivity.kt:242`)
- Native player: `PlayerActivity`, engines `ExoEngine` / `VlcEngine`; gets server, session cookie and item id as extras (`PlayerActivity.kt:252`)
- Deep links `plexodus://play?q=` and `plexodus://open?q=` (`AndroidManifest.xml:42`) → `/voice?q=` in the UI (`PlayLinkActivity.kt:9`)
- Server address or invite code: `ConnectActivity.kt`
- Self-update from `android-version.json` and `plexodus.apk` in the `latest` release (`Updater.kt:30`); Play Store build is the `store` flavour

All paths above are under `android/app/src/main/` (Kotlin under `java/app/plexodus/`).

## Connected to

- **owns:** none
- **owned-by:** [release](release.md) (built and published by CI)
- **joins:** [web UI](web-ui.md) through the bridge, [HTTP API](http-api.md)
- **looks-like-but-is-not:** the TV interface itself, which is web code

## If you change this

- **Hits:** bridge methods: both `native.ts` and `Bridge`; installed APKs update on their own schedule, so the web side must cope with older ones (`nativeHas`). The deep link scheme, its `play` / `open` hosts and the `q` / `from` parameters are used by LUMEN ([outside consumers](../../effects/CONTEXT.md#outside-consumers)). APK asset names are read by `Updater.kt` from releases already out.
- **Does not hit:** the server. A change here needs no server deploy, only a new APK (any push to `main` builds one).

## Surfaces

| Surface | Role |
|---|---|
| Fire TV, Android TV, phones | runs it |
| LUMEN, Alexa skill (via LUMEN) | open it by deep link |

## See

- Source: `android/README.md`, `android/app/src/main/java/app/plexodus/`
