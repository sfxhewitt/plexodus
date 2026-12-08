package trakt

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/sfxhewitt/plexodus/internal/db"
)

const (
	// How often each linked account is checked (one small request when
	// nothing changed on Trakt and nothing was played here).
	syncInterval = 15 * time.Minute
	// A play Trakt already has within this long of ours is the same play
	// (Plex's own Trakt scrobbler, another app, or an earlier link).
	sameplay = 24 * 3600
	// Plays per request when history is sent.
	pushBatch = 300
	// Trakt allows one write a second per account.
	writeGap = 1100 * time.Millisecond
)

// Status is what the last sync of one profile's Trakt account did.
type Status struct {
	At      int64  `json:"at,omitempty"`     // unix seconds, last run
	LastOk  int64  `json:"lastOk,omitempty"` // last run without an error
	Running bool   `json:"running"`
	Sent    int    `json:"sent"`   // plays sent by the last run
	Pulled  int    `json:"pulled"` // plays copied from Trakt by the last run
	NoID    int    `json:"noId"`   // plays waiting: title not matched to TMDB yet
	Error   string `json:"error,omitempty"`
	// Totals, counted when asked.
	OnTrakt   int `json:"onTrakt"`   // plays of this profile now on Trakt (sent or already there)
	NotFound  int `json:"notFound"`  // plays of titles Trakt doesn't know
	FromTrakt int `json:"fromTrakt"` // Trakt plays copied into Plexodus, ever
}

// Link is a code waiting to be entered at trakt.tv/activate.
type Link struct {
	UserCode  string `json:"userCode"`
	URL       string `json:"url"`
	ExpiresAt int64  `json:"expiresAt"`
	Error     string `json:"error,omitempty"`
	// Paste: sign in at URL, then paste the code Trakt shows (FinishLink);
	// otherwise UserCode is typed at URL.
	Paste    bool `json:"paste"`
	verifier string
	cancel   context.CancelFunc
}

// Account is a profile's linked Trakt account, as Settings shows it.
type Account struct {
	Username string `json:"username"`
	LinkedAt int64  `json:"linkedAt"`
	Pull     bool   `json:"pull"`
	// PlexPlays: plays made in Plex apps are sent too.
	PlexPlays bool   `json:"plexPlays"`
	Status    Status `json:"status"`
}

// Syncer keeps every linked profile in step with Trakt.
type Syncer struct {
	db     *db.DB
	client func(context.Context) *Client
	// Changed is called when a profile's watch state was changed from Trakt.
	Changed func(uid int64)

	kick  chan struct{}
	scrob chan playing

	mu       sync.Mutex
	linked   map[int64]bool // profiles with an account; nil until loaded
	links    map[int64]*Link
	running  map[int64]bool
	sessions map[int64]*session
	tokenMu  sync.Mutex
	fullAt   map[int64]int64 // when each account's whole Trakt history was last read
	// Tests shorten these.
	writeGap time.Duration
	now      func() int64
}

// NewSyncer returns a Syncer; client gives the API app as now set up.
func NewSyncer(d *db.DB, client func(context.Context) *Client) *Syncer {
	return &Syncer{db: d, client: client, kick: make(chan struct{}, 1), scrob: make(chan playing, 64),
		links: map[int64]*Link{}, running: map[int64]bool{}, sessions: map[int64]*session{}, fullAt: map[int64]int64{},
		writeGap: writeGap, now: db.Now}
}

// Kick starts a sync of every linked account soon.
func (s *Syncer) Kick() {
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

// Run syncs on a timer and when kicked, and reports what is playing, until
// ctx ends.
func (s *Syncer) Run(ctx context.Context) {
	go s.runScrobbles(ctx)
	t := time.NewTimer(45 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-s.kick:
			// Let a burst settle (a finished film reports "watched" for a while).
			select {
			case <-ctx.Done():
				return
			case <-time.After(3 * time.Second):
			}
			if !t.Stop() {
				select {
				case <-t.C:
				default:
				}
			}
		}
		s.All(ctx)
		t.Reset(syncInterval)
	}
}

// All syncs every linked account once.
func (s *Syncer) All(ctx context.Context) {
	c := s.client(ctx)
	if !c.Configured() {
		return
	}
	ids, err := s.accountIDs(ctx)
	if err != nil {
		log.Printf("trakt: %v", err)
		return
	}
	for _, uid := range ids {
		if ctx.Err() != nil {
			return
		}
		s.Sync(ctx, uid)
	}
}

