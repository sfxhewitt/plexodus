package plex

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/sfxhewitt/plexodus/internal/db"
)

// Friends' Plex history, copied into their own Plexodus accounts.
//
// Someone who signs in with Plex gets an account linked to their plex.tv
// id. The Plex server keeps every account's play history, and the owner's
// token can read all of it, so what a friend has watched in Plex is marked
// watched in their account here and listed in their History, with nothing
// needed from them.
//
// A resume point is different: only the friend's own token gets their
// "where I stopped" back from the Plex server, and only their token reads
// their plex.tv Watchlist. Sign in with Plex hands us that token, so it is
// kept (on this server only, never sent to an app) and used for those two
// things. A friend who signed in before this existed has no token saved
// until they next sign in; until then they get watched status and history.
//
// It all lands on the account's main profile: Plex knows one person per
// account, and so does this. Nothing is ever written to Plex.

const (
	friendsCursorKey = "plex_friends_cursor"
	// How long a friend's token for this Plex server is used before plex.tv
	// is asked for it again.
	friendAccessFor = 24 * time.Hour
	// A friend's whole history is applied this many plays at a time.
	friendBatch = 500
)

// FriendStatus is one friend's copy, for Settings.
type FriendStatus struct {
	Name string `json:"name"`
	// Full is true when the friend's own sign-in is saved, so resume points
	// and their Plex Watchlist are copied as well as what they've watched.
	Full     bool             `json:"full"`
	SyncedAt int64            `json:"syncedAt,omitempty"` // unix seconds
	Plays    int              `json:"plays"`              // plays copied from Plex so far
	Error    string           `json:"error,omitempty"`
	List     *WatchlistStatus `json:"watchlist,omitempty"`
}

// FriendsEnabled reports whether friends' history is copied (the default).
func (s *Syncer) FriendsEnabled(ctx context.Context) bool {
	return s.db.Setting(ctx, "plex_friends_sync") != "off"
}

// ServerAccount is one of the Plex server's own accounts: the owner (id 1) and
// everyone it is shared with (their plex.tv id).
type ServerAccount struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// Accounts lists the Plex server's accounts.
func (c *Client) Accounts(ctx context.Context) ([]ServerAccount, error) {
	var out struct {
		MediaContainer struct {
			Account []ServerAccount `json:"Account"`
		} `json:"MediaContainer"`
	}
	err := c.get(ctx, "/accounts", nil, &out)
	return out.MediaContainer.Account, err
}

type friend struct {
	uid         int64
	plexID      int64
	plexName    string
	name        string
	token       string
	access      string
	accessAt    int64
	backfilled  bool
	deckAt      int64
	listNext    int64
	accountID   int64 // the friend's account id on the Plex server
	plays       int   // copied this run
	err         string
	refused     string // the saved token, once plex.tv has refused it
	lastErr     string
	listStatus  *WatchlistStatus
	listChanged bool
}

const friendsQuery = `SELECT u.id, u.plex_id, COALESCE(u.plex_username, ''), COALESCE(NULLIF(u.display_name, ''), u.username),
	COALESCE(f.token, ''), COALESCE(f.access_token, ''), COALESCE(f.access_at, 0), COALESCE(f.backfilled, 0),
	COALESCE(f.deck_at, 0), COALESCE(f.watchlist_next, 0), COALESCE(f.error, '')
	FROM users u LEFT JOIN plex_friends f ON f.user_id = u.id
	WHERE u.plex_id IS NOT NULL AND u.parent_id IS NULL AND u.is_admin = 0 AND u.id <> ? ORDER BY u.id`

