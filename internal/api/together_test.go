package api

import (
	"context"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestWatchTogether(t *testing.T) {
	s, host := testServer(t)
	ctx := context.Background()
	if _, err := s.db.W.Exec(`INSERT INTO media_files(id, item_id, library_id, path, size, mtime) VALUES
		(1, 10, 1, '/m/Heat (1995)/Heat.mkv', 10, 1), (2, 20, 2, '/a/Akira/Akira.mkv', 5, 1)`); err != nil {
		t.Fatal(err)
	}
	clock := time.Unix(1_800_000_000, 0)
	s.together.now = func() time.Time { return clock }
	host.Name = "Daniel"

	friend, err := s.auth.CreateUser(ctx, "friend", "password123", false)
	if err != nil {
		t.Fatal(err)
	}
	friend.Name, friend.AllLibraries, friend.Libraries = "Sam", false, []int64{1}
	late, err := s.auth.CreateUser(ctx, "late", "password123", false)
	if err != nil {
		t.Fatal(err)
	}
	late.Name, late.AllLibraries, late.Libraries = "Alex", false, []int64{1}
	// Can't see Movies, where the film is.
	other, err := s.auth.CreateUser(ctx, "other", "password123", false)
	if err != nil {
		t.Fatal(err)
	}
	other.AllLibraries, other.Libraries = false, []int64{2}

	near := func(got, want float64) bool { return math.Abs(got-want) < 0.001 }

	// Create: the host is in the session, paused where they are.
	var st TogetherState
	if c := call(t, s, host, s.handleTogetherCreate, "POST", "/api/together", `{"itemId":10,"position":12}`, nil, &st); c != 200 {
		t.Fatal(c)
	}
	if len(st.Code) != 8 || st.Display != st.Code[:4]+"-"+st.Code[4:] || st.ItemID != 10 || st.FileID != 1 ||
		!st.Host || st.Playing || !near(st.Position, 12) || !reflect.DeepEqual(st.People, []string{"Daniel"}) {
		t.Fatalf("create: %+v", st)
	}
	code := map[string]string{"code": st.Code}
	if c := call(t, s, host, s.handleTogetherCreate, "POST", "/api/together", `{"itemId":999}`, nil, nil); c != 404 {
		t.Fatalf("unknown title: %d", c)
	}
	if c := call(t, s, host, s.handleTogetherCreate, "POST", "/api/together", `{"itemId":10,"fileId":2}`, nil, nil); c != 404 {
		t.Fatalf("another title's file: %d", c)
	}
	if c := call(t, s, other, s.handleTogetherCreate, "POST", "/api/together", `{"itemId":10}`, nil, nil); c != 404 {
		t.Fatalf("title the user can't see: %d", c)
	}

	// Join: only people who can see the title, with a valid code.
	if c := call(t, s, other, s.handleTogetherJoin, "POST", "/x", "", code, nil); c != 404 {
		t.Fatalf("join without access: %d", c)
	}
	if c := call(t, s, friend, s.handleTogetherJoin, "POST", "/x", "", map[string]string{"code": "ZZZZ-ZZZZ"}, nil); c != 404 {
		t.Fatalf("join unknown code: %d", c)
	}
	if c := call(t, s, friend, s.handleTogetherState, "GET", "/x", "", code, nil); c != 403 {
		t.Fatalf("poll before joining: %d", c)
	}
	// The code works as typed: lower case, with the dash.
	typed := map[string]string{"code": "  " + strings.ToLower(st.Display) + " "}
	if c := call(t, s, friend, s.handleTogetherJoin, "POST", "/x", "", typed, &st); c != 200 {
		t.Fatal(c)
	}
	if st.Host || st.Playing || !near(st.Position, 12) || !reflect.DeepEqual(st.People, []string{"Daniel", "Sam"}) {
		t.Fatalf("join: %+v", st)
	}

	// Play: everyone sees it playing, and the position moves on with time.
	if c := call(t, s, host, s.handleTogetherControl, "POST", "/x", `{"action":"play","position":12}`, code, &st); c != 200 {
		t.Fatal(c)
	}
	seq := st.Seq
	if !st.Playing || seq == 0 || st.By != "Daniel" {
		t.Fatalf("play: %+v", st)
	}
	clock = clock.Add(30 * time.Second)
	call(t, s, friend, s.handleTogetherState, "GET", "/x", "", code, &st)
	if !st.Playing || !near(st.Position, 42) || st.Seq != seq {
		t.Fatalf("friend while playing: %+v", st)
	}

	// A late joiner lands where everyone else is, already playing.
	if c := call(t, s, late, s.handleTogetherJoin, "POST", "/x", "", code, &st); c != 200 {
		t.Fatal(c)
	}
	if !st.Playing || !near(st.Position, 42) || !reflect.DeepEqual(st.People, []string{"Alex", "Daniel", "Sam"}) {
		t.Fatalf("late joiner: %+v", st)
	}

	// Pause by a guest: everyone stops at that spot, and it stays there.
	if c := call(t, s, friend, s.handleTogetherControl, "POST", "/x", `{"action":"pause","position":43.5}`, code, &st); c != 200 {
		t.Fatal(c)
	}
	if st.Playing || st.Seq != seq+1 || st.By != "Sam" {
		t.Fatalf("pause: %+v", st)
	}
	clock = clock.Add(5 * time.Second)
	call(t, s, host, s.handleTogetherState, "GET", "/x", "", code, &st)
	if st.Playing || !near(st.Position, 43.5) || st.Seq != seq+1 || st.By != "Sam" {
		t.Fatalf("host after pause: %+v", st)
	}

	// Seek while paused stays paused; play then carries on from there.
	if c := call(t, s, late, s.handleTogetherControl, "POST", "/x", `{"action":"seek","position":600}`, code, &st); c != 200 {
		t.Fatal(c)
	}
	if st.Playing || !near(st.Position, 600) || st.Seq != seq+2 || st.By != "Alex" {
		t.Fatalf("seek: %+v", st)
	}
	call(t, s, host, s.handleTogetherControl, "POST", "/x", `{"action":"play"}`, code, &st)
	clock = clock.Add(10 * time.Second)
	call(t, s, friend, s.handleTogetherState, "GET", "/x", "", code, &st)
	if !st.Playing || !near(st.Position, 610) || st.Seq != seq+3 {
		t.Fatalf("play after seek: %+v", st)
	}
	// Seek while playing keeps playing.
	call(t, s, friend, s.handleTogetherControl, "POST", "/x", `{"action":"seek","position":100}`, code, &st)
	clock = clock.Add(2 * time.Second)
	call(t, s, late, s.handleTogetherState, "GET", "/x", "", code, &st)
	if !st.Playing || !near(st.Position, 102) || st.Seq != seq+4 {
		t.Fatalf("seek while playing: %+v", st)
	}

	// Bad messages change nothing.
	for _, b := range []string{`{"action":"rewind"}`, `{"action":"seek"}`, `nope`} {
		if c := call(t, s, host, s.handleTogetherControl, "POST", "/x", b, code, nil); c != 400 {
			t.Fatalf("%s: %d", b, c)
		}
	}
	if c := call(t, s, other, s.handleTogetherControl, "POST", "/x", `{"action":"pause"}`, code, nil); c != 403 {
		t.Fatalf("control from outside the session: %d", c)
	}
	call(t, s, host, s.handleTogetherState, "GET", "/x", "", code, &st)
	if st.Seq != seq+4 || !st.Playing {
		t.Fatalf("after bad messages: %+v", st)
	}

	// Leave: that person is gone and can't control it any more.
	if c := call(t, s, late, s.handleTogetherLeave, "POST", "/x", "", code, nil); c != 200 {
		t.Fatal(c)
	}
	if c := call(t, s, late, s.handleTogetherControl, "POST", "/x", `{"action":"pause"}`, code, nil); c != 403 {
		t.Fatalf("control after leaving: %d", c)
	}
	call(t, s, host, s.handleTogetherState, "GET", "/x", "", code, &st)
	if !reflect.DeepEqual(st.People, []string{"Daniel", "Sam"}) {
		t.Fatalf("after leave: %+v", st.People)
	}

	// Someone who stops polling (closed the tab, lost the network) drops out.
	clock = clock.Add(togetherIdle - time.Second)
	call(t, s, host, s.handleTogetherState, "GET", "/x", "", code, &st)
	clock = clock.Add(2 * time.Second)
	call(t, s, host, s.handleTogetherState, "GET", "/x", "", code, &st)
	if !reflect.DeepEqual(st.People, []string{"Daniel"}) {
		t.Fatalf("after friend went quiet: %+v", st.People)
	}

	// The last one out ends the session.
	call(t, s, host, s.handleTogetherLeave, "POST", "/x", "", code, nil)
	if c := call(t, s, friend, s.handleTogetherJoin, "POST", "/x", "", code, nil); c != 404 {
		t.Fatalf("join after everyone left: %d", c)
	}
	if n := len(s.together.m); n != 0 {
		t.Fatalf("%d sessions left", n)
	}
}

// Nothing about solo playback depends on a session: without one, there is
// no state, and starting one doesn't touch anyone's watch progress.
func TestWatchTogetherLeavesSoloAlone(t *testing.T) {
	s, u := testServer(t)
	if _, err := s.db.W.Exec(`INSERT INTO media_files(id, item_id, library_id, path, size, mtime) VALUES (1, 10, 1, '/m/Heat.mkv', 10, 1)`); err != nil {
		t.Fatal(err)
	}
	if len(s.together.m) != 0 {
		t.Fatal("sessions exist before anyone started one")
	}
	if c := call(t, s, u, s.handleTogetherState, "GET", "/x", "", map[string]string{"code": "K7QM-2XPA"}, nil); c != 404 {
		t.Fatalf("state with no session: %d", c)
	}
	var st TogetherState
	call(t, s, u, s.handleTogetherCreate, "POST", "/api/together", `{"itemId":10,"position":30}`, nil, &st)
	call(t, s, u, s.handleTogetherControl, "POST", "/x", `{"action":"play"}`, map[string]string{"code": st.Code}, nil)
	var n int
	s.db.R.QueryRow(`SELECT COUNT(*) FROM watch_state`).Scan(&n)
	if n != 0 {
		t.Fatalf("watch-together wrote %d watch_state rows", n)
	}
}