func (s *Syncer) accountIDs(ctx context.Context) ([]int64, error) {
	rows, err := s.db.R.QueryContext(ctx, `SELECT user_id FROM trakt_accounts ORDER BY user_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// isLinked answers from memory, for the progress path.
func (s *Syncer) isLinked(ctx context.Context, uid int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.linked == nil {
		ids, err := s.accountIDs(ctx)
		if err != nil {
			return false
		}
		s.linked = map[int64]bool{}
		for _, id := range ids {
			s.linked[id] = true
		}
	}
	return s.linked[uid]
}

func (s *Syncer) setLinked(uid int64, on bool) {
	s.mu.Lock()
	if s.linked != nil {
		if on {
			s.linked[uid] = true
		} else {
			delete(s.linked, uid)
		}
	}
	s.mu.Unlock()
}

// ---- linking ----

// StartLink asks Trakt for a code for this profile and waits in the
// background for it to be entered at the address it returns. With paste,
// or when Trakt refuses the app a code, it returns a sign-in link instead,
// finished with FinishLink.
func (s *Syncer) StartLink(ctx context.Context, base context.Context, uid int64, paste bool) (*Link, error) {
	c := s.client(ctx)
	if !c.Configured() {
		return nil, errors.New("Trakt isn't set up on this server yet")
	}
	if paste {
		verifier, challenge := NewVerifier()
		l := &Link{URL: c.AuthorizeURL(challenge, "plexodus"), ExpiresAt: s.now() + 900, Paste: true, verifier: verifier}
		s.mu.Lock()
		if old := s.links[uid]; old != nil && old.cancel != nil {
			old.cancel()
		}
		s.links[uid] = l
		s.mu.Unlock()
		return l, nil
	}
	d, err := c.StartDevice(ctx)
	if err != nil {
		// Trakt wouldn't give this app a code to type: sign in with a link instead.
		if st := StatusCode(err); st >= 400 && st < 500 && st != 429 {
			log.Printf("trakt: no device code for this app (%d); offering the sign-in link", st)
			return s.StartLink(ctx, base, uid, true)
		}
		return nil, err
	}
	wait, cancel := context.WithTimeout(base, time.Duration(max(d.ExpiresIn, 60))*time.Second)
	l := &Link{UserCode: d.UserCode, URL: d.VerificationURL, ExpiresAt: s.now() + int64(d.ExpiresIn), cancel: cancel}
	if l.URL == "" {
		l.URL = "https://trakt.tv/activate"
	}
	s.mu.Lock()
	if old := s.links[uid]; old != nil && old.cancel != nil {
		old.cancel()
	}
	s.links[uid] = l
	s.mu.Unlock()
	go s.awaitLink(wait, cancel, c, uid, l, d)
	return l, nil
}

func (s *Syncer) awaitLink(ctx context.Context, cancel context.CancelFunc, c *Client, uid int64, l *Link, d DeviceCode) {
	defer cancel()
	every := time.Duration(max(d.Interval, 1)) * time.Second
	fail := func(msg string) {
		s.mu.Lock()
		if s.links[uid] == l {
			l.Error = msg
		}
		s.mu.Unlock()
	}
	for {
		select {
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				fail(ErrExpired.Error())
			}
			return
		case <-time.After(every):
		}
		tok, err := c.PollDevice(ctx, d.DeviceCode)
		if errors.Is(err, ErrPending) {
			continue
		}
		if err != nil {
			if ctx.Err() == nil {
				fail(err.Error())
			}
			return
		}
		if err := s.saveLink(ctx, c, uid, l, tok); err != nil {
			fail(err.Error())
		}
		return
	}
}

// saveLink stores a freshly linked account and starts its first sync.
func (s *Syncer) saveLink(ctx context.Context, c *Client, uid int64, l *Link, tok Token) error {
	name, _ := c.Username(ctx, tok.AccessToken)
	if _, err := s.db.W.ExecContext(ctx, `INSERT INTO trakt_accounts(user_id, username, access_token, refresh_token, expires_at, linked_at)
		VALUES(?, ?, ?, ?, ?, ?)
		ON CONFLICT(user_id) DO UPDATE SET username = excluded.username, access_token = excluded.access_token,
			refresh_token = excluded.refresh_token, expires_at = excluded.expires_at, linked_at = excluded.linked_at,
			activity = '', pulled_at = 0, status = ''`,
		uid, name, tok.AccessToken, tok.RefreshToken, tok.ExpiresAt(), s.now()); err != nil {
		return err
	}
	s.mu.Lock()
	if s.links[uid] == l {
		if l.cancel != nil {
			l.cancel()
		}
		delete(s.links, uid)
	}
	s.mu.Unlock()
	s.setLinked(uid, true)
	log.Printf("trakt: profile %d linked to %q", uid, name)
	s.Kick()
	return nil
}

// FinishLink completes a sign-in link (see Link.Paste) with the code Trakt
// showed the person.
func (s *Syncer) FinishLink(ctx context.Context, uid int64, code string) error {
	s.mu.Lock()
	l := s.links[uid]
	s.mu.Unlock()
	if l == nil || !l.Paste {
		return errors.New("start linking again, then paste the code")
	}
	if strings.TrimSpace(code) == "" {
		return errors.New("paste the code Trakt showed")
	}
	c := s.client(ctx)
	tok, err := c.Exchange(ctx, code, l.verifier)
	if err != nil {
		return err
	}
	return s.saveLink(ctx, c, uid, l, tok)
}

// CancelLink forgets a code that is waiting.
func (s *Syncer) CancelLink(uid int64) {
	s.mu.Lock()
	if l := s.links[uid]; l != nil {
		if l.cancel != nil {
			l.cancel()
		}
		delete(s.links, uid)
	}
	s.mu.Unlock()
}

// PendingLink returns the code waiting for this profile, if any.
func (s *Syncer) PendingLink(uid int64) *Link {
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.links[uid]
	if l == nil {
		return nil
	}
	if l.Error == "" && s.now() > l.ExpiresAt {
		l.Error = ErrExpired.Error()
	}
	cp := *l
	return &cp
}

// Unlink removes the profile's account and what was remembered about it.
// Nothing is removed from Trakt, and plays copied from it stay.
func (s *Syncer) Unlink(ctx context.Context, uid int64) error {
	var token string
	s.db.R.QueryRowContext(ctx, `SELECT access_token FROM trakt_accounts WHERE user_id = ?`, uid).Scan(&token)
	err := s.db.Tx(ctx, func(tx *sql.Tx) error {
		for _, q := range []string{
			`DELETE FROM trakt_accounts WHERE user_id = ?`,
			`DELETE FROM trakt_plays WHERE user_id = ?`,
			`DELETE FROM trakt_pushed WHERE history_id IN (SELECT id FROM watch_history WHERE user_id = ?)`,
		} {
			if _, err := tx.Exec(q, uid); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	s.setLinked(uid, false)
	s.mu.Lock()
	delete(s.sessions, uid)
	s.mu.Unlock()
	if c := s.client(ctx); token != "" && c.Configured() {
		go func() {
			rc, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			c.Revoke(rc, token)
		}()
	}
	return nil
}

// SetPull turns copying from Trakt into Plexodus on or off for a profile.
func (s *Syncer) SetPull(ctx context.Context, uid int64, on bool) error {
	_, err := s.db.W.ExecContext(ctx, `UPDATE trakt_accounts SET pull = ? WHERE user_id = ?`, on, uid)
	if err == nil && on {
		s.Kick()
	}
	return err
}

// Account returns the profile's linked account, or nil.
func (s *Syncer) Account(ctx context.Context, uid int64) *Account {
	var a Account
	var raw string
	if err := s.db.R.QueryRowContext(ctx, `SELECT username, linked_at, pull, plex_plays, status FROM trakt_accounts WHERE user_id = ?`, uid).
		Scan(&a.Username, &a.LinkedAt, &a.Pull, &a.PlexPlays, &raw); err != nil {
		return nil
	}
	json.Unmarshal([]byte(raw), &a.Status)
	s.mu.Lock()
	a.Status.Running = s.running[uid]
	s.mu.Unlock()
	rows, err := s.db.R.QueryContext(ctx, `SELECT p.state, COUNT(*) FROM trakt_pushed p
		JOIN watch_history h ON h.id = p.history_id WHERE h.user_id = ? GROUP BY p.state`, uid)
	if err == nil {
		for rows.Next() {
			var state string
			var n int
			if rows.Scan(&state, &n) == nil {
				if state == "blocked" {
					continue
				}
				if state == "notfound" {
					a.Status.NotFound += n
				} else {
					a.Status.OnTrakt += n
				}
			}
		}
		rows.Close()
	}
	s.db.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM watch_history WHERE user_id = ? AND source = 'trakt'`, uid).Scan(&a.Status.FromTrakt)
	return &a
}

