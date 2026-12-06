package plex

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/sfxhewitt/plexodus/internal/db"
)

// A friend who signed in with Plex gets what they watched in Plex: watched
// status and History from the server's play history, and with their own
// sign-in saved, resume points and their Plex Watchlist. Nobody else's
// plays reach them, and theirs reach nobody else.
func TestFriendsSync(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := d.W.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO users(id, username, password_hash, is_admin, created_at) VALUES(1, 'admin', 'x', 1, 0)`)
	// Ann's Plex server account has her plex.tv id; Bob's is only findable by name.
	exec(`INSERT INTO users(id, username, password_hash, is_admin, created_at, plex_id, plex_username) VALUES
		(2, 'ann', 'x', 0, 0, 7001, 'ann'), (3, 'bob', 'x', 0, 0, 7002, 'Bob')`)
	// A profile under Ann's account: nothing lands there.
	exec(`INSERT INTO users(id, username, password_hash, is_admin, created_at, parent_id) VALUES(4, 'profile:kid', 'x', 0, 0, 2)`)
	exec(`INSERT INTO libraries(id, name, kind, paths, created_at) VALUES(1, 'Movies', 'movies', '[]', 0)`)
	for id, title := range map[int]string{1: "Heat", 2: "Splash", 3: "Alien", 4: "Jaws", 5: "Dune"} {
		exec(`INSERT INTO items(id, library_id, kind, guid, title, sort_title, year, runtime, meta_state, added_at, updated_at)
			VALUES(?, 1, 'movie', ?, ?, ?, 2000, 100, 'matched', 0, 0)`, id, fmt.Sprint("g", id), title, strings.ToLower(title))
	}
	exec(`INSERT INTO plex_links(item_id, rating_key) VALUES(1, '301'), (3, '303'), (4, '304'), (5, '305')`)
	exec(`INSERT INTO media_files(id, item_id, library_id, path, size, mtime) VALUES(1, 2, 1, '/media/Splash.mkv', 1, 1)`)
	// Ann got further into Jaws here than Plex's old play: hers is kept.
	exec(`INSERT INTO watch_state(user_id, item_id, position, duration, watched, play_count, updated_at) VALUES(2, 4, 900, 6000, 0, 0, 5000)`)

	type play struct {
		key     string
		at, acc int64
	}
	history := []play{
		{"301", 1000, 7001}, {"301", 900000, 7001}, // Ann watched Heat twice
		{"302", 1500, 7001}, // Splash: not linked yet, found by file
		{"304", 1200, 7001}, // Jaws: older than her progress here
		{"399", 1100, 7001}, // deleted from Plex since
		{"303", 1700, 1},    // the owner's play
		{"303", 1800, 88},   // Bob's server account
		{"305", 1900, 9999}, // someone with no Plexodus account
	}
	deck := map[string][]any{}
	var historyReqs, deckReqs int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tok := r.Header.Get("X-Plex-Token")
		var md []any
		switch {
		case r.URL.Path == "/accounts" && tok == "owner":
			json.NewEncoder(w).Encode(map[string]any{"MediaContainer": map[string]any{"Account": []any{
				map[string]any{"id": 0, "name": ""}, map[string]any{"id": 1, "name": "danny"},
				map[string]any{"id": 7001, "name": "ann"}, map[string]any{"id": 88, "name": "bob"},
			}}})
			return
		case r.URL.Path == "/identity":
			json.NewEncoder(w).Encode(map[string]any{"MediaContainer": map[string]any{"machineIdentifier": "machine-1"}})
			return
		case r.URL.Path == "/status/sessions/history/all" && tok == "owner":
			historyReqs++
			acc, _ := strconv.ParseInt(r.URL.Query().Get("accountID"), 10, 64)
			var since int64
			for _, part := range strings.Split(r.URL.RawQuery, "&") {
				if v, ok := strings.CutPrefix(part, "viewedAt>="); ok {
					since, _ = strconv.ParseInt(v, 10, 64)
				}
			}
			for i := len(history) - 1; i >= 0; i-- {
				h := history[i]
				if (acc == 0 || h.acc == acc) && h.at >= since {
					md = append(md, map[string]any{"ratingKey": h.key, "viewedAt": h.at, "accountID": h.acc, "type": "movie"})
				}
			}
		case strings.HasPrefix(r.URL.Path, "/library/metadata/") && tok == "owner":
			for _, k := range strings.Split(strings.TrimPrefix(r.URL.Path, "/library/metadata/"), ",") {
				if k == "302" {
					md = append(md, map[string]any{"ratingKey": "302", "type": "movie", "title": "Splash",
						"Media": []any{map[string]any{"Part": []any{map[string]any{"file": "/media/Splash.mkv"}}}}})
				}
			}
		case r.URL.Path == "/library/onDeck":
			deckReqs++
			list, ok := deck[tok]
			if !ok {
				w.WriteHeader(401)
				return
			}
			md = list
		case r.URL.Path == "/api/v2/resources": // plex.tv
			switch tok {
			case "ann-plex":
				json.NewEncoder(w).Encode([]any{
					map[string]any{"clientIdentifier": "other", "accessToken": "nope"},
					map[string]any{"clientIdentifier": "machine-1", "accessToken": "ann-server"},
				})
			default:
				w.WriteHeader(401)
			}
			return
		case r.URL.Path == "/library/sections/watchlist/all": // Discover
			if tok != "ann-plex" {
				w.WriteHeader(401)
				return
			}
			md = []any{map[string]any{"guid": "plex://movie/dune", "type": "movie", "title": "Dune", "year": 2000}}
		case r.URL.Path == "/library/all":
			md = []any{map[string]any{"ratingKey": "305", "type": "movie", "title": "Dune"}}
		default:
			http.NotFound(w, r)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"MediaContainer": map[string]any{"Metadata": md}})
	}))
	defer srv.Close()
	oldTV, oldD := TVBase, DiscoverBase
	TVBase, DiscoverBase = srv.URL, srv.URL
	defer func() { TVBase, DiscoverBase = oldTV, oldD }()

	ctx := context.Background()
	c := NewClient(srv.URL, "owner")
	s := NewSyncer(d, func(context.Context) (*Client, PathMap) { return c, nil }, nil)
	s.Account = func(context.Context) Account { return Account{ClientID: "test"} }
	var changed []int64
	s.WatchlistChanged = func(uid int64) { changed = append(changed, uid) }

	state := func(uid, item int) string {
		t.Helper()
		var pos float64
		var watched bool
		var plays int
		var at int64
		if err := d.R.QueryRow(`SELECT position, watched, play_count, updated_at FROM watch_state WHERE user_id = ? AND item_id = ?`, uid, item).
			Scan(&pos, &watched, &plays, &at); err != nil {
			return "none"
		}
		return fmt.Sprintf("pos=%v watched=%v plays=%d at=%d", pos, watched, plays, at)
	}
	count := func(q string, args ...any) int {
		t.Helper()
		var n int
		if err := d.R.QueryRow(q, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	want := func(what, got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%s: %s, want %s", what, got, want)
		}
	}

	// First run: nobody has signed in since, so no tokens. History only.
	if err := s.syncFriends(ctx, c, nil, false); err != nil {
		t.Fatal(err)
	}
	want("Ann, Heat", state(2, 1), "pos=0 watched=true plays=2 at=900000")
	want("Ann, Splash (linked by file)", state(2, 2), "pos=0 watched=true plays=1 at=1500")
	want("Ann, Jaws (newer progress here kept)", state(2, 4), "pos=900 watched=false plays=0 at=5000")
	want("Ann, Alien (others' plays)", state(2, 3), "none")
	want("Bob, Alien (matched by name)", state(3, 3), "pos=0 watched=true plays=1 at=1800")
	want("Bob, Heat (Ann's plays)", state(3, 1), "none")
	want("owner, Heat", state(1, 1), "none")
	want("owner, Alien (left to the owner's own sync)", state(1, 3), "none")
	if n := count(`SELECT COUNT(*) FROM watch_state WHERE user_id = 4`); n != 0 {
		t.Errorf("%d rows landed on a profile", n)
	}
	if n := count(`SELECT COUNT(*) FROM watch_history WHERE user_id = 2 AND source = 'plex'`); n != 4 {
		t.Errorf("Ann has %d History entries, want 4 (Heat twice, Splash, Jaws)", n)
	}
	if deckReqs != 0 {
		t.Errorf("asked for resume points with no sign-in saved")
	}
	st := s.FriendsStatus(ctx)
	if len(st) != 2 || st[0].Name != "ann" || st[0].Full || st[0].Plays != 3 || st[0].Error != "" || st[1].Plays != 1 {
		t.Errorf("status %+v", st)
	}

	// Again with nothing new: one history request, nothing changes or counts twice.
	h0 := historyReqs
	changed = nil
	if err := s.syncFriends(ctx, c, nil, false); err != nil {
		t.Fatal(err)
	}
	if historyReqs-h0 != 1 {
		t.Errorf("a quiet run made %d history requests, want 1", historyReqs-h0)
	}
	want("Ann, Heat after a second run", state(2, 1), "pos=0 watched=true plays=2 at=900000")
	if len(changed) != 0 {
		t.Errorf("Home rebuilt for %v with nothing new", changed)
	}

	// Ann signs in with Plex: her token is saved, so what she is part-way
	// through and her Plex Watchlist come over too.
	now := db.Now()
	deck["ann-server"] = []any{
		map[string]any{"ratingKey": "303", "type": "movie", "viewOffset": 1500000, "duration": 6000000, "lastViewedAt": now - 60},
		map[string]any{"ratingKey": "304", "type": "movie", "viewOffset": 60000, "duration": 6000000, "lastViewedAt": 1200}, // older than here
	}
	if err := s.SetFriendToken(ctx, 2, "ann-plex"); err != nil {
		t.Fatal(err)
	}
	history = append(history, play{"305", now - 30, 88}) // and Bob watches Dune
	if err := s.syncFriends(ctx, c, nil, false); err != nil {
		t.Fatal(err)
	}
	want("Ann, Alien resume point", state(2, 3), fmt.Sprintf("pos=1500 watched=false plays=0 at=%d", now-60))
	want("Ann, Jaws", state(2, 4), "pos=900 watched=false plays=0 at=5000")
	want("Bob, Dune", state(3, 5), fmt.Sprintf("pos=0 watched=true plays=1 at=%d", now-30))
	want("Bob, Alien (no resume point from Ann)", state(3, 3), "pos=0 watched=true plays=1 at=1800")
	if n := count(`SELECT COUNT(*) FROM watchlist WHERE user_id = 2 AND item_id = 5`); n != 1 {
		t.Errorf("Ann's Plex Watchlist wasn't copied")
	}
	if n := count(`SELECT COUNT(*) FROM watchlist WHERE user_id <> 2`); n != 0 {
		t.Errorf("Ann's Plex Watchlist reached someone else")
	}
	st = s.FriendsStatus(ctx)
	if !st[0].Full || st[0].Error != "" || st[0].List == nil || st[0].List.Copied != 1 || st[1].Full {
		t.Errorf("status after sign-in %+v / %+v", st[0], st[0].List)
	}
	if got := fmt.Sprint(changed); got != "[2 3]" {
		t.Errorf("Home rebuilt for %s, want [2 3]", got)
	}

	// The Plex server stops accepting her server token: asked for again next
	// time, her sign-in kept.
	delete(deck, "ann-server")
	deck["ann-server-2"] = nil
	if err := s.syncFriends(ctx, c, nil, false); err != nil {
		t.Fatal(err)
	}
	if st = s.FriendsStatus(ctx); !st[0].Full || st[0].Error == "" {
		t.Errorf("refused server token: %+v", st[0])
	}

	// plex.tv no longer knows her token: it is dropped, history carries on.
	exec(`UPDATE plex_friends SET token = 'gone' WHERE user_id = 2`)
	history = append(history, play{"305", now - 10, 7001})
	if err := s.syncFriends(ctx, c, nil, false); err != nil {
		t.Fatal(err)
	}
	st = s.FriendsStatus(ctx)
	if st[0].Full || !strings.Contains(st[0].Error, "sign in") {
		t.Errorf("expired sign-in: %+v", st[0])
	}
	want("Ann, Dune after her sign-in expired", state(2, 5), fmt.Sprintf("pos=0 watched=true plays=1 at=%d", now-10))

	// Switched off: saved sign-ins are dropped and no new one is kept.
	exec(`UPDATE plex_friends SET token = 'ann-plex' WHERE user_id = 2`)
	if err := s.SetFriendsEnabled(ctx, false); err != nil {
		t.Fatal(err)
	}
	s.SetFriendToken(ctx, 3, "bob-plex")
	if n := count(`SELECT COUNT(*) FROM plex_friends WHERE token IS NOT NULL`); n != 0 || s.FriendsEnabled(ctx) {
		t.Errorf("switched off, but %d sign-ins are still saved", n)
	}
}
