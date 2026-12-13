---
type: process
status: verified
verified: 2026-12-06 @ ed61339
description: List library folders in parallel, compare size and mtime with the database, add new files and remove gone ones, never opening a file
consumes: [../objects/library/library.md]
produces: [../objects/library/item.md, ../objects/library/media-file.md]
---

# scan

Turns what's on disk into items and media files, without reading a single video byte.

## Input → Movement → Output

A library's root folders go in. Folders are listed concurrently (cloud mounts answer slowly but in parallel), each file's size and mtime is compared with what the database knows, and new files become items through shared guids. Files gone from a folder that listed fine are removed, and items left with no files go with them.

## Why this shape

On a dropped rclone mount every file looks gone. Deleting on "not found" would wipe the library and everyone's watch history (it cascades), so a root that is missing or suddenly empty deletes nothing.

## Steps

1. Startup scan, then every `-scan-interval` (default 15m), one library at a time; nightly full scan for libraries that trust folder times (`scheduleScans`, `cmd/plexodus/main.go:143`). Also on demand: admin buttons and `POST /api/scan?path=` (`internal/api/admin.go:151`, `:164`).
2. `Scan` refuses a second run on the same library (`ErrBusy`) (`internal/scanner/scanner.go:161`).
3. Work out start folders; a path-scoped scan starts below its root (`internal/scanner/scanner.go:204`).
4. Mark which starts are reachable: missing or empty roots are unreachable (`internal/scanner/scanner.go:228`). A folder scan (`?path=`) is different: a sub-folder that is missing or empty counts as reachable, so its files go (`internal/scanner/scanner.go:233`, `:237`), and the root's health isn't checked.
5. Load known files under each start (`loadKnown`, `internal/scanner/scanner.go:447`), list, and collect new or changed files (`collect`, `:510`; insert `:542`; items via `EnsureItem`, `:597`).
6. Remove gone files only under reachable starts (`internal/scanner/scanner.go:418`), then items with no files, then empty seasons and shows (`removeFiles`, `:647`, `:656`).
7. Signal `Changed`, which kicks the metadata agent and the probe worker (`internal/scanner/scanner.go:188`, `cmd/plexodus/main.go:82`).

## If you change this

- **Hits:** the reachability rule is what stands between a dropped mount and an empty library: keep it. It doesn't cover folder scans: if the mount drops and Sonarr asks for one show's folder, that show's files and everyone's history for it are deleted. Filename parsing (`internal/scanner/parse.go`) decides titles, years and episodes, so it decides guids: a parser change can split or merge existing items. Opening files during a scan breaks the "never touch your files" promise and costs Google Drive quota.
- **Does not hit:** metadata. A scan only creates `pending` items; [match metadata](match-metadata.md) fills them.

## Surfaces

| Surface | Role |
|---|---|
| scheduler, admin, Sonarr/Radarr hooks | start it |
| `GET /api/scan/status` | progress |

## See

- Objects: [library](../objects/library/library.md), [item](../objects/library/item.md), [media file](../objects/library/media-file.md)
- Source: `internal/scanner/scanner.go`
