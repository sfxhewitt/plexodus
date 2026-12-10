---
type: object
cluster: people
universe: live
status: verified
verified: 2026-12-06 @ ed61339
entity: internal/db/schema.sql#settings
description: Server-wide key/value settings (keys, Plex, Trakt, sign key); the database value wins over env vars for most keys, but not for auto-update
---

# Setting

A row in `settings`: what Settings in the UI saves, plus values the server makes for itself.

## Why this shape

A key/value table lets Settings add options without a migration. Startup flags and env vars (`internal/config/config.go`) are the fallback when the database has no value.

## Shape

- `key`, `value` (`internal/db/schema.sql:1`); read and written through `DB.Setting` / `SetSetting` (`internal/db/db.go:248`)
- **The database wins** for `tmdb_key` (`cmd/plexodus/main.go:54`) and `plex_url`, `plex_token`, `plex_path_map` (`internal/api/plex.go:23`). README says to put the Plex token in `/etc/plexodus.env`; a token saved in Settings overrides it.
- **The env wins** for auto-update: `PLEXODUS_AUTO_UPDATE=off` overrides Settings (`deploy/update.sh:83`)
- Made by the server on first start: `stream_sign_key` (signs stream links) and `api_key` (`internal/api/server.go:83`, `:111`)
- Other keys in use: `anthropic_key`, `trakt_client_id/secret`, `public_url`, `plex_sync*`, `plex_*_checked`, `invite_directory_secret`

## Connected to

- **owns:** none
- **owned-by:** none
- **joins:** none
- **looks-like-but-is-not:** per-user preferences (`user_library_prefs`, `pick_genres`), which are rows per viewer

## If you change this

- **Hits:** deleting or changing `stream_sign_key` breaks every stream link already handed out (VLC, Infuse, `.m3u`). Renaming a key orphans the saved value on every server. `GET /api/settings` returns keys masked through `maskKey` (`internal/api/admin.go:392`): a new secret setting needs the same treatment.
- **Does not hit:** the env file. Saving in Settings never writes `/etc/plexodus.env`.

## Surfaces

| Surface | Role |
|---|---|
| admin `GET/PUT /api/settings` | read, write (`internal/api/admin.go`) |
| background jobs | cursors and "last checked" stamps |

## See

- Source: `internal/db/db.go`, `internal/config/config.go`
