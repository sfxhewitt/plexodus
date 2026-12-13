---
type: object
cluster: viewing
universe: live
status: verified
verified: 2026-12-06 @ ed61339
entity: internal/db/schema.sql#pick_state
description: Memory for Surprise me / Help me choose per viewer and film (rests, skips, bans, votes), plus genre rules and film mood scores
---

# Pick state

`pick_state`, `pick_genres` and the shared `item_moods`: the data behind Picks ("Reel Pick" in comments).

## Why this shape

A pick shouldn't come back tomorrow: a suggested film rests for 30 days, three skips hide it for a year, and likes and dislikes shape later picks. Mood scores are worked out ahead of time per TMDB id (a bundled catalogue), else estimated from genres, so picks need no network.

## Shape

- `pick_state`: `shown_at`, `strikes`, `ban_until`, `ban_why`, `vote` (`internal/db/schema.sql:363`); rest and ban lengths `pickCooldown`, `pickBan` (`internal/api/picks.go:37`)
- `pick_genres`: never (1) or always (2) per viewer and genre (`internal/db/schema.sql:376`)
- `item_moods`: thirteen 0–100 scores, `src`, `sig` (`internal/db/schema.sql:340`); catalogue `internal/mood/catalog.json.gz` (`internal/mood/mood.go:57`)
- In-memory mood index, rebuilt when stale (`ensureMoods`, `internal/api/picks.go:54`)

## Connected to

- **owns:** none
- **owned-by:** viewer, [item](../library/item.md)
- **joins:** none
- **looks-like-but-is-not:** [hidden rows](hidden-rows.md) ("Remove from suggestions" on Home)

## If you change this

- **Hits:** `pick_genres` also filters the viewer's library pages, not just picks. `item_moods.sig` must change when a film's match or genres change, or its mood row goes stale (`moodSig`, `internal/api/picks.go:84`). The mood facets on library filters (`internal/api/libfilter.go:118`).
- **Does not hit:** Home suggestion rows, which use [hidden rows](hidden-rows.md) and smart rows.

## Surfaces

| Surface | Role |
|---|---|
| `/api/libraries/{id}/picks`, `/quiz`, `/api/picks/*` | read, write |
| web `components/Picks.tsx`, TV `tv/Picks.tsx` | UI |

## See

- Source: `internal/api/picks.go`, `internal/mood/`
