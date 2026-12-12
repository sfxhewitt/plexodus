package api

import (
	"context"
	"testing"

	"github.com/sfxhewitt/plexodus/internal/metadata"
)

func TestSplitYear(t *testing.T) {
	for in, want := range map[string]struct {
		q string
		y int
	}{
		"animol 2026":         {"animol", 2026},
		"Home  Sweet Home":    {"Home Sweet Home", 0},
		"blade runner (2049)": {"blade runner", 2049},
		"2012":                {"2012", 0},
		"1917 2019":           {"1917", 2019},
	} {
		if q, y := splitYear(in); q != want.q || y != want.y {
			t.Errorf("%q: got %q %d", in, q, y)
		}
	}
}

func TestUpcoming(t *testing.T) {
	s, admin := testServer(t)
	if _, err := s.db.W.Exec(`UPDATE items SET tmdb_id = 949 WHERE id = 10`); err != nil {
		t.Fatal(err)
	}
	calls, finds := 0, 0
	oldS, oldF := searchTMDB, findTMDB
	t.Cleanup(func() { searchTMDB, findTMDB = oldS, oldF })
	searchTMDB = func(_ *Server, _ context.Context, q string) ([]metadata.Found, error) {
		calls++
		if q != "home" {
			t.Errorf("TMDB asked for %q", q)
		}
		return []metadata.Found{
			{TMDB: 949, Kind: "movie", Title: "Heat", Year: 1995, ReleaseDate: "1995-12-15", Poster: "/h.jpg"},
			{TMDB: 5000, Kind: "movie", Title: "Home Sweet Home", Year: 2027, ReleaseDate: "2027-03-05", Poster: "/hsh.jpg"},
			{TMDB: 949, Kind: "show", Title: "Home", Year: 2020, ReleaseDate: "2020-01-01", Poster: "/s.jpg"},
			{TMDB: 5001, Kind: "movie", Title: "Home Old", Year: 2025, ReleaseDate: "2025-01-01", Poster: "/o.jpg"},
			{TMDB: 5002, Kind: "movie", Title: "Nothing to show"},
		}, nil
	}
	findTMDB = func(_ *Server, _ context.Context, kind string, id int64) (*metadata.Found, error) {
		finds++
		return &metadata.Found{TMDB: id, Kind: kind, Title: "Animol", Year: 2026, ReleaseDate: "2026-12-25"}, nil
	}
	search := func() []Upcoming {
		var out struct{ Items []Upcoming }
		if code := call(t, s, admin, s.handleUpcoming, "GET", "/api/search/upcoming?q=home+2027", "", nil, &out); code != 200 {
			t.Fatal(code)
		}
		return out.Items
	}
	// What the library has is left out (the show with the film's number is
	// not the film); the year typed puts that year first.
	got := search()
	if len(got) != 3 || got[0].TMDB != 5000 || got[0].Wanted || got[1].Kind != "show" || got[2].TMDB != 5001 {
		t.Fatalf("upcoming: %+v", got)
	}

	want := func(body string) map[string]any {
		out := map[string]any{}
		if code := call(t, s, admin, s.handleWanted, "POST", "/api/wanted", body, nil, &out); code != 200 {
			t.Fatal(code)
		}
		return out
	}
	want(`{"kind": "movie", "tmdbId": 5000, "on": true}`)
	want(`{"kind": "movie", "tmdbId": 6000, "on": true}`) // never searched for: TMDB is asked
	if finds != 1 {
		t.Fatalf("TMDB asked %d times for details, want 1", finds)
	}
	if got = search(); !got[0].Wanted || calls != 1 {
		t.Fatalf("wanted flag %v, TMDB searched %d times (want 1, cached)", got[0].Wanted, calls)
	}
	// Already in the library: straight onto the ordinary watchlist.
	if out := want(`{"kind": "movie", "tmdbId": 949, "on": true}`); out["itemId"] != float64(10) {
		t.Fatalf("in the library: %+v", out)
	}

	var wl struct {
		Items  []Card
		Wanted []Upcoming
	}
	list := func() {
		wl.Items, wl.Wanted = nil, nil
		call(t, s, admin, s.handleWatchlistAll, "GET", "/api/watchlist", "", nil, &wl)
	}
	list()
	if len(wl.Items) != 1 || len(wl.Wanted) != 2 || wl.Wanted[0].Title != "Animol" || wl.Wanted[1].Title != "Home Sweet Home" {
		t.Fatalf("watchlist: %+v", wl)
	}

	// The film arrives in a library the user can't see: nothing happens.
	// Then in one they can: it becomes an ordinary watchlist entry.
	friend, _ := s.auth.CreateUser(context.Background(), "friend", "password123", false)
	s.auth.SetAccess(context.Background(), friend.ID, false, []int64{1})
	friend, _ = s.auth.ByID(context.Background(), friend.ID)
	call(t, s, friend, s.handleWanted, "POST", "/api/wanted", `{"kind": "movie", "tmdbId": 5000, "on": true}`, nil, nil)
	s.db.W.Exec(`INSERT INTO items(id, library_id, kind, guid, title, sort_title, tmdb_id, added_at, updated_at)
		VALUES (30, 2, 'movie', 'm30', 'Home Sweet Home', 'home sweet home', 5000, 1, 1)`)
	s.claimAllWanted(context.Background())
	var n int
	s.db.R.QueryRow(`SELECT COUNT(*) FROM wanted WHERE user_id = ?`, friend.ID).Scan(&n)
	if n != 1 {
		t.Fatal("a title in a library the friend can't see was claimed")
	}
	list()
	if len(wl.Items) != 2 || len(wl.Wanted) != 1 || wl.Wanted[0].TMDB != 6000 {
		t.Fatalf("after arrival: %+v", wl)
	}
	if got = search(); len(got) != 2 || got[0].Kind != "show" {
		t.Fatalf("an arrived title still listed as upcoming: %+v", got)
	}

	// Taking one off again.
	want(`{"kind": "movie", "tmdbId": 6000, "on": false}`)
	if list(); len(wl.Wanted) != 0 {
		t.Fatalf("still wanted: %+v", wl.Wanted)
	}

	// A kids profile gets nothing from outside its libraries.
	age := 7
	kid := admin
	kid.MaxAge = &age
	var out struct{ Items []Upcoming }
	call(t, s, kid, s.handleUpcoming, "GET", "/api/search/upcoming?q=home", "", nil, &out)
	if len(out.Items) != 0 {
		t.Fatalf("kids: %+v", out.Items)
	}

	// The index is what finds library copies.
	var plan string
	rows, _ := s.db.R.Query(`EXPLAIN QUERY PLAN SELECT i.id FROM items i WHERE i.tmdb_id IN (1, 2) AND i.kind IN ('movie', 'show')`)
	for rows.Next() {
		var a, b, c int
		var d string
		rows.Scan(&a, &b, &c, &d)
		plan += d
	}
	rows.Close()
	if !contains(plan, "items_tmdb") {
		t.Fatalf("library look-up doesn't use the index: %s", plan)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
