package db

import (
	"context"
)

// Watched titles leave the watchlist by themselves: a film once it has been
// watched, a show once every episode in the library has been (specials
// aside). A show that later gets new episodes comes back through Up Next,
// which doesn't need the watchlist.
//
// Someone can still put a title they've already seen on the list, to watch
// it again: it stays until it is watched after the day it was added.

// watchlistDone is the condition for a watchlist row (alias wl) being
// finished. ?2 = 1 ignores when it was added.
const watchlistDone = `(
	EXISTS (SELECT 1 FROM items i JOIN watch_state w ON w.item_id = i.id AND w.user_id = wl.user_id
		WHERE i.id = wl.item_id AND i.kind = 'movie' AND w.watched = 1 AND (?2 OR w.updated_at >= wl.added_at))
	OR (
		EXISTS (SELECT 1 FROM items i WHERE i.id = wl.item_id AND i.kind = 'show')
		AND NOT EXISTS (SELECT 1 FROM items se JOIN items e ON e.parent_id = se.id
			WHERE se.parent_id = wl.item_id AND se.kind = 'season' AND e.kind = 'episode' AND e.season_number > 0
			AND NOT EXISTS (SELECT 1 FROM watch_state w WHERE w.user_id = wl.user_id AND w.item_id = e.id AND w.watched = 1))
		AND EXISTS (SELECT 1 FROM items se JOIN items e ON e.parent_id = se.id
			JOIN watch_state w ON w.user_id = wl.user_id AND w.item_id = e.id AND w.watched = 1
			WHERE se.parent_id = wl.item_id AND se.kind = 'season' AND e.kind = 'episode' AND e.season_number > 0
			AND (?2 OR w.updated_at >= wl.added_at))
	))`

// PruneWatchlist takes finished titles off the watchlist of one user (or of
// everyone, with uid 0) and returns the users whose list changed. With all
// set, a title counts as finished whenever it was watched; otherwise only
// if it was watched since it was added.
func (d *DB) PruneWatchlist(ctx context.Context, uid int64, all bool) ([]int64, error) {
	rows, err := d.W.QueryContext(ctx, `DELETE FROM watchlist AS wl WHERE (?1 = 0 OR wl.user_id = ?1) AND `+watchlistDone+`
		RETURNING user_id`, uid, all)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	seen := map[int64]bool{}
	var users []int64
	for rows.Next() {
		var u int64
		if err := rows.Scan(&u); err != nil {
			return users, err
		}
		if !seen[u] {
			seen[u] = true
			users = append(users, u)
		}
	}
	return users, rows.Err()
}

// Watched says whether the user has already finished a film, or every
// episode of a show (specials aside).
func (d *DB) Watched(ctx context.Context, uid, itemID int64) bool {
	var done bool
	d.R.QueryRowContext(ctx, `SELECT `+watchlistDone+` FROM (SELECT ?1 AS user_id, ?3 AS item_id, 0 AS added_at) wl`,
		uid, true, itemID).Scan(&done)
	return done
}
