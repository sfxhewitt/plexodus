package api

import (
	"context"
	"log"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sfxhewitt/plexodus/internal/auth"
	"github.com/sfxhewitt/plexodus/internal/db"
	"github.com/sfxhewitt/plexodus/internal/metadata"
)

// Films and shows that aren't in the library: not released yet, or simply
// not added yet. Search lists them, greyed, under what the library has, and
// they can be put on the watchlist; when the title turns up in a library it
// becomes an ordinary watchlist entry, ready to play.
//
// The search pages ask for these on their own (never as part of
// /api/search), so TMDB can take as long as it likes without holding a
// library result back.

// Upcoming is one such title.
type Upcoming struct {
	metadata.Found
	// On this user's watchlist, waiting for the title to arrive.
	Wanted bool `json:"wanted"`
}

const (
	maxUpcoming     = 12
	upcomingTTL     = 6 * time.Hour
	upcomingTimeout = 6 * time.Second
)

// Stand-ins for TMDB in tests.
var (
	searchTMDB = func(s *Server, ctx context.Context, q string) ([]metadata.Found, error) {
		t := s.agent.TMDB()
		if !t.Enabled() {
			return nil, errNoTMDB
		}
		return t.SearchAll(ctx, q)
	}
	findTMDB = func(s *Server, ctx context.Context, kind string, id int64) (*metadata.Found, error) {
		t := s.agent.TMDB()
		if !t.Enabled() {
			return nil, errNoTMDB
		}
		return t.Find(ctx, kind, id)
	}
)

type upcomingEntry struct {
	found []metadata.Found
	at    time.Time
}

var upcomingCache = struct {
	sync.Mutex
	byQuery map[string]upcomingEntry
	byID    map[string]metadata.Found // what searches have turned up, for adding without asking TMDB again
}{byQuery: map[string]upcomingEntry{}, byID: map[string]metadata.Found{}}

func upcomingKey(kind string, tmdb int64) string { return kind + ":" + strconv.FormatInt(tmdb, 10) }

var trailingYear = regexp.MustCompile(`^(.*\S)\s+\(?((?:19|20)\d\d)\)?$`)

// splitYear takes a year off the end of what was typed ("animol 2026"):
// TMDB matches titles, and the year isn't part of one.
func splitYear(q string) (string, int) {
	q = strings.Join(strings.Fields(q), " ")
	if m := trailingYear.FindStringSubmatch(q); m != nil {
		y, _ := strconv.Atoi(m[2])
		return m[1], y
	}
	return q, 0
}

// tmdbSearch is TMDB's answer for some text, kept for a few hours.
func (s *Server) tmdbSearch(ctx context.Context, raw string) ([]metadata.Found, error) {
	q, year := splitYear(raw)
	if len([]rune(q)) < 2 {
		return nil, nil
	}
	key := strings.ToLower(q) + "|" + strconv.Itoa(year)
	c := &upcomingCache
	c.Lock()
	e, hit := c.byQuery[key]
	c.Unlock()
	if hit && time.Since(e.at) < upcomingTTL {
		return e.found, nil
	}
	ctx, cancel := context.WithTimeout(ctx, upcomingTimeout)
	defer cancel()
	found, err := searchTMDB(s, ctx, q)
	if err != nil {
		return nil, err
	}
	// Nothing to show for a title with neither a poster nor a date.
	kept := found[:0]
	for _, f := range found {
		if f.Poster != "" || f.ReleaseDate != "" {
			kept = append(kept, f)
		}
	}
	found = kept
	if year > 0 {
		// The year typed puts that year's titles first (a year either side
		// counts: release dates differ by country).
		near := func(f metadata.Found) bool { return f.Year >= year-1 && f.Year <= year+1 }
		sort.SliceStable(found, func(a, b int) bool { return near(found[a]) && !near(found[b]) })
	}
	c.Lock()
	if len(c.byQuery) > 2000 {
		c.byQuery = map[string]upcomingEntry{}
	}
	if len(c.byID) > 20000 {
		c.byID = map[string]metadata.Found{}
	}
	c.byQuery[key] = upcomingEntry{found, time.Now()}
	for _, f := range found {
		c.byID[upcomingKey(f.Kind, f.TMDB)] = f
	}
	c.Unlock()
	return found, nil
}

// inLibrary maps the given TMDB titles to a copy this user can see.
func (s *Server) inLibrary(ctx context.Context, u auth.User, tmdbIDs []int64) map[string]int64 {
	have := map[string]int64{}
	if len(tmdbIDs) == 0 {
		return have
	}
	rows, err := s.db.R.QueryContext(ctx, `SELECT i.id, i.kind, i.tmdb_id FROM items i`+aclJoin(u, "i")+
		` WHERE i.tmdb_id IN (`+idList(tmdbIDs)+`) AND i.kind IN ('movie', 'show') ORDER BY i.id DESC`)
	if err != nil {
		log.Printf("upcoming: %v", err)
		return have
	}
	defer rows.Close()
	for rows.Next() {
		var id, t int64
		var k string
		if rows.Scan(&id, &k, &t) == nil {
			have[upcomingKey(k, t)] = id // the oldest copy wins
		}
	}
	return have
}

