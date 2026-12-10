---
type: object
cluster: people
universe: live
status: verified
verified: 2026-12-06 @ ed61339
entity: internal/db/schema.sql#sessions
description: A 90-day sign-in token (cookie or Bearer header) for an account, pointing at the active profile
---

# Session

A row in `sessions`: the token a browser, the Android app or LUMEN holds after signing in.

## Why this shape

The token stays the same when someone switches profile; only `profile_id` changes, so the TV doesn't sign in again. Lookups are cached for a minute so a busy player doesn't hit SQLite on every progress report.

## Shape

- `token`, `user_id` (the account), `expires_at` (`internal/db/schema.sql:14`); `profile_id` added in `migrate` (`internal/db/db.go:132`)
- 90-day life, cookie `plexodus_session` (`internal/auth/auth.go:21`)
- Read from the cookie or `Authorization: Bearer` (`internal/auth/auth.go:248`)
- `Lookup` caches for a minute (`internal/auth/auth.go:222`); `Forget()` clears the cache (`internal/auth/auth.go:216`)
- Stream links don't use sessions: they are signed URLs ([play](../../processes/play.md))

## Connected to

- **owns:** none
- **owned-by:** [account](account.md)
- **joins:** [profile](profile.md) via `profile_id`
- **looks-like-but-is-not:** the API key in [settings](setting.md) (`api_key`), which only `POST /api/scan` accepts; the secure-link handoff code (`GET /api/handoff/{code}`)

## If you change this

- **Hits:** `requireUser` / `requireAdmin` (`internal/api/server.go:375`). The Android app passes the cookie to its native player (`PlayerActivity` `EXTRA_COOKIE`, `android/app/src/main/java/app/plexodus/PlayerActivity.kt:253`). LUMEN reads the `plexodus_session` cookie from the `Set-Cookie` header after signing in, so renaming the cookie breaks its kids launcher.
- **Does not hit:** handed-out stream URLs. Signing out leaves them working until they expire; revoking library access is what stops them.

## Surfaces

| Surface | Role |
|---|---|
| `POST /api/login`, Plex sign-in, invite accept | create |
| `POST /api/logout`, password change, account delete | end |
| every signed-in route | read |

## See

- Source: `internal/auth/auth.go`
