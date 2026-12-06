package scanner

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/sfxhewitt/plexodus/internal/db"
)

// A folder scan during a dropped mount (root empty) keeps the folder's
// files; with the root back, a folder that is really gone loses its files.
func TestFolderScanKeepsFilesWhenRootDrops(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	root := filepath.Join(dir, "films")
	film := filepath.Join(root, "Film (2020)")
	other := filepath.Join(root, "Other (2021)")
	for _, f := range []string{filepath.Join(film, "Film (2020).mkv"), filepath.Join(other, "Other (2021).mkv")} {
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	d, err := db.Open(filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	paths, _ := json.Marshal([]string{root})
	if _, err := d.W.Exec(`INSERT INTO libraries(id, name, kind, paths, created_at) VALUES (1, 'Films', 'movies', ?, 0)`, string(paths)); err != nil {
		t.Fatal(err)
	}
	files := func() int {
		var n int
		d.R.QueryRow(`SELECT COUNT(*) FROM media_files`).Scan(&n)
		return n
	}
	sc := New(d, 2)
	if _, err := sc.Scan(ctx, 1, Options{Full: true}); err != nil {
		t.Fatal(err)
	}
	if n := files(); n != 2 {
		t.Fatalf("after first scan: %d files, want 2", n)
	}

	// The mount drops: the root is there but empty.
	if err := os.RemoveAll(root); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatal(err)
	}
	sc.Scan(ctx, 1, Options{Paths: []string{film}})
	if n := files(); n != 2 {
		t.Fatalf("folder scan with an empty root: %d files, want 2 (nothing deleted)", n)
	}

	// The mount is back, and the film's folder really was deleted.
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other, "Other (2021).mkv"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	sc.Scan(ctx, 1, Options{Paths: []string{film}})
	if n := files(); n != 1 {
		t.Fatalf("folder scan of a deleted folder: %d files, want 1", n)
	}
}
