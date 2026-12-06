# How to walk the map

Read [AGENTS.md](AGENTS.md) first. Then open one index, then one card. Never read all of `objects/`: the indexes exist so you don't have to.

## A walk for a change

1. Find the noun in [objects/CONTEXT.md](objects/CONTEXT.md), or the change in [effects/CONTEXT.md](effects/CONTEXT.md).
2. Open that card. Read **If you change this**. **Hits** is first-order only: open each hit's card before you call the change done. **Does not hit** names the likely wrong guess.
3. Follow **See** to the source. If the card and the code disagree, the code wins. Fix the card in the same change.
4. If your change adds a table, route, background job or JSON field another app reads, add or update its card and rerun the index.

## Universes

| Universe | Meaning | What to do |
|---|---|---|
| live | in force | build and cite against it |
| leftover | still present, no longer the main path | touch only if that path is in scope |
| ghost | named but not wired (notes, ideas, unused types) | don't build against it |

Current ghosts: [docs/research-features.md](../docs/research-features.md) is a ranked wish list from October 2026, not a spec. A feature named there may or may not exist; check the code.

## Card status

- `verified`: checked against the code at the commit in its frontmatter. Line numbers drift; the named function or table is what to search for.
- `stale`: the code moved since. Re-check before trusting a Hits line.
- `stub`: named so the map is complete; not filled yet. Fill it from the template when you need it.

Everything here was verified at commit `ed61339` (5 Dec 2026).
