// Package api serves the JSON API, media streams, artwork and the web UI.
package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/sfxhewitt/plexodus/internal/thumbs"
	"io/fs"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sfxhewitt/plexodus/internal/ask"
	"github.com/sfxhewitt/plexodus/internal/auth"
	"github.com/sfxhewitt/plexodus/internal/config"
	"github.com/sfxhewitt/plexodus/internal/db"
	"github.com/sfxhewitt/plexodus/internal/detect"
	"github.com/sfxhewitt/plexodus/internal/metadata"
	"github.com/sfxhewitt/plexodus/internal/plex"
	"github.com/sfxhewitt/plexodus/internal/probe"
	"github.com/sfxhewitt/plexodus/internal/scanner"
	"github.com/sfxhewitt/plexodus/internal/stream"
	"github.com/sfxhewitt/plexodus/internal/subs"
	"github.com/sfxhewitt/plexodus/internal/trakt"
)

type Server struct {
	cfg      *config.Config
	db       *db.DB
	auth     *auth.Auth
	scanner  *scanner.Scanner
	agent    *metadata.Agent
	art      *metadata.ArtCache
	prober   *probe.Worker
	streams  *stream.Manager
	subs     *subs.Manager
	online   *onlineSubs
	importer *plex.Importer
	plexSync *plex.Syncer
	trakt    *trakt.Syncer
	claude   *ask.Claude
	genres   genreCache
	detector *detect.Detector
	web      fs.FS
	signKey  []byte
	baseCtx  context.Context

	plexArtMu       sync.Mutex
	plexArtInflight map[string]*artFetch

	smart      smartCache
	finished   finishedOnce
	nowPlaying *nowPlaying
	directory  *directory
	files      fileStats
	// Files a rescan replaced while someone was pressing play: old file id -> item id.
	movedFiles sync.Map
	homes      homeCache
	thumbs     *thumbs.Manager
	phone      phoneSessions
	comp       *companion
	tunnel     *tunnel
	moods      moodCache
}

func New(ctx context.Context, cfg *config.Config, d *db.DB, sc *scanner.Scanner, agent *metadata.Agent,
	art *metadata.ArtCache, prober *probe.Worker, streams *stream.Manager, web fs.FS) *Server {
	s := &Server{cfg: cfg, db: d, auth: auth.New(d), scanner: sc, agent: agent, art: art, prober: prober, streams: streams,
		importer: plex.NewImporter(d), web: web, baseCtx: ctx, plexArtInflight: map[string]*artFetch{}, nowPlaying: newNowPlaying(), comp: newCompanion(), tunnel: newTunnel(cfg.DataDir), directory: newDirectory(),
		subs:   subs.New(cfg.FFmpeg, cfg.FFprobe, filepath.Join(cfg.DataDir, "subs")),
		online: newOnlineSubs(cfg.DataDir),
		thumbs: thumbs.New(cfg.FFmpeg, filepath.Join(cfg.DataDir, "thumbs"))}
	key := d.Setting(ctx, "stream_sign_key")
	if key == "" {
		key = randomHex(32)
		d.SetSetting(ctx, "stream_sign_key", key)
	}
	s.comp.stills = newStillMaker(cfg.FFmpeg)
	s.claude = ask.NewClaude(s.anthropicKey(ctx), cfg.AskModel)
	s.detector = detect.New(d, cfg.FFmpeg, cfg.FFprobe)
	agent.OnRematch = s.allHomesChanged
	s.plexSync = plex.NewSyncer(d, s.plexClient, func() bool { return s.importer.Status().Running })
	s.plexSync.Rematched = s.plexRematched
	s.plexSync.Account = s.plexAccount
	s.plexSync.WatchlistChanged = s.forgetHome
	s.trakt = trakt.NewSyncer(d, s.traktClient)
	s.trakt.Changed = s.traktChanged
	s.signKey, _ = hex.DecodeString(key)
	// Once: everything already watched leaves the watchlists (from then on
	// titles leave as they are finished, see db.PruneWatchlist).
	if d.Setting(ctx, "watchlist_pruned") == "" {
		if users, err := d.PruneWatchlist(ctx, 0, true); err != nil {
			log.Printf("watchlist: %v", err)
		} else {
			d.SetSetting(ctx, "watchlist_pruned", "1")
			if len(users) > 0 {
				log.Printf("watchlist: took the titles already watched off %d watchlist(s)", len(users))
			}
		}
	}
	if d.Setting(ctx, "api_key") == "" {
		d.SetSetting(ctx, "api_key", randomHex(16))
	}
	// Search: the films-and-shows index for libraries that predate it, and
	// the genre list the plain-English search needs.
	go func() {
		start := time.Now()
		if err := d.BuildTitleIndex(ctx); err != nil {
			log.Printf("search: building the title index failed: %v", err)
		} else if took := time.Since(start); took > time.Second {
			log.Printf("search: title index built in %s", took.Round(time.Millisecond))
		}
		s.refreshGenres()
	}()
	go s.watchWanted(ctx)
	go s.thumbsAhead(ctx)
	// Mood profiles for the library filters and picks, ready before anyone asks.
	go func() {
		select {
		case <-ctx.Done():
		case <-time.After(20 * time.Second):
			s.ensureMoods(ctx)
		}
	}()
	return s
}

func randomHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	// Public
	mux.HandleFunc("GET /api/status", s.handleStatus)
	mux.HandleFunc("POST /api/setup", s.handleSetup)
	mux.HandleFunc("POST /api/login", s.handleLogin)
	mux.HandleFunc("POST /api/logout", s.handleLogout)
	mux.HandleFunc("POST /api/auth/plex/pin", s.handlePlexPin)
	mux.HandleFunc("GET /api/auth/plex/pin/{id}", s.handlePlexPinCheck)
	mux.HandleFunc("POST /api/auth/plex", s.handlePlexToken)
	mux.HandleFunc("GET /identity", handlePlexIdentity)
	mux.HandleFunc("GET /api/handoff/{code}", s.handleHandoff)
	mux.HandleFunc("GET /api/invites/{token}", s.handleGetInvite)
	mux.HandleFunc("POST /api/invites/{token}/accept", s.handleAcceptInvite)
	mux.HandleFunc("GET /art/{size}/{file}", s.handleArt)
	mux.HandleFunc("GET /art/plex/{size}", s.handlePlexArt)
	// Signed URLs, so <video> and external players need no cookie.
	mux.HandleFunc("GET /api/stream/{id}/{name}", s.handleStream)
	mux.HandleFunc("HEAD /api/stream/{id}/{name}", s.handleStream)
	mux.HandleFunc("GET /api/lipsync-calibration.mkv", s.handleCalibrationClip)
	// Lip sync with a phone: the page and its upload need only the TV's code.
	mux.HandleFunc("GET /sync", s.handleLipsyncPage)
	mux.HandleFunc("GET /sync/{code}", s.handleLipsyncPage)
	mux.HandleFunc("GET /api/lipsync/phone/{code}", s.handleLipsyncPhoneState)
	mux.HandleFunc("POST /api/lipsync/phone/{code}/video", s.handleLipsyncUpload)
	// Admin session or API key (for Sonarr/Radarr/autoscan hooks).
	mux.HandleFunc("POST /api/scan", s.handleScanPath)

	// Signed in
	user := func(p string, h http.HandlerFunc) { mux.Handle(p, s.requireUser(h)) }
	admin := func(p string, h http.HandlerFunc) { mux.Handle(p, s.requireAdmin(h)) }
	// keyed routes also answer an access key (Settings → Claude access):
	// looking titles up, what the viewer has watched, and their watchlist.
	// Everything else needs a real sign-in.
	keyed := func(p string, h http.HandlerFunc) { mux.Handle(p, s.requireUserOrKey(h)) }

	keyed("GET /api/me", s.handleMe)
	user("GET /api/profiles", s.handleProfiles)
	user("POST /api/profiles", s.handleCreateProfile)
	user("PUT /api/profiles/{id}", s.handleUpdateProfile)
	user("DELETE /api/profiles/{id}", s.handleDeleteProfile)
	user("POST /api/profiles/{id}/switch", s.handleSwitchProfile)
	user("PUT /api/me/password", s.handleMyPassword)
	user("GET /api/me/keys", s.handleKeys)
	user("POST /api/me/keys", s.handleCreateKey)
	user("DELETE /api/me/keys/{id}", s.handleDeleteKey)
	user("DELETE /api/me", s.handleDeleteMe)
	user("GET /api/home", s.handleHome)
	user("GET /api/wrapped", s.handleWrapped)
	keyed("GET /api/libraries", s.handleLibraries)
	user("PUT /api/me/libraries/{id}", s.handleLibraryPrefs)
	user("GET /api/libraries/{id}/items", s.handleLibraryItems)
	user("GET /api/libraries/{id}/genres", s.handleLibraryGenres)
	user("GET /api/libraries/{id}/facets", s.handleLibraryFacets)
	user("GET /api/libraries/{id}/picks", s.handlePicks)
	user("POST /api/libraries/{id}/quiz", s.handleQuiz)
	user("GET /api/picks/state", s.handlePickState)
	user("PUT /api/picks/genres", s.handlePickGenres)
	user("POST /api/picks/feedback", s.handlePickFeedback)
	user("POST /api/picks/reset", s.handlePickReset)
	user("GET /api/picks/export", s.handlePickExport)
	user("GET /api/items/{id}/mood", s.handleItemMood)
	keyed("GET /api/items/{id}", s.handleItem)
	user("POST /api/items/{id}/progress", s.handleProgress)
	user("POST /api/items/{id}/watched", s.handleWatched)
	user("POST /api/player/closed", s.handlePlayerClosed)
	keyed("POST /api/items/{id}/watchlist", s.handleWatchlist)
	user("POST /api/items/{id}/continue/hide", s.handleHideContinue)
	user("POST /api/items/{id}/suggestions/hide", s.handleHideSuggestion)
	user("GET /api/suggestions/hidden", s.handleHiddenSuggestions)
	user("DELETE /api/suggestions/hidden", s.handleRestoreSuggestions)
	user("DELETE /api/suggestions/hidden/{id}", s.handleRestoreSuggestions)
	user("GET /api/play/{fileId}", s.handlePlay)
	user("POST /api/hls", s.handleHLSStart)
	user("GET /api/files/{fileId}/audio-offset", s.handleGetAudioOffset)
	user("PUT /api/files/{fileId}/audio-offset", s.handleSetAudioOffset)
	user("POST /api/lipsync/sessions", s.handleLipsyncStart)
	user("GET /api/lipsync/sessions/{code}", s.handleLipsyncPoll)
	user("POST /api/lipsync/sessions/{code}/applied", s.handleLipsyncApplied)
	user("GET /api/lipsync/sessions/{code}/qr.png", s.handleLipsyncQR)
	user("POST /api/hls/{sid}/ping", s.handleHLSPing)
	user("POST /api/hls/{sid}/stop", s.handleHLSStop)
	user("GET /api/hls/{sid}/{name}", s.handleHLSFile)
	keyed("GET /api/search", s.handleSearch)
	keyed("GET /api/search/upcoming", s.handleUpcoming)
	keyed("POST /api/wanted", s.handleWanted)
	user("GET /api/collections", s.handleCollections)
	user("GET /api/collections/{id}", s.handleCollection)
	keyed("GET /api/watchlist", s.handleWatchlistAll)
	keyed("GET /api/history", s.handleHistory)
	user("DELETE /api/history/{id}", s.handleHistoryRemove)
	user("GET /api/trakt", s.handleTraktGet)
	user("PUT /api/trakt", s.handleTraktPut)
	user("DELETE /api/trakt", s.handleTraktUnlink)
	user("POST /api/trakt/link", s.handleTraktLink)
	user("DELETE /api/trakt/link", s.handleTraktLinkCancel)
	user("POST /api/trakt/link/code", s.handleTraktLinkCode)
	user("POST /api/trakt/sync", s.handleTraktSync)
	user("GET /api/trakt/sent", s.handleTraktSent)
	user("POST /api/trakt/sent/remove", s.handleTraktRemove)
	user("POST /api/trakt/sent/allow", s.handleTraktAllow)
	user("GET /api/share/targets", s.handleShareTargets)
	user("GET /api/ask", s.handleAsk)
	user("GET /api/companion", s.handleCompanion)
	user("POST /api/companion/ask", s.handleCompanionAsk)
	user("POST /api/companion/secure", s.handleSecureLink)
	user("GET /api/scan/status", s.handleScanStatus)
	user("GET /api/items/{id}/markers", s.handleMarkers)
	user("GET /api/items/{id}/trailer", s.handleTrailer)
	user("GET /api/items/{id}/extras", s.handleExtras)
	user("GET /api/items/{id}/guide", s.handleGuide)
	user("GET /api/people/{id}", s.handlePerson)
	user("GET /api/files/{id}/thumbs", s.handleThumbs)
	user("GET /api/files/{id}/thumbs/{n}", s.handleThumbSheet)
	user("GET /api/screensaver", s.handleScreensaver)
	user("GET /api/subs/{fileId}", s.handleSubtitleTracks)
	user("POST /api/subs/{fileId}/online", s.handleOnlineSubs)
	user("GET /api/subs/{fileId}/tracks/{track}", s.handleSubtitleTrack)
	user("GET /api/subs/{fileId}/fonts", s.handleSubtitleFonts)
	user("GET /api/subs/{fileId}/fonts/{font}", s.handleSubtitleFont)

	admin("POST /api/libraries", s.handleCreateLibrary)
	admin("PUT /api/libraries/{id}", s.handleUpdateLibrary)
	admin("DELETE /api/libraries/{id}", s.handleDeleteLibrary)
	admin("POST /api/libraries/{id}/scan", s.handleScanLibrary)
	admin("POST /api/libraries/scan", s.handleScanAll)
	admin("POST /api/libraries/{id}/refresh", s.handleRefreshLibrary)
	admin("GET /api/items/{id}/match", s.handleMatchCandidates)
	admin("POST /api/items/{id}/match", s.handleMatch)
	admin("POST /api/items/{id}/refresh", s.handleRefresh)
	admin("GET /api/settings", s.handleGetSettings)
	admin("PUT /api/settings", s.handlePutSettings)
	admin("GET /api/activity", s.handleActivity)
	admin("GET /api/users", s.handleUsers)
	admin("POST /api/users", s.handleCreateUser)
	admin("DELETE /api/users/{id}", s.handleDeleteUser)
	admin("PUT /api/users/{id}/password", s.handleUserPassword)
	admin("PUT /api/users/{id}/access", s.handleUserAccess)
	admin("GET /api/invites", s.handleListInvites)
	admin("POST /api/invites", s.handleCreateInvite)
	admin("DELETE /api/invites/{token}", s.handleDeleteInvite)
	admin("GET /api/fs", s.handleBrowseFS)
	admin("PUT /api/trakt/app", s.handleTraktApp)
	admin("GET /api/plex", s.handlePlexGet)
	admin("PUT /api/plex", s.handlePlexPut)
	admin("POST /api/plex/test", s.handlePlexTest)
	admin("POST /api/plex/import", s.handlePlexImport)
	admin("POST /api/plex/sync", s.handlePlexSync)
	admin("POST /api/share/watchlist", s.handleShareWatchlist)
	admin("POST /api/share/link", s.handleShareLinkStart)
	admin("GET /api/share/link/{id}", s.handleShareLinkCheck)
	admin("PUT /api/share/targets/{id}", s.handleShareTargetUpdate)
	admin("DELETE /api/share/targets/{id}", s.handleShareTargetDelete)

	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, http.StatusNotFound, "not found")
	})
	mux.Handle("/", s.webHandler())
	return s.logRequests(mux)
}

