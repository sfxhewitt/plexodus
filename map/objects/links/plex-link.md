---
type: object
cluster: links
universe: live
status: verified
verified: 2026-12-06 @ ed61339
entity: internal/db/schema.sql#plex_links
description: An item's link to its source on a Plex server (ratingKey, guid), used for import, markers, watch sync, collections and artwork
---

# Plex link

A row in `plex_links`, plus the Plex settings that reach the server. Plex is optional after the first import.

## Why this shape

Plex knows things a scan can't learn without reading files: markers, ratings, watch history, collections, artwork. The link keeps Plex's `rating_key` per item so later syncs can ask about that title directly. `plex_guid` notices when someone fixes a match in Plex, so the fix can be copied over.

## Shape

- `item_id`, `rating_key`, `markers_at` (`internal/db/schema.sql:189`); `plex_guid` in `migrate` (`internal/db/db.go:166`)
- Written by match and marker passes (`internal/plex/matches.go:231`, `internal/plex/markers.go:158`)
- Connection settings: database first, env second (`plexSettings`, `internal/api/plex.go:23`); path rewriting `PLEX_PATH_MAP` (`internal/plex/importer.go:23`)
- Watch sync copies **only the owner's** Plex plays (`OwnerPlay`, `internal/plex/sync.go:524`) into the account set as `plex_sync_user`
- Artwork is fetched through the Plex server and cached locally (`internal/api/plex.go:219`)

## Connected to

- **owns:** none
- **owned-by:** [item](../library/item.md)
- **joins:** [skip markers](../viewing/marker.md), [watchlist](../viewing/watchlist.md) (`plex_watchlist`), [collection](../library/collection.md)
- **looks-like-but-is-not:** Sign in with Plex (`users.plex_id`, `internal/auth/plex.go`), which links people, not titles

## If you change this

- **Hits:** the importer and every sync pass look titles up by `rating_key` (`plex_links_key` index). The sync is skipped while an import runs (`internal/api/server.go:92`). Plex history lands in [watch history](../viewing/watch-history.md) with `source = 'plex'` and in [watch state](../viewing/watch-state.md).
- **Does not hit:** scans. Removing every link only stops Plex syncing; libraries keep working.

## Surfaces

| Surface | Role |
|---|---|
| admin `/api/plex*` | settings, test, import, sync now |
| [Plex import and sync](../../processes/plex-import-and-sync.md) | writes |
| `/art/plex/{size}` | artwork proxy |

## See

- Source: `internal/plex/`, `internal/api/plex.go`
