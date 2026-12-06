---
type: process
status: verified
verified: 2026-12-06 @ ed61339
description: Progress reports update the resume point; the first report past the finish line records a play, prunes the watchlist, refreshes Home and tells Trakt
consumes: [../objects/viewing/marker.md]
produces: [../objects/viewing/watch-state.md, ../objects/viewing/watch-history.md, ../objects/viewing/watchlist.md]
---

# finish a play

What every progress report does, and the extra work done once when a title is finished.

## Input → Movement → Output

The player posts position, duration and state every few seconds. The resume point is upserted; once the position passes the finish line, the first such report records a play, then the watchlist is pruned and Home rebuilt. Trakt gets "watching" updates and the finish.

## Why this shape

Reports keep arriving after the finish line (credits rolling, TV boxes retrying), so a guard (`finishedOnce`) makes one sitting one play. Rewinding before the end clears the guard so a real rewatch counts again.

## Steps

1. `POST /api/items/{id}/progress` (`handleProgress`, `internal/api/items.go:1037`).
2. Finish line: 90%, or past a late credits marker (`finishedAt`, `internal/api/items.go:1185`).
3. Upsert `watch_state` (`internal/api/items.go:1076`).
4. First finish: `RecordPlay`, `pruneWatchlist`, `forgetHome` (`internal/api/items.go:1093`).
5. Every report: `homeChanged`, Trakt `Playing`, and near the end, get the next episode's markers ready (`internal/api/items.go:1105`).

## If you change this

- **Hits:** [watch state](../objects/viewing/watch-state.md), [watch history](../objects/viewing/watch-history.md), [watchlist](../objects/viewing/watchlist.md), Home cache, [Trakt](../objects/links/trakt-account.md). This handler runs constantly on TV boxes; slow work here stalls players (it logs anything over 3 s, `internal/api/items.go:1098`).
- **Does not hit:** Plex. Nothing is reported back to Plex.

## Surfaces

| Surface | Role |
|---|---|
| all players | post progress |
| `POST /api/player/closed` | logs how a TV sitting went (`internal/api/items.go:1118`) |

## See

- Objects: [watch state](../objects/viewing/watch-state.md), [watch history](../objects/viewing/watch-history.md)
- Source: `internal/api/items.go`, `internal/api/finished.go`
