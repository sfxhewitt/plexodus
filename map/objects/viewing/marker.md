---
type: object
cluster: viewing
universe: live
status: verified
verified: 2026-12-06 @ ed61339
entity: internal/db/schema.sql#markers
description: Intro, credits and recap times for Skip buttons, from Plex, file chapters or audio matching, ranked by source
---

# Skip marker

A row in `markers`: where an intro, the credits or a recap starts and ends. Shared by everyone, not per viewer.

## Why this shape

Plex has intro and credit markers but no recaps, so Plexodus fills gaps itself: chapter names first, else by matching an episode's opening audio against the episode before. Reading audio from a cloud mount is costly, so detection runs only when an episode is played, never during scans. When sources overlap, Plex beats chapters beats audio.

## Shape

- `markers`: `item_id`, `type` intro|credits|recap, `start`, `end` (`internal/db/schema.sql:160`); `source` plex|chapter|audio in `migrate` (`internal/db/db.go:138`)
- Support tables: `fingerprints` (per file), `detect_runs` (per item, with detector version) (`internal/db/schema.sql:170`, `:181`)
- Writers: Plex import and sync (`internal/plex/importer.go:378`, `internal/plex/markers.go:268`), detector (`internal/detect/detector.go:274`)
- Ranking: `markerRank` (`internal/api/plex.go:406`); served by `handleMarkers` (`internal/api/plex.go:319`)
- Detection is queued on play and near the end of the previous episode (`internal/detect/detector.go:53`, `:60`; `internal/api/items.go:1108`)

## Connected to

- **owns:** none
- **owned-by:** [item](../library/item.md); fingerprints by [media file](../library/media-file.md)
- **joins:** [Plex link](../links/plex-link.md)
- **looks-like-but-is-not:** subtitles timing or chapters as shown in the player

## If you change this

- **Hits:** credits markers decide when a title counts as finished (`finishedAt`, `internal/api/items.go:1185`), so moving them changes when plays are recorded. Improving detection: bump `detect.Version` (`internal/detect/detector.go:19`) or old results are never redone. Player skip buttons in web, TV and the Android native player.
- **Does not hit:** scans. Nothing here runs during a scan.

## Surfaces

| Surface | Role |
|---|---|
| `GET /api/items/{id}/markers` | read |
| Settings → Skip buttons | turns detection off |

## See

- Source: `internal/detect/`, `internal/plex/markers.go`
