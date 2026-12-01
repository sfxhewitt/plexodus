package api

import (
	"net/http"
	"sort"
	"sync"
	"time"
)

// Watch together: people in different places watch the same title in step.
// One person starts a session from a title and shares its code ("K7QM-2XPA",
// the same kind of code as invites) or link (/together/K7QM2XPA); everyone
// who joins needs an account on this server that can see the title. Each
// player streams the file itself, exactly as it would alone; the server only
// keeps the shared play/pause/position and who is in the room.
//
// Sessions live in memory. Players poll the session every second or so;
// anyone not heard from for a while is dropped, and a session with nobody
// left in it ends.

const (
	togetherIdle    = 45 * time.Second // a member not heard from for this long has left
	togetherMax     = 50              // sessions at once
	togetherMaxSize = 20              // people in one session
)

type togetherMember struct {
	viewer int64
	name   string
	seen   time.Time
}

type togetherSession struct {
	code   string
	item   int64
	file   int64
	host   int64
	people map[int64]*togetherMember

	playing bool
	pos     float64   // position at `at`
	at      time.Time // when pos was set
	seq     int64     // bumped on every play, pause and seek
	by      string    // who made the last change
}

type togetherSessions struct {
	mu  sync.Mutex
	m   map[string]*togetherSession
	now func() time.Time // tests move the clock
}

func (t *togetherSessions) clock() time.Time {
	if t.now != nil {
		return t.now()
	}
	return time.Now()
}

// sweep drops members who stopped polling and sessions nobody is in.
// Callers hold mu.
func (t *togetherSessions) sweep(now time.Time) {
	for code, s := range t.m {
		for v, p := range s.people {
			if now.Sub(p.seen) > togetherIdle {
				delete(s.people, v)
			}
		}
		if len(s.people) == 0 {
			delete(t.m, code)
		}
	}
}

// position is where playback is now: it moves on while playing.
func (s *togetherSession) position(now time.Time) float64 {
	if !s.playing {
		return s.pos
	}
	return s.pos + now.Sub(s.at).Seconds()
}

// TogetherState is what every player in a session polls for.
type TogetherState struct {
	Code     string   `json:"code"`    // "K7QM2XPA"
	Display  string   `json:"display"` // "K7QM-2XPA"
	ItemID   int64    `json:"itemId"`
	FileID   int64    `json:"fileId"`
	Playing  bool     `json:"playing"`
	Position float64  `json:"position"` // seconds, as of this answer
	Seq      int64    `json:"seq"`
	By       string   `json:"by,omitempty"`
	Host     bool     `json:"host"`
	People   []string `json:"people"`
}

func (s *togetherSession) state(now time.Time, viewer int64) TogetherState {
	st := TogetherState{Code: s.code, Display: formatCode(s.code), ItemID: s.item, FileID: s.file,
		Playing: s.playing, Position: s.position(now), Seq: s.seq, By: s.by, Host: s.host == viewer, People: []string{}}
	for _, p := range s.people {
		st.People = append(st.People, p.name)
	}
	sort.Strings(st.People)
	return st
}

func viewerName(r *http.Request) string {
	u := currentUser(r)
	if u.Name != "" {
		return u.Name
	}
	return u.Username
}

// POST /api/together {itemId, fileId, position}: start a session for a title
// (a film or an episode) and join it.
func (s *Server) handleTogetherCreate(w http.ResponseWriter, r *http.Request) {
	var b struct {
		ItemID   int64   `json:"itemId"`
		FileID   int64   `json:"fileId"`
		Position float64 `json:"position"`
	}
	if err := readJSON(r, &b); err != nil || b.ItemID <= 0 {
		writeErr(w, 400, "bad request")
		return
	}
	if !s.itemVisible(r, b.ItemID) {
		writeErr(w, 404, "not found")
		return
	}
	// The file must be one of this title's own (any version), defaulting to the first.
	q := `SELECT id FROM media_files WHERE item_id = ? ORDER BY id LIMIT 1`
	args := []any{b.ItemID}
	if b.FileID > 0 {
		q = `SELECT id FROM media_files WHERE item_id = ? AND id = ?`
		args = append(args, b.FileID)
	}
	if err := s.db.R.QueryRowContext(r.Context(), q, args...).Scan(&b.FileID); err != nil {
		writeErr(w, 404, "no playable file for this title")
		return
	}
	if b.Position < 0 {
		b.Position = 0
	}

	t := &s.together
	now := t.clock()
	viewer := currentUser(r).ID
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.m == nil {
		t.m = map[string]*togetherSession{}
	}
	t.sweep(now)
	if len(t.m) >= togetherMax {
		writeErr(w, http.StatusTooManyRequests, "too many watch-together sessions; try again in a few minutes")
		return
	}
	code := newInviteCode()
	for t.m[code] != nil {
		code = newInviteCode()
	}
	sess := &togetherSession{code: code, item: b.ItemID, file: b.FileID, host: viewer,
		people: map[int64]*togetherMember{viewer: {viewer: viewer, name: viewerName(r), seen: now}},
		pos:    b.Position, at: now, by: viewerName(r)}
	t.m[code] = sess
	writeJSON(w, sess.state(now, viewer))
}