// ---- tokens ----

type account struct {
	uid              int64
	access, refresh  string
	expires, pulled  int64
	pull             bool
	activity, status string
}

func (s *Syncer) load(ctx context.Context, uid int64) (account, error) {
	a := account{uid: uid}
	err := s.db.R.QueryRowContext(ctx, `SELECT access_token, refresh_token, expires_at, pull, activity, pulled_at, status
		FROM trakt_accounts WHERE user_id = ?`, uid).Scan(&a.access, &a.refresh, &a.expires, &a.pull, &a.activity, &a.pulled, &a.status)
	return a, err
}

// errRelink means Trakt no longer accepts the account's tokens.
var errRelink = errors.New("Trakt no longer accepts this link; link the account again in Settings")

// token returns an access token that works, renewing it when it is about
// to run out. Renewals are one at a time: a refresh token works once.
func (s *Syncer) token(ctx context.Context, c *Client, uid int64) (string, error) {
	s.tokenMu.Lock()
	defer s.tokenMu.Unlock()
	a, err := s.load(ctx, uid)
	if err != nil {
		return "", err
	}
	if a.expires-s.now() > 3600 {
		return a.access, nil
	}
	if a.refresh == "" {
		return "", errRelink
	}
	tok, err := c.Refresh(ctx, a.refresh)
	if err != nil {
		if st := StatusCode(err); st == 400 || st == 401 {
			// Refused for good: stop asking until the account is linked again.
			s.db.W.ExecContext(ctx, `UPDATE trakt_accounts SET refresh_token = '', expires_at = 0 WHERE user_id = ?`, uid)
			return "", errRelink
		}
		if a.expires > s.now() {
			return a.access, nil // still good for now; renew next time
		}
		return "", err
	}
	if tok.RefreshToken == "" {
		tok.RefreshToken = a.refresh
	}
	if _, err := s.db.W.ExecContext(ctx, `UPDATE trakt_accounts SET access_token = ?, refresh_token = ?, expires_at = ? WHERE user_id = ?`,
		tok.AccessToken, tok.RefreshToken, tok.ExpiresAt(), uid); err != nil {
		return "", err
	}
	return tok.AccessToken, nil
}

// ---- one sync ----

// Sync brings one profile and its Trakt account into step: reads what
// changed on Trakt, copies it into Plexodus (when the profile wants that),
// then sends every play Trakt doesn't have. The first run after linking is
// the whole history, both ways.
func (s *Syncer) Sync(ctx context.Context, uid int64) {
	c := s.client(ctx)
	if !c.Configured() {
		return
	}
	s.mu.Lock()
	if s.running[uid] {
		s.mu.Unlock()
		return
	}
	s.running[uid] = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.running, uid)
		s.mu.Unlock()
	}()

	var prev Status
	if a, err := s.load(ctx, uid); err == nil {
		json.Unmarshal([]byte(a.status), &prev)
	} else {
		return
	}
	st := Status{At: s.now(), LastOk: prev.LastOk}
	err := s.sync(ctx, c, uid, &st)
	if ctx.Err() != nil {
		return // shutting down; the next start carries on
	}
	if err != nil {
		st.Error = err.Error()
		if prev.Error != st.Error {
			log.Printf("trakt: profile %d: %v", uid, err)
		}
	} else {
		st.LastOk = st.At
	}
	if st.Sent > 0 || st.Pulled > 0 {
		log.Printf("trakt: profile %d: sent %d plays, copied %d from Trakt", uid, st.Sent, st.Pulled)
	}
	raw, _ := json.Marshal(st)
	s.db.W.ExecContext(ctx, `UPDATE trakt_accounts SET status = ? WHERE user_id = ?`, string(raw), uid)
}

