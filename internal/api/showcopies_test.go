package api

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/sfxhewitt/plexodus/internal/db"
)

// A show kept in three folders (three shows in the database, all matched to
// one TMDB show) is one search card, and its page has every copy's seasons
// and episodes, each episode once.
func TestShowCopiesAreOneShow(t *testing.T) {
	s, u := testServer(t)
	now := db.Now()
	if _, err := s.db.W.Exec(`INSERT INTO items(id, library_id, kind, guid, title, sort_title, year, tmdb_id, parent_id, season_number, episode_number, added_at, updated_at) VALUES
		(100, 1, 'show', 's100', 'Barney Miller', 'barney miller', 1975, 2071, NULL, NULL, NULL, ?1, ?1),
		(101, 1, 'season', 'x101', 'Season 1', 's', 0, NULL, 100, 1, NULL, ?1, ?1),
		(102, 1, 'episode', 'e102', 'Ramon', 'e', 0, NULL, 101, 1, 1, ?1, ?1),
		(103, 1, 'episode', 'e103', 'Experience', 'e', 0, NULL, 101, 1, 2, ?1, ?1),
		(200, 2, 'show', 's200', 'Barney Miller', 'barney miller', 1975, 2071, NULL, NULL, NULL, ?1, ?1),
		(201, 2, 'season', 'x201', 'Season 1', 's', 0, NULL, 200, 1, NULL, ?1, ?1),
		(202, 2, 'episode', 'e202', 'Experience', 'e', 0, NULL, 201, 1, 2, ?1, ?1),
		(203, 2, 'episode', 'e203', 'Snow Job', 'e', 0, NULL, 201, 1, 3, ?1, ?1),
		(204, 2, 'season', 'x204', 'Season 2', 's', 0, NULL, 200, 2, NULL, ?1, ?1),
		(205, 2, 'episode', 'e205', 'Doomsday', 'e', 0, NULL, 204, 2, 1, ?1, ?1),
		(300, 1, 'show', 's300', 'Barney Miller', 'barney miller', 1975, 2071, NULL, NULL, NULL, ?1, ?1),
		(301, 1, 'season', 'x301', 'Season 3', 's', 0, NULL, 300, 3, NULL, ?1, ?1),
		(302, 1, 'episode', 'e302', 'Evacuation', 'e', 0, NULL, 301, 3, 1, ?1, ?1),
		(400, 1, 'show', 's400', 'Barney', 'barney', 1992, 999, NULL, NULL, NULL, ?1, ?1),
		(401, 1, 'season', 'x401', 'Season 1', 's', 0, NULL, 400, 1, NULL, ?1, ?1),
		(402, 1, 'episode', 'e402', 'Hello', 'e', 0, NULL, 401, 1, 1, ?1, ?1)`, now); err != nil {
		t.Fatal(err)
	}
	var res searchResult
	call(t, s, u, s.handleSearch, "GET", "/api/search?q=Barney+miller", "", nil, &res)
	if len(res.Shows) != 1 || res.Shows[0].ID != 200 {
		t.Fatalf("search shows = %+v, want the one fullest copy (200)", ids(res.Shows))
	}
	call(t, s, u, s.handleSearch, "GET", "/api/search?q=Barney", "", nil, &res)
	if got := ids(res.Shows); got != "200,400" && got != "400,200" {
		t.Errorf("search for Barney = %s, want Barney Miller once and Barney", got)
	}

	// Whichever copy is opened, the page is the whole show.
	for _, id := range []int64{100, 200, 300} {
		var d Detail
		call(t, s, u, s.handleItem, "GET", "/", "", map[string]string{"id": fmt.Sprint(id)}, &d)
		if got := ids(d.Children); got != "201,204,301" {
			t.Errorf("show %d seasons = %s", id, got)
		}
		if d.LeafCount != 5 || d.Children[0].LeafCount != 3 {
			t.Errorf("show %d: %d episodes, season 1 has %d; want 5 and 3", id, d.LeafCount, d.Children[0].LeafCount)
		}
		if d.OnDeck == nil || d.OnDeck.ID != 102 {
			t.Errorf("show %d starts at %+v, want episode 102", id, d.OnDeck)
		}
	}
	// Season 1 from either copy: episode 2 once (the fullest copy's).
	for _, id := range []int64{101, 201} {
		var d Detail
		call(t, s, u, s.handleItem, "GET", "/", "", map[string]string{"id": fmt.Sprint(id)}, &d)
		if got := ids(d.Children); got != "102,202,203" {
			t.Errorf("season %d episodes = %s", id, got)
		}
		if got := ids(d.Siblings); got != "201,204,301" {
			t.Errorf("season %d tabs = %s", id, got)
		}
	}
	// The player finds what's next from an episode's season.
	var ep Detail
	call(t, s, u, s.handleItem, "GET", "/", "", map[string]string{"id": "102"}, &ep)
	if got := ids(ep.Siblings); got != "102,202,203" {
		t.Errorf("episode's season = %s", got)
	}

	// A copy's episode that has been watched is the one kept, and the show
	// carries on from there.
	if _, err := s.db.W.Exec(`INSERT INTO watch_state(user_id, item_id, position, duration, watched, updated_at) VALUES
		(?1, 102, 0, 1500, 1, ?2), (?1, 103, 0, 1500, 1, ?2)`, u.ID, now); err != nil {
		t.Fatal(err)
	}
	var d Detail
	call(t, s, u, s.handleItem, "GET", "/", "", map[string]string{"id": "200"}, &d)
	if d.ViewedLeaves != 2 || d.OnDeck == nil || d.OnDeck.ID != 203 {
		t.Errorf("after two episodes: watched %d, next %+v; want 2 and episode 203", d.ViewedLeaves, d.OnDeck)
	}
	call(t, s, u, s.handleSearch, "GET", "/api/search?q=Barney+miller", "", nil, &res)
	if len(res.Shows) != 1 || res.Shows[0].ID != 100 {
		t.Errorf("search keeps the copy being watched: %s", ids(res.Shows))
	}

	// Episode 3 half watched in the fullest copy, then finished in another:
	// finished wins. (Copy 300 gets a third episode of season 1 for this.)
	if _, err := s.db.W.Exec(`INSERT INTO items(id, library_id, kind, guid, title, sort_title, parent_id, season_number, episode_number, added_at, updated_at) VALUES
		(303, 1, 'season', 'x303', 'Season 1', 's', 300, 1, NULL, ?1, ?1),
		(304, 1, 'episode', 'e304', 'Snow Job', 'e', 303, 1, 3, ?1, ?1)`, now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.W.Exec(`INSERT INTO watch_state(user_id, item_id, position, duration, watched, updated_at) VALUES
		(?1, 203, 600, 1500, 0, ?2), (?1, 304, 0, 1500, 1, ?2)`, u.ID, now); err != nil {
		t.Fatal(err)
	}
	call(t, s, u, s.handleItem, "GET", "/", "", map[string]string{"id": "200"}, &d)
	if d.ViewedLeaves != 3 || d.OnDeck == nil || d.OnDeck.ID != 205 {
		t.Errorf("after finishing episode 3 in another copy: watched %d, next %+v; want 3 and episode 205", d.ViewedLeaves, d.OnDeck)
	}

	// Mark unwatched then watched on the show reaches every copy.
	for _, w := range []string{"false", "true"} {
		call(t, s, u, s.handleWatched, "POST", "/", `{"watched":`+w+`}`, map[string]string{"id": "100"}, nil)
		d = Detail{}
		call(t, s, u, s.handleItem, "GET", "/", "", map[string]string{"id": "200"}, &d)
		if want := map[string]int{"false": 0, "true": 5}[w]; d.ViewedLeaves != want {
			t.Errorf("marked watched=%s: %d of %d watched, want %d", w, d.ViewedLeaves, d.LeafCount, want)
		}
	}
	// And on a season, that season of every copy.
	call(t, s, u, s.handleWatched, "POST", "/", `{"watched":false}`, map[string]string{"id": "101"}, nil)
	d = Detail{}
	call(t, s, u, s.handleItem, "GET", "/", "", map[string]string{"id": "200"}, &d)
	if d.ViewedLeaves != 2 || d.Children[0].ViewedLeaves != 0 {
		t.Errorf("season 1 unwatched: show has %d watched, season 1 %d; want 2 and 0", d.ViewedLeaves, d.Children[0].ViewedLeaves)
	}

	// The guide counts every copy's episodes.
	local := s.localEpisodes(context.Background(), []int64{200, 100, 300})
	if len(local) != 3 || local[1].id != 201 /* fullest first */ || len(local[1].episodes) != 3 || local[1].episodes[1] != 102 || local[3].id != 301 {
		t.Errorf("guide's library episodes = %+v", local)
	}
}

func ids(cs []Card) string {
	var out []string
	for _, c := range cs {
		out = append(out, fmt.Sprint(c.ID))
	}
	return strings.Join(out, ",")
}
