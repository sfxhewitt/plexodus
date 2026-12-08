package api

import (
	"context"
	"net/http"
	"strings"

	"github.com/sfxhewitt/plexodus/internal/trakt"
)

// Trakt (trakt.tv): each profile can link its own account; see package trakt.
//
// The server talks to Trakt as an "API app" (a client id; a secret too for
// apps made before October 2026, newer ones have none), which
// comes from Settings, else the environment (TRAKT_CLIENT_ID and
// TRAKT_CLIENT_SECRET).

func (s *Server) traktApp(ctx context.Context) (id, secret, source string) {
	id, secret = s.db.Setting(ctx, "trakt_client_id"), s.db.Setting(ctx, "trakt_client_secret")
	if id != "" {
		return id, secret, "settings"
	}
	if s.cfg.TraktClientID != "" {
		return s.cfg.TraktClientID, s.cfg.TraktClientSecret, "environment"
	}
	return "", "", ""
}

func (s *Server) traktClient(ctx context.Context) *trakt.Client {
	id, secret, _ := s.traktApp(ctx)
	c := trakt.NewClient(id, secret, "Plexodus/"+s.cfg.Version)
	if s.cfg.TraktURL != "" {
		c.Base = s.cfg.TraktURL
	}
	return c
}

// RunTrakt keeps linked profiles in step with Trakt until ctx ends.
func (s *Server) RunTrakt(ctx context.Context) { s.trakt.Run(ctx) }

// traktChanged runs when Trakt marked things watched for a profile.
func (s *Server) traktChanged(uid int64) {
	s.pruneWatchlist(s.baseCtx, uid)
	s.forgetHome(uid)
}

func (s *Server) handleTraktGet(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	_, _, source := s.traktApp(r.Context())
	writeJSON(w, map[string]any{
		"configured": source != "",
		"appSource":  source,
		"canSetUp":   u.IsAdmin,
		"account":    s.trakt.Account(r.Context(), u.ID),
		"link":       s.trakt.PendingLink(u.ID),
	})
}

func (s *Server) handleTraktLink(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Paste bool `json:"paste"`
	}
	readJSON(r, &body)
	if _, err := s.trakt.StartLink(r.Context(), s.baseCtx, currentUser(r).ID, body.Paste); err != nil {
		writeErr(w, 502, err.Error())
		return
	}
	s.handleTraktGet(w, r)
}

// handleTraktLinkCode finishes a sign-in link with the code Trakt showed.
func (s *Server) handleTraktLinkCode(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code string `json:"code"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if err := s.trakt.FinishLink(r.Context(), currentUser(r).ID, body.Code); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	s.handleTraktGet(w, r)
}

func (s *Server) handleTraktLinkCancel(w http.ResponseWriter, r *http.Request) {
	s.trakt.CancelLink(currentUser(r).ID)
	s.handleTraktGet(w, r)
}

func (s *Server) handleTraktUnlink(w http.ResponseWriter, r *http.Request) {
	if err := s.trakt.Unlink(r.Context(), currentUser(r).ID); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	s.handleTraktGet(w, r)
}

func (s *Server) handleTraktPut(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Pull      *bool `json:"pull"`
		PlexPlays *bool `json:"plexPlays"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if body.Pull != nil {
		if err := s.trakt.SetPull(r.Context(), currentUser(r).ID, *body.Pull); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
	}
	if body.PlexPlays != nil {
		if err := s.trakt.SetPlexPlays(r.Context(), currentUser(r).ID, *body.PlexPlays); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
	}
	s.handleTraktGet(w, r)
}

func (s *Server) handleTraktSync(w http.ResponseWriter, r *http.Request) {
	uid := currentUser(r).ID
	if s.trakt.Account(r.Context(), uid) == nil {
		writeErr(w, 400, "no Trakt account is linked to this profile")
		return
	}
	go s.trakt.Sync(s.baseCtx, uid)
	s.handleTraktGet(w, r)
}

// handleTraktApp saves the server's Trakt API app (admin). Empty values
// clear it, falling back to the environment.
func (s *Server) handleTraktApp(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ClientID     string `json:"clientId"`
		ClientSecret string `json:"clientSecret"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	id, secret := strings.TrimSpace(body.ClientID), strings.TrimSpace(body.ClientSecret)
	if id == "" && secret != "" {
		writeErr(w, 400, "enter the Client ID")
		return
	}
	s.db.SetSetting(r.Context(), "trakt_client_id", id)
	s.db.SetSetting(r.Context(), "trakt_client_secret", secret)
	s.trakt.Kick()
	s.handleTraktGet(w, r)
}

// handleTraktSent lists the films and shows this profile's plays went to
// Trakt for, and the ones it never sends.
func (s *Server) handleTraktSent(w http.ResponseWriter, r *http.Request) {
	sent, blocked, err := s.trakt.Sent(r.Context(), currentUser(r).ID)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, map[string]any{"sent": sent, "blocked": blocked})
}

// handleTraktRemove takes whole films and shows off the profile's Trakt
// history and stops sending them.
func (s *Server) handleTraktRemove(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Titles []trakt.BlockedTitle `json:"titles"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	n, err := s.trakt.Remove(r.Context(), currentUser(r).ID, body.Titles)
	if err != nil {
		writeErr(w, 502, err.Error())
		return
	}
	sent, blocked, _ := s.trakt.Sent(r.Context(), currentUser(r).ID)
	writeJSON(w, map[string]any{"removed": n, "sent": sent, "blocked": blocked})
}

// handleTraktAllow sends a film or show to Trakt again.
func (s *Server) handleTraktAllow(w http.ResponseWriter, r *http.Request) {
	var body trakt.BlockedTitle
	if err := readJSON(r, &body); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if err := s.trakt.Allow(r.Context(), currentUser(r).ID, body); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	s.handleTraktSent(w, r)
}
