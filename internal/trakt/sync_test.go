package trakt

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sfxhewitt/plexodus/internal/db"
)

// fakeTrakt is enough of Trakt for a link, a sync and a scrobble.
type fakeTrakt struct {
	mu        sync.Mutex
	polls     int
	history   []map[string]any // what GET /sync/history returns
	added     []HistoryBatch   // bodies of POST /sync/history
	scrobbles []string         // "start m:10 12", ...
	activity  string
	refreshes int
	nextID    int64
	removed   []string
	challenge string
	noDevice  bool     // refuse device codes, as for an app that must use PKCE
	bodies    []string // every /oauth body
}

func (f *fakeTrakt) handler(t *testing.T) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if r.Header.Get("trakt-api-key") != "id" || r.Header.Get("trakt-api-version") != "2" || r.Header.Get("User-Agent") == "" {
			t.Errorf("%s %s: missing headers", r.Method, r.URL.Path)
		}
		body, _ := io.ReadAll(r.Body)
		auth := r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		if strings.HasPrefix(r.URL.Path, "/oauth/") {
			f.bodies = append(f.bodies, string(body))
		}
		switch r.Method + " " + r.URL.Path {
		case "POST /oauth/device/code":
			if f.noDevice {
				w.WriteHeader(400)
				fmt.Fprint(w, `{"error":"invalid_request","error_description":"code_challenge is required for this client"}`)
				return
			}
			fmt.Fprint(w, `{"device_code":"dev","user_code":"ABCD1234","verification_url":"https://trakt.tv/activate","expires_in":600,"interval":0}`)
		case "POST /oauth/device/token":
			f.polls++
			if f.polls < 2 {
				w.WriteHeader(400)
				return
			}
			fmt.Fprintf(w, `{"access_token":"tok1","refresh_token":"ref1","expires_in":86400,"created_at":%d}`, time.Now().Unix())
		case "POST /oauth/token":
			if strings.Contains(string(body), `"authorization_code"`) {
				var b map[string]string
				json.Unmarshal(body, &b)
				sum := sha256.Sum256([]byte(b["code_verifier"]))
				if b["code"] != "PASTED" || base64.RawURLEncoding.EncodeToString(sum[:]) != f.challenge || b["redirect_uri"] != RedirectOOB {
					w.WriteHeader(400)
					return
				}
				fmt.Fprintf(w, `{"access_token":"tok1","refresh_token":"ref1","expires_in":86400,"created_at":%d}`, time.Now().Unix())
				return
			}
			f.refreshes++
			if !strings.Contains(string(body), `"ref1"`) {
				w.WriteHeader(401)
				return
			}
			fmt.Fprintf(w, `{"access_token":"tok2","refresh_token":"ref2","expires_in":86400,"created_at":%d}`, time.Now().Unix())
		case "POST /oauth/revoke":
			fmt.Fprint(w, `{}`)
		case "GET /users/settings":
			fmt.Fprint(w, `{"user":{"username":"dan"}}`)
		case "GET /sync/last_activities":
			fmt.Fprintf(w, `{"movies":{"watched_at":%q},"episodes":{"watched_at":"x"}}`, f.activity)
		case "GET /sync/history":
			if !strings.HasPrefix(auth, "Bearer tok") {
				w.WriteHeader(401)
				return
			}
			w.Header().Set("X-Pagination-Page-Count", "1")
			json.NewEncoder(w).Encode(f.history)
		case "POST /sync/history":
			var b HistoryBatch
			if err := json.Unmarshal(body, &b); err != nil {
				t.Errorf("bad history body: %v", err)
			}
			f.added = append(f.added, b)
			eps := 0
			for _, s := range b.Shows {
				for _, se := range s.Seasons {
					eps += len(se.Episodes)
				}
			}
			f.activity = fmt.Sprint("changed", len(f.added))
			fmt.Fprintf(w, `{"added":{"movies":%d,"episodes":%d},"not_found":{"movies":[],"shows":[]}}`, len(b.Movies), eps)
		case "POST /sync/history/remove":
			var b Titles
			json.Unmarshal(body, &b)
			for _, m := range b.Movies {
				f.removed = append(f.removed, movieKey(m.IDs.TMDB))
			}
			for _, sh := range b.Shows {
				f.removed = append(f.removed, fmt.Sprintf("s:%d", sh.IDs.TMDB))
			}
			fmt.Fprint(w, `{"deleted":{"movies":1,"episodes":2}}`)
		case "POST /scrobble/start", "POST /scrobble/pause", "POST /scrobble/stop":
			var sc Scrobble
			json.Unmarshal(body, &sc)
			what := ""
			if sc.Movie != nil {
				what = movieKey(sc.Movie.IDs.TMDB)
			} else if sc.Show != nil && sc.Episode != nil {
				what = episodeKey(sc.Show.IDs.TMDB, sc.Episode.Season, sc.Episode.Number)
			}
			f.scrobbles = append(f.scrobbles, fmt.Sprintf("%s %s %.0f", strings.TrimPrefix(r.URL.Path, "/scrobble/"), what, sc.Progress))
			w.WriteHeader(201)
			fmt.Fprint(w, `{}`)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(404)
		}
	})
}

