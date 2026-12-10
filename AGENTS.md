# Plexodus: start here

Self-hosted media server: one Go binary with SQLite and an embedded React UI, plus an Android app that wraps the same UI. Humans start at [README.md](README.md).

## Before you change anything

- **A push to `main` is a deploy.** [build.yml](.github/workflows/build.yml) publishes the rolling `latest` release, and every installed server pulls it within about 2 minutes and restarts, even mid-film ([update.sh](deploy/update.sh)). Danny's seedbox and his friends' servers run it. Changes that only touch `*.md` or `map/` skip that build.
- **Other apps call this server.** Danny's LUMEN TV launcher (repo `sfxhewitt/Portal-Live`) reads `/api/status`, `/api/profiles` and `/api/home` and opens `plexodus://play` / `plexodus://open` links. See [outside consumers](map/effects/CONTEXT.md#outside-consumers) before you rename a JSON field or route.
- Shared code rules for all of Danny's repos: `standards/code.md` in `sfxhewitt/HQ`.

## Where things live

| Need | Go to |
|---|---|
| What a table, type or app is, and what a change to it hits | [map/AGENTS.md](map/AGENTS.md) |
| "I'm changing X, what else moves?" | [map/effects/CONTEXT.md](map/effects/CONTEXT.md) |
| Source layout, flags, env vars | [README.md](README.md) (Development, flags table) |
| TV UI dev loop | [docs/tv-dev.md](docs/tv-dev.md) |
| Android app | [android/README.md](android/README.md) |

## Commands

- `make test`: `go vet ./... && go test ./...`, then `npm run typecheck` in `web/`
- `make build`: web UI then the static binary (Go 1.25, per `go.mod`; Node 20+)
- TV focus tests: `npx playwright test` in `web/` (see [web/e2e/README.md](web/e2e/README.md)). CI runs them but they do not block the release: run them before merging a TV change
