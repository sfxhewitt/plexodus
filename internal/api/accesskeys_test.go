package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sfxhewitt/plexodus/internal/auth"
)

func keyCall(t *testing.T, h http.Handler, method, path, bearer, body string, out any) int {
	t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if bearer != "" {
		r.Header.Set("Authorization", "Bearer "+bearer)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if out != nil {
		json.Unmarshal(w.Body.Bytes(), out)
	}
	return w.Code
}

// An access key reads and changes its viewer's watchlist and nothing else,
// and stops working the moment it is switched off.
func TestAccessKey(t *testing.T) {
	s, u := testServer(t)
	ctx := context.Background()
	h := s.Handler()
	session, _, err := s.auth.Login(ctx, "daniel", "password123")
	if err != nil {
		t.Fatal(err)
	}

	var made struct {
		Key  string         `json:"key"`
		Info auth.AccessKey `json:"info"`
	}
	if code := keyCall(t, h, "POST", "/api/me/keys", session, `{"name":"Claude"}`, &made); code != 200 {
		t.Fatalf("create: %d", code)
	}
	if !strings.HasPrefix(made.Key, auth.KeyPrefix) || made.Info.Hint != made.Key[len(made.Key)-4:] {
		t.Fatalf("key = %+v", made)
	}
	var stored string
	s.db.R.QueryRow(`SELECT hash FROM access_keys WHERE id = ?`, made.Info.ID).Scan(&stored)
	if stored == "" || strings.Contains(stored, made.Key) {
		t.Fatalf("the key must be stored hashed, got %q", stored)
	}

	// What a key may do.
	var me auth.User
	if code := keyCall(t, h, "GET", "/api/me", made.Key, "", &me); code != 200 || me.ID != u.ID || me.IsAdmin || !me.Key {
		t.Fatalf("me: %d %+v", code, me)
	}
	if code := keyCall(t, h, "POST", "/api/items/10/watchlist", made.Key, `{"on":true}`, nil); code != 200 {
		t.Fatalf("add to watchlist: %d", code)
	}
	var n int
	s.db.R.QueryRow(`SELECT COUNT(*) FROM watchlist WHERE user_id = ? AND item_id = 10`, u.ID).Scan(&n)
	if n != 1 {
		t.Fatalf("watchlist rows = %d", n)
	}
	for _, p := range []string{"/api/watchlist", "/api/search?q=heat&part=titles", "/api/history", "/api/items/10", "/api/libraries"} {
		if code := keyCall(t, h, "GET", p, made.Key, "", nil); code != 200 {
			t.Errorf("GET %s with a key: %d", p, code)
		}
	}

	// What it may not: admin routes, playing, settings, more keys, deleting.
	for _, c := range [][2]string{
		{"GET", "/api/settings"}, {"GET", "/api/users"}, {"GET", "/api/home"}, {"GET", "/api/play/1"},
		{"POST", "/api/me/keys"}, {"GET", "/api/me/keys"}, {"DELETE", "/api/me"}, {"POST", "/api/items/10/watched"},
		{"PUT", "/api/me/password"}, {"POST", "/api/libraries/scan"}, {"GET", "/api/profiles"},
	} {
		if code := keyCall(t, h, c[0], c[1], made.Key, `{}`, nil); code != http.StatusUnauthorized {
			t.Errorf("%s %s with a key: %d, want 401", c[0], c[1], code)
		}
	}
	// A key in the session cookie is not a sign-in.
	r := httptest.NewRequest("GET", "/api/me", nil)
	r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: made.Key})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("key as cookie: %d", w.Code)
	}
	if code := keyCall(t, h, "GET", "/api/me", auth.KeyPrefix+"nope", "", nil); code != http.StatusUnauthorized {
		t.Errorf("wrong key: %d", code)
	}

	// Listed without the key itself, then switched off.
	var list struct {
		Keys []auth.AccessKey `json:"keys"`
	}
	keyCall(t, h, "GET", "/api/me/keys", session, "", &list)
	if len(list.Keys) != 1 || list.Keys[0].LastUsed == 0 || list.Keys[0].Name != "Claude" {
		t.Fatalf("list = %+v", list)
	}
	if code := keyCall(t, h, "DELETE", "/api/me/keys/"+itoa(made.Info.ID), session, "", nil); code != 200 {
		t.Fatalf("delete: %d", code)
	}
	if code := keyCall(t, h, "GET", "/api/me", made.Key, "", nil); code != http.StatusUnauthorized {
		t.Errorf("switched-off key still works: %d", code)
	}
}

// A key made on a profile acts as that profile, and dies with it.
func TestAccessKeyProfile(t *testing.T) {
	s, u := testServer(t)
	ctx := context.Background()
	res, err := s.db.W.Exec(`INSERT INTO users(username, password_hash, is_admin, created_at, parent_id, display_name)
		VALUES('profile:abc', '', 0, 0, ?, 'Dad')`, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	pid, _ := res.LastInsertId()
	key, _, err := s.auth.CreateKey(ctx, auth.User{ID: pid, AccountID: u.ID, IsProfile: true}, "")
	if err != nil {
		t.Fatal(err)
	}
	got, ok := s.auth.LookupKey(ctx, key)
	if !ok || got.ID != pid || got.AccountID != u.ID || got.IsAdmin || !got.Key {
		t.Fatalf("lookup = %+v %v", got, ok)
	}
	if _, ok := s.auth.Lookup(ctx, key); ok {
		t.Fatal("a key must not pass as a session")
	}
	s.db.W.Exec(`DELETE FROM users WHERE id = ?`, pid)
	s.auth.Forget()
	if _, ok := s.auth.LookupKey(ctx, key); ok {
		t.Fatal("key outlived its profile")
	}
}
