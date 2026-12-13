---
type: object
cluster: library
universe: live
status: verified
verified: 2026-12-06 @ ed61339
entity: internal/db/schema.sql#collections
description: Film franchises from TMDB and collections copied from Plex, in one table with two ways of listing members
---

# Collection

A row in `collections`: a TMDB franchise ("The Lord of the Rings Collection") or a Plex collection.

## Why this shape

TMDB says which single franchise a film belongs to, so those members are found through `items.collection_id`. Plex collections are hand-made lists in an order and can hold shows, so their members live in `collection_items`. `source` says which rule applies.

## Shape

- `collections`: `id` (the TMDB id for TMDB rows), `name`, artwork (`internal/db/schema.sql:297`); `source` tmdb|plex, `plex_key`, `kind`, `summary`, `smart`, `art_checked_at` added in `migrate` (`internal/db/db.go:153`)
- `items.collection_id`: 0 = TMDB says none, NULL = not asked yet (`internal/db/db.go:150`)
- `collection_items`: Plex members in order (`internal/db/schema.sql:308`)
- Filled by the metadata agent (`internal/metadata/collections.go:32`, backfill `:48`) and the Plex sync (`internal/plex/collections.go`)

## Connected to

- **owns:** `collection_items`
- **owned-by:** none (not tied to one library)
- **joins:** [item](item.md)
- **looks-like-but-is-not:** a [library](library.md); "smart rows" on Home (`internal/api/smart.go`), which are queries, not stored collections

## If you change this

- **Hits:** the members rule depends on `source`: code listing members must handle both (`internal/api/collections.go:43`). Access: members are filtered per viewer, so a collection can look empty to a friend or a kids profile. `Collection` in `web/src/api.ts:102` and the TV collection pages.
- **Does not hit:** libraries. Deleting a collection leaves its films alone.

## Surfaces

| Surface | Role |
|---|---|
| metadata agent, Plex sync | write |
| `GET /api/collections`, `GET /api/collections/{id}` | read (`internal/api/collections.go:101`) |

## See

- Source: `internal/api/collections.go`, `internal/metadata/collections.go`