func (s *Syncer) sync(ctx context.Context, c *Client, uid int64, st *Status) error {
	token, err := s.token(ctx, c, uid)
	if err != nil {
		return err
	}
	a, err := s.load(ctx, uid)
	if err != nil {
		return err
	}
	// 1. What changed on Trakt.
	activity, err := c.Activity(ctx, token)
	if err != nil {
		return err
	}
	if activity != a.activity || a.pulled == 0 {
		started := s.now()
		// Usually only what was watched since the last look. Once a day
		// (and after a restart) the whole history, which also catches plays
		// added on Trakt with a date in the past.
		var since time.Time
		s.mu.Lock()
		full := a.pulled == 0 || started-s.fullAt[uid] > 24*3600
		if full {
			s.fullAt[uid] = started
		}
		s.mu.Unlock()
		if !full {
			since = time.Unix(a.pulled-3600, 0)
		}
		if err := c.History(ctx, token, since, func(page []Play) error { return s.remember(ctx, uid, page) }); err != nil {
			return err
		}
		if _, err := s.db.W.ExecContext(ctx, `UPDATE trakt_accounts SET activity = ?, pulled_at = ? WHERE user_id = ?`, activity, started, uid); err != nil {
			return err
		}
	}
	// 2. Into Plexodus.
	if a.pull {
		n, err := s.apply(ctx, uid)
		st.Pulled = n
		if n > 0 && s.Changed != nil {
			s.Changed(uid)
		}
		if err != nil {
			return err
		}
	}
	// 3. To Trakt.
	return s.push(ctx, c, token, uid, st)
}

// remember stores a page of the account's Trakt history; plays already
// known are left as they are.
func (s *Syncer) remember(ctx context.Context, uid int64, plays []Play) error {
	return s.db.Tx(ctx, func(tx *sql.Tx) error {
		for _, p := range plays {
			var tmdb int64
			season, episode := -1, -1
			switch {
			case p.Type == "movie" && p.Movie != nil:
				tmdb = p.Movie.IDs.TMDB
			case p.Type == "episode" && p.Episode != nil && p.Show != nil:
				tmdb, season, episode = p.Show.IDs.TMDB, p.Episode.Season, p.Episode.Number
			}
			if tmdb <= 0 || p.ID == 0 || p.WatchedAt.IsZero() {
				continue
			}
			if _, err := tx.Exec(`INSERT OR IGNORE INTO trakt_plays(user_id, trakt_id, tmdb, season, episode, watched_at)
				VALUES(?, ?, ?, ?, ?, ?)`, uid, p.ID, tmdb, season, episode, p.WatchedAt.Unix()); err != nil {
				return err
			}
		}
		return nil
	})
}

