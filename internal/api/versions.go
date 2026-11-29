package api

import (
	"context"
	"database/sql"
	"net/http"
	"path/filepath"
	"regexp"
	"sort"
)

// A Version is one copy of a film or episode: a 4K Dolby Vision file and a
// 1080p one, say. Copies can be files of the same title or the same title in
// another library ("Movies" and "Movies 4K"), so each names the item to play.
type Version struct {
	ItemID  int64  `json:"itemId"`
	FileID  int64  `json:"fileId"`
	Library string `json:"library"`
	// "4K", "1080p", "720p", "SD", or empty when not known.
	Res string `json:"res,omitempty"`
	// dv, hdr10+, hdr10, hlg, sdr, or empty when not known.
	HDR        string `json:"hdr,omitempty"`
	VideoCodec string `json:"videoCodec,omitempty"`
	Size       int64  `json:"size"`
}

var (
	nameDV     = regexp.MustCompile(`(?i)(^|[^a-z0-9])(dv|dovi|dolby[ ._-]?vision)([^a-z0-9]|$)`)
	nameHDR10P = regexp.MustCompile(`(?i)(^|[^a-z0-9])hdr10(\+|plus|p)([^a-z0-9]|$)`)
	nameHDR    = regexp.MustCompile(`(?i)(^|[^a-z0-9])hdr(10)?([^a-z0-9]|$)`)
	nameHLG    = regexp.MustCompile(`(?i)(^|[^a-z0-9])hlg([^a-z0-9]|$)`)
	name2160   = regexp.MustCompile(`(?i)(^|[^a-z0-9])(2160p|4k|uhd)([^a-z0-9]|$)`)
	name1080   = regexp.MustCompile(`(?i)(^|[^a-z0-9])1080[pi]([^a-z0-9]|$)`)
	name720    = regexp.MustCompile(`(?i)(^|[^a-z0-9])720p([^a-z0-9]|$)`)
	nameSDRes  = regexp.MustCompile(`(?i)(^|[^a-z0-9])(480p|576p|dvdrip)([^a-z0-9]|$)`)
)

// hdrOf is a file's dynamic range: what ffprobe saw, sharpened by the file's
// name. The name wins where ffprobe can't tell: an old ffprobe doesn't see
// Dolby Vision or HDR10+, and a file that hasn't been played yet hasn't been
// looked at.
func hdrOf(probed, name string) string {
	guess := ""
	switch {
	case nameDV.MatchString(name):
		guess = "dv"
	case nameHDR10P.MatchString(name):
		guess = "hdr10+"
	case nameHDR.MatchString(name):
		guess = "hdr10"
	case nameHLG.MatchString(name):
		guess = "hlg"
	}
	switch probed {
	case "", "sdr":
		if guess != "" {
			return guess
		}
	case "hdr10":
		if guess == "dv" || guess == "hdr10+" {
			return guess
		}
	}
	return probed
}

// resOf is a file's resolution as people say it, from its size in pixels,
// else from its name.
func resOf(width, height int, name string) string {
	switch {
	case width >= 3200 || height >= 2000:
		return "4K"
	case width >= 1800 || height >= 1000:
		return "1080p"
	case width >= 1200 || height >= 700:
		return "720p"
	case width > 0 || height > 0:
		return "SD"
	case name2160.MatchString(name):
		return "4K"
	case name1080.MatchString(name):
		return "1080p"
	case name720.MatchString(name):
		return "720p"
	case nameSDRes.MatchString(name):
		return "SD"
	}
	return ""
}

// versions lists every copy of a film or episode the user can play: the
// item's own files and the same title in other libraries (matched by TMDB id;
// an episode by its show's id, season and number). Nil unless there are at
// least two. Biggest first, the item's own files ahead of other libraries'.
func (s *Server) versions(r *http.Request, id int64, kind string) []Version {
	ctx := r.Context()
	ids := []int64{id}
	q := `SELECT o.id FROM items i JOIN items o ON o.tmdb_id = i.tmdb_id AND o.kind = 'movie' AND o.id <> i.id
		WHERE i.id = ? AND i.tmdb_id > 0`
	if kind == "episode" {
		q = `SELECT oe.id FROM items e
			JOIN items se ON se.id = e.parent_id
			JOIN items sh ON sh.id = se.parent_id
			JOIN items osh ON osh.tmdb_id = sh.tmdb_id AND osh.kind = 'show' AND osh.id <> sh.id
			JOIN items ose ON ose.parent_id = osh.id AND ose.season_number = se.season_number
			JOIN items oe ON oe.parent_id = ose.id AND oe.episode_number = e.episode_number
			WHERE e.id = ? AND sh.tmdb_id > 0`
	}
	if others, err := readInt64s(ctx, s.db.R, q, id); err == nil {
		for _, o := range others {
			if s.itemVisible(r, o) {
				ids = append(ids, o)
			}
		}
	}
	rows, err := s.db.R.QueryContext(ctx, `SELECT f.id, f.item_id, l.name, f.path, f.size, COALESCE(f.width, 0), COALESCE(f.height, 0),
		COALESCE(f.video_codec, ''), COALESCE(f.hdr, '') FROM media_files f JOIN libraries l ON l.id = f.library_id
		WHERE f.item_id IN (`+idList(ids)+`)`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []Version
	for rows.Next() {
		var v Version
		var path string
		var w, h int
		if rows.Scan(&v.FileID, &v.ItemID, &v.Library, &path, &v.Size, &w, &h, &v.VideoCodec, &v.HDR) != nil {
			continue
		}
		name := filepath.Base(path)
		v.HDR, v.Res = hdrOf(v.HDR, name), resOf(w, h, name)
		out = append(out, v)
	}
	if len(out) < 2 {
		return nil
	}
	sort.SliceStable(out, func(a, b int) bool {
		if own := out[a].ItemID == id; own != (out[b].ItemID == id) {
			return own
		}
		return out[a].Size > out[b].Size
	})
	return out
}

func readInt64s(ctx context.Context, d *sql.DB, q string, args ...any) ([]int64, error) {
	rows, err := d.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var n int64
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}
