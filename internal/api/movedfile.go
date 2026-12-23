package api

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/sfxhewitt/plexodus/internal/scanner"
)

// A file that was replaced on the drive after the library listed it (a
// better copy of a new episode, a rename) leaves a title that cannot play
// until the next scan reaches its folder. When someone presses play on one,
// look at its folder there and then and play what is in it now.

const (
	msgFileGone   = "This file is no longer on the drive, and nothing has replaced it yet."
	msgFileMoving = "This file has moved on the drive. The library is being rescanned, so try again in a few minutes."
)

// fileMissing is true only when the file is plainly not there: its folder
// (or, for an episode whose season folder went too, its show's folder) still
// answers. A mount that has dropped, or a drive that errors, is not
// "missing": the regular scans never delete on that, and nor does this.
// dir is the folder to look in for a replacement, or "" when that would
// mean listing a whole library.
func (s *Server) fileMissing(ctx context.Context, libID int64, path string) (missing bool, dir string) {
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		return false, ""
	}
	lib, err := scanner.LoadLibrary(ctx, s.db.R, libID)
	if err != nil {
		return false, ""
	}
	root := ""
	for _, r := range lib.Roots {
		if path != r && len(path) > len(r) && path[:len(r)+1] == r+string(filepath.Separator) {
			root = r
			break
		}
	}
	if root == "" {
		return false, ""
	}
	dir = filepath.Dir(path)
	for i := 0; i < 2 && dir != root; i++ {
		if fi, err := os.Stat(dir); err == nil && fi.IsDir() {
			return true, dir
		} else if !errors.Is(err, os.ErrNotExist) {
			return false, ""
		}
		dir = filepath.Dir(dir)
	}
	if dir == root {
		// Loose in the library's top folder: missing if that folder still
		// lists anything, but too big to rescan for one title.
		if entries, err := os.ReadDir(root); err == nil && len(entries) > 0 {
			return true, ""
		}
	}
	return false, ""
}

// replacement rescans dir and returns the title's file as it is now. ok is
// false when there is none, with the message for the person.
func (s *Server) replacement(ctx context.Context, fileID, itemID, libID int64, path, dir string) (newID int64, newPath string, msg string, ok bool) {
	if dir == "" || s.scanner == nil {
		return 0, "", msgFileGone, false
	}
	sctx, cancel := context.WithTimeout(s.baseCtx, 40*time.Second)
	defer cancel()
	res, err := s.scanner.Scan(sctx, libID, scanner.Options{Paths: []string{dir}, Full: true})
	if errors.Is(err, scanner.ErrBusy) {
		return 0, "", msgFileMoving, false
	}
	s.files.forget()
	log.Printf("play: %s is gone; rescanned %s: +%d -%d (err=%v)", path, dir, res.Added, res.Removed, err)

	rows, qerr := s.db.R.QueryContext(ctx, `SELECT id, path FROM media_files WHERE item_id = ? ORDER BY size DESC`, itemID)
	if qerr != nil {
		return 0, "", msgFileGone, false
	}
	type cand struct {
		id   int64
		path string
	}
	var cands []cand
	for rows.Next() {
		var c cand
		rows.Scan(&c.id, &c.path)
		cands = append(cands, c)
	}
	rows.Close()
	for _, c := range cands {
		if _, err := os.Stat(c.path); err == nil {
			// Pages opened before now still ask for the old file.
			s.movedFiles.Store(fileID, itemID)
			return c.id, c.path, "", true
		}
	}
	return 0, "", msgFileGone, false
}

// movedFile finds the file that took the place of one a rescan removed, for
// a page that still holds the old file's id.
func (s *Server) movedFile(ctx context.Context, oldID int64) (int64, bool) {
	item, ok := s.movedFiles.Load(oldID)
	if !ok {
		return 0, false
	}
	var id int64
	err := s.db.R.QueryRowContext(ctx, `SELECT id FROM media_files WHERE item_id = ? ORDER BY size DESC LIMIT 1`, item.(int64)).Scan(&id)
	return id, err == nil
}
