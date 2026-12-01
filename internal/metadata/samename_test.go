package metadata

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sfxhewitt/plexodus/internal/db"
)

// A stand-in TMDB with the three shows called "I'm a Celebrity... Get Me
// Out of Here!": the Australian one first, as TMDB's search can return it.
func fakeTMDB(t *testing.T) {
	t.Helper()
	type show struct {
		id      int64
		name    string
		country string
		seasons int
	}
	shows := []show{
		{61913, "I'm a Celebrity: Get Me Out of Here!", "AU", 13},
		{18650, "I'm a Celebrity...Get Me Out of Here!", "US", 2},
		{30901, "I'm a Celebrity...Get Me Out of Here!", "GB", 26},
		{1, "The Office", "US", 9},
		{2, "The Office", "GB", 2},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var out any = map[string]any{}
		switch {
		case r.URL.Path == "/search/tv":
			var res []map[string]any
			q := normName(r.URL.Query().Get("query"))
			for _, s := range shows {
				if normName(s.name) == q {
					res = append(res, map[string]any{"id": s.id, "name": s.name, "origin_country": []string{s.country}})
				}
			}
			out = map[string]any{"results": res}
		case strings.Contains(r.URL.Path, "/season/"):
			out = map[string]any{"name": "", "episodes": []any{}}
		default:
			for _, s := range shows {
				if r.URL.Path == "/tv/"+itoa(s.id) {
					var seasons []map[string]int
					for n := 1; n <= s.seasons; n++ {
						eps := 22
						if s.id == 2 {
							eps = 6
						}
						seasons = append(seasons, map[string]int{"season_number": n, "episode_count": eps})
					}
					out = map[string]any{"id": s.id, "name": s.name, "origin_country": []string{s.country}, "seasons": seasons}
				}
			}
		}
		json.NewEncoder(w).Encode(out)
	}))
	old := apiBase
	apiBase = srv.URL
	t.Cleanup(func() { apiBase = old; srv.Close() })
}

func itoa(n int64) string { b, _ := json.Marshal(n); return string(b) }

func testAgent(t *testing.T) *Agent {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.W.Close(); d.R.Close() })
	a := NewAgent(d, "key", NewArtCache(t.TempDir()))
	a.Country = "GB"
	return a
}

// addShow makes a show with one season holding episodes 1..last.
func addShow(t *testing.T, a *Agent, lib, title string, season, last int, tmdb int64) int64 {
	t.Helper()
	var libID int64
	if a.db.W.QueryRow(`SELECT id FROM libraries WHERE name = ?`, lib).Scan(&libID) != nil {
		res, err := a.db.W.Exec(`INSERT INTO libraries(name, kind, paths, created_at) VALUES (?, 'shows', '[]', 0)`, lib)
		if err != nil {
			t.Fatal(err)
		}
		libID, _ = res.LastInsertId()
	}
	ins := func(kind string, parent any, seasonNo, ep any, state string, tm any) int64 {
		res, err := a.db.W.Exec(`INSERT INTO items(library_id, kind, guid, parent_id, title, sort_title, season_number, episode_number,
			meta_state, tmdb_id, added_at, updated_at) VALUES (?, ?, hex(randomblob(8)), ?, ?, ?, ?, ?, ?, ?, 0, 0)`,
			libID, kind, parent, title, title, seasonNo, ep, state, tm)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := res.LastInsertId()
		return id
	}
	state, tm := "pending", any(nil)
	if tmdb != 0 {
		state, tm = "matched", tmdb
	}
	show := ins("show", nil, nil, nil, state, tm)
	se := ins("season", show, season, nil, state, nil)
	for e := 1; e <= last; e++ {
		ins("episode", se, season, e, state, nil)
	}
	return show
}