func (s *Server) webHandler() http.Handler {
	if s.cfg.DevProxy != "" {
		u, err := url.Parse(s.cfg.DevProxy)
		if err == nil {
			return httputil.NewSingleHostReverseProxy(u)
		}
	}
	files := http.FileServer(http.FS(s.web))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if p != "" {
			if _, err := fs.Stat(s.web, p); err == nil {
				if strings.HasPrefix(p, "assets/") {
					// Vite fingerprints asset names, so they never change.
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				files.ServeHTTP(w, r)
				return
			}
		}
		// SPA fallback: client-side routes all load index.html.
		w.Header().Set("Cache-Control", "no-cache")
		b, err := fs.ReadFile(s.web, "index.html")
		if err != nil {
			http.Error(w, "web UI not built: run `make web`", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(b)
	})
}

type statusWriter struct {
	http.ResponseWriter
	code int
}

func (w *statusWriter) WriteHeader(c int) { w.code = c; w.ResponseWriter.WriteHeader(c) }

// slowWarn is how long an API request may run before it is logged while
// still in progress, so a request that never finishes still leaves a trace
// (with how busy the database pools are) instead of nothing at all.
const slowWarn = 15 * time.Second

// longRunning are API paths that are meant to stay open (video and subtitle
// streams), which the slow-request warning leaves alone.
func longRunning(p string) bool {
	for _, pre := range []string{"/api/stream/", "/api/hls/", "/api/play/", "/api/subs/"} {
		if strings.HasPrefix(p, pre) {
			return true
		}
	}
	return false
}

func (s *Server) logRequests(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, code: 200}
		api := strings.HasPrefix(r.URL.Path, "/api/")
		if api && !longRunning(r.URL.Path) {
			t := time.AfterFunc(slowWarn, func() {
				log.Printf("still waiting: %s %s after %s (%s)", r.Method, r.URL.Path, slowWarn, s.poolStats())
			})
			defer t.Stop()
		}
		h.ServeHTTP(sw, r)
		took := time.Since(start)
		if api && (os.Getenv("PLEXODUS_LOG_REQUESTS") != "" || took > time.Second) {
			log.Printf("%s %s %d %s", r.Method, r.URL.Path, sw.code, took.Round(time.Millisecond))
		}
	})
}

