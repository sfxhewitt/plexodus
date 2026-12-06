# Objects: the nouns

One card per noun, grouped by how you'd ask about it. Open the cluster's index, then the one card you need.

| Cluster | Holds | Index |
|---|---|---|
| library | libraries, items, media files, collections; their side tables | [library/_index.md](library/_index.md) |
| people | accounts, profiles, sessions, invites, settings | [people/_index.md](people/_index.md) |
| viewing | resume points, plays, watchlist, hidden rows, skip markers, picks | [viewing/_index.md](viewing/_index.md) |
| links | Plex and Trakt connections | [links/_index.md](links/_index.md) |
| surfaces | the HTTP API, the web/TV UI, the Android app, the release | [surfaces/_index.md](surfaces/_index.md) |

Every SQL table lives in [internal/db/schema.sql](../../internal/db/schema.sql). Columns added later are in `migrate` in [internal/db/db.go](../../internal/db/db.go) (`db.go:122`). A card names both when it has both.
