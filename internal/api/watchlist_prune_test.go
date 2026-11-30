package api

import (
	"context"
	"testing"

	"github.com/sfxhewitt/plexodus/internal/db"
)

// Watched titles leave the watchlist by themselves; a finished show still
// comes back in Up Next when a new episode arrives.
func TestWatchlistLosesWatchedTitles(t *testing.T) {
	s, u := testServer(t)
	ctx := context.Background()
	now := db.Now()
	day := int64(86400)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := s.db.W.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO items(id, library_id, kind, guid, title, sort_title, added_at, updated_at) VALUES (100, 1, 'show', 's', 'Show', 'show', 0, 0)`)
	exec(`INSERT INTO items(id, library_id, kind, guid, title, sort_title, parent_id, season_number, added_at, updated_at) VALUES
		(101, 1, 'season', 'x1', 'Season 1', 's', 100, 1, 0, 0), (109, 1, 'season', 'x0', 'Specials', 's', 100, 0, 0, 0)`)
	exec(`INSERT INTO items(id, library_id, kind, guid, title, sort_title, parent_id, season_number, episode_number, added_at, updated_at) VALUES
		(102, 1, 'episode', 'e1', 'Ep', 'ep', 101, 1, 1, ?1, 0), (103, 1, 'episode', 'e2', 'Ep', 'ep', 101, 1, 2, ?1, 0),
		(110, 1, 'episode', 'e0', 'Special', 'ep', 109, 0, 1, ?1, 0)`, now-400*day)
	list := func() map[int64]bool {
		t.Helper()
		rows, err := s.db.R.Query(`SELECT item_id FROM watchlist WHERE user_id = ?`, u.ID)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		got := map[int64]bool{}
		for rows.Next() {
			var id int64
			rows.Scan(&id)
			got[id] = true
		}
		return got
	}
	add := func(id int64) {
		t.Helper()
		if c := call(t, s, u, s.handleWatchlist, "POST", "/x", `{"on":true}`, map[string]string{"id": itoa(id)}, nil); c != 200 {
			t.Fatalf("watchlist %d: %d", id, c)
		}
	}
	progress := func(id int64, pos float64) {
		t.Helper()
		if c := call(t, s, u, s.handleProgress, "POST", "/x", `{"position":`+itoa(int64(pos))+`,"duration":1000}`, map[string]string{"id": itoa(id)}, nil); c != 200 {
			t.Fatalf("progress %d: %d", id, c)
		}
	}

	// Akira was watched last month; adding it now is a rewatch, so it stays.
	exec(`INSERT INTO watch_state(user_id, item_id, position, duration, watched, updated_at) VALUES (?, 20, 0, 1000, 1, ?)`, u.ID, now-30*day)
	exec(`INSERT INTO watchlist(user_id, item_id, added_at) VALUES (?, 20, ?)`, u.ID, now-day)
	add(10)
	add(100)

	// Half a film, one of two episodes: nothing leaves.
	progress(10, 500)
	progress(102, 950)
	if got := list(); !got[10] || !got[100] || !got[20] {
		t.Fatalf("after partial watching: %v", got)
	}
	// The film finished: it leaves. The show and the rewatch stay.
	progress(10, 950)
	if got := list(); got[10] || !got[100] || !got[20] {
		t.Fatalf("after the film: %v", got)
	}
	// The last episode (the unwatched special doesn't count): the show leaves.
	progress(103, 950)
	if got := list(); got[100] || !got[20] {
		t.Fatalf("after the last episode: %v", got)
	}
	// Mark as watched does the same.
	add(100)
	exec(`DELETE FROM watch_state WHERE item_id = 103`)
	if c := call(t, s, u, s.handleWatched, "POST", "/x", `{"watched":true}`, map[string]string{"id": "100"}, nil); c != 200 {
		t.Fatal(c)
	}
	if got := list(); got[100] {
		t.Fatalf("after Mark as watched: %v", got)
	}
	// The one-off clean-up takes the old rewatch too.
	if _, err := s.db.PruneWatchlist(ctx, 0, true); err != nil {
		t.Fatal(err)
	}
	if got := list(); len(got) != 0 {
		t.Fatalf("after the clean-up: %v", got)
	}
	if !s.db.Watched(ctx, u.ID, 100) || !s.db.Watched(ctx, u.ID, 10) {
		t.Fatal("Watched should be true for the finished film and show")
	}

	// A new season arrives: off the watchlist, but back in Up Next.
	exec(`UPDATE watch_state SET updated_at = ? WHERE user_id = ?`, now-500*day, u.ID)
	exec(`INSERT INTO items(id, library_id, kind, guid, title, sort_title, parent_id, season_number, added_at, updated_at) VALUES (104, 1, 'season', 'x2', 'Season 2', 's', 100, 2, 0, 0)`)
	exec(`INSERT INTO items(id, library_id, kind, guid, title, sort_title, parent_id, season_number, episode_number, added_at, updated_at) VALUES
		(105, 1, 'episode', 'e3', 'Ep', 'ep', 104, 2, 1, ?, 0)`, now-day)
	if s.db.Watched(ctx, u.ID, 100) {
		t.Fatal("a show with a new episode isn't finished")
	}
	var h struct {
		Rows []Row `json:"rows"`
	}
	call(t, s, u, s.handleHome, "GET", "/api/home", "", nil, &h)
	if len(h.Rows) == 0 || h.Rows[0].Title != "Up Next" || len(h.Rows[0].Items) != 1 || h.Rows[0].Items[0].ID != 105 {
		t.Fatalf("Up Next should offer the new episode: %+v", h.Rows)
	}
}
