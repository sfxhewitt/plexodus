---
type: object
cluster: links
universe: live
status: verified
verified: 2026-12-06 @ ed61339
entity: internal/db/schema.sql#trakt_accounts
description: A profile's link to trakt.tv (OAuth tokens) plus the plays Trakt has and which local plays were sent
---

# Trakt account

`trakt_accounts`, `trakt_plays` and `trakt_pushed`: Settings → Trakt, per profile.

## Why this shape

Each profile links its own Trakt account with a device code. Plays go up as they finish; what's watched elsewhere comes down. `trakt_plays` mirrors Trakt's history so nothing is sent twice, and `activity` lets an unchanged account cost one small request.

## Shape

- `trakt_accounts`: tokens, `expires_at`, `pull`, `activity`, `status` (`internal/db/schema.sql:405`)
- `trakt_plays`: Trakt history, `applied` once copied in (`internal/db/schema.sql:421`); `trakt_pushed`: per local play, sent|scrobbled|dup|notfound (`internal/db/schema.sql:436`)
- Every 15 minutes (`internal/trakt/sync.go:18`); link by device code (`StartLink`, `internal/trakt/sync.go:196`); pull and apply (`:533`, `:560`); push skips plays from Trakt (`:688`)
- Live "watching" and finish scrobbles from progress reports (`Playing`, `internal/trakt/sync.go:869`, called at `internal/api/items.go:1106`)
- The API app's client id and secret are server-wide [settings](../people/setting.md) (`PUT /api/trakt/app`)

## Connected to

- **owns:** `trakt_plays`
- **owned-by:** [profile](../people/profile.md) or [account](../people/account.md)
- **joins:** [watch history](../viewing/watch-history.md) through `trakt_pushed`
- **looks-like-but-is-not:** the Plex link (server-wide, owner only)

## If you change this

- **Hits:** pulled plays write [watch state](../viewing/watch-state.md) without overriding a newer local resume point, and `watch_history` with `source = 'trakt'`. Nothing may ever be removed from Trakt, and hand-marked watched must not be sent (README, Trakt section): keep both true.
- **Does not hit:** other profiles. Each link is per viewer.

## Surfaces

| Surface | Role |
|---|---|
| `/api/trakt*` | link, settings, sync now, unlink |
| web `components/Trakt.tsx`, TV `tv/Trakt.tsx` | UI |

## See

- Source: `internal/trakt/`