// apply copies Trakt plays not yet in Plexodus onto the library's own
// films and episodes: each becomes watched (unless it was played here more
// recently) and one entry in the play history. Plays of titles the library
// doesn't have wait until it does. It returns how many plays were copied.
func (s *Syncer) apply(ctx context.Context, uid int64) (int, error) {
	type hit struct {
		trakt, at int64
		items     []int64
	}
	var hits []*hit
	byID := map[int64]*hit{}
	for _, q := range []string{
		`SELECT p.trakt_id, p.watched_at, i.id FROM trakt_plays p
			JOIN items i ON i.tmdb_id = p.tmdb AND i.kind = 'movie'
			WHERE p.user_id = ? AND p.applied = 0 AND p.season = -1 ORDER BY p.watched_at, i.id`,
		`SELECT p.trakt_id, p.watched_at, e.id FROM trakt_plays p
			JOIN items sh ON sh.tmdb_id = p.tmdb AND sh.kind = 'show'
			JOIN items se ON se.parent_id = sh.id AND se.kind = 'season' AND se.season_number = p.season
			JOIN items e ON e.parent_id = se.id AND e.kind = 'episode' AND e.episode_number = p.episode
			WHERE p.user_id = ? AND p.applied = 0 AND p.season >= 0 ORDER BY p.watched_at, e.id`,
	} {
		rows, err := s.db.R.QueryContext(ctx, q, uid)
		if err != nil {
			return 0, err
		}
		for rows.Next() {
			var trakt, at, item int64
			if err := rows.Scan(&trakt, &at, &item); err != nil {
				rows.Close()
				return 0, err
			}
			h := byID[trakt]
			if h == nil {
				h = &hit{trakt: trakt, at: at}
				byID[trakt] = h
				hits = append(hits, h)
			}
			h.items = append(h.items, item)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return 0, err
		}
	}
	done := 0
	for start := 0; start < len(hits); start += 400 {
		chunk := hits[start:min(start+400, len(hits))]
		err := s.db.Tx(ctx, func(tx *sql.Tx) error {
			for _, h := range chunk {
				known := false
				for _, item := range h.items {
					if err := watched(tx, uid, item, h.at); err != nil {
						return err
					}
					var n int
					tx.QueryRow(`SELECT COUNT(*) FROM watch_history WHERE user_id = ? AND item_id = ? AND watched_at BETWEEN ? AND ?`,
						uid, item, h.at-db.PlayGap, h.at+db.PlayGap).Scan(&n)
					known = known || n > 0
				}
				if !known {
					if err := db.RecordPlay(ctx, tx, uid, h.items[0], h.at, length(tx, h.items[0]), "trakt"); err != nil {
						return err
					}
				}
				if _, err := tx.Exec(`UPDATE trakt_plays SET applied = 1 WHERE user_id = ? AND trakt_id = ?`, uid, h.trakt); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return done, err
		}
		done += len(chunk)
	}
	return done, nil
}

// watched marks an item watched as of a play on Trakt, unless Plexodus has
// newer news of it (a resume point from last night beats a play from last
// year).
func watched(tx *sql.Tx, uid, item, at int64) error {
	_, err := tx.Exec(`INSERT INTO watch_state(user_id, item_id, position, duration, watched, play_count, updated_at, played_at)
		VALUES(?1, ?2, 0, 0, 1, 1, ?3, ?3)
		ON CONFLICT(user_id, item_id) DO UPDATE SET
			position = CASE WHEN watch_state.updated_at < ?3 THEN 0 ELSE watch_state.position END,
			play_count = watch_state.play_count + (watch_state.updated_at < ?3 AND NOT watch_state.watched),
			watched = CASE WHEN watch_state.updated_at < ?3 THEN 1 ELSE watch_state.watched END,
			played_at = MAX(watch_state.played_at, ?3),
			updated_at = MAX(watch_state.updated_at, ?3)`, uid, item, at)
	return err
}

func length(tx *sql.Tx, item int64) float64 {
	var secs float64
	tx.QueryRow(`SELECT COALESCE((SELECT MAX(duration) FROM media_files WHERE item_id = ?1),
		(SELECT runtime * 60 FROM items WHERE id = ?1), 0)`, item).Scan(&secs)
	return secs
}

// ref is what Trakt needs to know a film or an episode.
type ref struct {
	tmdb            int64 // the film's, or the show's
	season, episode int   // -1 for a film
}

func (r ref) ok() bool { return r.tmdb > 0 && (r.season == -1 || (r.season >= 0 && r.episode >= 0)) }

// refSQL selects an item's ref columns; the item is aliased i.
const refSQL = `i.kind, COALESCE(CASE WHEN i.kind = 'movie' THEN i.tmdb_id ELSE sh.tmdb_id END, 0),
	COALESCE(i.season_number, se.season_number, -1), COALESCE(i.episode_number, -1)`
const refJoin = ` LEFT JOIN items se ON i.kind = 'episode' AND se.id = i.parent_id
	LEFT JOIN items sh ON sh.id = se.parent_id`

func scanRef(kind string, tmdb int64, season, episode int) ref {
	if kind == "movie" {
		return ref{tmdb, -1, -1}
	}
	if kind != "episode" || season < 0 || episode < 0 {
		return ref{}
	}
	return ref{tmdb, season, episode}
}

// push sends the profile's plays that Trakt doesn't have yet.
func (s *Syncer) push(ctx context.Context, c *Client, token string, uid int64, st *Status) error {
	type row struct {
		id, at int64
		ref    ref
	}
	rows, err := s.db.R.QueryContext(ctx, `SELECT h.id, h.watched_at, `+refSQL+`
		FROM watch_history h JOIN items i ON i.id = h.item_id`+refJoin+`
		WHERE h.user_id = ?1 AND h.source != 'trakt'
			AND (h.source = 'plexodus' OR (SELECT plex_plays FROM trakt_accounts WHERE user_id = ?1) = 1)
			AND NOT EXISTS (SELECT 1 FROM trakt_pushed p WHERE p.history_id = h.id)
		ORDER BY h.watched_at, h.id`, uid)
	if err != nil {
		return err
	}
	var todo []row
	for rows.Next() {
		var r row
		var kind string
		var tmdb int64
		var season, episode int
		if err := rows.Scan(&r.id, &r.at, &kind, &tmdb, &season, &episode); err != nil {
			rows.Close()
			return err
		}
		r.ref = scanRef(kind, tmdb, season, episode)
		todo = append(todo, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if len(todo) == 0 {
		return nil
	}
	blocked, err := s.blocked(ctx, uid)
	if err != nil {
		return err
	}
	// When each title was played according to Trakt, to leave out plays it has.
	have := map[ref][]int64{}
	prows, err := s.db.R.QueryContext(ctx, `SELECT tmdb, season, episode, watched_at FROM trakt_plays WHERE user_id = ?`, uid)
	if err != nil {
		return err
	}
	for prows.Next() {
		var r ref
		var at int64
		if err := prows.Scan(&r.tmdb, &r.season, &r.episode, &at); err != nil {
			prows.Close()
			return err
		}
		have[r] = append(have[r], at)
	}
	prows.Close()
	has := func(r ref, at int64) bool {
		for _, t := range have[r] {
			if t >= at-sameplay && t <= at+sameplay {
				return true
			}
		}
		return false
	}
	mark := func(states map[int64]string) error {
		if len(states) == 0 {
			return nil
		}
		now := s.now()
		return s.db.Tx(ctx, func(tx *sql.Tx) error {
			for id, state := range states {
				if _, err := tx.Exec(`INSERT OR REPLACE INTO trakt_pushed(history_id, state, at) VALUES(?, ?, ?)`, id, state, now); err != nil {
					return err
				}
			}
			return nil
		})
	}

	dups := map[int64]string{}
	var batch []row
	inBatch := map[ref]bool{}
	first := true
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		if !first {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(s.writeGap):
			}
		}
		first = false
		var b HistoryBatch
		shows := map[int64]int{}
		seasons := map[[2]int64]int{}
		for _, r := range batch {
			at := time.Unix(r.at, 0).UTC().Format("2006-01-02T15:04:05.000Z")
			if r.ref.season == -1 {
				b.Movies = append(b.Movies, HistoryMovie{WatchedAt: at, IDs: IDs{TMDB: r.ref.tmdb}})
				continue
			}
			si, ok := shows[r.ref.tmdb]
			if !ok {
				si = len(b.Shows)
				shows[r.ref.tmdb] = si
				b.Shows = append(b.Shows, HistoryShow{IDs: IDs{TMDB: r.ref.tmdb}})
			}
			k := [2]int64{r.ref.tmdb, int64(r.ref.season)}
			ni, ok := seasons[k]
			if !ok {
				ni = len(b.Shows[si].Seasons)
				seasons[k] = ni
				b.Shows[si].Seasons = append(b.Shows[si].Seasons, HistorySeason{Number: r.ref.season})
			}
			sn := &b.Shows[si].Seasons[ni]
			sn.Episodes = append(sn.Episodes, HistoryEpisode{Number: r.ref.episode, WatchedAt: at})
		}
		res, err := c.AddHistory(ctx, token, b)
		if err != nil {
			return err
		}
		missing := map[[2]int64]bool{} // {0 film | 1 show, tmdb}
		for _, m := range res.NotFound.Movies {
			missing[[2]int64{0, m.IDs.TMDB}] = true
		}
		for _, m := range res.NotFound.Shows {
			missing[[2]int64{1, m.IDs.TMDB}] = true
		}
		states := map[int64]string{}
		for _, r := range batch {
			kind := int64(1)
			if r.ref.season == -1 {
				kind = 0
			}
			if missing[[2]int64{kind, r.ref.tmdb}] {
				states[r.id] = "notfound"
			} else {
				states[r.id] = "sent"
			}
		}
		st.Sent += res.Added.Movies + res.Added.Episodes
		batch, inBatch = nil, map[ref]bool{}
		return mark(states)
	}
	for _, r := range todo {
		if !r.ref.ok() {
			st.NoID++
			continue
		}
		if blocked[r.ref.title()] {
			dups[r.id] = "blocked"
			continue
		}
		if has(r.ref, r.at) {
			dups[r.id] = "dup"
			continue
		}
		have[r.ref] = append(have[r.ref], r.at)
		// The same title twice goes in separate requests.
		if inBatch[r.ref] || len(batch) >= pushBatch {
			if err := flush(); err != nil {
				mark(dups)
				return err
			}
		}
		batch = append(batch, r)
		inBatch[r.ref] = true
	}
	if err := mark(dups); err != nil {
		return err
	}
	return flush()
}

// ---- what is playing ----

type playing struct {
	uid, item int64
	pct       float64
	state     string // playing | paused | stopped
	finished  bool
}

type session struct {
	item     int64
	ref      ref
	started  bool  // Trakt shows it as playing
	startAt  int64 // when it was last told so
	seen     int64 // last report
	finished bool  // the play was sent
	pct      float64
}

// Playing notes a progress report from a player, for the profile's Trakt
// account if it has one: Trakt shows the title as being watched, and the
// play is added to the history the moment it finishes. It never blocks.
func (s *Syncer) Playing(ctx context.Context, uid, item int64, position, duration float64, state string, finished bool) {
	if s == nil || !s.isLinked(ctx, uid) {
		return
	}
	pct := 0.0
	if duration > 0 {
		pct = min(100, max(0, position/duration*100))
	}
	if state == "" {
		state = "playing"
	}
	select {
	case s.scrob <- playing{uid, item, pct, state, finished}:
	default:
	}
}

func (s *Syncer) runScrobbles(ctx context.Context) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case p := <-s.scrob:
			s.scrobble(ctx, p)
		case <-tick.C:
			s.reap(ctx)
		}
	}
}

