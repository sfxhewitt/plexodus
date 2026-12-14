package api

import (
	"database/sql"
	"fmt"
	"net/http"
	"sort"
)

// A show can be in the library more than once: in "TV" and "TV 4K", or split
// over several folders that each hold some of its seasons. Each folder is a
// show of its own in the database. People see one show, so search lists it
// once and its page offers every season and episode of every copy.
//
// Copies are shows matched to the same TMDB show. A show without a match
// stands alone.

// showCopies is every copy of a show the user may see, the fullest first
// (then the oldest), so each page of the show picks the same copy. It is just
// the show itself when there is no other.
func (s *Server) showCopies(r *http.Request, showID int64) []int64 {
	rows, err := s.db.R.QueryContext(r.Context(), `SELECT o.id FROM items i
		JOIN items o ON o.tmdb_id = i.tmdb_id AND o.kind = 'show'`+aclJoin(currentUser(r), "o")+`
		WHERE i.id = ?1 AND i.kind = 'show' AND i.tmdb_id > 0
		ORDER BY (SELECT COUNT(*) FROM items sn JOIN items e ON e.parent_id = sn.id WHERE sn.parent_id = o.id) DESC, o.id`, showID)
	if err != nil {
		return []int64{showID}
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	if len(ids) < 2 {
		return []int64{showID}
	}
	return ids
}

// copyRank orders cards by which copy they belong to, the fullest copy first.
func copyRank(copies []int64) map[int64]int {
	rank := make(map[int64]int, len(copies))
	for i, id := range copies {
		rank[id] = i
	}
	return rank
}

// copiesEpisodes is the episodes of one season across the copies, one per
// episode number: the fullest copy's, unless another copy's has been watched
// further (a finished copy over a started one, a started one over none). Episodes without a number are all kept.
func (s *Server) copiesEpisodes(r *http.Request, copies []int64, season int) []Card {
	eps, _ := s.cards(r, `WHERE i.kind = 'episode' AND i.parent_id IN (SELECT id FROM items
		WHERE parent_id IN (`+idList(copies)+`) AND kind = 'season' AND COALESCE(season_number, 0) = ?2)
		ORDER BY i.episode_number, i.id`, season)
	rank := copyRank(copies)
	sort.SliceStable(eps, func(a, b int) bool { return rank[eps[a].ShowID] < rank[eps[b].ShowID] })
	out := eps[:0:0]
	at := map[int]int{}
	for _, e := range eps {
		if e.EpisodeNumber == nil {
			out = append(out, e)
			continue
		}
		if i, dup := at[*e.EpisodeNumber]; dup {
			if seen(e) > seen(out[i]) {
				out[i] = e
			}
			continue
		}
		at[*e.EpisodeNumber] = len(out)
		out = append(out, e)
	}
	sort.SliceStable(out, func(a, b int) bool {
		x, y := out[a].EpisodeNumber, out[b].EpisodeNumber
		if x == nil || y == nil {
			return x != nil && y == nil
		}
		return *x < *y
	})
	return out
}

// copiesSeasons is the show's seasons across the copies, one per season
// number (the fullest copy's), specials last, each counting the episodes of
// every copy.
func (s *Server) copiesSeasons(r *http.Request, copies []int64) []Card {
	all, _ := s.cards(r, `WHERE i.kind = 'season' AND i.parent_id IN (`+idList(copies)+`) ORDER BY i.season_number, i.id`)
	rank := copyRank(copies)
	sort.SliceStable(all, func(a, b int) bool { return rank[all[a].ParentID] < rank[all[b].ParentID] })
	out := all[:0:0]
	seen := map[int]bool{}
	for _, c := range all {
		n := seasonNo(c)
		if seen[n] {
			continue
		}
		seen[n] = true
		eps := s.copiesEpisodes(r, copies, n)
		c.LeafCount, c.ViewedLeaves = len(eps), 0
		for _, e := range eps {
			if e.Watched {
				c.ViewedLeaves++
			}
		}
		out = append(out, c)
	}
	sort.SliceStable(out, func(a, b int) bool {
		x, y := seasonNo(out[a]), seasonNo(out[b])
		if (x == 0) != (y == 0) {
			return y == 0
		}
		return x < y
	})
	return out
}

func seasonNo(c Card) int {
	if c.SeasonNumber == nil {
		return 0
	}
	return *c.SeasonNumber
}

// copiesNextEpisode is nextEpisode across the copies: the first unwatched
// regular episode after the last watched one.
func (s *Server) copiesNextEpisode(r *http.Request, copies []int64, seasons []Card) *Card {
	var eps []Card
	for _, sn := range seasons {
		if n := seasonNo(sn); n > 0 {
			eps = append(eps, s.copiesEpisodes(r, copies, n)...)
		}
	}
	last := -1
	for i, e := range eps {
		if e.Watched {
			last = i
		}
	}
	for i := last + 1; i < len(eps); i++ {
		if !eps[i].Watched && eps[i].EpisodeNumber != nil {
			return &eps[i]
		}
	}
	return nil
}

// oneCardPerShow folds copies of one show into a single search card: the
// copy being watched, else the one with the most episodes. Its page covers
// the episodes of them all.
func oneCardPerShow(cards []Card) []Card {
	out := cards[:0:0]
	at := map[string]int{}
	for _, c := range cards {
		if c.Kind != "show" || c.tmdb <= 0 {
			out = append(out, c)
			continue
		}
		k := fmt.Sprintf("t|%d", c.tmdb)
		i, dup := at[k]
		if !dup {
			at[k] = len(out)
			out = append(out, c)
			continue
		}
		have, started := out[i], c.ViewedLeaves > 0
		if haveStarted := have.ViewedLeaves > 0; started != haveStarted {
			if started {
				out[i] = c
			}
		} else if c.LeafCount > have.LeafCount {
			out[i] = c
		}
	}
	return out
}

// copyOrder is an ORDER BY term putting col's shows in the copies' order.
func copyOrder(col string, copies []int64) string {
	s := "CASE " + col
	for i, id := range copies {
		s += fmt.Sprintf(" WHEN %d THEN %d", id, i)
	}
	return s + " ELSE 0 END"
}

// seen is how far an episode has been watched: 2 finished, 1 started, 0 not.
func seen(c Card) int {
	switch {
	case c.Watched:
		return 2
	case c.Position > 0:
		return 1
	}
	return 0
}

// copiesOf is the items a page of id stands for: every copy of a show, the
// same season of every copy, or just the item.
func (s *Server) copiesOf(r *http.Request, id int64) []int64 {
	var kind string
	var parent, season sql.NullInt64
	if s.db.R.QueryRowContext(r.Context(), `SELECT kind, parent_id, season_number FROM items WHERE id = ?`, id).Scan(&kind, &parent, &season) != nil {
		return []int64{id}
	}
	switch kind {
	case "show":
		return s.showCopies(r, id)
	case "season":
		if copies := s.showCopies(r, parent.Int64); len(copies) > 1 {
			ids, err := readInt64s(r.Context(), s.db.R, `SELECT id FROM items WHERE kind = 'season' AND parent_id IN (`+idList(copies)+`)
				AND COALESCE(season_number, 0) = ?`, season.Int64)
			if err == nil && len(ids) > 0 {
				return ids
			}
		}
	}
	return []int64{id}
}