// poolStats summarises the database connection pools for slow-request logs.
func (s *Server) poolStats() string {
	if s.db == nil {
		return "no db"
	}
	rs, ws := s.db.R.Stats(), s.db.W.Stats()
	return fmt.Sprintf("db readers %d/%d in use, %d waits so far; writer %d in use, %d waits so far",
		rs.InUse, rs.MaxOpenConnections, rs.WaitCount, ws.InUse, ws.WaitCount)
}

func (s *Server) requireUser(h http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, ok := s.auth.Lookup(r.Context(), auth.TokenFrom(r))
		if !ok {
			writeErr(w, http.StatusUnauthorized, "sign in required")
			return
		}
		h(w, r.WithContext(auth.WithUser(r.Context(), u)))
	})
}

// requireUserOrKey is requireUser for the few routes an access key may use.
func (s *Server) requireUserOrKey(h http.HandlerFunc) http.Handler {
	signedIn := s.requireUser(h)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := accessKeyFrom(r)
		if key == "" {
			signedIn.ServeHTTP(w, r)
			return
		}
		u, ok := s.auth.LookupKey(r.Context(), key)
		if !ok {
			writeErr(w, http.StatusUnauthorized, "this access key is switched off or wrong")
			return
		}
		h(w, r.WithContext(auth.WithUser(r.Context(), u)))
	})
}

