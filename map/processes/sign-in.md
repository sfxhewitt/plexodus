---
type: process
status: verified
verified: 2026-12-06 @ ed61339
description: Password or Plex sign-in creates a 90-day session for an account; switching profile (with an optional PIN) repoints the same session
consumes: [../objects/people/account.md, ../objects/people/profile.md]
produces: [../objects/people/session.md]
---

# sign in

From a username and password (or a Plex PIN) to a session, and from "Who's watching?" to the active profile.

## Input → Movement → Output

Credentials go in. The server rate-limits failures per client IP, checks the password (accounts only), creates a session and sets the cookie. Plex sign-in polls a plex.tv PIN, then signs in or creates the matching account. Switching profile checks the target's PIN and changes the session's `profile_id`.

## Why this shape

A TV should never have to sign in twice, so profile switches keep the token. Failed sign-ins are limited per IP; behind a local reverse proxy the real IP comes from `X-Forwarded-For`.

## Steps

1. `POST /api/login` → `handleLoginWith`: limiter, `auth.Login`, cookie (`internal/api/server.go:492`; `internal/auth/auth.go:175`; limiter `internal/api/sharing.go:294`).
2. Plex: `POST /api/auth/plex/pin`, poll `GET .../pin/{id}`, or `POST /api/auth/plex` with a token (`internal/api/plexauth.go:296`, `:331`, `:357`).
3. Profile switch: `POST /api/profiles/{id}/switch` → `SwitchProfile` (`internal/auth/profiles.go:230`), PIN attempts rate-limited (`internal/api/profiles.go:129`).
4. Every later request: `requireUser` → `Lookup` (`internal/api/server.go:375`).

## If you change this

- **Hits:** LUMEN signs in with `/api/login` or `/api/auth/plex` and switches to a kids profile ([outside consumers](../effects/CONTEXT.md#outside-consumers)). The first-run setup route only works while no account exists (`handleSetup`, `internal/api/server.go:466`).
- **Does not hit:** stream links (signed separately) or the scan API key.

## Surfaces

| Surface | Role |
|---|---|
| web, TV, Android app, LUMEN | sign in |

## See

- Objects: [session](../objects/people/session.md), [profile](../objects/people/profile.md)
- Source: `internal/auth/`, `internal/api/plexauth.go`
