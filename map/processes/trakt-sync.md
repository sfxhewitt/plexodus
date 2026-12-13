---
type: process
status: verified
verified: 2026-12-06 @ ed61339
description: Every 15 minutes per linked profile, read Trakt's history if it changed, apply new plays here, and send local plays Trakt doesn't have
consumes: [../objects/links/trakt-account.md, ../objects/viewing/watch-history.md]
produces: [../objects/viewing/watch-state.md, ../objects/viewing/watch-history.md]
---

# Trakt sync

Two-way, add-only play sync with trakt.tv.

## Input → Movement → Output

A linked profile's tokens and its plays go in. The syncer refreshes the token if needed, checks Trakt's activity stamp, reads new history into `trakt_plays`, applies unapplied ones as local plays, then pushes local plays not from Trakt. Live scrobbles happen separately from progress reports.

## Why this shape

An unchanged account should cost one small request, and nothing may be sent twice or removed, so both sides' histories are remembered (`trakt_plays`, `trakt_pushed`).

## Steps

1. Timer (`internal/trakt/sync.go:18`, `Run` `:99`) and on demand (`POST /api/trakt/sync`).
2. Per account: `Sync` (`internal/trakt/sync.go:436`), token (`:395`), `sync` (`:480`).
3. Remember Trakt plays (`remember`, `:533`), apply them (`apply`, `:560`; `RecordPlay` `:616`).
4. Push local plays with `source != 'trakt'` (`:688`), record outcomes (`:745`).
5. Live: `Playing` from each progress report (`:869`); a finish scrobble is marked so it isn't pushed again (`:980`).

## If you change this

- **Hits:** [watch history](../objects/viewing/watch-history.md) sources, [watch state](../objects/viewing/watch-state.md) resume points (a newer local one must win). The README promises (never remove, don't send hand-marked watched) are behaviour, not comments.
- **Does not hit:** Plex sync, profiles without a link.

## Surfaces

| Surface | Role |
|---|---|
| trakt.tv API | read, write |
| Settings → Trakt | link and toggles |

## See

- Objects: [Trakt account](../objects/links/trakt-account.md)
- Source: `internal/trakt/sync.go`