// accessKeyFrom reads an access key from the Authorization header only: a
// key never comes from a cookie, so no web page can be made to use one.
func accessKeyFrom(r *http.Request) string {
	if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer "+auth.KeyPrefix) {
		return strings.TrimPrefix(h, "Bearer ")
	}
	return ""
}

func (s *Server) requireAdmin(h http.HandlerFunc) http.Handler {
	return s.requireUser(func(w http.ResponseWriter, r *http.Request) {
		if u, _ := auth.UserFrom(r.Context()); !u.IsAdmin {
			writeErr(w, http.StatusForbidden, "admin only")
			return
		}
		h(w, r)
	})
}

func currentUser(r *http.Request) auth.User {
	u, _ := auth.UserFrom(r.Context())
	return u
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func readJSON(r *http.Request, v any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	if err := dec.Decode(v); err != nil {
		return errors.New("invalid JSON body")
	}
	return nil
}

func pathID(r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	return id, err == nil && id > 0
}

func queryInt(r *http.Request, name string, def, max int) int {
	v, err := strconv.Atoi(r.URL.Query().Get(name))
	if err != nil || v < 0 {
		return def
	}
	if max > 0 && v > max {
		return max
	}
	return v
}

// ---- auth handlers ----

// bootID changes every time the server starts. Players compare it to tell
// a restart (an update) from a slow network, and pick up where they were.
var bootID = randomHex(8)

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{
		"boot":          bootID,
		"name":          "Plexodus",
		"setupRequired": !s.auth.HasUsers(r.Context()),
		"plexSignIn":    s.plexSignInEnabled(r.Context()),
		"ffmpeg":        s.streams.Available(),
	})
}

