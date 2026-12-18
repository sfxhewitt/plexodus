package api

import (
	"context"
	"log"
	"net/http"
	"time"

	"github.com/sfxhewitt/plexodus/internal/auth"
	"github.com/sfxhewitt/plexodus/internal/db"
)

const (
	// Scrub previews are made ahead for this many episodes of each show in
	// Up Next, counting the one on the card.
	thumbsAheadEpisodes = 3
	thumbsAheadEvery    = 10 * time.Minute
	// Only for people who have watched something this recently.
	thumbsAheadActiveDays = 30
)

type aheadFile struct {
	id       int64
	path     string
	duration float64
	probed   bool
}

// thumbsAhead keeps the scrub previews of the coming episodes made: for
// every show in someone's Up Next, the episode on the card and the couple
// after it. Never the whole library, and nothing already watched. Films in
// Up Next have been played, which makes theirs.
func (s *Server) thumbsAhead(ctx context.Context) {
	select {
	case <-ctx.Done():
		return
	case <-time.After(2 * time.Minute):
	}
	tick := time.NewTicker(thumbsAheadEvery)
	defer tick.Stop()
	for {
		if n := s.queueThumbsAhead(ctx); n > 0 {
			log.Printf("thumbs: %d upcoming episode(s) from Up Next queued", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// queueThumbsAhead queues what thumbsAhead wants and isn't made yet.
func (s *Server) queueThumbsAhead(ctx context.Context) int {
	files, err := s.upNextAheadFiles(ctx)
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("thumbs: looking through Up Next: %v", err)
		}
		return 0
	}
	n := 0
	for _, f := range files {
		if _, ok := s.thumbs.Meta(f.id); ok {
			continue
		}
		if f.duration < 60 && !f.probed {
			// Not played yet, so its length isn't known: ask the file.
			pctx, cancel := context.WithTimeout(ctx, 45*time.Second)
			s.prober.ProbeNow(pctx, f.id, f.path)
			cancel()
			s.db.R.QueryRowContext(ctx, `SELECT COALESCE(duration, 0) FROM media_files WHERE id = ?`, f.id).Scan(&f.duration)
		}
		if s.thumbs.Ahead(s.baseCtx, f.id, f.path, f.duration) {
			n++
		}
	}
	return n
}

// upNextAheadFiles lists the files of the coming episodes of every show in
// Up Next, for everyone who has watched something lately, most recent
// viewer first.
func (s *Server) upNextAheadFiles(ctx context.Context) ([]aheadFile, error) {
	uids, err := s.queryIDs(ctx, `SELECT user_id FROM watch_state WHERE updated_at > ? GROUP BY user_id ORDER BY MAX(updated_at) DESC`,
		db.Now()-thumbsAheadActiveDays*86400)
	if err != nil {
		return nil, err
	}
	var out []aheadFile
	seen := map[int64]bool{}
	for _, uid := range uids {
		u, err := s.auth.ByID(ctx, uid)
		if err != nil {
			continue
		}
		r, err := http.NewRequestWithContext(auth.WithUser(ctx, u), "GET", "/", nil)
		if err != nil {
			return nil, err
		}
		cards, err := s.upNext(r)
		if err != nil {
			return nil, err
		}
		for _, c := range cards {
			if c.Kind != "episode" || c.ShowID == 0 || c.SeasonNumber == nil || c.EpisodeNumber == nil {
				continue
			}
			// The biggest copy of each episode, as the player picks.
			rows, err := s.db.R.QueryContext(ctx, `SELECT f.id, f.path, COALESCE(f.duration, 0), f.probed_at IS NOT NULL
				FROM (SELECT e.id, e.season_number * 10000 + e.episode_number AS n FROM items e
					WHERE e.kind = 'episode' AND e.parent_id IN (SELECT id FROM items WHERE parent_id = ?1 AND kind = 'season')
					AND e.season_number > 0 AND e.season_number * 10000 + e.episode_number >= ?2
					AND NOT EXISTS (SELECT 1 FROM watch_state w WHERE w.user_id = ?3 AND w.item_id = e.id AND w.watched = 1)
					ORDER BY e.season_number, e.episode_number LIMIT ?4) x
				JOIN media_files f ON f.id = (SELECT id FROM media_files WHERE item_id = x.id ORDER BY size DESC LIMIT 1)
				ORDER BY x.n`,
				c.ShowID, *c.SeasonNumber*10000+*c.EpisodeNumber, uid, thumbsAheadEpisodes)
			if err != nil {
				return nil, err
			}
			for rows.Next() {
				var f aheadFile
				if err := rows.Scan(&f.id, &f.path, &f.duration, &f.probed); err != nil {
					rows.Close()
					return nil, err
				}
				if !seen[f.id] {
					seen[f.id] = true
					out = append(out, f)
				}
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}
