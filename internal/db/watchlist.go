package db

import (
	"context"
	"database/sql"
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
	var users []int64
	err := d.Tx(ctx, func(tx *sql.Tx) error {
		users = nil
		now := Now()
		// Remembered first, so a title that has gone can be explained.
		if _, err := tx.ExecContext(ctx, `INSERT INTO watchlist_removed(user_id, item_id, added_at, removed_at, reason)
			SELECT wl.user_id, wl.item_id, wl.added_at, ?3, 'watched' FROM watchlist AS wl
			WHERE (?1 = 0 OR wl.user_id = ?1) AND `+watchlistDone, uid, all, now); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `DELETE FROM watchlist AS wl WHERE (?1 = 0 OR wl.user_id = ?1) AND `+watchlistDone+`
			RETURNING user_id`, uid, all)
		if err != nil {
			return err
		}
		defer rows.Close()
		seen := map[int64]bool{}
		for rows.Next() {
			var u int64
			if err := rows.Scan(&u); err != nil {
				return err
			}
			if !seen[u] {
				seen[u] = true
				users = append(users, u)
			}
		}
		return rows.Err()
	})
	return users, err
}

// watchlistRemovedKept is how long a removal is remembered.
const watchlistRemovedKept = 90 * 86400

// RemoveFromWatchlist takes one title off a user's watchlist at their
// asking, and remembers that it was (reason "removed", or "key" for an
// access key).
func (d *DB) RemoveFromWatchlist(ctx context.Context, uid, itemID int64, reason string) error {
	return d.Tx(ctx, func(tx *sql.Tx) error {
		now := Now()
		if _, err := tx.ExecContext(ctx, `INSERT INTO watchlist_removed(user_id, item_id, added_at, removed_at, reason)
			SELECT user_id, item_id, added_at, ?3, ?4 FROM watchlist WHERE user_id = ?1 AND item_id = ?2`, uid, itemID, now, reason); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM watchlist_removed WHERE removed_at < ?`, now-watchlistRemovedKept); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM watchlist WHERE user_id = ? AND item_id = ?`, uid, itemID)
		return err
	})
}

// WatchlistRemoval is a title that left a watchlist.
type WatchlistRemoval struct {
	ID        int64  `json:"id"`
	Title     string `json:"title"`
	Year      int    `json:"year,omitempty"`
	AddedAt   int64  `json:"addedAt"`
	RemovedAt int64  `json:"removedAt"`
	Reason    string `json:"reason"` // watched | removed | key
}

// WatchlistRemovals lists what lately left a user's watchlist, newest first.
func (d *DB) WatchlistRemovals(ctx context.Context, uid int64, limit int) []WatchlistRemoval {
	list := []WatchlistRemoval{}
	rows, err := d.R.QueryContext(ctx, `SELECT r.item_id, i.title, COALESCE(i.year, 0), r.added_at, r.removed_at, r.reason
		FROM watchlist_removed r JOIN items i ON i.id = r.item_id
		WHERE r.user_id = ? ORDER BY r.removed_at DESC, r.rowid DESC LIMIT ?`, uid, limit)
	if err != nil {
		return list
	}
	defer rows.Close()
	for rows.Next() {
		var x WatchlistRemoval
		if rows.Scan(&x.ID, &x.Title, &x.Year, &x.AddedAt, &x.RemovedAt, &x.Reason) == nil {
			list = append(list, x)
		}
	}
	return list
}

// Watched says whether the user has already finished a film, or every
// episode of a show (specials aside).
func (d *DB) Watched(ctx context.Context, uid, itemID int64) bool {
	var done bool
	d.R.QueryRowContext(ctx, `SELECT `+watchlistDone+` FROM (SELECT ?1 AS user_id, ?3 AS item_id, 0 AS added_at) wl`,
		uid, true, itemID).Scan(&done)
	return done
}
