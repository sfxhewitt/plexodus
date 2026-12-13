# Plexodus map: catalog

A walkable map of Plexodus for agents about to change it: the nouns (tables, apps, the release), the movements between them, and what a change to each one hits. The code is the source of truth. Cards cite it and never restate it.

## Names that collide

| You'll hear | In the code it is |
|---|---|
| user (of an API call, a watch row) | the **viewer**: `auth.User.ID`, which is a profile's own `users` row while one is active. See [profile](objects/people/profile.md) |
| profile | a `users` row with `parent_id` set to its account. No password. See [profile](objects/people/profile.md) |
| account | a `users` row with `parent_id IS NULL`. See [account](objects/people/account.md) |
| title, film, show, season, episode | one `items` table, told apart by `kind`. See [item](objects/library/item.md) |
| file, version | `media_files`. An item can have several. See [media file](objects/library/media-file.md) |
| play (a finished one) | a `watch_history` row. Not `watch_state`, which is the resume point. See [watch history](objects/viewing/watch-history.md) |
| History (the page) | `watch_state.played_at`, **not** `watch_history`. See [watch state](objects/viewing/watch-state.md) |
| Share (to a friend) | puts a title on someone's Plex Watchlist on plex.tv (`internal/api/share.go`). Not [invites](objects/people/invite.md), which share libraries |
| Ask, plain-English search | `internal/ask` plus `GET /api/ask`. Not the scene companion (`companion.go`) |
| Picks, Surprise me, Help me choose | `pick_state`, `pick_genres`, `item_moods`. "Reel Pick" in code comments. See [pick state](objects/viewing/pick-state.md) |
| TV app | the same React build in TV mode (`web/src/tv/`), inside the Android app's WebView. See [web UI](objects/surfaces/web-ui.md), [Android app](objects/surfaces/android-app.md) |
| LUMEN | Danny's TV launcher and voice app, a separate repo that calls in. See [outside consumers](effects/CONTEXT.md#outside-consumers) |
| settings | the `settings` key/value table, which wins over env vars for most keys. See [setting](objects/people/setting.md) |

## Where to go

| If you need | Open |
|---|---|
| how to read a card, what live/leftover/ghost mean | [CONTEXT.md](CONTEXT.md) |
| "I'm changing X, what moves?" | [effects/CONTEXT.md](effects/CONTEXT.md) |
| a noun (table, type, app) | [objects/CONTEXT.md](objects/CONTEXT.md), then the cluster's `_index.md` |
| a movement (scan, match, play, finish, sync, release) | [processes/_index.md](processes/_index.md) |
| card fields and allowed values | [_meta/schema.md](_meta/schema.md) |
| a new card | copy [_templates/object.md](_templates/object.md) or [_templates/process.md](_templates/process.md) |

## Checks

Run from `map/`: `python3 -I _tools/links.py` (every link resolves) and `python3 -I _tools/index.py objects/library objects/people objects/viewing objects/links objects/surfaces processes` (rebuilds every `_index.md`; never edit those by hand).