func (s *Server) wantedKeys(ctx context.Context, uid int64) map[string]bool {
	keys := map[string]bool{}
	rows, err := s.db.R.QueryContext(ctx, `SELECT kind, tmdb_id FROM wanted WHERE user_id = ?`, uid)
	if err != nil {
		return keys
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		var t int64
		if rows.Scan(&k, &t) == nil {
			keys[upcomingKey(k, t)] = true
		}
	}
	return keys
}

// handleUpcoming answers GET /api/search/upcoming?q=: titles matching the
// text that aren't in the user's libraries. Any trouble reaching TMDB is an
// empty list, not an error: the library's own results are the search.
func (s *Server) handleUpcoming(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	items := []Upcoming{}
	raw := r.URL.Query().Get("q")
	// A kids profile sees only what's in its own libraries.
	if u.MaxAge == nil && !u.Kids {
		found, err := s.tmdbSearch(r.Context(), raw)
		if err != nil && r.Context().Err() == nil && err != errNoTMDB {
			log.Printf("upcoming: %q: %v", raw, err)
		}
		var ids []int64
		for _, f := range found {
			ids = append(ids, f.TMDB)
		}
		have := s.inLibrary(r.Context(), u, ids)
		wanted := s.wantedKeys(r.Context(), u.ID)
		for _, f := range found {
			k := upcomingKey(f.Kind, f.TMDB)
			if _, ok := have[k]; ok {
				continue
			}
			items = append(items, Upcoming{Found: f, Wanted: wanted[k]})
			if len(items) == maxUpcoming {
				break
			}
		}
	}
	writeJSON(w, map[string]any{"items": items})
}

// handleWanted puts a title that isn't in the library on the user's
// watchlist ({"kind", "tmdbId", "on": true}) or takes it off again. A title
// that has turned up in the meantime goes on the ordinary watchlist, and
// the answer carries its itemId.
func (s *Server) handleWanted(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Kind string `json:"kind"`
		TMDB int64  `json:"tmdbId"`
		On   bool   `json:"on"`
	}
	if err := readJSON(r, &body); err != nil || body.TMDB <= 0 || (body.Kind != "movie" && body.Kind != "show") {
		writeErr(w, http.StatusBadRequest, "bad request")
		return
	}
	u := currentUser(r)
	ctx := r.Context()
	if !body.On {
		if _, err := s.db.W.ExecContext(ctx, `DELETE FROM wanted WHERE user_id = ? AND kind = ? AND tmdb_id = ?`, u.ID, body.Kind, body.TMDB); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, map[string]any{"ok": true})
		return
	}
	if u.MaxAge != nil || u.Kids {
		writeErr(w, http.StatusForbidden, "Not available on this profile")
		return
	}
	key := upcomingKey(body.Kind, body.TMDB)
	if id, ok := s.inLibrary(ctx, u, []int64{body.TMDB})[key]; ok {
		_, err := s.db.W.ExecContext(ctx, `INSERT INTO watchlist(user_id, item_id, added_at) VALUES(?, ?, ?)
			ON CONFLICT(user_id, item_id) DO NOTHING`, u.ID, id, db.Now())
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.forgetHome(u.ID)
		writeJSON(w, map[string]any{"ok": true, "itemId": id})
		return
	}
	upcomingCache.Lock()
	f, known := upcomingCache.byID[key]
	upcomingCache.Unlock()
	checked := int64(0)
	if !known {
		fctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		got, err := findTMDB(s, fctx, body.Kind, body.TMDB)
		cancel()
		if err != nil || got == nil {
			writeErr(w, http.StatusBadGateway, "Couldn't reach TMDB for this title. Try again in a moment")
			return
		}
		f, checked = *got, db.Now()
	}
	_, err := s.db.W.ExecContext(ctx, `INSERT INTO wanted(user_id, kind, tmdb_id, title, year, release_date, poster, overview, added_at, checked_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT(user_id, kind, tmdb_id) DO NOTHING`,
		u.ID, body.Kind, body.TMDB, f.Title, f.Year, f.ReleaseDate, f.Poster, f.Overview, db.Now(), checked)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

