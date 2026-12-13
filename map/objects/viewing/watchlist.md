---
type: object
cluster: viewing
universe: live
status: verified
verified: 2026-12-06 @ ed61339
entity: internal/db/schema.sql#watchlist
description: Each viewer's watchlist, pruned automatically as titles are finished, plus a copy of the owner's Plex Watchlist
---

# Watchlist

A row in `watchlist`, and its feeder `plex_watchlist` (the owner's Plex Watchlist as last read from plex.tv).

## Why this shape

Watched titles leave by themselves, so the list stays "things to watch". The Plex list is copied in once per title: after that, removing it here sticks even though it's still on Plex.

## Shape

- `watchlist`: `user_id`, `item_id`, `added_at` (`internal/db/schema.sql:226`)
- `plex_watchlist`: Plex key, title, ids, matched `item_id`, position (`internal/db/schema.sql:237`)
- Add / remove: `handleWatchlist` (`internal/api/prefs.go:113`)
- Prune rule and `PruneWatchlist`: films once watched, shows once every episode is (`internal/db/watchlist.go:7`, `:35`)
- Plex copy: `internal/plex/watchlist.go:311`

## Connected to

- **owns:** none
- **owned-by:** viewer, [item](../library/item.md)
- **joins:** [Plex link](../links/plex-link.md) (matching the Plex list)
- **looks-like-but-is-not:** Plex Discover's watchlist itself; "Up Next", which brings back shows with new episodes without the watchlist

## If you change this

- **Hits:** the prune rule runs on every recorded play (`internal/api/items.go:1095`) and drives "Watchlist clean-up after finishing a title". Home's watchlist row needs `forgetHome`.
- **Does not hit:** Plex. This list is never written back to plex.tv. "Share" (`POST /api/share/watchlist`, `internal/api/share.go`) looks related but is separate: it puts a title on *someone else's* Plex Watchlist and doesn't touch this table.

## Surfaces

| Surface | Role |
|---|---|
| `POST /api/items/{id}/watchlist`, `GET /api/watchlist` | write, read |
| Plex sync | copies the owner's Plex list |

## See

- Source: `internal/db/watchlist.go`, `internal/plex/watchlist.go`
