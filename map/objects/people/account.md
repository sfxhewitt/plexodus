---
type: object
cluster: people
universe: live
status: verified
verified: 2026-12-06 @ ed61339
entity: internal/db/schema.sql#users
description: A users row with no parent: something that signs in, with a password or a linked Plex account, and owns up to 8 profiles
---

# Account

A row in `users` with `parent_id IS NULL`. The admin, a friend who took an invite, or a Plex friend who signed in with Plex.

## Why this shape

Accounts and [profiles](profile.md) share the `users` table so every per-viewer table can key on one `user_id`. Only accounts can sign in, which is why every sign-in query adds `parent_id IS NULL`.

## Shape

- `users`: `username` UNIQUE NOCASE, `password_hash` (bcrypt), `is_admin` (`internal/db/schema.sql:6`)
- Added in `migrate`: `all_libraries`, `plex_id`, `plex_username`, `access_custom` (`internal/db/db.go:124`, `:140`, `:144`)
- Library access: `all_libraries = 1`, or the rows in `user_libraries` (`internal/db/schema.sql:197`); loaded into `auth.User` by `LoadAccess` (`internal/auth/auth.go:67`), checked by `User.CanSee` (`internal/auth/auth.go:54`)
- Password sign-in: `Login` (`internal/auth/auth.go:175`); Plex sign-in: `ByPlex`, `CreatePlexUser` (`internal/auth/plex.go:22`, `:50`)
- `access_custom = 1` stops the hourly Plex friends check from overwriting an admin's choice of libraries (`internal/db/db.go:142`, `internal/api/plexauth.go:399`); a friend no longer shared in Plex still loses all access and is signed out (`internal/api/plexauth.go:444`)

## Connected to

- **owns:** [profiles](profile.md), [sessions](session.md), invites it created, its Trakt link and its own viewing rows
- **owned-by:** none
- **joins:** [library](../library/library.md) via `user_libraries`
- **looks-like-but-is-not:** a [profile](profile.md): same table, no password, can't sign in

## If you change this

- **Hits:** access rules: `aclJoin` and `canView` in the API (`internal/api/items.go:119`, `:288`) and the stream link re-check in `handleStream` (`internal/api/play.go:136`). Access is cached per session for a minute (`internal/auth/auth.go:243`): code that changes access must call `auth.Forget()` as `SetAccess` does (`internal/auth/auth.go:102`). Deleting an account cascades to its profiles and all their viewing rows.
- **Does not hit:** profiles' own rows when you change an account's access: profiles inherit access at lookup time, nothing is copied.

## Surfaces

| Surface | Role |
|---|---|
| first-run `POST /api/setup` | creates the admin (`internal/api/server.go:466`) |
| admin `/api/users` | create, delete, password, access (`internal/api/admin.go`) |
| [invites](invite.md), Plex sign-in | create accounts |
| `cmd/plexodus reset-password` | resets a password from the shell (`cmd/plexodus/reset.go`) |

## See

- Source: `internal/auth/auth.go`, `internal/auth/plex.go`
