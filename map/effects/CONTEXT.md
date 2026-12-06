# Change impact: what to open before a change

A catalog, not a copy: find your change, open those cards, read their **If you change this**. If this table and a card disagree, fix the card.

## Inside the tree

| If you are changing | Open |
|---|---|
| a table or column | the table's card in [objects](../objects/CONTEXT.md); new columns also go in `migrate` (`internal/db/db.go:122`) |
| how files are found, parsed or removed | [scan](../processes/scan.md), [item](../objects/library/item.md) (guids), [media file](../objects/library/media-file.md) |
| item guids or `EnsureItem` | [item](../objects/library/item.md), [scan](../processes/scan.md), [Plex import and sync](../processes/plex-import-and-sync.md) |
| who can see what (sharing, kids) | [account](../objects/people/account.md), [profile](../objects/people/profile.md), [HTTP API](../objects/surfaces/http-api.md), [play](../processes/play.md) |
| a new query over items | [HTTP API](../objects/surfaces/http-api.md) (`aclJoin`, `canView`, `kidsCond`) |
| sign-in, sessions, profile switching | [sign in](../processes/sign-in.md), [session](../objects/people/session.md) |
| stream links, HLS, the player | [play](../processes/play.md), [media file](../objects/library/media-file.md), [setting](../objects/people/setting.md) (`stream_sign_key`) |
| progress, "watched", finish rules | [finish a play](../processes/finish-a-play.md), [watch state](../objects/viewing/watch-state.md), [watch history](../objects/viewing/watch-history.md), [skip markers](../objects/viewing/marker.md) |
| Home rows or Continue Watching | [watch state](../objects/viewing/watch-state.md), [hidden rows](../objects/viewing/hidden-rows.md), [HTTP API](../objects/surfaces/http-api.md) (Home cache) |
| watchlist | [watchlist](../objects/viewing/watchlist.md), [finish a play](../processes/finish-a-play.md) |
| skip intro / credits / recap | [skip markers](../objects/viewing/marker.md) |
| Picks, Surprise me, moods | [pick state](../objects/viewing/pick-state.md), [match metadata](../processes/match-metadata.md) |
| TMDB matching | [match metadata](../processes/match-metadata.md), [item](../objects/library/item.md) |
| anything Plex | [Plex link](../objects/links/plex-link.md), [Plex import and sync](../processes/plex-import-and-sync.md) |
| anything Trakt | [Trakt account](../objects/links/trakt-account.md), [Trakt sync](../processes/trakt-sync.md) |
| a route or JSON field | [HTTP API](../objects/surfaces/http-api.md), [web UI](../objects/surfaces/web-ui.md), and [outside consumers](#outside-consumers) below |
| the TV interface | [web UI](../objects/surfaces/web-ui.md) (D-pad tests), [Android app](../objects/surfaces/android-app.md) |
| the Android bridge or deep links | [Android app](../objects/surfaces/android-app.md), [web UI](../objects/surfaces/web-ui.md) (`native.ts`) |
| CI, release assets, install scripts | [release](../objects/surfaces/release.md), [release and update](../processes/release-and-update.md) |
| settings keys or env vars | [setting](../objects/people/setting.md) |
| invites | [invite](../objects/people/invite.md) |

## Outside consumers

Nothing inside this repo names these, so no test catches a break. Check here before you rename a route, field, asset or link.

| Consumer | Depends on | Where it lives |
|---|---|---|
| LUMEN kids launcher | finds the server among the Plex server's custom addresses, which Plexodus publishes (`customConnections`, `internal/api/plexauth.go:525`); `GET /api/status` → `name == "Plexodus"`; `POST /api/login`, `POST /api/auth/plex`, then the `plexodus_session` cookie from `Set-Cookie`; `GET /api/profiles` → `current`, `profiles[].id, name, kids, maxAge, isAccount`; `POST /api/profiles/{id}/switch`; `GET /api/home` → `hero[]`, `rows[].title` (looks for `"Up Next"`), `rows[].items[]` cards: `kind, id, title, year, poster, position, duration, showId, showTitle, showPoster, seasonNumber, episodeNumber` (a card with a blank title is dropped); artwork `/art/w342<path>` and `/art/plex/w342?p=`; opens `plexodus://play` / `open` links | `sfxhewitt/Portal-Live`, `launcher/app/src/main/java/com/portallive/home/data/Plexodus.kt` |
| LUMEN voice (and the Alexa skill through it) | `plexodus://play?q=<title>[&from=start]`, `plexodus://open?q=<title>`; Android package `app.plexodus` | `sfxhewitt/Portal-Live`, `app/src/main/java/com/portallive/tv/voice/VoiceActions.kt`; skill in `sfxhewitt/lumen-alexa` |
| installed servers | release assets `plexodus-linux-amd64/arm64`, `SHA256SUMS`, `update.sh` behaviour | every server's `/usr/local/sbin/plexodus-update` ([release](../objects/surfaces/release.md)) |
| installed Android apps | `android-version.json`, `plexodus*.apk` in `latest`; bridge methods the current web UI calls | phones and TVs ([Android app](../objects/surfaces/android-app.md)) |
| new installs and README readers | `releases/download/latest/install.sh` and `setup.sh` | [README.md](../../README.md) |
| invite code directory | code format `^[A-Z2-9]{8}$`, the Supabase functions' arguments | Supabase project; schema in `deploy/supabase/invite_codes.sql` |
| Sonarr, Radarr, autoscan hooks | `POST /api/scan?path=` with the API key (`?apikey=` or `X-Api-Key`) | the user's own tools |
| VLC, Infuse, `.m3u` playlists | signed `/api/stream/...` URLs, valid 7 days | viewers' devices |

Not found calling in (checked 6 Dec 2026): `sfxhewitt/HQ`, `sfxhewitt/Fire-remote`. If you find another, add a row.