func (s *Server) setCookie(w http.ResponseWriter, r *http.Request, tok string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: auth.CookieName, Value: tok, Path: "/", HttpOnly: true, MaxAge: maxAge,
		SameSite: http.SameSiteLaxMode, Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https",
	})
}

type credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (s *Server) handleSetup(w http.ResponseWriter, r *http.Request) {
	if s.auth.HasUsers(r.Context()) {
		writeErr(w, http.StatusConflict, "already set up")
		return
	}
	var c credentials
	if err := readJSON(r, &c); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := s.auth.CreateUser(r.Context(), c.Username, c.Password, true); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.handleLoginWith(w, r, c)
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var c credentials
	if err := readJSON(r, &c); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.handleLoginWith(w, r, c)
}

func (s *Server) handleLoginWith(w http.ResponseWriter, r *http.Request, c credentials) {
	ip := clientIP(r)
	if limiter.blocked(ip) {
		writeErr(w, http.StatusTooManyRequests, "too many attempts, try again in a few minutes")
		return
	}
	tok, u, err := s.auth.Login(r.Context(), c.Username, c.Password)
	if err != nil {
		limiter.fail(ip)
		writeErr(w, http.StatusUnauthorized, err.Error())
		return
	}
	s.setCookie(w, r, tok, 90*24*3600)
	writeJSON(w, u)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	s.auth.Logout(r.Context(), auth.TokenFrom(r))
	s.setCookie(w, r, "", -1)
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	if u.IsAdmin {
		s.notePublicURL(r)
	}
	writeJSON(w, u)
}

func (s *Server) handleMyPassword(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Current string `json:"current"`
		New     string `json:"new"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	u := currentUser(r)
	if u.IsProfile {
		writeErr(w, http.StatusForbidden, "profiles don't have a password")
		return
	}
	if _, _, err := s.auth.Login(r.Context(), u.Username, body.Current); err != nil {
		writeErr(w, http.StatusForbidden, "current password is wrong")
		return
	}
	if err := s.auth.SetPassword(r.Context(), u.ID, body.New); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// handleDeleteMe deletes the signed-in account and everything kept for it
// (profiles, watch state, history, watchlist, sessions). App stores require
// that anyone who can create an account in the app can delete it there too.
// The server's admins manage their accounts from Settings > Users instead.
func (s *Server) handleDeleteMe(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	if u.IsProfile {
		writeErr(w, http.StatusForbidden, "switch to the main profile to delete the account")
		return
	}
	if u.IsAdmin {
		writeErr(w, http.StatusForbidden, "an admin account can't delete itself; another admin can remove it in Settings > Users")
		return
	}
	if _, err := s.db.W.ExecContext(r.Context(), `DELETE FROM users WHERE id = ?`, u.AccountID); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.auth.Forget()
	s.setCookie(w, r, "", -1)
	writeJSON(w, map[string]bool{"ok": true})
}

// ---- artwork ----

func (s *Server) handleArt(w http.ResponseWriter, r *http.Request) {
	local, err := s.art.Get(r.Context(), r.PathValue("size"), "/"+r.PathValue("file"))
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	http.ServeFile(w, r, local)
}
