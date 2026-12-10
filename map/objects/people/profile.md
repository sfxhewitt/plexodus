---
type: object
cluster: people
universe: live
status: verified
verified: 2026-12-06 @ ed61339
entity: internal/auth/profiles.go
description: An extra viewer under an account (Netflix-style), a users row with parent_id set; kids profiles carry max_age
---

# Profile

"Who's watching?" A row in `users` with `parent_id` set to its [account](account.md). Code calls the active one the **viewer**.

## Why this shape

A household shares one sign-in but wants separate Continue Watching, watchlists and history. Making a profile a `users` row means every per-user table works for profiles with no extra key. A profile has no password and can't sign in on its own; the [session](session.md) points at it.

## Shape

- Columns from `migrate`: `parent_id`, `display_name`, `avatar`, `color`, `max_age`, `pin_hash` (`internal/db/db.go:126`)
- Up to 8 per account (`internal/auth/profiles.go:24`); create, update, delete, switch at `:104`, `:147`, `:215`, `:230`
- While active, `auth.User.ID` is the profile's id and `AccountID` is the account's (`internal/auth/auth.go:26`)
- A profile inherits its account's library access but is **never admin**, even under the admin account (`internal/auth/auth.go:305`)
- Kids: `max_age` set; titles above that age or unrated are hidden (`internal/api/profiles.go:17`)

## Connected to

- **owns:** its own rows in every [viewing](../viewing/_index.md) table, its Trakt link
- **owned-by:** [account](account.md) (`ON DELETE CASCADE`)
- **joins:** [session](session.md) via `sessions.profile_id`
- **looks-like-but-is-not:** an [account](account.md)

## If you change this

- **Hits:** anything that keys on `currentUser(r).ID` is per profile; use `AccountID` only for account-wide things. Kids filtering lives in `aclJoin` / `canView` / `kidsTop` (`internal/api/profiles.go:36`): a new query over items that skips them leaks titles to kids. `/api/profiles` JSON (`current`, `profiles[].id/name/kids/maxAge/isAccount`) is read by LUMEN's kids launcher ([outside consumers](../../effects/CONTEXT.md#outside-consumers)).
- **Does not hit:** admin checks: a profile already fails `requireAdmin`, so an admin page needs no extra kids check.

## Surfaces

| Surface | Role |
|---|---|
| `/api/profiles*` | list, create, update, delete, switch (`internal/api/server.go:176`) |
| web and TV "Who's watching?" | `web/src/components/Profiles.tsx`, `web/src/tv/profiles.tsx` |
| LUMEN launcher | switches to a kids profile and reads its Home |

## See

- Source: `internal/auth/profiles.go`, `internal/api/profiles.go`
