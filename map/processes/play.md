---
type: process
status: verified
verified: 2026-12-06 @ ed61339
description: Hand a player a signed stream URL for direct play, or start an HLS remux (video copied, audio copied or converted to AAC) for browsers that can't decode the file; never transcode
consumes: [../objects/library/media-file.md, ../objects/people/session.md]
produces: [../objects/viewing/watch-state.md]
---

# play

From pressing Play to bytes reaching a player.

## Input → Movement → Output

A viewer asks to play a file. The server checks access, probes the file if it never has, and returns a signed stream URL plus what's needed to decide how to play it. The player either streams the original bytes with range requests, asks for an HLS remux (audio copied unless the player asks for AAC, `internal/stream/stream.go:191`), or hands the URL to VLC, Infuse or the Android native player.

## Why this shape

`<video>` tags and external players can't send a session cookie, so stream URLs carry their own HMAC signature (7 days). Because those URLs outlive sessions, the stream handler re-checks library and kids access on every request, so revoking a library stops links already handed out.

## Steps

1. `GET /api/play/{fileId}`: access check, first-play probe, signed URL (`handlePlay`, `internal/api/play.go:57`; `sign`, `:25`; `streamPath`, `:31`).
2. `GET /api/stream/{id}/{name}`: signature, expiry, then access re-check for the signed user id (`handleStream`, `internal/api/play.go:121`, `:136`).
3. Browser can't decode: `POST /api/hls` starts a session (`internal/api/hls.go:22`) in the stream manager (`Manager.Start`, `internal/stream/stream.go:184`); MKV gets a full playlist from its keyframe index (`internal/stream/stream.go:236`); segments served by `handleHLSFile` (`internal/api/hls.go:97`) and reaped after playback stops (`cmd/plexodus/main.go:67`).
4. Android: the UI calls `nativePlay` (`web/src/native.ts:78`) → `Bridge.play` (`android/app/src/main/java/app/plexodus/MainActivity.kt:244`) → `PlayerActivity`.
5. The player fetches markers, which also queues skip detection (`internal/api/plex.go:366`), and reports progress ([finish a play](finish-a-play.md)).

## If you change this

- **Hits:** the signature input (`fileID:userID:exp`) and `stream_sign_key`: any change kills every link in the wild. Access re-check in `handleStream` must stay. HLS needs `ffmpeg`; without it the UI offers external players (`hls` flag in the play response).
- **Does not hit:** watch state: playing writes nothing until the first progress report.

## Surfaces

| Surface | Role |
|---|---|
| web player, TV player, Android native player, VLC, Infuse | consume |

## See

- Objects: [media file](../objects/library/media-file.md), [Android app](../objects/surfaces/android-app.md)
- Source: `internal/api/play.go`, `internal/stream/`