// wantedList is what the user is waiting for: titles with a date first,
// soonest first, then the unannounced ones.
func (s *Server) wantedList(ctx context.Context, uid int64) []Upcoming {
	list := []Upcoming{}
	rows, err := s.db.R.QueryContext(ctx, `SELECT kind, tmdb_id, title, year, release_date, poster, overview FROM wanted
		WHERE user_id = ? ORDER BY release_date = '', release_date, title`, uid)
	if err != nil {
		log.Printf("upcoming: %v", err)
		return list
	}
	defer rows.Close()
	for rows.Next() {
		u := Upcoming{Wanted: true}
		if rows.Scan(&u.Kind, &u.TMDB, &u.Title, &u.Year, &u.ReleaseDate, &u.Poster, &u.Overview) == nil {
			list = append(list, u)
		}
	}
	return list
}

// claimWanted moves what a user was waiting for onto their watchlist once
// it is in a library they can see, and returns how many titles arrived.
func (s *Server) claimWanted(ctx context.Context, u auth.User) int {
	var ids []int64
	rows, err := s.db.R.QueryContext(ctx, `SELECT tmdb_id FROM wanted WHERE user_id = ?`, u.ID)
	if err != nil {
		return 0
	}
	for rows.Next() {
		var t int64
		if rows.Scan(&t) == nil {
			ids = append(ids, t)
		}
	}
	rows.Close()
	if len(ids) == 0 {
		return 0
	}
	wanted := s.wantedKeys(ctx, u.ID)
	n := 0
	for key, item := range s.inLibrary(ctx, u, ids) {
		if !wanted[key] {
			continue // the film is wanted and a show has the same number, or the other way round
		}
		kind, tmdb, _ := strings.Cut(key, ":")
		tx, err := s.db.W.BeginTx(ctx, nil)
		if err != nil {
			log.Printf("upcoming: %v", err)
			return n
		}
		_, err = tx.Exec(`INSERT INTO watchlist(user_id, item_id, added_at) VALUES(?, ?, ?)
			ON CONFLICT(user_id, item_id) DO NOTHING`, u.ID, item, db.Now())
		if err == nil {
			_, err = tx.Exec(`DELETE FROM wanted WHERE user_id = ? AND kind = ? AND tmdb_id = ?`, u.ID, kind, tmdb)
		}
		if err != nil {
			tx.Rollback()
			log.Printf("upcoming: %v", err)
			continue
		}
		if tx.Commit() == nil {
			n++
		}
	}
	if n > 0 {
		log.Printf("upcoming: %d title(s) %s was waiting for arrived and went on the watchlist", n, u.Username)
		s.forgetHome(u.ID)
	}
	return n
}

// claimAllWanted does that for everyone who is waiting for something.
func (s *Server) claimAllWanted(ctx context.Context) {
	var users []int64
	rows, err := s.db.R.QueryContext(ctx, `SELECT DISTINCT user_id FROM wanted`)
	if err != nil {
		return
	}
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			users = append(users, id)
		}
	}
	rows.Close()
	for _, id := range users {
		if u, err := s.auth.ByID(ctx, id); err == nil {
			s.claimWanted(ctx, u)
		}
	}
}

// refreshWanted asks TMDB again, once a day, about waiting titles that
// aren't out yet: release dates get announced and moved.
func (s *Server) refreshWanted(ctx context.Context) {
	today := time.Now().Format("2006-01-02")
	rows, err := s.db.R.QueryContext(ctx, `SELECT DISTINCT kind, tmdb_id FROM wanted
		WHERE checked_at < ? AND (release_date = '' OR release_date >= ?) LIMIT 40`, db.Now()-86400, today)
	if err != nil {
		return
	}
	type title struct {
		kind string
		tmdb int64
	}
	var due []title
	for rows.Next() {
		var t title
		if rows.Scan(&t.kind, &t.tmdb) == nil {
			due = append(due, t)
		}
	}
	rows.Close()
	for _, t := range due {
		fctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		f, err := findTMDB(s, fctx, t.kind, t.tmdb)
		cancel()
		if err != nil || f == nil {
			// Not asked again until tomorrow either way.
			s.db.W.ExecContext(ctx, `UPDATE wanted SET checked_at = ? WHERE kind = ? AND tmdb_id = ?`, db.Now(), t.kind, t.tmdb)
			continue
		}
		s.db.W.ExecContext(ctx, `UPDATE wanted SET title = ?, year = ?, release_date = ?, poster = ?, overview = ?, checked_at = ?
			WHERE kind = ? AND tmdb_id = ?`, f.Title, f.Year, f.ReleaseDate, f.Poster, f.Overview, db.Now(), t.kind, t.tmdb)
	}
}

// watchWanted keeps an eye out for arrivals. Scans and matching happen in
// the background at their own pace, so this simply looks every few minutes;
// with nobody waiting for anything it is one empty query.
func (s *Server) watchWanted(ctx context.Context) {
	tick := time.NewTicker(5 * time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			s.claimAllWanted(ctx)
			s.refreshWanted(ctx)
		}
	}
}