// lookup finds a live session by its code as typed. Callers hold mu.
func (t *togetherSessions) lookup(raw string, now time.Time) *togetherSession {
	t.sweep(now)
	code := normalizeCode(raw)
	if code == "" || t.m == nil {
		return nil
	}
	return t.m[code]
}

// POST /api/together/{code}/join: join a session; the answer says where
// playback is right now, so a late joiner starts in step.
func (s *Server) handleTogetherJoin(w http.ResponseWriter, r *http.Request) {
	t := &s.together
	now := t.clock()
	t.mu.Lock()
	sess := t.lookup(r.PathValue("code"), now)
	var item int64
	if sess != nil {
		item = sess.item
	}
	t.mu.Unlock()
	// Checked outside the lock: it reads the database.
	if sess == nil || !s.itemVisible(r, item) {
		writeErr(w, 404, "That watch-together session has ended, or the code is wrong.")
		return
	}
	viewer := currentUser(r).ID
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.lookup(sess.code, now) != sess {
		writeErr(w, 404, "That watch-together session has ended.")
		return
	}
	if p := sess.people[viewer]; p != nil {
		p.seen = now
	} else {
		if len(sess.people) >= togetherMaxSize {
			writeErr(w, http.StatusTooManyRequests, "This watch-together session is full.")
			return
		}
		sess.people[viewer] = &togetherMember{viewer: viewer, name: viewerName(r), seen: now}
	}
	writeJSON(w, sess.state(now, viewer))
}

// inTogether finds the session and checks the viewer is in it. Callers hold mu.
func (s *Server) inTogether(w http.ResponseWriter, r *http.Request, now time.Time) (*togetherSession, *togetherMember) {
	sess := s.together.lookup(r.PathValue("code"), now)
	if sess == nil {
		writeErr(w, 404, "The watch-together session has ended.")
		return nil, nil
	}
	p := sess.people[currentUser(r).ID]
	if p == nil {
		writeErr(w, 403, "Join the session first.")
		return nil, nil
	}
	p.seen = now
	return sess, p
}

// GET /api/together/{code}: the shared state, polled by every player.
func (s *Server) handleTogetherState(w http.ResponseWriter, r *http.Request) {
	t := &s.together
	now := t.clock()
	t.mu.Lock()
	defer t.mu.Unlock()
	sess, _ := s.inTogether(w, r, now)
	if sess == nil {
		return
	}
	writeJSON(w, sess.state(now, currentUser(r).ID))
}

// POST /api/together/{code}/control {action: play|pause|seek, position}:
// someone pressed play, pause or moved the position; everyone follows.
func (s *Server) handleTogetherControl(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Action   string   `json:"action"`
		Position *float64 `json:"position"`
	}
	if err := readJSON(r, &b); err != nil {
		writeErr(w, 400, "bad request")
		return
	}
	if b.Position != nil && *b.Position < 0 {
		zero := 0.0
		b.Position = &zero
	}
	t := &s.together
	now := t.clock()
	t.mu.Lock()
	defer t.mu.Unlock()
	sess, p := s.inTogether(w, r, now)
	if sess == nil {
		return
	}
	pos := sess.position(now)
	if b.Position != nil {
		pos = *b.Position
	}
	switch b.Action {
	case "play":
		sess.playing = true
	case "pause":
		sess.playing = false
	case "seek":
		if b.Position == nil {
			writeErr(w, 400, "seek needs a position")
			return
		}
	default:
		writeErr(w, 400, "action must be play, pause or seek")
		return
	}
	sess.pos, sess.at = pos, now
	sess.seq++
	sess.by = p.name
	writeJSON(w, sess.state(now, p.viewer))
}

// POST /api/together/{code}/leave: leave; the last one out ends the session.
func (s *Server) handleTogetherLeave(w http.ResponseWriter, r *http.Request) {
	t := &s.together
	now := t.clock()
	t.mu.Lock()
	defer t.mu.Unlock()
	if sess := t.lookup(r.PathValue("code"), now); sess != nil {
		delete(sess.people, currentUser(r).ID)
		if len(sess.people) == 0 {
			delete(t.m, sess.code)
		}
	}
	writeJSON(w, map[string]bool{"ok": true})
}
