package api

import (
	"database/sql"
	"net/http"
	"strconv"
	"strings"
)

// CollectionCard is a collection as a grid tile: a TMDB franchise ("The
// Matrix Collection") or any collection from Plex, films or shows.
type CollectionCard struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Poster   string `json:"poster,omitempty"`
	Backdrop string `json:"backdrop,omitempty"`
	Count    int    `json:"count"`
	Watched  int    `json:"watched"`
	Source   string `json:"source"` // tmdb | plex
	Kind     string `json:"kind"`   // movie | show
	Summary  string `json:"summary,omitempty"`
	Group    string `json:"group"`
}

// collectionQuery picks which collections collectionRows lists.
type collectionQuery struct {
	id      int64  // just this one
	like    string // names matching this LIKE pattern
	minTMDB int    // franchises need this many films the viewer can see
}

// collectionRows lists collections the user can see something in: TMDB
// franchises with at least minTMDB films, and Plex collections with at
// least one title. A Plex collection that is the same franchise as a TMDB
// one (Plex makes those itself) replaces it.
//
// It counts from indexes, never the whole items table: the
// items_collection_films_v2 index for franchises (every lookup by collection_id
// says collection_id > 0 so SQLite can use that partial index) and
// collection_items for Plex. Without that the artwork fallback scanned all
// ~770k items once per collection, and on Daniel's library the Collections
// tab never finished.
func (s *Server) collectionRows(r *http.Request, cq collectionQuery) ([]CollectionCard, error) {
	u := currentUser(r)
	args := []any{u.ID, cq.minTMDB}
	films, plexOnly, names := "", "", ""
	if cq.id > 0 {
		args = append(args, cq.id)
		n := strconv.Itoa(len(args))
		films = " AND i.collection_id = ?" + n
		plexOnly = " AND ci.collection_id = ?" + n
	}
	if cq.like != "" {
		args = append(args, cq.like)
		names = " WHERE c.name LIKE ?" + strconv.Itoa(len(args)) + " ESCAPE '\\'"
	}
	// The same film in two libraries (Movies and Movies 4K) counts once,
	// and as watched when either copy is.
	key := titleKey("i")
	count := `COUNT(DISTINCT ` + key + `)`
	watched := `COUNT(DISTINCT CASE WHEN EXISTS (SELECT 1 FROM watch_state w WHERE w.user_id = ?1 AND w.item_id = i.id AND w.watched = 1) THEN ` + key + ` END)`
	rows, err := s.db.R.QueryContext(r.Context(), `SELECT c.id, c.name, c.source, c.kind, COALESCE(c.summary, ''),
		COALESCE(c.poster, CASE WHEN c.source = 'plex'
			THEN (SELECT i2.poster FROM collection_items ci2 JOIN items i2 ON i2.id = ci2.item_id WHERE ci2.collection_id = c.id AND i2.poster IS NOT NULL ORDER BY ci2.position LIMIT 1)
			ELSE (SELECT i2.poster FROM items i2 WHERE i2.collection_id = c.id AND i2.collection_id > 0 AND i2.poster IS NOT NULL ORDER BY i2.year LIMIT 1) END, ''),
		COALESCE(c.backdrop, CASE WHEN c.source = 'plex'
			THEN (SELECT i2.backdrop FROM collection_items ci2 JOIN items i2 ON i2.id = ci2.item_id WHERE ci2.collection_id = c.id AND i2.backdrop IS NOT NULL ORDER BY ci2.position LIMIT 1)
			ELSE (SELECT i2.backdrop FROM items i2 WHERE i2.collection_id = c.id AND i2.collection_id > 0 AND i2.backdrop IS NOT NULL ORDER BY i2.year LIMIT 1) END, ''),
		f.n, f.watched
		FROM (SELECT i.collection_id AS cid, `+count+` AS n, `+watched+` AS watched
			FROM items i`+aclJoin(u, "i")+`
			WHERE i.collection_id > 0 AND i.kind = 'movie'`+kidsCond(u, "i")+films+`
			GROUP BY i.collection_id HAVING `+count+` >= ?2
		UNION ALL
		SELECT ci.collection_id, `+count+`, `+watched+`
			FROM collection_items ci JOIN items i ON i.id = ci.item_id`+aclJoin(u, "i")+`
			WHERE 1`+kidsCond(u, "i")+plexOnly+`
			GROUP BY ci.collection_id) f
		JOIN collections c ON c.id = f.cid`+names+`
		ORDER BY c.sort_name`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CollectionCard{}
	for rows.Next() {
		var c CollectionCard
		if err := rows.Scan(&c.ID, &c.Name, &c.Source, &c.Kind, &c.Summary, &c.Poster, &c.Backdrop, &c.Count, &c.Watched); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return groupCollections(out), nil
}

// handleCollections lists every collection the user can see something in,
// sorted into groups (see collectionGroups); ?q= filters by name.
func (s *Server) handleCollections(w http.ResponseWriter, r *http.Request) {
	cq := collectionQuery{minTMDB: 2}
	if q := strings.TrimSpace(r.URL.Query().Get("q")); q != "" {
		cq.like = likePattern(q)
	}
	cs, err := s.collectionRows(r, cq)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	var pending int
	s.db.R.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM items WHERE kind = 'movie' AND tmdb_id > 0 AND collection_id IS NULL`).Scan(&pending)
	if cq.like != "" {
		writeJSON(w, map[string]any{"collections": cs, "pending": pending})
		return
	}
	// Each collection once, inside its group: on a big library the list is
	// thousands long, and the TV's WebView parses all of it.
	writeJSON(w, map[string]any{"groups": collectionShelves(cs), "count": len(cs), "pending": pending})
}

// handleCollection is one collection: franchises in release order, other
// Plex collections in the order Plex keeps them.
func (s *Server) handleCollection(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		writeErr(w, 400, "bad id")
		return
	}
	cs, err := s.collectionRows(r, collectionQuery{id: id, minTMDB: 1})
	if err != nil || len(cs) == 0 {
		writeErr(w, 404, "not found")
		return
	}
	c := cs[0]
	var items []Card
	switch {
	case c.Source != "plex":
		items, err = s.cards(r, `WHERE i.collection_id = ?2 AND i.collection_id > 0 AND i.kind = 'movie' ORDER BY i.release_date IS NULL, i.release_date, i.year, i.sort_title`, id)
	case c.Group == groupFranchises:
		items, err = s.cards(r, `JOIN collection_items ci ON ci.item_id = i.id AND ci.collection_id = ?2 ORDER BY i.release_date IS NULL, i.release_date, i.year, ci.position`, id)
	default:
		items, err = s.cards(r, `JOIN collection_items ci ON ci.item_id = i.id AND ci.collection_id = ?2 ORDER BY ci.position`, id)
	}
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, map[string]any{"collection": c, "items": s.onePerTitle(r, items, 0)})
}

// itemCollection is the franchise a film is in, when it has another film
// the user can see.
func (s *Server) itemCollection(r *http.Request, itemID int64) *CollectionCard {
	var cid sql.NullInt64
	s.db.R.QueryRowContext(r.Context(), `SELECT collection_id FROM items WHERE id = ?`, itemID).Scan(&cid)
	if !cid.Valid || cid.Int64 <= 0 {
		return nil
	}
	cs, err := s.collectionRows(r, collectionQuery{id: cid.Int64, minTMDB: 2})
	if err != nil || len(cs) == 0 {
		return nil
	}
	return &cs[0]
}

// handleWatchlistAll is the user's whole watchlist, newest first, watched
// titles included (the Home row shows only unwatched ones). "removed" is
// what left it lately and why, for answering "where has this film gone?".
func (s *Server) handleWatchlistAll(w http.ResponseWriter, r *http.Request) {
	// Anything they were waiting for that has arrived is on the list by now.
	s.claimWanted(r.Context(), currentUser(r))
	cards, err := s.cards(r, `JOIN watchlist wl2 ON wl2.item_id = i.id AND wl2.user_id = ?1 ORDER BY COALESCE(w.watched, 0), wl2.added_at DESC`)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, map[string]any{"items": cards, "wanted": s.wantedList(r.Context(), currentUser(r).ID),
		"removed": s.db.WatchlistRemovals(r.Context(), currentUser(r).ID, 50)})
}

// searchCollections finds collections by name ("bond", "lord of the rings").
func (s *Server) searchCollections(r *http.Request, q string) []CollectionCard {
	q = strings.TrimSpace(q)
	if len([]rune(q)) < 2 {
		return []CollectionCard{}
	}
	cs, err := s.collectionRows(r, collectionQuery{like: likePattern(q), minTMDB: 2})
	if err != nil {
		return []CollectionCard{}
	}
	if len(cs) > 20 {
		cs = cs[:20]
	}
	return cs
}

// likePattern matches names containing q, for LIKE ... ESCAPE '\'.
func likePattern(q string) string {
	return "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q) + "%"
}

// titleKey identifies a title across libraries: its TMDB id, else its name
// and year. The same film in Movies and Movies 4K has one key.
func titleKey(a string) string {
	return `COALESCE(` + a + `.kind || ':' || NULLIF(` + a + `.tmdb_id, 0), ` + a + `.kind || ':' || lower(` + a + `.title) || '|' || COALESCE(` + a + `.year, 0))`
}

// onePerTitle keeps one card per title, in the list's order, when a film is
// in more than one library. It keeps prefer if that is one of the copies,
// else the copy you're part-way through, else one you've watched, else the
// first; the kept card counts as watched when any copy is.
func (s *Server) onePerTitle(r *http.Request, cards []Card, prefer int64) []Card {
	if len(cards) < 2 {
		return cards
	}
	ids := make([]int64, len(cards))
	for i, c := range cards {
		ids[i] = c.ID
	}
	rows, err := s.db.R.QueryContext(r.Context(), `SELECT i.id, `+titleKey("i")+` FROM items i WHERE i.id IN (`+idList(ids)+`)`)
	if err != nil {
		return cards
	}
	keys := map[int64]string{}
	for rows.Next() {
		var id int64
		var k string
		if rows.Scan(&id, &k) == nil {
			keys[id] = k
		}
	}
	rows.Close()
	rank := func(c Card) int {
		switch {
		case c.ID == prefer:
			return 3
		case c.Position > 0 && !c.Watched:
			return 2
		case c.Watched:
			return 1
		}
		return 0
	}
	at := map[string]int{} // key -> index in out
	out := make([]Card, 0, len(cards))
	for _, c := range cards {
		k, ok := keys[c.ID]
		if !ok {
			out = append(out, c)
			continue
		}
		j, seen := at[k]
		if !seen {
			at[k] = len(out)
			out = append(out, c)
			continue
		}
		watched := out[j].Watched || c.Watched
		if rank(c) > rank(out[j]) {
			out[j] = c
		}
		out[j].Watched = watched
	}
	return out
}
