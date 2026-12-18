package api

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/sfxhewitt/plexodus/internal/db"
	"github.com/sfxhewitt/plexodus/internal/thumbs"
)

// Scrub previews are made ahead for the coming episodes of a show in Up
// Next: the one on the card and the two after it, never the ones already
// watched, and nothing from shows that aren't in Up Next.
func TestThumbsAheadFiles(t *testing.T) {
	s, u := testServer(t)
	now := db.Now()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := s.db.W.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	show := func(id int64, title string) {
		exec(`INSERT INTO items(id, library_id, kind, guid, title, sort_title, added_at, updated_at) VALUES (?, 1, 'show', ?, ?, ?, 0, 0)`,
			id, "s"+title, title, title)
		exec(`INSERT INTO items(id, library_id, kind, guid, title, sort_title, parent_id, season_number, added_at, updated_at)
			VALUES (?, 1, 'season', ?, 'Season', 'season', ?, 1, 0, 0)`, id+1, "x"+itoa(id), id)
	}
	// episode n of the show, with a file whose id is the episode's id + 5000
	episode := func(showID int64, n int, size int64) int64 {
		id := showID + 10 + int64(n)
		exec(`INSERT INTO items(id, library_id, kind, guid, title, sort_title, parent_id, season_number, episode_number, added_at, updated_at)
			VALUES (?, 1, 'episode', ?, 'Ep', 'ep', ?, 1, ?, 0, 0)`, id, "e"+itoa(id), showID+1, n)
		exec(`INSERT INTO media_files(id, item_id, library_id, path, size, mtime, duration, probed_at) VALUES (?, ?, 1, ?, ?, 0, 1500, 1)`,
			id+5000, id, "/m/"+itoa(id)+".mkv", size)
		return id
	}
	show(1000, "watching")
	var eps []int64
	for n := 1; n <= 6; n++ {
		eps = append(eps, episode(1000, n, 100))
	}
	// A smaller second copy of episode 2: the big one is what plays.
	exec(`INSERT INTO media_files(id, item_id, library_id, path, size, mtime, duration, probed_at) VALUES (9999, ?, 1, '/m/small.mkv', 5, 0, 1500, 1)`, eps[1])
	exec(`INSERT INTO watch_state(user_id, item_id, position, duration, watched, updated_at) VALUES (?, ?, 0, 1500, 1, ?)`, u.ID, eps[0], now-86400)
	show(2000, "untouched")
	episode(2000, 1, 100)

	files, err := s.upNextAheadFiles(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var got []int64
	for _, f := range files {
		got = append(got, f.id)
	}
	want := []int64{eps[1] + 5000, eps[2] + 5000, eps[3] + 5000}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
		t.Fatalf("files = %v, want %v", got, want)
	}
}

// The whole way: an episode coming up in Up Next gets its sheets without
// being played.
func TestThumbsAheadMakes(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}
	s, u := testServer(t)
	s.thumbs = thumbs.New(ff, filepath.Join(t.TempDir(), "thumbs"))
	src := filepath.Join(t.TempDir(), "ep2.mkv")
	if out, err := exec.Command(ff, "-v", "error", "-f", "lavfi", "-i", "testsrc=size=320x180:rate=1", "-t", "120",
		"-g", "5", "-c:v", "libx264", "-preset", "ultrafast", src).CombinedOutput(); err != nil {
		t.Fatalf("make source: %v %s", err, out)
	}
	ins := func(q string, args ...any) {
		t.Helper()
		if _, err := s.db.W.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	ins(`INSERT INTO items(id, library_id, kind, guid, title, sort_title, added_at, updated_at) VALUES (1000, 1, 'show', 's', 'S', 's', 0, 0)`)
	ins(`INSERT INTO items(id, library_id, kind, guid, title, sort_title, parent_id, season_number, added_at, updated_at) VALUES (1001, 1, 'season', 'x', 'Season', 'season', 1000, 1, 0, 0)`)
	for n := int64(1); n <= 2; n++ {
		ins(`INSERT INTO items(id, library_id, kind, guid, title, sort_title, parent_id, season_number, episode_number, added_at, updated_at)
			VALUES (?, 1, 'episode', ?, 'Ep', 'ep', 1001, 1, ?, 0, 0)`, 1010+n, "e"+itoa(n), n)
	}
	ins(`INSERT INTO media_files(id, item_id, library_id, path, size, mtime, duration, probed_at) VALUES (7000, 1012, 1, ?, 100, 0, 120, 1)`, src)
	ins(`INSERT INTO watch_state(user_id, item_id, position, duration, watched, updated_at) VALUES (?, 1011, 0, 120, 1, ?)`, u.ID, db.Now()-3600)

	if n := s.queueThumbsAhead(context.Background()); n != 1 {
		t.Fatalf("queued %d, want 1", n)
	}
	deadline := time.Now().Add(30 * time.Second)
	for {
		if meta, ok := s.thumbs.Meta(7000); ok {
			if meta.Count != 12 {
				t.Fatalf("meta = %+v", meta)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("sheets never made")
		}
		time.Sleep(100 * time.Millisecond)
	}
	if _, err := os.Stat(s.thumbs.Sheet(7000, 0)); err != nil {
		t.Fatal(err)
	}
	// Made already: nothing more to queue.
	if n := s.queueThumbsAhead(context.Background()); n != 0 {
		t.Fatalf("queued %d again", n)
	}
}
