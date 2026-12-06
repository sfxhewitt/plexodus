---
type: object
cluster: library
universe: live
status: verified
verified: 2026-12-06 @ ed61339
entity: internal/db/schema.sql#libraries
description: A named set of root folders of one kind (movies or shows) that the scanner walks
---

# Library

A row in `libraries`: a name, a kind (`movies` | `shows`) and a JSON array of root folders. Product and code use the same word.

## Why this shape

One library can span several mount folders (`paths` is an array), but it holds one kind only, because the kind picks the filename parser: films by title and year, shows by show folder, season and episode. Access control is per library, so it is also the unit you share with a friend.

## Shape

- `libraries`: `id`, `name`, `kind` CHECK movies|shows, `paths` JSON array, `trust_dir_mtime`, `last_scan_at` (`internal/db/schema.sql:21`)
- `directories`: folder mtimes remembered between scans, only used when `trust_dir_mtime = 1` (`internal/db/schema.sql:33`)
- Loaded for a scan by `scanner.LoadLibrary`, which cleans each root path (`internal/scanner/scanner.go:94`)
- Big libraries are switched to trusting folder times at startup by `trustBigLibraries` (`cmd/plexodus/main.go:122`); a nightly full scan still lists everything (`cmd/plexodus/main.go:143`)

## Connected to

- **owns:** [item](item.md), [media file](media-file.md), `directories` (all `ON DELETE CASCADE`)
- **owned-by:** none
- **joins:** [account](../people/account.md) through `user_libraries` (access) and `user_library_prefs` (hidden from menu / Home, display only)
- **looks-like-but-is-not:** a [collection](collection.md) (a franchise or Plex collection across libraries)

## If you change this

- **Hits:** deleting a library cascades to every item, file, resume point, play and watchlist row in it (`internal/api/admin.go:105`). Editing it starts a full scan (`internal/api/admin.go:101`). Changing `kind` values hits the CHECK constraint, `scanner` parsing and `Library.kind` in [web UI](../surfaces/web-ui.md) (`web/src/api.ts:127`).
- **Does not hit:** removing a root from `paths` does **not** delete that root's files. The scan only removes files under roots it walks (`internal/scanner/scanner.go:418`), so they stay in the database and stay browsable. Clean them up deliberately if you build "remove a folder".

## Surfaces

| Surface | Role |
|---|---|
| admin API `/api/libraries` | writes (`internal/api/admin.go:62`) |
| [scan](../../processes/scan.md) | reads roots, writes `last_scan_at`, `directories` |
| [Plex import](../../processes/plex-import-and-sync.md) | creates libraries for Plex sections (`internal/plex/importer.go:154`) |
| [HTTP API](../surfaces/http-api.md) | `GET /api/libraries`, filtered by access (`internal/api/items.go:164`) |

## See

- Source: `internal/db/schema.sql`, `internal/api/admin.go`
