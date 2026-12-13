---
type: object
cluster: library
universe: live
status: verified
verified: 2026-12-06 @ ed61339
entity: internal/db/schema.sql#items
description: Every browsable thing (film, show, season, episode) in one items table, keyed by a guid the scanner and Plex importer share
---

# Item

A row in `items`. "Title", "film", "show", "season" and "episode" are all items, told apart by `kind`.

## Why this shape

One table with a `parent_id` tree (show → season → episode) keeps browsing, search and watch state on one key. The `guid` is built from the library and the path or title, not from a database id, so a rescan and a Plex import land on the same row instead of duplicating it.

## Shape

- Columns: `kind` CHECK movie|show|season|episode, `guid` UNIQUE, `parent_id`, titles, TMDB ids, artwork paths, `meta_state` pending|matched|unmatched|error (`internal/db/schema.sql:43`)
- Added later in `migrate`: `content_rating`, `age`, `collection_id`, `match_manual`, `rt_critic`, `rt_audience` (`internal/db/db.go:134`, `:137`, `:151`, `:168`, `:171`)
- Guid formats: `movie:<lib>:<title>:<year>`, `show:<lib>:<showDir>`, `season:<showId>:<n>`, `episode:<seasonId>:<n>` (`internal/scanner/scanner.go:589`)
- `EnsureItem` inserts by guid, used by the scanner and the Plex importer (`internal/scanner/scanner.go:597`, `internal/plex/importer.go:506`)
- Search: `items_fts` (everything) and `titles_fts` (films and shows only), kept in step by triggers (`internal/db/schema.sql:111`, `:137`)
- Kids filter: `age`, inherited by seasons and episodes from the show; no age counts as 99, so unrated titles are hidden (`internal/api/profiles.go:17`)

## Connected to

- **owns:** [media file](media-file.md), [skip markers](../viewing/marker.md), `companion_notes`, `item_moods`, and every per-viewer row in [viewing](../viewing/)
- **owned-by:** [library](library.md)
- **joins:** [collection](collection.md) via `collection_id` (TMDB) or `collection_items` (Plex); [Plex link](../links/plex-link.md)
- **looks-like-but-is-not:** the API `Card` (`internal/api/items.go:22`), a flattened view with show fields (`showId`, `showTitle`, `showPoster`) on episodes

## If you change this

- **Hits:** the guid format: changing it makes the next scan create a second copy of everything, and the Plex importer must build the same guid. A new column: add it to `migrate` too, or existing databases never get it. Deleting an item (the scanner does when its last file goes, `internal/scanner/scanner.go:656`) cascades to that title's resume points, plays, watchlist rows and markers. `kind` values: CHECK constraint, `Kind` in `web/src/api.ts:1`, and LUMEN's `/api/home` parser ([outside consumers](../../effects/CONTEXT.md#outside-consumers)).
- **Does not hit:** search indexes need no code when `title`, `original_title` or `overview` change: the triggers handle it. A rename in `Card` JSON is not a schema change, but it is an API change: see [HTTP API](../surfaces/http-api.md).

## Surfaces

| Surface | Role |
|---|---|
| [scan](../../processes/scan.md), [Plex import](../../processes/plex-import-and-sync.md) | create |
| [match](../../processes/match-metadata.md) | fills metadata, sets `meta_state` |
| [HTTP API](../surfaces/http-api.md) | reads, always through `aclJoin` / `canView` |

## See

- Source: `internal/db/schema.sql`, `internal/scanner/scanner.go`
