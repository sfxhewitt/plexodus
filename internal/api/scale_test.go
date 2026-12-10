package api

import (
	"context"
	"fmt"
	"math/rand"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/sfxhewitt/plexodus/internal/ask"
	"github.com/sfxhewitt/plexodus/internal/auth"
	"github.com/sfxhewitt/plexodus/internal/config"
	"github.com/sfxhewitt/plexodus/internal/db"
)

func TestScaleHome(t *testing.T) {
	if os.Getenv("PLEXODUS_SCALE") == "" {
		t.Skip()
	}
	s, u := scaleServer(t)
	kid := u
	age := 13
	kid.MaxAge = &age
	for _, who := range []auth.User{u, kid} {
		u := who
		for i := 0; i < 2; i++ {
			start := time.Now()
			call(t, s, u, s.handleLibraries, "GET", "/api/libraries", "", nil, nil)
			t.Logf("libraries took %s", time.Since(start))
			start = time.Now()
			call(t, s, u, s.handleHome, "GET", "/api/home", "", nil, nil)
			t.Logf("home took %s (kids=%v)", time.Since(start), u.MaxAge != nil)
		}
	}
}

// scaleServer is a library the size of Daniel's: 30k films (one in three
// in one of 4,000 TMDB collections, half without their own artwork) and
// 13k shows with 676k episodes.
//
// PLEXODUS_SCALE_DB=<file> keeps the built library there and reuses it on
// later runs, which saves the few minutes it takes to build.
func scaleServer(t *testing.T) (*Server, auth.User) {
	if keep := os.Getenv("PLEXODUS_SCALE_DB"); keep != "" {
		if _, err := os.Stat(keep); err == nil {
			d, err := db.Open(keep)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { d.Close() })
			start := time.Now()
			if err := d.BuildTitleIndex(context.Background()); err != nil {
				t.Fatal(err)
			}
			t.Logf("title index (%s) ready in %s", d.TitleFTS(), time.Since(start))
			s := &Server{db: d, auth: auth.New(d), baseCtx: context.Background()}
			_, u, err := s.auth.Login(context.Background(), "daniel", "password123")
			if err != nil {
				t.Fatal(err)
			}
			return s, u
		}
	}
	s, u := testServer(t)
	tx, _ := s.db.W.Begin()
	tx.Exec(`INSERT INTO libraries(id, name, kind, paths, created_at) VALUES (3, 'TV', 'shows', '[]', 0)`)
	now := db.Now()
	rnd := rand.New(rand.NewSource(1))
	id := int64(1000)
	genres := []string{`["Drama","Crime"]`, `["Comedy"]`, `["Action","Thriller"]`, `["Animation"]`}
	var eps, movies []int64
	words := scaleWords(rnd)
	for i := 0; i < 30000; i++ {
		id++
		title := fmt.Sprint("Film ", i, " ", words(1+rnd.Intn(3)))
		if i == 12345 {
			title = "About Time"
		}
		tx.Exec(`INSERT INTO items(id, library_id, kind, guid, title, sort_title, poster, backdrop, genres, rating, runtime, year, added_at, updated_at, meta_state, tmdb_id, overview)
			VALUES (?, 1, 'movie', ?, ?, ?, '/p.jpg', '/b.jpg', ?, ?, ?, ?, ?, ?, 'matched', ?, ?)`, id, fmt.Sprint("m", id), title, strings.ToLower(title), genres[i%4], 5+rnd.Float64()*4, 70+rnd.Intn(90), 1950+rnd.Intn(75), now-int64(rnd.Intn(3000))*86400, now, id, words(40+rnd.Intn(40)))
		tx.Exec(`INSERT INTO media_files(item_id, library_id, path, size, mtime) VALUES (?, 1, ?, 1000, 0)`, id, fmt.Sprint("/m/", id))
		movies = append(movies, id)
	}
	for sh := 0; sh < 13000; sh++ {
		id++
		show := id
		tx.Exec(`INSERT INTO items(id, library_id, kind, guid, title, sort_title, poster, backdrop, genres, rating, added_at, updated_at, meta_state, tmdb_id, overview)
			VALUES (?, 3, 'show', ?, ?, ?, '/p.jpg', '/b.jpg', ?, ?, ?, ?, 'matched', ?, ?)`, show, fmt.Sprint("s", show), fmt.Sprint("Show ", sh, " ", words(1+rnd.Intn(3))), fmt.Sprint("show ", sh), genres[sh%4], 5+rnd.Float64()*4, now-int64(rnd.Intn(3000))*86400, now, id, words(40+rnd.Intn(40)))
		for se := 1; se <= 4; se++ {
			id++
			season := id
			tx.Exec(`INSERT INTO items(id, library_id, kind, guid, parent_id, title, sort_title, season_number, added_at, updated_at) VALUES (?, 3, 'season', ?, ?, ?, ?, ?, 0, 0)`, season, fmt.Sprint("x", season), show, fmt.Sprint("Season ", se), "s", se)
			for e := 1; e <= 13; e++ {
				id++
				tx.Exec(`INSERT INTO items(id, library_id, kind, guid, parent_id, title, sort_title, season_number, episode_number, runtime, added_at, updated_at, overview) VALUES (?, 3, 'episode', ?, ?, ?, 'ep', ?, ?, 45, 0, 0, ?)`, id, fmt.Sprint("e", id), season, words(1+rnd.Intn(4)), se, e, words(20+rnd.Intn(30)))
				tx.Exec(`INSERT INTO media_files(item_id, library_id, path, size, mtime) VALUES (?, 3, ?, 1000, 0)`, id, fmt.Sprint("/e/", id))
				eps = append(eps, id)
			}
		}
	}
	for i := 0; i < 15000; i++ {
		it := eps[rnd.Intn(len(eps))]
		if i%3 == 0 {
			it = movies[rnd.Intn(len(movies))]
		}
		at := now - int64(rnd.Intn(800))*86400
		tx.Exec(`INSERT OR REPLACE INTO watch_state(user_id, item_id, position, duration, watched, play_count, updated_at) VALUES (?, ?, 0, 3000, 1, 1, ?)`, u.ID, it, at)
		tx.Exec(`INSERT INTO watch_history(user_id, item_id, watched_at, seconds, source) VALUES (?, ?, ?, 3000, 'plex')`, u.ID, it, at)
	}
	for c := 1; c <= 4000; c++ {
		var poster any
		if c%2 == 0 {
			poster = "/c.jpg"
		}
		tx.Exec(`INSERT INTO collections(id, name, sort_name, poster, backdrop, updated_at) VALUES (?, ?, ?, ?, ?, 0)`, c, fmt.Sprint("Saga ", c), fmt.Sprint("saga ", c), poster, poster)
	}
	for i, m := range movies {
		if i%3 == 0 {
			tx.Exec(`UPDATE items SET collection_id = ? WHERE id = ?`, 1+rnd.Intn(4000), m)
		} else if i%3 == 1 {
			tx.Exec(`UPDATE items SET collection_id = 0 WHERE id = ?`, m)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	s.db.W.Exec(`UPDATE items SET age = (id % 4) * 6 WHERE kind IN ('movie','show')`)
	s.db.W.Exec(`ANALYZE`)
	t.Logf("built %d items", id)
	if keep := os.Getenv("PLEXODUS_SCALE_DB"); keep != "" {
		if _, err := s.db.W.Exec(`VACUUM INTO ?`, keep); err != nil {
			t.Fatal(err)
		}
	}
	return s, u
}

// scaleWords makes plot-summary-like text: words drawn with the long-tailed
// frequencies of real English, so "about" and "time" turn up in a few
// percent of summaries, as they do in a real library.
func scaleWords(rnd *rand.Rand) func(n int) string {
	common := strings.Fields(`the a to of and in his is her with for on that he as an by from who their when they she at
		after life has into it new but about young man this are him out one up family time two world find must them
		love what will while have story all where friends can be back years woman series only finds home against first`)
	z := rand.NewZipf(rnd, 1.1, 2, 30000)
	return func(n int) string {
		var b strings.Builder
		for i := 0; i < n; i++ {
			if i > 0 {
				b.WriteByte(' ')
			}
			if k := int(z.Uint64()); k < len(common) {
				b.WriteString(common[k])
			} else {
				fmt.Fprintf(&b, "w%d", k)
			}
		}
		return b.String()
	}
}

// Searching for "About time" (two of the commonest words in plot summaries)
// has to answer at once, in both the title search and the plain-English one.
func TestScaleSearch(t *testing.T) {
	if os.Getenv("PLEXODUS_SCALE") == "" {
		t.Skip()
	}
	s, u := scaleServer(t)
	s.cfg = &config.Config{}
	s.claude = ask.NewClaude("", "")
	// What typing a title sends, letter by letter: films and shows only.
	for _, q := range []string{"t", "th", "the", "a", "s", "w9", "the+w", "about+t", "w900+w901+w9"} {
		var res struct{ Movies, Shows []Card }
		start := time.Now()
		call(t, s, u, s.handleSearch, "GET", "/api/search?part=titles&q="+q, "", nil, &res)
		t.Logf("typing %q took %s (%d films, %d shows)", q, time.Since(start), len(res.Movies), len(res.Shows))
	}
	for _, q := range []string{"About+time", "time", "the", "abo", "family", "something+like+about+time", "w900+w901"} {
		for i := 0; i < 2; i++ {
			var res struct{ Movies, Shows, Episodes []Card }
			start := time.Now()
			call(t, s, u, s.handleSearch, "GET", "/api/search?q="+q, "", nil, &res)
			top := ""
			if len(res.Movies) > 0 {
				top = res.Movies[0].Title
			}
			t.Logf("search %q took %s (%d films, top %q, %d shows, %d episodes)", q, time.Since(start), len(res.Movies), top, len(res.Shows), len(res.Episodes))
			var a askResult
			start = time.Now()
			call(t, s, u, s.handleAsk, "GET", "/api/ask?q="+q, "", nil, &a)
			t.Logf("ask %q took %s (%d picks, %d matches)", q, time.Since(start), len(a.Picks), len(a.Matches))
		}
	}
}

func TestScaleCollections(t *testing.T) {
	if os.Getenv("PLEXODUS_SCALE") == "" {
		t.Skip()
	}
	s, u := scaleServer(t)
	// Plus 1,500 Plex collections of 40 films and 300 of 20 shows, half
	// without their own poster.
	tx, _ := s.db.W.Begin()
	rnd := rand.New(rand.NewSource(2))
	for c := 0; c < 1800; c++ {
		id, kind, n, lo, span := int64(1_000_000_000_000+c), "movie", 40, 1001, 30000
		if c >= 1500 {
			kind, n, lo, span = "show", 20, 0, 0
		}
		var poster any
		if c%2 == 0 {
			poster = "plex:/p.jpg"
		}
		tx.Exec(`INSERT OR IGNORE INTO collections(id, name, sort_name, source, kind, poster, updated_at) VALUES (?, ?, ?, 'plex', ?, ?, 0)`,
			id, fmt.Sprint("Plex ", c), fmt.Sprint("plex ", c), kind, poster)
		for i := 0; i < n; i++ {
			var item int64
			if kind == "movie" {
				item = int64(lo + 1 + rnd.Intn(span))
			} else {
				tx.QueryRow(`SELECT id FROM items WHERE kind = 'show' LIMIT 1 OFFSET ?`, rnd.Intn(13000)).Scan(&item)
			}
			tx.Exec(`INSERT OR IGNORE INTO collection_items(collection_id, item_id, position) VALUES (?, ?, ?)`, id, item, i)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	kid := u
	age := 13
	kid.MaxAge = &age
	for _, who := range []auth.User{u, kid} {
		u := who
		for i := 0; i < 2; i++ {
			start := time.Now()
			var out struct {
				Count   int
				Pending int
			}
			call(t, s, u, s.handleCollections, "GET", "/api/collections", "", nil, &out)
			t.Logf("collections took %s: %d collections, %d pending (kids=%v)", time.Since(start), out.Count, out.Pending, u.MaxAge != nil)
		}
	}
}

// The TV filter panel's live counts and a filtered grid page at full size.
func TestScaleLibraryFacets(t *testing.T) {
	if os.Getenv("PLEXODUS_SCALE") == "" {
		t.Skip()
	}
	s, u := scaleServer(t)
	s.db.W.Exec(`UPDATE media_files SET width = 1920, height = 1080 WHERE library_id = 1 AND item_id % 3 = 0`)
	s.db.W.Exec(`UPDATE media_files SET width = 3840, height = 2160 WHERE library_id = 1 AND item_id % 7 = 0`)
	for _, q := range []string{"", "genre=Drama", "genre=Drama&res=4k&filter=unwatched&decade=1990"} {
		for _, lib := range []string{"1", "3"} {
			start := time.Now()
			call(t, s, u, s.handleLibraryFacets, "GET", "/api/libraries/"+lib+"/facets?"+q, "", map[string]string{"id": lib}, nil)
			t.Logf("facets lib %s %q took %s", lib, q, time.Since(start))
			start = time.Now()
			call(t, s, u, s.handleLibraryItems, "GET", "/api/libraries/"+lib+"/items?sort=title&limit=120&letters=1&"+q, "", map[string]string{"id": lib}, nil)
			t.Logf("items lib %s %q took %s", lib, q, time.Since(start))
		}
	}
}

func TestScalePicks(t *testing.T) {
	if os.Getenv("PLEXODUS_SCALE") == "" {
		t.Skip()
	}
	s, u := scaleServer(t)
	for _, c := range []struct {
		name string
		h    http.HandlerFunc
		m, q string
		body string
	}{
		{"first items (builds moods)", s.handleLibraryItems, "GET", "items?limit=120", ""},
		{"items mood", s.handleLibraryItems, "GET", "items?limit=120&mood=fg", ""},
		{"items best match", s.handleLibraryItems, "GET", "items?limit=120&mood=fg&sort=match", ""},
		{"items best match, no filter", s.handleLibraryItems, "GET", "items?limit=120&sort=match", ""},
		{"facets", s.handleLibraryFacets, "GET", "facets", ""},
		{"facets mood", s.handleLibraryFacets, "GET", "facets?mood=fg&content=noscares", ""},
		{"surprise", s.handlePicks, "GET", "picks?mood=th", ""},
		{"surprise, no filter", s.handlePicks, "GET", "picks", ""},
		{"quiz", s.handleQuiz, "POST", "quiz", `{"feel":"low","mode":"change","who":"date"}`},
	} {
		start := time.Now()
		code := call(t, s, u, c.h, c.m, "/api/libraries/1/"+c.q, c.body, map[string]string{"id": "1"}, nil)
		t.Logf("%s: %d in %s", c.name, code, time.Since(start))
	}
}
