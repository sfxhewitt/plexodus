---
type: object
cluster: surfaces
universe: live
status: verified
verified: 2026-12-06 @ ed61339
entity: internal/api/server.go
description: The one HTTP server - public, signed-in and admin routes, JSON shapes, access filtering, and the embedded UI
---

# HTTP API

`internal/api`: every route, in one table, plus the embedded web UI at `/`.

## Why this shape

Three tiers in one place make it easy to see what's reachable without signing in. Access rules are applied in SQL (`aclJoin`) rather than after the query, so a friend or a kids profile never gets a row they shouldn't, even in counts.

## Shape

- Route table: `Handler` (`internal/api/server.go:142`): public routes first, then `user(...)`, then `admin(...)`
- Middleware: `requireUser`, `requireAdmin` (`internal/api/server.go:375`, `:386`)
- Access in queries: `aclJoin` (libraries and kids age) and `canView` for single items (`internal/api/items.go:119`, `:288`)
- JSON types: `Card` (`internal/api/items.go:22`), `Row` (`:420`), Home = `{hero, rows}` (`:567`); `/api/status` says `"name": "Plexodus"` (`internal/api/server.go:447`)
- Home is cached per viewer, in memory and under `<data>/home-cache` (`internal/api/homecache.go:16`)
- `POST /api/scan` also accepts the API key, for Sonarr/Radarr hooks (`internal/api/admin.go:164`)

## Connected to

- **owns:** none
- **owned-by:** `cmd/plexodus` (`api.New`, `cmd/plexodus/main.go:66`)
- **joins:** every object card
- **looks-like-but-is-not:** a public API. It has no versioning, but other apps depend on parts of it

## If you change this

- **Hits:** a route or JSON field change hits `web/src/api.ts` and both UIs ([web UI](web-ui.md)), the Android native player's request ([Android app](android-app.md)), and LUMEN for `/api/status`, `/api/profiles`, `/api/home`, `/api/login`, `/api/auth/plex` ([outside consumers](../../effects/CONTEXT.md#outside-consumers)). A new query over items must go through `aclJoin` / `canView` / `kidsCond`, or titles leak to friends and kids. Anything that changes Home must call `forgetHome` or `homeChanged`. The first Home after a deploy is the one saved on disk, in the old shape, then rebuilt.
- **Does not hit:** stream links' auth: `/api/stream` is public and checks its own signature ([play](../../processes/play.md)).

## Surfaces

| Surface | Role |
|---|---|
| [web UI](web-ui.md), [Android app](android-app.md) | main clients |
| LUMEN launcher, Sonarr/Radarr, external players | outside clients |

## See

- Source: `internal/api/server.go`
