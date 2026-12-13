---
type: object
cluster: viewing
universe: live
status: verified
verified: 2026-12-06 @ ed61339
entity: internal/db/schema.sql#watch_state
description: One row per viewer and item - resume point, watched flag, play count, last played; feeds Continue Watching, Up Next and the History page
---

# Watch state

A row in `watch_state`: where a viewer is in a title and whether they've watched it.

## Why this shape

Players report progress every few seconds, so this is one upserted row per viewer and item, not a log. The log of finished plays is [watch history](watch-history.md). `played_at` is separate from `updated_at` so marking something watched by hand doesn't make it look recently played.

## Shape

- `user_id` (the viewer), `item_id`, `position`, `duration`, `watched`, `play_count`, `updated_at` (`internal/db/schema.sql:99`); `played_at` added in `migrate` (`internal/db/db.go:163`)
- Written by progress reports (`handleProgress`, `internal/api/items.go:1037`), "mark watched" (`handleWatched`, `internal/api/items.go:1207`), Plex sync and Trakt pull
- Finished = 90% through, or past a credits marker that starts after 70% (`finishedAt`, `internal/api/items.go:1185`)
- **The History page reads this table** (`played_at > 0`), not `watch_history` (`internal/api/history.go:33`); removing from History sets `played_at = 0` (`internal/api/history.go:83`)

## Connected to

- **owns:** none
- **owned-by:** [profile](../people/profile.md) or [account](../people/account.md), [item](../library/item.md)
- **joins:** [watch history](watch-history.md) (a finish writes both)
- **looks-like-but-is-not:** [watch history](watch-history.md)

## If you change this

- **Hits:** Continue Watching and Up Next (`upNext`, `internal/api/items.go:619`), the cached Home, which must be told (`homeChanged` / `forgetHome`, `internal/api/homecache.go:216`), the History page, kids and library filters through `aclJoin`, and LUMEN's "Up Next" row. The finish rule in `finishedAt` decides when a [play](watch-history.md) is recorded and the watchlist pruned.
- **Does not hit:** Trakt directly: Trakt is sent plays from `watch_history` and "watching" from the progress handler, never this table.

## Surfaces

| Surface | Role |
|---|---|
| web, TV and Android players | write via `POST /api/items/{id}/progress` |
| [Plex sync](../../processes/plex-import-and-sync.md), [Trakt sync](../../processes/trakt-sync.md) | write |
| Home, item pages, History | read |

## See

- Source: `internal/api/items.go`, `internal/api/history.go`