func (s *Syncer) friends(ctx context.Context) ([]*friend, error) {
	owner, _ := s.syncUser(ctx)
	rows, err := s.db.R.QueryContext(ctx, friendsQuery, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*friend
	for rows.Next() {
		f := &friend{}
		if err := rows.Scan(&f.uid, &f.plexID, &f.plexName, &f.name, &f.token, &f.access, &f.accessAt, &f.backfilled, &f.deckAt, &f.listNext, &f.lastErr); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// FriendsStatus lists the friends whose Plex history is copied.
func (s *Syncer) FriendsStatus(ctx context.Context) []FriendStatus {
	owner, _ := s.syncUser(ctx)
	rows, err := s.db.R.QueryContext(ctx, `SELECT COALESCE(NULLIF(u.display_name, ''), u.username), COALESCE(f.token, '') <> '',
		COALESCE(f.synced_at, 0), COALESCE(f.plays, 0), COALESCE(f.error, ''), COALESCE(f.watchlist, '')
		FROM users u LEFT JOIN plex_friends f ON f.user_id = u.id
		WHERE u.plex_id IS NOT NULL AND u.parent_id IS NULL AND u.is_admin = 0 AND u.id <> ? ORDER BY u.username COLLATE NOCASE`, owner)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []FriendStatus
	for rows.Next() {
		var f FriendStatus
		var list string
		if rows.Scan(&f.Name, &f.Full, &f.SyncedAt, &f.Plays, &f.Error, &list) != nil {
			continue
		}
		if list != "" {
			var wl WatchlistStatus
			if json.Unmarshal([]byte(list), &wl) == nil {
				wl.Waiting = nil // the owner doesn't need each friend's list of titles
				f.List = &wl
			}
		}
		out = append(out, f)
	}
	return out
}

// SetFriendToken saves the plex.tv token a friend just signed in with and
// brings their history over straight away.
func (s *Syncer) SetFriendToken(ctx context.Context, uid int64, token string) error {
	token = strings.TrimSpace(token)
	if token == "" || !s.FriendsEnabled(ctx) {
		return nil // switched off: no sign-in is kept
	}
	_, err := s.db.W.ExecContext(ctx, `INSERT INTO plex_friends(user_id, token) VALUES(?, ?)
		ON CONFLICT(user_id) DO UPDATE SET access_token = CASE WHEN plex_friends.token = excluded.token THEN plex_friends.access_token ELSE NULL END,
			token = excluded.token, error = '', watchlist_next = 0`, uid, token)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.friendsNow = true
	s.mu.Unlock()
	select {
	case s.friendKick <- struct{}{}:
	default:
	}
	return nil
}

// SetFriendsEnabled switches the copy on or off. Off also drops every saved
// sign-in; friends' are saved again as they next sign in with Plex.
func (s *Syncer) SetFriendsEnabled(ctx context.Context, on bool) error {
	v := "on"
	if !on {
		v = "off"
		if _, err := s.db.W.ExecContext(ctx, `UPDATE plex_friends SET token = NULL, access_token = NULL`); err != nil {
			return err
		}
	}
	return s.db.SetSetting(ctx, "plex_friends_sync", v)
}

// ForgetFriendToken drops a friend's saved sign-in (their Plex share ended).
func (s *Syncer) ForgetFriendToken(ctx context.Context, uid int64) {
	s.db.W.ExecContext(ctx, `UPDATE plex_friends SET token = NULL, access_token = NULL WHERE user_id = ?`, uid)
}

// startFriends copies friends' history in the background, unless a copy is
// already running.
func (s *Syncer) startFriends(ctx context.Context) {
	if !s.FriendsEnabled(ctx) {
		return
	}
	s.mu.Lock()
	if s.friendsRunning {
		s.mu.Unlock()
		return
	}
	s.friendsRunning = true
	now := s.friendsNow
	s.friendsNow = false
	s.mu.Unlock()
	go func() {
		defer func() {
			s.mu.Lock()
			s.friendsRunning = false
			s.mu.Unlock()
		}()
		c, pm := s.client(ctx)
		if !c.Configured() || (s.busy != nil && s.busy()) {
			return
		}
		fctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
		defer cancel()
		if err := s.syncFriends(fctx, c, pm, now); err != nil {
			log.Printf("plex friends sync: %v", err)
		}
	}()
}

// serverAccounts is the Plex server's account list, remembered for an hour.
// It is only a help for matching by name; without it friends are matched by
// their plex.tv id alone.
func (s *Syncer) serverAccounts(ctx context.Context, c *Client) map[int64]string {
	s.mu.Lock()
	m, at := s.accounts, s.accountsAt
	s.mu.Unlock()
	if m != nil && time.Since(at) < time.Hour {
		return m
	}
	list, err := c.Accounts(ctx)
	m = map[int64]string{}
	if err == nil {
		for _, a := range list {
			m[a.ID] = a.Name
		}
	}
	s.mu.Lock()
	s.accounts, s.accountsAt = m, time.Now()
	s.mu.Unlock()
	return m
}

// syncFriends copies each friend's Plex plays, and for friends whose
// sign-in is saved their resume points and Plex Watchlist. listsNow copies
// the watchlists even if they aren't due.
func (s *Syncer) syncFriends(ctx context.Context, c *Client, pm PathMap, listsNow bool) error {
	friends, err := s.friends(ctx)
	if err != nil || len(friends) == 0 {
		return err
	}

	// Which Plex server account is which friend: Plex numbers a shared
	// account by its plex.tv id; failing that, the same name.
	accounts := s.serverAccounts(ctx, c)
	byAccount := map[int64]*friend{}
	for _, f := range friends {
		f.accountID = f.plexID
		if _, known := accounts[f.plexID]; !known && f.plexName != "" {
			for id, name := range accounts {
				if id > 1 && byAccount[id] == nil && strings.EqualFold(name, f.plexName) {
					f.accountID = id
					break
				}
			}
		}
		byAccount[f.accountID] = f
	}

	// One request covers every friend's plays since the last run.
	started := time.Now().Unix()
	since, _ := strconv.ParseInt(s.db.Setting(ctx, friendsCursorKey), 10, 64)
	recent := map[*friend][]HistoryEntry{}
	if since > 0 {
		err := c.History(ctx, since-15*60, func(page []HistoryEntry) error {
			for _, h := range page {
				if f := byAccount[h.AccountID]; f != nil && !OwnerPlay(h) && playable(h) {
					recent[f] = append(recent[f], h)
				}
			}
			return nil
		})
		if err != nil {
			return fmt.Errorf("history: %w", err)
		}
	}

	var machine string
	for _, f := range friends {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		plays := recent[f]
		if !f.backfilled {
			// First time: everything they have ever watched on this server.
			plays = nil
			if err := c.HistoryOf(ctx, f.accountID, 1, func(page []HistoryEntry) error {
				for _, h := range page {
					if playable(h) {
						plays = append(plays, h)
					}
				}
				return nil
			}); err != nil {
				f.err = "couldn't read their Plex history: " + err.Error()
				s.saveFriend(ctx, f, started)
				continue
			}
		}
		n, err := s.applyFriendPlays(ctx, c, pm, f.uid, plays)
		f.plays += n
		if err != nil {
			f.err = err.Error()
			s.saveFriend(ctx, f, started)
			continue
		}
		if !f.backfilled {
			f.backfilled = true
			log.Printf("plex friends sync: %s: %d past plays copied from Plex", f.name, n)
		}

		if f.token != "" {
			if machine == "" {
				machine = s.machine(ctx, c)
			}
			s.friendOwnState(ctx, c, pm, f, machine, started, listsNow)
		}
		s.saveFriend(ctx, f, started)
		if f.plays > 0 || f.listChanged {
			// Watched titles leave their watchlist, as they do for a play here.
			if _, err := s.db.PruneWatchlist(ctx, f.uid, false); err != nil {
				log.Printf("plex friends sync: watchlist: %v", err)
			}
			// Their Home is rebuilt (the watchlist copy asks for that itself).
			if s.WatchlistChanged != nil && !f.listChanged {
				s.WatchlistChanged(f.uid)
			}
		}
	}
	return s.db.SetSetting(ctx, friendsCursorKey, strconv.FormatInt(started, 10))
}

func playable(h HistoryEntry) bool {
	return h.ViewedAt > 0 && h.RatingKey != "" && (h.Type == "" || h.Type == "movie" || h.Type == "episode")
}

// machine is the Plex server's identifier, to find it among a friend's servers.
func (s *Syncer) machine(ctx context.Context, c *Client) string {
	s.mu.Lock()
	id := s.machineID
	s.mu.Unlock()
	if id != "" {
		return id
	}
	id, err := c.Identity(ctx)
	if err != nil {
		return ""
	}
	s.mu.Lock()
	s.machineID = id
	s.mu.Unlock()
	return id
}

// friendOwnState copies what only the friend's own sign-in can read: where
// they stopped in what they are part-way through, and their Plex Watchlist.
func (s *Syncer) friendOwnState(ctx context.Context, c *Client, pm PathMap, f *friend, machine string, started int64, listsNow bool) {
	if s.Account == nil {
		return
	}
	acct := s.Account(ctx)
	if f.access == "" || started-f.accessAt > int64(friendAccessFor/time.Second) {
		if machine == "" {
			f.err = "couldn't ask the Plex server which server it is"
			return
		}
		res, err := acct.Resources(ctx, f.token)
		if errors.Is(err, ErrBadToken) {
			f.refused, f.token, f.access = f.token, "", ""
			f.err = "their Plex sign-in has expired; resume points and their Plex Watchlist come back when they next sign in with Plex"
			return
		}
		if err != nil {
			f.err = "plex.tv: " + err.Error()
			return
		}
		f.access = ""
		for _, r := range res {
			if r.ClientIdentifier == machine {
				if f.access = r.AccessToken; f.access == "" {
					f.access = f.token
				}
			}
		}
		if f.access == "" {
			f.err = "this server is no longer shared with their Plex account"
			return
		}
		f.accessAt = started
	}

	fc := c.WithToken(f.access)
	deck, err := fc.OnDeck(ctx)
	switch {
	case errors.Is(err, ErrUnauthorized):
		f.access = "" // asked for afresh next time
		f.err = "the Plex server didn't accept their sign-in; trying again shortly"
	case err != nil:
		f.err = "couldn't read their resume points: " + err.Error()
	default:
		seen := map[string]int64{}
		var moved []Metadata
		for _, m := range deck {
			// Only what moved since the last look; the rest was applied then.
			if m.ViewOffset > 0 && (m.LastViewedAt == 0 || f.deckAt == 0 || m.LastViewedAt >= f.deckAt-15*60) {
				seen[m.RatingKey] = m.LastViewedAt
				moved = append(moved, m)
			}
		}
		if len(moved) > 0 {
			n, err := s.apply(ctx, f.uid, moved, seen, pm)
			f.plays += n
			if err != nil {
				f.err = err.Error()
				return
			}
		}
		f.deckAt = started
	}

	if listsNow || started >= f.listNext {
		wait := watchlistInterval
		st, err := s.copyWatchlistFor(ctx, c, pm, f.uid, f.token)
		if err != nil {
			st.Error = err.Error()
			if errors.Is(err, ErrBadToken) {
				st.Error = "Plex didn't accept their sign-in for the Watchlist"
				wait = watchlistRefusedWait
			}
		}
		st.At = started
		f.listStatus, f.listChanged = &st, st.Added > 0
		f.listNext = started + int64(wait/time.Second)
	}
}

// saveFriend records where a friend's copy has got to.
func (s *Syncer) saveFriend(ctx context.Context, f *friend, at int64) {
	var list any
	if f.listStatus != nil {
		if b, err := json.Marshal(f.listStatus); err == nil {
			list = string(b)
		}
	}
	null := func(v string) any {
		if v == "" {
			return nil
		}
		return v
	}
	// A sign-in while this ran saved a newer token: that one stays, and the
	// server token worked out for the old one is dropped.
	_, err := s.db.W.ExecContext(ctx, `INSERT INTO plex_friends(user_id, access_token, access_at, backfilled, deck_at, watchlist_next, plays, synced_at, error, watchlist)
		VALUES(?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10)
		ON CONFLICT(user_id) DO UPDATE SET
			access_token = CASE WHEN plex_friends.token IS ?11 AND ?12 = '' THEN ?2 ELSE NULL END,
			token = CASE WHEN ?12 <> '' AND plex_friends.token = ?12 THEN NULL ELSE plex_friends.token END,
			access_at = ?3, backfilled = ?4, deck_at = ?5,
			watchlist_next = CASE WHEN plex_friends.token IS ?11 THEN ?6 ELSE 0 END,
			plays = plex_friends.plays + ?7, synced_at = ?8, error = ?9, watchlist = COALESCE(?10, plex_friends.watchlist)`,
		f.uid, null(f.access), f.accessAt, f.backfilled, f.deckAt, f.listNext, f.plays, at, f.err, list, null(f.token+f.refused), f.refused)
	if err != nil {
		log.Printf("plex friends sync: %s: %v", f.name, err)
	}
	if f.err != "" && f.err != f.lastErr {
		log.Printf("plex friends sync: %s: %s", f.name, f.err)
	}
}

// applyFriendPlays marks what a friend watched in Plex as watched in their
// account and adds each play to their History. It reports how many plays
// changed something.
func (s *Syncer) applyFriendPlays(ctx context.Context, c *Client, pm PathMap, uid int64, plays []HistoryEntry) (int, error) {
	if len(plays) == 0 {
		return 0, nil
	}
	// Titles Plex has that were never linked (they arrived after the
	// import) are linked by file path first; that needs the item from Plex.
	var unlinked []string
	seen := map[string]bool{}
	for _, h := range plays {
		if seen[h.RatingKey] {
			continue
		}
		seen[h.RatingKey] = true
		var n int
		s.db.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM plex_links WHERE rating_key = ?`, h.RatingKey).Scan(&n)
		if n == 0 {
			unlinked = append(unlinked, h.RatingKey)
		}
	}
	for i := 0; i < len(unlinked); i += 50 {
		items, err := c.Items(ctx, unlinked[i:min(i+50, len(unlinked))])
		if err != nil {
			if ctx.Err() != nil {
				return 0, ctx.Err()
			}
			continue // deleted from Plex since they watched it
		}
		if err := s.db.Tx(ctx, func(tx *sql.Tx) error {
			for j := range items {
				if _, err := matchItems(tx, &items[j], pm); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return 0, err
		}
	}

	// Oldest first, so the newest play is the state that is left.
	sort.SliceStable(plays, func(a, b int) bool { return plays[a].ViewedAt < plays[b].ViewedAt })
	changed := 0
	for i := 0; i < len(plays); i += friendBatch {
		batch := plays[i:min(i+friendBatch, len(plays))]
		err := s.db.Tx(ctx, func(tx *sql.Tx) error {
			for _, h := range batch {
				ids, err := queryIDs(tx, `SELECT item_id FROM plex_links WHERE rating_key = ?`, h.RatingKey)
				if err != nil {
					return err
				}
				for _, id := range ids {
					ok, err := applyWatched(tx, uid, id, h.ViewedAt)
					if err != nil {
						return err
					}
					if ok {
						changed++
					}
					if err := db.RecordPlay(ctx, tx, uid, id, h.ViewedAt, playLength(tx, id), "plex"); err != nil {
						return err
					}
				}
			}
			return nil
		})
		if err != nil {
			return changed, err
		}
	}
	return changed, nil
}

// applyWatched records one finished play from Plex's history, unless the
// account already has something as new: progress made in Plexodus, or the
// same play copied before.
func applyWatched(tx *sql.Tx, uid, itemID, at int64) (bool, error) {
	var updated int64
	err := tx.QueryRow(`SELECT updated_at FROM watch_state WHERE user_id = ? AND item_id = ?`, uid, itemID).Scan(&updated)
	if err == nil && updated >= at {
		return false, nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	res, err := tx.Exec(`INSERT INTO watch_state(user_id, item_id, position, duration, watched, play_count, updated_at, played_at)
		SELECT ?1, ?2, 0, ?3, 1, 1, ?4, ?4 WHERE EXISTS (SELECT 1 FROM items WHERE id = ?2)
		ON CONFLICT(user_id, item_id) DO UPDATE SET position = 0, watched = 1, play_count = watch_state.play_count + 1,
			duration = CASE WHEN watch_state.duration > 0 THEN watch_state.duration ELSE excluded.duration END,
			updated_at = excluded.updated_at, played_at = MAX(watch_state.played_at, excluded.played_at)`,
		uid, itemID, playLength(tx, itemID), at)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}
