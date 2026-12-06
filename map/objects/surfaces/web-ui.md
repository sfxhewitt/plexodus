---
type: object
cluster: surfaces
universe: live
status: verified
verified: 2026-12-06 @ ed61339
entity: web/src/main.tsx
description: The React + TypeScript UI, built into the binary; one build with two interfaces, regular web and the 10-foot TV mode
---

# Web UI

`web/`: the regular interface (`web/src/pages`, `components`) and the TV interface (`web/src/tv`), chosen at load.

## Why this shape

One build serves browsers, phones and TVs. Each interface is its own chunk with its own styles so neither pays for the other. The TV interface is what the Android app shows on Fire TV and Android TV.

## Shape

- Split: `isTvMode()` picks `tv/TvApp` or `webApp` (`web/src/main.tsx:6`, `web/src/tv/detect.ts:2`); `?tv=1` forces TV mode in a browser
- API client and shared types: `web/src/api.ts` (`api` object at `:407`)
- TV routes (`web/src/tv/TvApp.tsx:328`); `/voice` handles `plexodus://play` and `open` (`web/src/tv/TvApp.tsx:144`)
- Android bridge: `window.PlexodusNative` (`web/src/native.ts:60`)
- Built to `web/dist` and embedded with `go:embed all:dist` (`web/embed.go:9`)
- Tests: `npm run typecheck` (in `make test`) and Playwright D-pad focus tests against a mocked API (`web/e2e/`, CI job `tv-ui`)

## Connected to

- **owns:** none
- **owned-by:** the binary (embedded)
- **joins:** [HTTP API](http-api.md), [Android app](android-app.md)
- **looks-like-but-is-not:** a separate TV app. It's the same build in TV mode

## If you change this

- **Hits:** a type in `api.ts` must match the Go JSON. A feature usually needs both `pages/` and `tv/pages/`. TV screens must keep D-pad focus working: run the e2e tests and keep `web/e2e/mock.ts` (the mocked API) in step with real responses. Calls to `native.*` must check `nativeHas(...)` because older installed APKs lack newer bridge methods (`web/src/native.ts:70`).
- **Does not hit:** the Android Kotlin code, unless you change the bridge.

## Surfaces

| Surface | Role |
|---|---|
| browsers, phones | regular interface |
| Android app WebView on TVs | TV interface |

## See

- Source: `web/src/`, dev loop in `docs/tv-dev.md`
