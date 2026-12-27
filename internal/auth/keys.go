package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"
)

// Access keys let an assistant (Claude, a script) search the library, read
// what a viewer has watched and manage their watchlist, with no signed-in
// device. A key stands for the profile that made it, is never an admin, and
// only opens the few routes the API marks for it. Only its hash is stored,
// so the key itself is shown once, when it is made.

// KeyPrefix starts every access key, so a key is never mistaken for a
// session and is easy to spot if it leaks.
const KeyPrefix = "pxk_"

const maxKeysPerViewer = 10

type AccessKey struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Hint     string `json:"hint"` // the last four characters
	Created  int64  `json:"created"`
	LastUsed int64  `json:"lastUsed"`
}

func keyHash(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

// IsKey reports whether a token is an access key, not a session.
func IsKey(token string) bool { return strings.HasPrefix(token, KeyPrefix) }

// CreateKey makes an access key for the active viewer and returns it; it
// can't be read back afterwards.
func (a *Auth) CreateKey(ctx context.Context, u User, name string) (string, AccessKey, error) {
	if u.Key {
		return "", AccessKey{}, errors.New("an access key can't make another key")
	}
	if u.Kids || u.MaxAge != nil {
		return "", AccessKey{}, errors.New("not available on this profile")
	}
	if name = limit(name, 40); name == "" {
		name = "Claude"
	}
	var n int
	a.db.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM access_keys WHERE viewer_id = ?`, u.ID).Scan(&n)
	if n >= maxKeysPerViewer {
		return "", AccessKey{}, errors.New("switch off a key you no longer use first")
	}
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", AccessKey{}, err
	}
	key := KeyPrefix + hex.EncodeToString(b)
	k := AccessKey{Name: name, Hint: key[len(key)-4:], Created: time.Now().Unix()}
	res, err := a.db.W.ExecContext(ctx, `INSERT INTO access_keys(account_id, viewer_id, name, hash, hint, created_at)
		VALUES(?, ?, ?, ?, ?, ?)`, u.AccountID, u.ID, k.Name, keyHash(key), k.Hint, k.Created)
	if err != nil {
		return "", AccessKey{}, err
	}
	k.ID, _ = res.LastInsertId()
	return key, k, nil
}

// Keys lists the active viewer's access keys, newest first.
func (a *Auth) Keys(ctx context.Context, u User) ([]AccessKey, error) {
	rows, err := a.db.R.QueryContext(ctx, `SELECT id, name, hint, created_at, last_used_at FROM access_keys
		WHERE viewer_id = ? ORDER BY id DESC`, u.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AccessKey{}
	for rows.Next() {
		var k AccessKey
		if err := rows.Scan(&k.ID, &k.Name, &k.Hint, &k.Created, &k.LastUsed); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

// DeleteKey switches one of the viewer's keys off for good.
func (a *Auth) DeleteKey(ctx context.Context, u User, id int64) error {
	_, err := a.db.W.ExecContext(ctx, `DELETE FROM access_keys WHERE id = ? AND viewer_id = ?`, id, u.ID)
	a.Forget()
	return err
}

// LookupKey returns the viewer an access key stands for, marked Key and
// never an admin. Sessions are not accepted here, and Lookup never accepts
// a key, so a key only works on the routes that ask for it.
func (a *Auth) LookupKey(ctx context.Context, key string) (User, bool) {
	if !IsKey(key) || len(key) > 128 {
		return User{}, false
	}
	a.mu.RLock()
	c, ok := a.cache[key]
	a.mu.RUnlock()
	if ok && time.Now().Before(c.expires) {
		return c.user, true
	}
	var id, accountID, viewerID int64
	err := a.db.R.QueryRowContext(ctx, `SELECT id, account_id, viewer_id FROM access_keys WHERE hash = ?`, keyHash(key)).
		Scan(&id, &accountID, &viewerID)
	if err != nil {
		return User{}, false
	}
	u, err := a.viewer(ctx, accountID, viewerID)
	if err != nil || u.ID != viewerID {
		// The account or the profile the key was made for has gone.
		return User{}, false
	}
	u.Key, u.IsAdmin = true, false
	a.mu.Lock()
	a.cache[key] = cached{user: u, expires: time.Now().Add(time.Minute)}
	a.mu.Unlock()
	// At most once a minute per key, thanks to the cache above.
	a.db.W.ExecContext(ctx, `UPDATE access_keys SET last_used_at = ? WHERE id = ?`, time.Now().Unix(), id)
	return u, true
}
