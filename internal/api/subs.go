package api

import (
	"context"
	"encoding/json"
	"fmt"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/sfxhewitt/plexodus/internal/probe"
	"github.com/sfxhewitt/plexodus/internal/subs"
)

// Subtitles for the browser player. Tracks are listed from the probe data
// plus one listing of the video's folder; reading a track or the fonts
// happens only when the player asks for them. See internal/subs.

// subFile loads a media file the user can see, probing it first if it has
// no track list yet (files imported from Plex).
func (s *Server) subFile(w http.ResponseWriter, r *http.Request) (int64, string, []probe.Stream, bool) {
	fileID, ok := pathID(r, "fileId")
	if !ok {
		writeErr(w, 400, "bad id")
		return 0, "", nil, false
	}
	var path, streams string
	var libID int64
	err := s.db.R.QueryRowContext(r.Context(), `SELECT path, library_id, COALESCE(streams, 'null') FROM media_files WHERE id = ?`, fileID).
		Scan(&path, &libID, &streams)
	if err != nil || !currentUser(r).CanSee(libID) {
		writeErr(w, 404, "file not found")
		return 0, "", nil, false
	}
	if streams == "null" {
		ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
		s.prober.ProbeNow(ctx, fileID, path)
		cancel()
		s.db.R.QueryRowContext(r.Context(), `SELECT COALESCE(streams, 'null') FROM media_files WHERE id = ?`, fileID).Scan(&streams)
	}
	var ss []probe.Stream
	json.Unmarshal([]byte(streams), &ss)
	return fileID, path, ss, true
}

func embeddedTracks(ss []probe.Stream) ([]subs.Track, []subs.EmbeddedStream) {
	var tracks []subs.Track
	var es []subs.EmbeddedStream
	for _, st := range ss {
		if st.Type != "subtitle" {
			continue
		}
		tracks = append(tracks, subs.Track{
			ID: "s" + strconv.Itoa(st.Index), Codec: st.Codec, Language: st.Language, Title: st.Title,
			Format: subs.FormatOf(st.Codec), Default: st.Default, Forced: st.Forced,
		})
		es = append(es, subs.EmbeddedStream{Index: st.Index, Codec: st.Codec, Language: st.Language, Title: st.Title, Default: st.Default, Forced: st.Forced})
	}
	return tracks, es
}

func (s *Server) handleSubtitleTracks(w http.ResponseWriter, r *http.Request) {
	fileID, path, ss, ok := s.subFile(w, r)
	if !ok {
		return
	}
	tracks, _ := embeddedTracks(ss)
	tracks = append(tracks, subs.Sidecars(path)...)
	tracks, online := s.withOnline(r.Context(), fileID, tracks)
	tracks, embedded := englishTracks(tracks)
	writeJSON(w, map[string]any{"tracks": tracks, "embedded": embedded, "ffmpeg": s.subs.Available(), "online": online})
}

var englishTitle = regexp.MustCompile(`(?i)\b(english|eng)\b`)

// subLang sorts a track into "en", "other" or "" (not labelled). A track
// with no language tag but "English" in its name counts as English.
func subLang(t subs.Track) string {
	l := strings.ToLower(strings.TrimSpace(t.Language))
	if i := strings.IndexAny(l, "-_"); i > 0 {
		l = l[:i]
	}
	switch l {
	case "en", "eng", "english":
		return "en"
	case "", "und", "unk", "zxx", "mis", "mul":
		if englishTitle.MatchString(t.Title) {
			return "en"
		}
		return ""
	}
	return "other"
}

// englishTracks is the list the players offer: English and English forced
// tracks only, whatever else the file carries. Subtitles Plexodus downloaded
// and unlabelled files beside the video stay (they are English in practice);
// an unlabelled track inside the video shows only when nothing is labelled
// English, so an old file's one unnamed track isn't lost. embedded says, for
// each subtitle track inside the video in file order, whether it is offered:
// the TV app lists those tracks itself and hides the rest by this.
func englishTracks(tracks []subs.Track) (shown []subs.Track, embedded []bool) {
	hasEnglish := false
	for _, t := range tracks {
		if !t.Online && subLang(t) == "en" {
			hasEnglish = true
		}
	}
	shown, embedded = []subs.Track{}, []bool{}
	for _, t := range tracks {
		l := subLang(t)
		keep := t.Online || l == "en" || (l == "" && (!hasEnglish || t.External))
		if !t.External && !t.Online {
			embedded = append(embedded, keep)
		}
		if keep {
			shown = append(shown, t)
		}
	}
	return shown, embedded
}

