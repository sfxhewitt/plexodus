# Schema: card types and fields

Two card types. Nothing else goes on a shelf.

## object (a noun)

Copied from [object.md](../_templates/object.md). Lives in `objects/<cluster>/<slug>.md`.

| Field | Values |
|---|---|
| `type` | `object` |
| `cluster` | `library` · `people` · `viewing` · `links` · `surfaces` |
| `universe` | `live` · `leftover` · `ghost` |
| `status` | `verified` · `stale` · `stub` |
| `entity` | the owning file, or `path#table` for a SQL table |
| `description` | one line, shown in `_index.md` |
| `verified` | date and commit, when `status: verified` |

Clusters follow how an editor asks, not the folder layout: **library** (what's on disk and how it's described), **people** (who signs in and what they may see), **viewing** (what each viewer did), **links** (Plex and Trakt), **surfaces** (the API, the UIs, the release).

## process (a verb)

Copied from [process.md](../_templates/process.md). Lives in `processes/<slug>.md`. Adds `consumes` and `produces`: lists of object card paths relative to the card.

## Naming

Kebab-case slugs named for the product noun (`watch-history.md`), not the Go file. Citations are `path:line` from the repo root, line numbers as of the card's commit.