func tplay(id int64, at int64, movie int64, show int64, season, number int) map[string]any {
	p := map[string]any{"id": id, "watched_at": time.Unix(at, 0).UTC().Format(time.RFC3339), "action": "watch"}
	if movie > 0 {
		p["type"] = "movie"
		p["movie"] = map[string]any{"ids": map[string]any{"tmdb": movie}}
	} else {
		p["type"] = "episode"
		p["episode"] = map[string]any{"season": season, "number": number}
		p["show"] = map[string]any{"ids": map[string]any{"tmdb": show}}
	}
	return p
}

const day = 86400

func setup(t *testing.T) (*db.DB, *fakeTrakt, *Syncer) {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	for _, q := range []string{
		`INSERT INTO users(id, username, password_hash, is_admin, created_at) VALUES (1, 'a', 'x', 1, 0)`,
		`INSERT INTO libraries(id, name, kind, paths, created_at) VALUES (1, 'M', 'movies', '[]', 0), (2, 'T', 'shows', '[]', 0)`,
		// Film 10 (two copies), film 11, film 12 with no TMDB id; show 20 with S1E1-E3.
		`INSERT INTO items(id, library_id, kind, guid, title, sort_title, tmdb_id, added_at, updated_at) VALUES
			(1, 1, 'movie', 'a', 'A', 'a', 10, 0, 0), (2, 1, 'movie', 'a2', 'A', 'a', 10, 0, 0),
			(3, 1, 'movie', 'b', 'B', 'b', 11, 0, 0), (4, 1, 'movie', 'c', 'C', 'c', NULL, 0, 0),
			(10, 2, 'show', 's', 'S', 's', 20, 0, 0)`,
		`INSERT INTO items(id, library_id, kind, guid, parent_id, title, sort_title, season_number, added_at, updated_at) VALUES
			(11, 2, 'season', 's1', 10, 'S1', 's1', 1, 0, 0)`,
		`INSERT INTO items(id, library_id, kind, guid, parent_id, title, sort_title, season_number, episode_number, added_at, updated_at) VALUES
			(12, 2, 'episode', 'e1', 11, 'E1', 'e1', 1, 1, 0, 0), (13, 2, 'episode', 'e2', 11, 'E2', 'e2', 1, 2, 0, 0),
			(14, 2, 'episode', 'e3', 11, 'E3', 'e3', 1, 3, 0, 0)`,
	} {
		if _, err := d.W.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	f := &fakeTrakt{activity: "a0"}
	srv := httptest.NewServer(f.handler(t))
	t.Cleanup(srv.Close)
	s := NewSyncer(d, func(context.Context) *Client {
		c := NewClient("id", secretForTest, "Plexodus/test")
		c.Base, c.RetryWait = srv.URL, 0
		return c
	})
	s.writeGap = 0
	return d, f, s
}

func link(t *testing.T, s *Syncer) {
	t.Helper()
	ctx := context.Background()
	l, err := s.StartLink(ctx, ctx, 1, false)
	if err != nil {
		t.Fatal(err)
	}
	if l.UserCode != "ABCD1234" {
		t.Fatalf("code = %q", l.UserCode)
	}
	for i := 0; s.Account(ctx, 1) == nil; i++ {
		if i > 400 {
			t.Fatalf("never linked: %+v", s.PendingLink(1))
		}
		time.Sleep(10 * time.Millisecond)
	}
	if a := s.Account(ctx, 1); a.Username != "dan" || !a.Pull {
		t.Fatalf("account = %+v", a)
	}
	if s.PendingLink(1) != nil {
		t.Error("the code is still waiting after linking")
	}
}

// The first sync after linking sends every play Trakt lacks, each with its
// own time, leaves out the ones it has, and copies what was watched
// elsewhere into Plexodus. The next one sends nothing.
func TestBackfillBothWays(t *testing.T) {
	d, f, s := setup(t)
	ctx := context.Background()
	T := int64(1_700_000_000)
	for _, q := range []string{
		// Film 10 on both copies the same evening (one play), again a year on;
		// S1E1; S1E2, which Trakt already has from that evening; film 12 (no id).
		fmt.Sprintf(`INSERT INTO watch_history(id, user_id, item_id, watched_at, source) VALUES
			(1, 1, 1, %d, 'plex'), (2, 1, 2, %d, 'state'), (3, 1, 1, %d, 'plexodus'),
			(4, 1, 12, %d, 'plex'), (5, 1, 13, %d, 'plexodus'), (6, 1, 4, %d, 'plexodus')`,
			T, T+3600, T+400*day, T+day, T+2*day, T+3*day),
		// E2 has a resume point from after the Trakt play of film 11... and
		// E3 is in progress here, more recently than its Trakt play.
		fmt.Sprintf(`INSERT INTO watch_state(user_id, item_id, position, duration, watched, play_count, updated_at) VALUES
			(1, 14, 300, 1200, 0, 0, %d)`, T+50*day),
	} {
		if _, err := d.W.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	f.history = []map[string]any{
		tplay(900, T+2*day+500, 0, 20, 1, 2), // S1E2, same evening as ours
		tplay(901, T+5*day, 11, 0, 0, 0),     // film 11, watched elsewhere
		tplay(902, T+6*day, 0, 20, 1, 3),     // S1E3, before the resume point here
		tplay(903, T+7*day, 999, 0, 0, 0),    // not in the library
	}
	link(t, s)
	s.Sync(ctx, 1)

	a := s.Account(ctx, 1)
	if a.Status.Error != "" {
		t.Fatalf("sync failed: %s", a.Status.Error)
	}
	if len(f.added) != 2 {
		t.Fatalf("history requests = %d, want 2 (the second play of film 10 on its own): %+v", len(f.added), f.added)
	}
	first := f.added[0]
	if len(first.Movies) != 1 || first.Movies[0].IDs.TMDB != 10 || first.Movies[0].WatchedAt != time.Unix(T, 0).UTC().Format("2006-01-02T15:04:05.000Z") {
		t.Errorf("films sent first = %+v", first.Movies)
	}
	if len(first.Shows) != 1 || first.Shows[0].IDs.TMDB != 20 || len(first.Shows[0].Seasons) != 1 ||
		first.Shows[0].Seasons[0].Number != 1 || len(first.Shows[0].Seasons[0].Episodes) != 1 || first.Shows[0].Seasons[0].Episodes[0].Number != 1 {
		t.Errorf("episodes sent = %+v", first.Shows)
	}
	if m := f.added[1].Movies; len(m) != 1 || m[0].IDs.TMDB != 10 || len(f.added[1].Shows) != 0 {
		t.Errorf("second request = %+v", f.added[1])
	}
	states := map[int64]string{}
	rows, _ := d.R.Query(`SELECT history_id, state FROM trakt_pushed`)
	for rows.Next() {
		var id int64
		var st string
		rows.Scan(&id, &st)
		states[id] = st
	}
	rows.Close()
	want := map[int64]string{1: "sent", 2: "dup", 3: "sent", 4: "sent", 5: "dup"}
	if fmt.Sprint(states) != fmt.Sprint(want) {
		t.Errorf("states = %v, want %v", states, want)
	}
	if a.Status.Sent != 3 || a.Status.NoID != 1 || a.Status.OnTrakt != 5 {
		t.Errorf("status = %+v", a.Status)
	}

	// From Trakt: film 11 is watched and in the history; E3 keeps its newer
	// resume point; E2's play is not counted twice.
	var w, plays int
	var at int64
	d.R.QueryRow(`SELECT watched, play_count, played_at FROM watch_state WHERE user_id = 1 AND item_id = 3`).Scan(&w, &plays, &at)
	if w != 1 || plays != 1 || at != T+5*day {
		t.Errorf("film 11: watched %d plays %d played_at %d", w, plays, at)
	}
	var pos float64
	d.R.QueryRow(`SELECT watched, position FROM watch_state WHERE user_id = 1 AND item_id = 14`).Scan(&w, &pos)
	if w != 0 || pos != 300 {
		t.Errorf("E3 lost its resume point: watched %d position %v", w, pos)
	}
	var n int
	d.R.QueryRow(`SELECT COUNT(*) FROM watch_history WHERE user_id = 1 AND source = 'trakt'`).Scan(&n)
	if n != 2 { // film 11 and E3
		t.Errorf("plays copied from Trakt = %d, want 2", n)
	}
	d.R.QueryRow(`SELECT COUNT(*) FROM watch_history WHERE user_id = 1 AND item_id = 13`).Scan(&n)
	if n != 1 {
		t.Errorf("E2 plays = %d, want 1", n)
	}
	if a.Status.Pulled != 3 || a.Status.FromTrakt != 2 {
		t.Errorf("pulled %d, from Trakt %d", a.Status.Pulled, a.Status.FromTrakt)
	}

	// Again: nothing new either way, and nothing copied from Trakt goes back.
	s.Sync(ctx, 1)
	if len(f.added) != 2 {
		t.Errorf("the second sync sent plays again: %+v", f.added[2:])
	}
	// The film arrives in the library later: its Trakt play is copied then.
	d.W.Exec(`INSERT INTO items(id, library_id, kind, guid, title, sort_title, tmdb_id, added_at, updated_at) VALUES (5, 1, 'movie', 'z', 'Z', 'z', 999, 0, 0)`)
	s.Sync(ctx, 1)
	d.R.QueryRow(`SELECT watched FROM watch_state WHERE user_id = 1 AND item_id = 5`).Scan(&w)
	if w != 1 {
		t.Error("a film that arrived later wasn't marked watched from Trakt")
	}
	if len(f.added) != 2 {
		t.Errorf("a play copied from Trakt was sent back: %+v", f.added[2:])
	}
}

// With copying from Trakt switched off, nothing in Plexodus changes, but
// Trakt's history still stops plays being sent twice.
func TestPullOff(t *testing.T) {
	d, f, s := setup(t)
	ctx := context.Background()
	T := int64(1_700_000_000)
	d.W.Exec(`INSERT INTO watch_history(id, user_id, item_id, watched_at) VALUES (1, 1, 3, ?)`, T)
	f.history = []map[string]any{tplay(1, T+60, 11, 0, 0, 0), tplay(2, T, 10, 0, 0, 0)}
	link(t, s)
	if err := s.SetPull(ctx, 1, false); err != nil {
		t.Fatal(err)
	}
	s.Sync(ctx, 1)
	var n int
	d.R.QueryRow(`SELECT COUNT(*) FROM watch_state`).Scan(&n)
	if n != 0 || len(f.added) != 0 {
		t.Errorf("watch states %d, requests %d; want none", n, len(f.added))
	}
}

// A film playing shows on Trakt, and goes into its history as it finishes;
// the sync that follows doesn't send it again.
func TestScrobble(t *testing.T) {
	d, f, s := setup(t)
	ctx := context.Background()
	link(t, s)
	s.Sync(ctx, 1)
	now := s.now()
	feed := func(p playing) { s.scrobble(ctx, p) }
	if !s.isLinked(ctx, 1) || s.isLinked(ctx, 2) {
		t.Fatal("isLinked is wrong")
	}
	feed(playing{1, 12, 10, "playing", false})
	feed(playing{1, 12, 11, "playing", false}) // no second start
	feed(playing{1, 12, 12, "paused", false})
	feed(playing{1, 12, 12, "playing", false})
	d.W.Exec(`INSERT INTO watch_history(id, user_id, item_id, watched_at) VALUES (50, 1, 12, ?)`, now)
	feed(playing{1, 12, 93, "playing", true})
	feed(playing{1, 12, 95, "playing", true}) // credits
	feed(playing{1, 1, 5, "playing", false})  // next: a film
	feed(playing{1, 13, 0, "playing", false}) // changed their mind
	want := "start e:20:1:1 10|pause e:20:1:1 12|start e:20:1:1 12|stop e:20:1:1 93|start m:10 5|pause m:10 5|start e:20:1:2 0"
	if got := strings.Join(f.scrobbles, "|"); got != want {
		t.Errorf("scrobbles:\n got %s\nwant %s", got, want)
	}
	var st string
	d.R.QueryRow(`SELECT state FROM trakt_pushed WHERE history_id = 50`).Scan(&st)
	if st != "scrobbled" {
		t.Errorf("state = %q", st)
	}
	s.Sync(ctx, 1)
	if len(f.added) != 0 {
		t.Errorf("the scrobbled play was sent again: %+v", f.added)
	}
}

// An access token about to run out is renewed, once, and the new pair kept.
func TestTokenRenewal(t *testing.T) {
	d, f, s := setup(t)
	ctx := context.Background()
	link(t, s)
	d.W.Exec(`UPDATE trakt_accounts SET expires_at = ?`, s.now()+60)
	s.Sync(ctx, 1)
	s.Sync(ctx, 1)
	var access, refresh string
	d.R.QueryRow(`SELECT access_token, refresh_token FROM trakt_accounts`).Scan(&access, &refresh)
	if f.refreshes != 1 || access != "tok2" || refresh != "ref2" {
		t.Errorf("refreshes %d, tokens %s %s", f.refreshes, access, refresh)
	}
	// Refused for good: says to link again and stops asking.
	d.W.Exec(`UPDATE trakt_accounts SET expires_at = 0`)
	s.Sync(ctx, 1)
	s.Sync(ctx, 1)
	a := s.Account(ctx, 1)
	if f.refreshes != 2 || !strings.Contains(a.Status.Error, "link the account again") {
		t.Errorf("refreshes %d, error %q", f.refreshes, a.Status.Error)
	}
	// Unlinking clears what was remembered.
	if err := s.Unlink(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if s.Account(ctx, 1) != nil || s.isLinked(ctx, 1) {
		t.Error("still linked")
	}
}

// secretForTest is the API app's secret in these tests; "" for an app
// Trakt gave none.
var secretForTest = "secret"

// An app with no secret (made since October 2026) links with the device
// code, renews its token, and never sends a client_secret.
func TestNoSecret(t *testing.T) {
	secretForTest = ""
	defer func() { secretForTest = "secret" }()
	d, f, s := setup(t)
	ctx := context.Background()
	link(t, s)
	d.W.Exec(`UPDATE trakt_accounts SET expires_at = ?`, s.now()+60)
	s.Sync(ctx, 1)
	if a := s.Account(ctx, 1); a.Status.Error != "" || f.refreshes != 1 {
		t.Fatalf("error %q, refreshes %d", a.Status.Error, f.refreshes)
	}
	for _, b := range f.bodies {
		if strings.Contains(b, "client_secret") || !strings.Contains(b, `"client_id":"id"`) {
			t.Errorf("body %s", b)
		}
	}
}

// When Trakt refuses the app a device code, linking falls back to a
// sign-in link whose code is pasted back (PKCE).
func TestPasteLink(t *testing.T) {
	secretForTest = ""
	defer func() { secretForTest = "secret" }()
	_, f, s := setup(t)
	f.noDevice = true
	ctx := context.Background()
	l, err := s.StartLink(ctx, ctx, 1, false)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(l.URL)
	q := u.Query()
	if !l.Paste || u.Host != "auth.trakt.tv" || u.Path != "/oauth/authorize" || q.Get("client_id") != "id" ||
		q.Get("code_challenge_method") != "S256" || q.Get("redirect_uri") != RedirectOOB || q.Get("response_type") != "code" {
		t.Fatalf("link = %+v", l)
	}
	f.mu.Lock()
	f.challenge = q.Get("code_challenge")
	f.mu.Unlock()
	if err := s.FinishLink(ctx, 1, "WRONG"); err == nil || s.Account(ctx, 1) != nil {
		t.Fatalf("a wrong code linked: %v", err)
	}
	if err := s.FinishLink(ctx, 1, " PASTED\n"); err != nil {
		t.Fatal(err)
	}
	if a := s.Account(ctx, 1); a == nil || a.Username != "dan" || s.PendingLink(1) != nil {
		t.Fatalf("account = %+v", a)
	}
}

// Someone else's show comes off Trakt and is never sent again, plays made
// in Plex apps can be held back, and a title can be allowed again.
func TestRemoveAndBlock(t *testing.T) {
	d, f, s := setup(t)
	ctx := context.Background()
	T := int64(1_700_000_000)
	d.W.Exec(`UPDATE items SET title = 'Late Night' WHERE id = 10`)
	d.W.Exec(`INSERT INTO watch_history(id, user_id, item_id, watched_at, source) VALUES
		(1, 1, 12, ?, 'plex'), (2, 1, 13, ?, 'plex'), (3, 1, 1, ?, 'plexodus')`, T, T+day, T+2*day)
	link(t, s)
	s.Sync(ctx, 1)
	sent, blocked, err := s.Sent(ctx, 1)
	if err != nil || len(sent) != 2 || len(blocked) != 0 {
		t.Fatalf("sent %+v blocked %+v err %v", sent, blocked, err)
	}
	if sent[0].Kind != "movie" || sent[0].TMDB != 10 || sent[0].InPlex != 0 ||
		sent[1].Kind != "show" || sent[1].TMDB != 20 || sent[1].Title != "Late Night" || sent[1].Plays != 2 || sent[1].InPlex != 2 {
		t.Fatalf("sent = %+v", sent)
	}
	n, err := s.Remove(ctx, 1, []BlockedTitle{{Kind: "show", TMDB: 20, Title: "Late Night"}})
	if err != nil || n != 3 || fmt.Sprint(f.removed) != "[s:20]" {
		t.Fatalf("removed %d %v, err %v", n, f.removed, err)
	}
	sent, blocked, _ = s.Sent(ctx, 1)
	if len(sent) != 1 || len(blocked) != 1 || blocked[0].Title != "Late Night" {
		t.Fatalf("after: sent %+v blocked %+v", sent, blocked)
	}
	if a := s.Account(ctx, 1); a.Status.OnTrakt != 1 {
		t.Errorf("on Trakt = %d, want 1", a.Status.OnTrakt)
	}
	// A new play of the show, by sync or as it finishes, says nothing to Trakt.
	sends := len(f.added)
	d.W.Exec(`INSERT INTO watch_history(id, user_id, item_id, watched_at, source) VALUES (4, 1, 14, ?, 'plex')`, s.now())
	s.scrobble(ctx, playing{1, 14, 50, "playing", false})
	s.scrobble(ctx, playing{1, 14, 95, "playing", true})
	s.Sync(ctx, 1)
	if len(f.added) != sends || len(f.scrobbles) != 0 {
		t.Errorf("a blocked show was sent: %+v %v", f.added[sends:], f.scrobbles)
	}
	// Plays made in Plex held back: a film played in Plex waits.
	a := s.Account(ctx, 1)
	if !a.PlexPlays {
		t.Fatal("Plex plays should be sent by default")
	}
	s.SetPlexPlays(ctx, 1, false)
	d.W.Exec(`INSERT INTO watch_history(id, user_id, item_id, watched_at, source) VALUES (5, 1, 3, ?, 'plex')`, T+9*day)
	s.Sync(ctx, 1)
	if len(f.added) != sends {
		t.Errorf("a Plex play was sent with Plex plays off: %+v", f.added[sends:])
	}
	s.SetPlexPlays(ctx, 1, true)
	s.Sync(ctx, 1)
	if len(f.added) != sends+1 || len(f.added[sends].Movies) != 1 || len(f.added[sends].Shows) != 0 {
		t.Fatalf("with Plex plays on again: %+v", f.added[sends:])
	}
	// Allowed again: the show's plays go back.
	if err := s.Allow(ctx, 1, BlockedTitle{Kind: "show", TMDB: 20}); err != nil {
		t.Fatal(err)
	}
	s.Sync(ctx, 1)
	last := f.added[len(f.added)-1]
	if len(last.Shows) != 1 || len(last.Shows[0].Seasons[0].Episodes) != 3 {
		t.Errorf("after allowing: %+v", last)
	}
}