func (r ref) scrobble(pct float64) Scrobble {
	var sc Scrobble
	sc.Progress = pct
	if r.season == -1 {
		sc.Movie = &struct {
			IDs IDs `json:"ids"`
		}{IDs{TMDB: r.tmdb}}
		return sc
	}
	sc.Show = &struct {
		IDs IDs `json:"ids"`
	}{IDs{TMDB: r.tmdb}}
	sc.Episode = &struct {
		Season int `json:"season"`
		Number int `json:"number"`
	}{r.season, r.episode}
	return sc
}

func (s *Syncer) send(ctx context.Context, uid int64, action string, r ref, pct float64) error {
	c := s.client(ctx)
	if !c.Configured() {
		return errors.New("not set up")
	}
	rc, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	token, err := s.token(rc, c, uid)
	if err != nil {
		return err
	}
	return c.Scrobble(rc, token, action, r.scrobble(pct))
}

func (s *Syncer) scrobble(ctx context.Context, p playing) {
	now := s.now()
	s.mu.Lock()
	se := s.sessions[p.uid]
	s.mu.Unlock()
	if se == nil || se.item != p.item {
		if se != nil && se.started && !se.finished {
			s.send(ctx, p.uid, "pause", se.ref, se.pct)
		}
		se = &session{item: p.item}
		var kind string
		var tmdb int64
		var season, episode int
		if err := s.db.R.QueryRowContext(ctx, `SELECT `+refSQL+` FROM items i`+refJoin+` WHERE i.id = ?`, p.item).
			Scan(&kind, &tmdb, &season, &episode); err == nil {
			se.ref = scanRef(kind, tmdb, season, episode)
		}
		s.mu.Lock()
		s.sessions[p.uid] = se
		s.mu.Unlock()
	}
	se.seen, se.pct = now, p.pct
	if se.ref.ok() {
		// Never sent for this profile: say nothing about it to Trakt. The
		// sync marks its play as dealt with.
		if b, err := s.blocked(ctx, p.uid); err == nil && b[se.ref.title()] {
			if p.finished {
				s.Kick()
			}
			return
		}
	}
	if !se.ref.ok() {
		if p.finished {
			s.Kick()
		}
		return
	}
	switch {
	case p.finished:
		if se.finished {
			return
		}
		se.finished, se.started = true, false
		// The history row for this play, written just before this report.
		var hid int64
		s.db.R.QueryRowContext(ctx, `SELECT h.id FROM watch_history h WHERE h.user_id = ? AND h.item_id = ? AND h.watched_at >= ?
			AND NOT EXISTS (SELECT 1 FROM trakt_pushed p WHERE p.history_id = h.id)
			ORDER BY h.watched_at DESC LIMIT 1`, p.uid, p.item, now-600).Scan(&hid)
		if hid == 0 {
			return // counted as the same sitting as an earlier play; nothing new to send
		}
		if err := s.send(ctx, p.uid, "stop", se.ref, max(p.pct, 90)); err != nil {
			s.Kick() // the regular sync sends it instead
			return
		}
		s.db.W.ExecContext(ctx, `INSERT OR IGNORE INTO trakt_pushed(history_id, state, at) VALUES(?, 'scrobbled', ?)`, hid, now)
	case se.finished:
		// Credits still rolling after the play was sent.
	case p.state == "playing":
		if !se.started || now-se.startAt > 15*60 {
			if s.send(ctx, p.uid, "start", se.ref, p.pct) == nil {
				se.started, se.startAt = true, now
			}
		}
	default:
		if se.started {
			se.started = false
			s.send(ctx, p.uid, "pause", se.ref, p.pct)
		}
	}
}

