---
type: process
status: verified
verified: 2026-12-06 @ ed61339
description: The background agent matches pending films and shows on TMDB, fills metadata and artwork paths, then seasons and episodes; admins can fix a match
consumes: [../objects/library/item.md]
produces: [../objects/library/item.md, ../objects/library/collection.md]
---

# match metadata

Turns a parsed title ("Severance", 2022) into a described one: overview, genres, artwork, ratings, collection.

## Input → Movement → Output

Items with `meta_state = 'pending'` go in, newest first. The agent searches TMDB, prefers the right year and, for shows sharing a name, the configured country, and applies the result. Items come out `matched`, `unmatched` or `error`, with seasons and episodes filled after their show.

## Why this shape

Matching is slow and rate-limited, so it runs behind the scan rather than inside it, in small batches, and never blocks browsing. Manual fixes are kept (`match_manual`) so a later pass doesn't undo them.

## Steps

1. Woken by a scan (`Kick`) or its own timer (`Agent.Run`, `internal/metadata/agent.go:51`).
2. Take up to 50 pending films and shows (`pass`, `internal/metadata/agent.go:92`), match each (`matchItem`, `:151`; year preference `:192`; same-name country rule `internal/metadata/samename.go`).
3. Apply: write metadata, then seasons and episodes (`Apply`, `internal/metadata/agent.go:228`; `updateSeasons`, `:279`).
4. Collections are looked up per film and backfilled (`internal/metadata/collections.go:32`, `:48`).
5. Fix match: admin picks a candidate (`handleMatch`, `internal/api/admin.go:276`), which goes through the same `Apply`.

## If you change this

- **Hits:** `item_moods.sig` depends on TMDB id and genres, so a re-match refreshes mood rows ([pick state](../objects/viewing/pick-state.md)). Kids filtering depends on `age` from content ratings (`internal/metadata/certs.go`): a match that drops the rating hides the title from kids. Search indexes update through triggers.
- **Does not hit:** files or watch state. Re-matching keeps the item id.

## Surfaces

| Surface | Role |
|---|---|
| TMDB key: Settings or `TMDB_API_KEY` | needed to run |
| `GET/POST /api/items/{id}/match`, `/refresh` | admin |

## See

- Objects: [item](../objects/library/item.md), [collection](../objects/library/collection.md)
- Source: `internal/metadata/agent.go`
