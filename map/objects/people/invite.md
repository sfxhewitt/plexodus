---
type: object
cluster: people
universe: live
status: verified
verified: 2026-12-06 @ ed61339
entity: internal/db/schema.sql#invites
description: A share link and short code that lets someone create an account seeing only chosen libraries; codes resolve through a public Supabase directory
---

# Invite

A row in `invites`: Settings → Share libraries. A link (`/invite/<token>`) and a typed code ("K7QM-2XPA").

## Why this shape

Friends don't know the server's address, so each invite also gets a short code. The Android app looks the code up in a small public directory (Supabase) that maps it to this server's URL; the server then checks the code itself like a link. Most invites are single-use; `max_uses` 0 means any number (for an app store reviewer).

## Shape

- `token`, `created_by`, `all_libraries`, `libraries` JSON, `expires_at`, `used_by`, `used_at` (`internal/db/schema.sql:203`); `code`, `max_uses`, `uses` in `migrate` (`internal/db/db.go:147`)
- Created by `handleCreateInvite` (`internal/api/sharing.go:126`), accepted by `handleAcceptInvite` (`internal/api/sharing.go:244`)
- Directory client and code alphabet: `internal/api/invitecodes.go:15`; the directory's own schema: `deploy/supabase/invite_codes.sql`

## Connected to

- **owns:** none
- **owned-by:** [account](account.md) (creator)
- **joins:** [library](../library/library.md) (the libraries it grants)
- **looks-like-but-is-not:** Plex friend sharing (`internal/api/plexauth.go`), which mirrors who the owner shares with in Plex

## If you change this

- **Hits:** the code format is checked in three places: here, the Supabase function (`deploy/supabase/invite_codes.sql`, regex `^[A-Z2-9]{8}$`) and the Android app's `InviteCodes.kt`. The `/invite/<token>` path is matched by `inviteFromPath` in `web/src/api.ts:237`. Accepting writes `user_libraries` through `SetAccess`.
- **Does not hit:** existing accounts. Deleting an invite doesn't remove the account made from it.

## Surfaces

| Surface | Role |
|---|---|
| admin `/api/invites` | create, list, delete |
| public `GET /api/invites/{token}`, `POST /api/invites/{token}/accept` | read, accept |
| Supabase directory (outside the repo) | maps code → server URL |
| Android `ConnectActivity` | types the code, opens `/invite/<code>` |

## See

- Source: `internal/api/sharing.go`, `internal/api/invitecodes.go`
