package api

import (
	"net/http"
)

// Access keys (Settings → Claude access). The viewer makes a key while
// signed in, hands it to their assistant, and can switch it off again. What
// a key can do is the `keyed` list in Handler; see internal/auth/keys.go.

func (s *Server) handleKeys(w http.ResponseWriter, r *http.Request) {
	keys, err := s.auth.Keys(r.Context(), currentUser(r))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, map[string]any{"keys": keys})
}

func (s *Server) handleCreateKey(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	key, k, err := s.auth.CreateKey(r.Context(), currentUser(r), body.Name)
	if err != nil {
		writeErr(w, http.StatusForbidden, err.Error())
		return
	}
	// The only time the key itself leaves the server.
	writeJSON(w, map[string]any{"key": key, "info": k})
}

func (s *Server) handleDeleteKey(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	if err := s.auth.DeleteKey(r.Context(), currentUser(r), id); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}
