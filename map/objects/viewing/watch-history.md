---
type: object
cluster: viewing
universe: live
status: verified
verified: 2026-12-06 @ ed61339
entity: internal/db/schema.sql#watch_history
description: Every completed play, with its source (plexodus, plex, trakt, state); used by Wrapped, "Because you watched" and Trakt scrobbling
---

# Watch history

A row in `watch_history`: one finished play. Code and comments call it a "play".

## Why this shape

`watch_state` keeps only the latest state, so rewatches and dates would be lost. This keeps each view with its date and where it came from, so Plex and Trakt imports don't send plays back to where they came from.

## Shape

- `user_id`, `item_id`, `watched_at`, `seconds`, `source` plexodus|plex|trakt|state (`internal/db/schema.sql:274`)
- Writer: `db.RecordPlay` (`internal/db/history.go:20`), which skips a play within 6 hours of another for the same item (`PlayGap`, `internal/db/history.go:16`), so Plex and Plexodus reporting one view count once. Called by the progress handler on the first finish (`internal/api/items.go:1094`), the Plex sync (`internal/plex/sync.go:538`) and Trakt pull (`internal/trakt/sync.go:616`)
- `finishedOnce` (`internal/api/finished.go:8`) only saves database work during the credits; it isn't what de-duplicates plays
- The `state` rows were seeded once from old watch state (`seedHistory`, `internal/db/history.go:33`)
- `trakt_pushed` remembers which plays went to Trakt (`internal/db/schema.sql:436`)

## Connected to

- **owns:** `trakt_pushed`
- **owned-by:** viewer, [item](../library/item.md)
- **joins:** [Trakt account](../links/trakt-account.md)
- **looks-like-but-is-not:** [watch state](watch-state.md), and the History page, which reads `watch_state`

## If you change this

- **Hits:** Wrapped (`internal/api/wrapped.go`), "Because you watched" and smart rows (`internal/api/smart.go`), Trakt push, which skips `source = 'trakt'` so plays that came from Trakt aren't sent back (`internal/trakt/sync.go:688`). Recording a play also prunes the watchlist and clears the cached Home (`internal/api/items.go:1095`).
- **Does not hit:** the History page or resume points. Marking watched by hand writes `watch_state` only (`internal/api/items.go:1224`), so it adds no play and sends nothing to Trakt, as README promises.

## Surfaces

| Surface | Role |
|---|---|
| [finish a play](../../processes/finish-a-play.md) | writes |
| Plex sync, Trakt pull | write with their own `source` |
| Wrapped, suggestions, Trakt push | read |

## See

- Source: `internal/db/history.go`, `internal/api/finished.go`
