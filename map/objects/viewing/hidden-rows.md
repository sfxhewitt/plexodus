---
type: object
cluster: viewing
universe: live
status: verified
verified: 2026-12-06 @ ed61339
entity: internal/db/schema.sql#continue_hidden
description: Per-viewer "Remove from Continue Watching" and "Remove from suggestions" choices
---

# Hidden rows

Two small tables: `continue_hidden` and `suggest_hidden`.

## Why this shape

Hiding is a viewer's choice about a row on Home, not about the title. A title hidden from Continue Watching comes back once it's watched again after `hidden_at`; one hidden from suggestions stays out of Home's suggestion rows, featured titles, Recently Added and the screensaver but still shows in libraries and search.

## Shape

- `continue_hidden` (`internal/db/schema.sql:252`), written by `internal/api/prefs.go:143`
- `suggest_hidden` (`internal/db/schema.sql:263`), written by `internal/api/suggest.go:61`; list and restore at `GET/DELETE /api/suggestions/hidden`

## Connected to

- **owns:** none
- **owned-by:** viewer, [item](../library/item.md)
- **joins:** none
- **looks-like-but-is-not:** library visibility (`user_library_prefs`, hide a whole library from menu or Home) and [pick state](pick-state.md) bans

## If you change this

- **Hits:** every Home query that builds those rows (`internal/api/items.go`, `internal/api/smart.go`, `internal/api/suggest.go`) and the screensaver (`GET /api/screensaver`). Changes need `forgetHome`.
- **Does not hit:** search, library pages, the watchlist.

## Surfaces

| Surface | Role |
|---|---|
| card menus in web and TV | write |
| Home builders | read |

## See

- Source: `internal/api/prefs.go`, `internal/api/suggest.go`
