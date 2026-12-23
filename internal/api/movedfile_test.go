package api

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/sfxhewitt/plexodus/internal/scanner"
)

// An episode whose file was swapped for another on the drive after the scan
// plays the new file as soon as someone asks for it, as the same episode.
func TestReplacedFileIsFoundOnPlay(t *testing.T) {
	s, _ := testServer(t)
	s.scanner = scanner.New(s.db, 2)
	ctx := context.Background()
	root := t.TempDir()
	season := filepath.Join(root, "Dexter Resurrection", "Season 02")
	os.MkdirAll(season, 0o755)
	write := func(name string) string {
		p := filepath.Join(season, name)
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	write("Dexter.Resurrection.S02E08.1080p.mkv")
	old := write("Dexter.Resurrection.S02E09.720p.WEB.mkv")
	paths, _ := json.Marshal([]string{root})
	if _, err := s.db.W.Exec(`INSERT INTO libraries(id, name, kind, paths, created_at) VALUES (7, 'TV', 'shows', ?, 0)`, string(paths)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.scanner.Scan(ctx, 7, scanner.Options{}); err != nil {
		t.Fatal(err)
	}
	var fileID, itemID int64
	if err := s.db.R.QueryRow(`SELECT id, item_id FROM media_files WHERE path = ?`, old).Scan(&fileID, &itemID); err != nil {
		t.Fatal(err)
	}
	if missing, _ := s.fileMissing(ctx, 7, old); missing {
		t.Fatal("a file that is there was called missing")
	}

	// The drive's owner replaces the episode with a better copy.
	os.Remove(old)
	better := write("Dexter.Resurrection.S02E09.1080p.REPACK.mkv")
	missing, dir := s.fileMissing(ctx, 7, old)
	if !missing || dir != season {
		t.Fatalf("missing=%v dir=%q, want the season folder", missing, dir)
	}
	newID, newPath, msg, ok := s.replacement(ctx, fileID, itemID, 7, old, dir)
	if !ok || newPath != better {
		t.Fatalf("replacement = %q ok=%v (%s), want %q", newPath, ok, msg, better)
	}
	var newItem int64
	s.db.R.QueryRow(`SELECT item_id FROM media_files WHERE id = ?`, newID).Scan(&newItem)
	if newItem != itemID {
		t.Errorf("the new file is item %d, want the same episode %d (its watch state and place in Up Next)", newItem, itemID)
	}
	// A page that still holds the old file's id is sent to the new one.
	if id, ok := s.movedFile(ctx, fileID); !ok || id != newID {
		t.Errorf("old file id leads to %d ok=%v, want %d", id, ok, newID)
	}
	var n int
	s.db.R.QueryRow(`SELECT COUNT(*) FROM media_files WHERE library_id = 7`).Scan(&n)
	if n != 2 {
		t.Errorf("%d files listed, want 2 (episode 8 untouched, one episode 9)", n)
	}

	// Gone with nothing in its place: said plainly, and the dead entry goes.
	os.Remove(better)
	missing, dir = s.fileMissing(ctx, 7, better)
	if _, _, msg, ok := s.replacement(ctx, newID, itemID, 7, better, dir); !missing || ok || msg != msgFileGone {
		t.Errorf("missing=%v ok=%v msg=%q, want the file reported gone", missing, ok, msg)
	}

	// A mount that has dropped is not "missing": nothing is rescanned or removed.
	other := filepath.Join(t.TempDir(), "unmounted")
	p2, _ := json.Marshal([]string{other})
	s.db.W.Exec(`INSERT INTO libraries(id, name, kind, paths, created_at) VALUES (8, 'TV2', 'shows', ?, 0)`, string(p2))
	if missing, _ := s.fileMissing(ctx, 8, filepath.Join(other, "Show", "Season 01", "Show.S01E01.mkv")); missing {
		t.Error("a file on a dropped mount was called missing")
	}
}
