---
type: process
status: verified
verified: 2026-12-06 @ ed61339
description: One-pass import of libraries, titles, artwork, markers and history from Plex, then a timed sync of the owner's plays, markers, ratings, collections and watchlist
consumes: [../objects/people/setting.md]
produces: [../objects/library/library.md, ../objects/library/item.md, ../objects/links/plex-link.md, ../objects/viewing/marker.md, ../objects/viewing/watch-history.md, ../objects/viewing/watchlist.md]
---

# Plex import and sync

Brings an existing Plex setup over in minutes, then keeps the useful parts in step.

## Input → Movement → Output

The Plex URL, token and path map go in. The import walks Plex's sections and creates libraries and items through the same guids a scan uses, with Plex's metadata, markers and history. After that a syncer copies new owner plays and runs extra passes (markers, matches, ratings, collections, Plex Watchlist) on an interval.

## Why this shape

Plex has already read every file once; asking it is far cheaper than reading a cloud library again. Paths may differ between Plex and Plexodus (Docker), so every Plex path goes through the path map before it's compared.

## Steps

1. Admin `POST /api/plex/import` (`internal/api/plex.go:188`) → `Importer.Start` (`internal/plex/importer.go:84`) → `run` (`:118`), `ensureLibrary` (`:154`), items via `scanner.EnsureItem` (`:506`), markers (`:378`).
2. Syncer on a timer, skipped while an import runs (`Syncer.Run`, `internal/plex/sync.go:238`; `once`, `:275`).
3. Owner plays only (`OwnerPlay`, `internal/plex/sync.go:524`) → `RecordPlay` with `source = 'plex'` (`:538`).
4. Extra passes (`runExtras`, `internal/plex/sync.go:347`): markers, matches (writes `plex_links`), ratings, collections, Plex Watchlist.
5. Separately, Plex friends and sign-in: hourly sharing check (`RunPlexFriends`, `internal/api/plexauth.go:399`).

## If you change this

- **Hits:** guids must stay identical to the scanner's, or import and scan duplicate each other ([item](../objects/library/item.md)). Path map logic (`internal/plex/importer.go:23`). Plays copied here must keep `source = 'plex'`.
- **Does not hit:** Plex itself, except Share, which writes to other people's Plex Watchlists (`internal/api/share.go`).

## Surfaces

| Surface | Role |
|---|---|
| Settings → Import from Plex | start, check, sync now |
| Plex server | read |

## See

- Objects: [Plex link](../objects/links/plex-link.md)
- Source: `internal/plex/importer.go`, `internal/plex/sync.go`