// reap tells Trakt a title stopped when its player went quiet without
// saying so, and forgets old sittings.
func (s *Syncer) reap(ctx context.Context) {
	now := s.now()
	s.mu.Lock()
	var quiet []int64
	for uid, se := range s.sessions {
		switch {
		case se.started && now-se.seen > 180:
			quiet = append(quiet, uid)
		case now-se.seen > db.PlayGap:
			delete(s.sessions, uid)
		}
	}
	s.mu.Unlock()
	for _, uid := range quiet {
		s.mu.Lock()
		se := s.sessions[uid]
		s.mu.Unlock()
		if se != nil && se.started {
			se.started = false
			s.send(ctx, uid, "pause", se.ref, se.pct)
		}
	}
}

// ---- what was sent, and taking it back ----

// titleKey names a whole film or show: kind is movie | show.
type titleKey struct {
	kind string
	tmdb int64
}

func (r ref) title() titleKey {
	if r.season == -1 {
		return titleKey{"movie", r.tmdb}
	}
	return titleKey{"show", r.tmdb}
}

func (s *Syncer) blocked(ctx context.Context, uid int64) (map[titleKey]bool, error) {
	rows, err := s.db.R.QueryContext(ctx, `SELECT kind, tmdb FROM trakt_blocked WHERE user_id = ?`, uid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[titleKey]bool{}
	for rows.Next() {
		var k titleKey
		if err := rows.Scan(&k.kind, &k.tmdb); err != nil {
			return nil, err
		}
		out[k] = true
	}
	return out, rows.Err()
}

// SetPlexPlays chooses whether plays made in Plex apps go to Trakt.
func (s *Syncer) SetPlexPlays(ctx context.Context, uid int64, on bool) error {
	_, err := s.db.W.ExecContext(ctx, `UPDATE trakt_accounts SET plex_plays = ? WHERE user_id = ?`, on, uid)
	if err == nil && on {
		s.Kick()
	}
	return err
}

// SentTitle is a film or show with plays of this profile on Trakt.
type SentTitle struct {
	Kind  string `json:"kind"` // movie | show
	TMDB  int64  `json:"tmdb"`
	Title string `json:"title"`
	Year  int    `json:"year,omitempty"`
	Plays int    `json:"plays"`
	// InPlex of those plays were made in a Plex app, the rest in Plexodus.
	InPlex int   `json:"inPlex"`
	Last   int64 `json:"last"` // unix seconds, latest play
}

// BlockedTitle is a film or show this profile never sends to Trakt.
type BlockedTitle struct {
	Kind  string `json:"kind"`
	TMDB  int64  `json:"tmdb"`
	Title string `json:"title"`
}

// Sent lists the films and shows whose plays Plexodus sent to the profile's
// Trakt (or found there already), latest play first, and the ones it never
// sends.
func (s *Syncer) Sent(ctx context.Context, uid int64) ([]SentTitle, []BlockedTitle, error) {
	rows, err := s.db.R.QueryContext(ctx, `SELECT CASE WHEN i.kind = 'movie' THEN 'movie' ELSE 'show' END AS k,
			COALESCE(CASE WHEN i.kind = 'movie' THEN i.tmdb_id ELSE sh.tmdb_id END, 0) AS t,
			MAX(CASE WHEN i.kind = 'movie' THEN i.title ELSE sh.title END),
			MAX(COALESCE(CASE WHEN i.kind = 'movie' THEN i.year ELSE sh.year END, 0)),
			COUNT(*), SUM(h.source != 'plexodus'), MAX(h.watched_at)
		FROM trakt_pushed p JOIN watch_history h ON h.id = p.history_id
		JOIN items i ON i.id = h.item_id`+refJoin+`
		WHERE h.user_id = ? AND p.state IN ('sent', 'scrobbled', 'dup')
		GROUP BY k, t HAVING t > 0 ORDER BY MAX(h.watched_at) DESC`, uid)
	if err != nil {
		return nil, nil, err
	}
	sent := []SentTitle{}
	for rows.Next() {
		var t SentTitle
		if err := rows.Scan(&t.Kind, &t.TMDB, &t.Title, &t.Year, &t.Plays, &t.InPlex, &t.Last); err != nil {
			rows.Close()
			return nil, nil, err
		}
		sent = append(sent, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	brows, err := s.db.R.QueryContext(ctx, `SELECT kind, tmdb, title FROM trakt_blocked WHERE user_id = ? ORDER BY title`, uid)
	if err != nil {
		return nil, nil, err
	}
	defer brows.Close()
	blocked := []BlockedTitle{}
	for brows.Next() {
		var b BlockedTitle
		if err := brows.Scan(&b.Kind, &b.TMDB, &b.Title); err != nil {
			return nil, nil, err
		}
		blocked = append(blocked, b)
	}
	return sent, blocked, brows.Err()
}

// pushedOf selects the trakt_pushed rows of a profile's plays of one title.
const pushedOf = `history_id IN (SELECT h.id FROM watch_history h JOIN items i ON i.id = h.item_id` + refJoin + `
	WHERE h.user_id = ?1 AND ((?2 = 'movie' AND i.kind = 'movie' AND i.tmdb_id = ?3)
		OR (?2 = 'show' AND i.kind = 'episode' AND sh.tmdb_id = ?3)))`

// Remove takes every play of the given films and shows out of the profile's
// Trakt history and stops sending them: for what someone else watched.
// Nothing changes in Plexodus. It returns how many plays Trakt removed.
func (s *Syncer) Remove(ctx context.Context, uid int64, titles []BlockedTitle) (int, error) {
	c := s.client(ctx)
	if !c.Configured() {
		return 0, errors.New("Trakt isn't set up on this server")
	}
	var t Titles
	var keep []BlockedTitle
	for _, b := range titles {
		switch {
		case b.TMDB <= 0:
		case b.Kind == "movie":
			t.Movies = append(t.Movies, TitleRef{IDs{TMDB: b.TMDB}})
			keep = append(keep, b)
		case b.Kind == "show":
			t.Shows = append(t.Shows, TitleRef{IDs{TMDB: b.TMDB}})
			keep = append(keep, b)
		}
	}
	if len(keep) == 0 {
		return 0, errors.New("nothing chosen")
	}
	// Blocked first, so a play finishing meanwhile isn't sent after all.
	now := s.now()
	err := s.db.Tx(ctx, func(tx *sql.Tx) error {
		for _, b := range keep {
			if _, err := tx.Exec(`INSERT INTO trakt_blocked(user_id, kind, tmdb, title, at) VALUES(?, ?, ?, ?, ?)
				ON CONFLICT(user_id, kind, tmdb) DO UPDATE SET title = excluded.title`, uid, b.Kind, b.TMDB, b.Title, now); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	token, err := s.token(ctx, c, uid)
	if err != nil {
		return 0, err
	}
	n, err := c.RemoveHistory(ctx, token, t)
	if err != nil {
		return 0, err
	}
	err = s.db.Tx(ctx, func(tx *sql.Tx) error {
		for _, b := range keep {
			if _, err := tx.Exec(`UPDATE trakt_pushed SET state = 'blocked', at = ?4 WHERE `+pushedOf, uid, b.Kind, b.TMDB, now); err != nil {
				return err
			}
			q := `DELETE FROM trakt_plays WHERE user_id = ? AND tmdb = ? AND season >= 0`
			if b.Kind == "movie" {
				q = `DELETE FROM trakt_plays WHERE user_id = ? AND tmdb = ? AND season = -1`
			}
			if _, err := tx.Exec(q, uid, b.TMDB); err != nil {
				return err
			}
		}
		return nil
	})
	log.Printf("trakt: profile %d: took %d titles (%d plays) off Trakt and stopped sending them", uid, len(keep), n)
	return n, err
}

// Allow sends a film or show to Trakt again, with its past plays.
func (s *Syncer) Allow(ctx context.Context, uid int64, b BlockedTitle) error {
	err := s.db.Tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.Exec(`DELETE FROM trakt_blocked WHERE user_id = ? AND kind = ? AND tmdb = ?`, uid, b.Kind, b.TMDB); err != nil {
			return err
		}
		_, err := tx.Exec(`DELETE FROM trakt_pushed WHERE state = 'blocked' AND `+pushedOf, uid, b.Kind, b.TMDB)
		return err
	})
	if err == nil {
		s.Kick()
	}
	return err
}