func tmdbOf(t *testing.T, a *Agent, id int64) int64 {
	t.Helper()
	var n int64
	if err := a.db.W.QueryRow(`SELECT COALESCE(tmdb_id, 0) FROM items WHERE id = ?`, id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestSplitCountryTag(t *testing.T) {
	for in, want := range map[string][2]string{
		"The Office (US)":   {"The Office", "US"},
		"Shameless (uk)":    {"Shameless", "GB"},
		"The Office":        {"The Office", ""},
		"(US)":              {"(US)", ""},
		"Law & Order (SVU)": {"Law & Order (SVU)", ""},
	} {
		if a, b := splitCountryTag(in); a != want[0] || b != want[1] {
			t.Errorf("%q: got %q %q", in, a, b)
		}
	}
}

func TestNewShowPicksTheRightSameNamedShow(t *testing.T) {
	fakeTMDB(t)
	a := testAgent(t)
	ctx := context.Background()
	// Series 25 exists only in the British show.
	celeb := addShow(t, a, "Lumen Recordings", "I'm a Celebrity Get Me Out of Here", 25, 20, 0)
	// A recording numbered in a way no show has: the country decides.
	odd := addShow(t, a, "Lumen Recordings", "I'm a Celebrity... Get Me Out of Here!", 2025, 3, 0)
	// Season 2 episode 20 is the American Office: the files win over the country.
	office := addShow(t, a, "TV", "The Office", 2, 20, 0)
	// Six episodes of season 1 fit both: the country decides.
	officeUK := addShow(t, a, "TV", "the office", 1, 6, 0)
	// The folder says which.
	officeUS := addShow(t, a, "TV", "The Office (US)", 1, 6, 0)
	a.pass(ctx)
	for name, c := range map[string][2]int64{
		"celebrity": {celeb, 30901}, "odd numbering": {odd, 30901}, "office by files": {office, 1},
		"office by country": {officeUK, 2}, "office by folder": {officeUS, 1},
	} {
		if got := tmdbOf(t, a, c[0]); got != c[1] {
			t.Errorf("%s: matched TMDB %d, want %d", name, got, c[1])
		}
	}
}

func TestRematchSameNameMovesTheAustralianMatch(t *testing.T) {
	fakeTMDB(t)
	a := testAgent(t)
	ctx := context.Background()
	celeb := addShow(t, a, "Lumen Recordings", "I'm a Celebrity: Get Me Out of Here!", 25, 20, 61913)
	// Copied from Plex in a recordings library: still moved.
	linked := addShow(t, a, "Lumen Recordings", "I'm a Celebrity: Get Me Out of Here!", 1, 5, 61913)
	// Copied from Plex in an ordinary library: Plex's choice stands.
	plexOffice := addShow(t, a, "TV", "The Office", 1, 6, 1)
	// Matched by hand: stands.
	manual := addShow(t, a, "Other", "The Office", 1, 6, 1)
	// The files say American: stands.
	office := addShow(t, a, "Other", "The Office", 2, 20, 1)
	for _, id := range []int64{linked, plexOffice} {
		if _, err := a.db.W.Exec(`INSERT INTO plex_links(item_id, rating_key) VALUES (?, 'k')`, id); err != nil {
			t.Fatal(err)
		}
	}
	a.db.W.Exec(`UPDATE items SET match_manual = 1 WHERE id = ?`, manual)

	if n := a.rematchSameName(ctx); n != 2 {
		t.Errorf("moved %d shows, want 2", n)
	}
	for name, c := range map[string][2]int64{
		"celebrity": {celeb, 30901}, "plex recording": {linked, 30901}, "plex office": {plexOffice, 1},
		"manual": {manual, 1}, "office by files": {office, 1},
	} {
		if got := tmdbOf(t, a, c[0]); got != c[1] {
			t.Errorf("%s: TMDB %d, want %d", name, got, c[1])
		}
	}
	// Once only.
	a.db.W.Exec(`UPDATE items SET tmdb_id = 61913 WHERE id = ?`, celeb)
	if n := a.rematchSameName(ctx); n != 0 || tmdbOf(t, a, celeb) != 61913 {
		t.Errorf("ran a second time (moved %d)", n)
	}
}
