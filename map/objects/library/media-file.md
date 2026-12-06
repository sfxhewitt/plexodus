---
type: object
cluster: library
universe: live
status: verified
verified: 2026-12-06 @ ed61339
entity: internal/db/schema.sql#media_files
description: One video file on disk, attached to an item; size and mtime drive scans, ffprobe fills codecs on first play
---

# Media file

A row in `media_files`. The UI calls a second file for the same title a "version".

## Why this shape

Scans must never open a file on a cloud mount, so a file is known by path, size and modified time alone. Codec details (`container`, codecs, `streams`, `hdr`) come later from ffprobe, by default only the first time it's played, because reading every file on Google Drive is slow and quota-limited.

## Shape

- `path` UNIQUE, `size`, `mtime`, then probe columns and `probed_at` / `probe_error` (`internal/db/schema.sql:77`); `hdr` added in `migrate` (`internal/db/db.go:136`)
- Written by the scanner on insert (`internal/scanner/scanner.go:542`), probe columns by `probe.Save` (`internal/probe/probe.go:138`)
- Background probing is off by default: `-probe-workers 0` (README flags table; `internal/probe/probe.go:159`)
- Side tables keyed by `file_id`: `fingerprints`, `av_offsets`, `online_subs` (`internal/db/schema.sql:170`, `:288`, `:387`)

## Connected to

- **owns:** fingerprints (marker detection), `av_offsets` (lip sync), `online_subs`
- **owned-by:** [item](item.md), [library](library.md)
- **joins:** none
- **looks-like-but-is-not:** an HLS session in `internal/stream` (temporary remux output under `<data>/stream`, never in the database)

## If you change this

- **Hits:** `path` is the identity: changing how paths are stored (cleaning, a path map) makes every file look new and gone on the next scan. Stream links sign the file id ([play](../../processes/play.md)), so recreating rows breaks links already handed to external players. `streams` JSON is read by the browser compatibility check in `handlePlay` (`internal/api/play.go:57`) and the `MediaFile` type in `web/src/api.ts:50`.
- **Does not hit:** scans. Adding a probe column needs no scanner change, because the scanner never reads codecs.

## Surfaces

| Surface | Role |
|---|---|
| [scan](../../processes/scan.md) | writes path, size, mtime; deletes gone files |
| probe worker | writes codec columns |
| [play](../../processes/play.md) | reads path; streams the bytes |

## See

- Source: `internal/db/schema.sql`, `internal/probe/probe.go`