func (s *Server) handleSubtitleTrack(w http.ResponseWriter, r *http.Request) {
	fileID, path, ss, ok := s.subFile(w, r)
	if !ok {
		return
	}
	id := strings.TrimSuffix(r.PathValue("track"), ".ass")
	// raw=1 hands the TV app a file track the way it is (SRT stays SRT, so
	// the viewer's subtitle style applies); the browser always gets ASS.
	raw := r.URL.Query().Get("raw") == "1"
	var body []byte
	var err error
	switch {
	case id == onlineTrackID:
		body, err = s.onlineSRT(r.Context(), fileID)
		if err != nil {
			writeErr(w, 404, "no such subtitle track")
			return
		}
		if !raw {
			body, err = s.subs.TextToASS(r.Context(), body, "srt", "downloaded subtitles")
		}
	case strings.HasPrefix(id, "s"):
		idx, perr := strconv.Atoi(id[1:])
		tracks, es := embeddedTracks(ss)
		var t *subs.Track
		for i := range tracks {
			if tracks[i].ID == id {
				t = &tracks[i]
			}
		}
		if perr != nil || t == nil {
			writeErr(w, 404, "no such subtitle track")
			return
		}
		if t.Format == "image" {
			writeErr(w, 415, "picture-based subtitles (PGS/VobSub) can't be shown in the browser")
			return
		}
		if !s.subs.Available() {
			writeErr(w, 501, "ffmpeg is not installed on the server, so embedded subtitles can't be read")
			return
		}
		body, err = s.subs.Embedded(r.Context(), fileID, path, es, idx)
	case strings.HasPrefix(id, "x"):
		var t *subs.Track
		for _, st := range subs.Sidecars(path) {
			if st.ID == id {
				st := st
				t = &st
			}
		}
		if t == nil {
			writeErr(w, 404, "no such subtitle track")
			return
		}
		if raw {
			body, err = s.subs.SidecarRaw(path, *t)
		} else {
			body, err = s.subs.Sidecar(r.Context(), path, *t)
		}
	default:
		writeErr(w, 404, "no such subtitle track")
		return
	}
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		writeErr(w, 502, err.Error())
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Write(body)
}

func (s *Server) handleSubtitleFonts(w http.ResponseWriter, r *http.Request) {
	fileID, path, _, ok := s.subFile(w, r)
	if !ok {
		return
	}
	fonts, err := s.subs.Fonts(r.Context(), fileID, path)
	if err != nil {
		if r.Context().Err() == nil {
			writeErr(w, 502, err.Error())
		}
		return
	}
	type font struct {
		Name string `json:"name"`
		URL  string `json:"url"`
	}
	out := []font{}
	for _, f := range fonts {
		out = append(out, font{f.Name, fmt.Sprintf("/api/subs/%d/fonts/%s", fileID, f.ID)})
	}
	writeJSON(w, map[string]any{"fonts": out})
}

func (s *Server) handleSubtitleFont(w http.ResponseWriter, r *http.Request) {
	fileID, ok := pathID(r, "fileId")
	if !ok {
		writeErr(w, 400, "bad id")
		return
	}
	var libID int64
	if err := s.db.R.QueryRowContext(r.Context(), `SELECT library_id FROM media_files WHERE id = ?`, fileID).Scan(&libID); err != nil || !currentUser(r).CanSee(libID) {
		writeErr(w, 404, "file not found")
		return
	}
	p := s.subs.FontPath(fileID, r.PathValue("font"))
	if p == "" {
		writeErr(w, 404, "font not found")
		return
	}
	f, err := os.Open(p)
	if err != nil {
		writeErr(w, 404, "font not found")
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		writeErr(w, 404, "font not found")
		return
	}
	ct := mime.TypeByExtension(filepath.Ext(p))
	if ct == "" {
		ct = "font/ttf"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "private, max-age=86400")
	http.ServeContent(w, r, fi.Name(), fi.ModTime(), f)
}
