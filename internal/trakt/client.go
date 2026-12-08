// Package trakt keeps a profile's watch history in step with its Trakt
// account (trakt.tv): every completed play goes to Trakt, what is watched
// elsewhere and recorded on Trakt comes back, and what is playing right now
// shows on Trakt as it plays.
package trakt

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// DefaultBase is Trakt's API.
const DefaultBase = "https://api.trakt.tv"

// Client talks to Trakt as one API app (client id and secret).
type Client struct {
	Base      string
	ID        string
	Secret    string
	AuthBase  string // sign-in pages; AuthorizeBase when empty
	UserAgent string
	HTTP      *http.Client
	// Pause between a "slow down" answer and the retry, when Trakt doesn't say.
	RetryWait time.Duration
}

// NewClient returns a client for the API app.
func NewClient(id, secret, userAgent string) *Client {
	return &Client{Base: DefaultBase, ID: strings.TrimSpace(id), Secret: strings.TrimSpace(secret), UserAgent: userAgent,
		HTTP: &http.Client{Timeout: 60 * time.Second}, RetryWait: 2 * time.Second}
}

// Configured reports whether the API app's client id is known. The secret
// is optional: apps made since October 2026 are given none (Trakt signs
// their users in with PKCE), older ones still send theirs.
func (c *Client) Configured() bool { return c != nil && c.ID != "" }

// app is a request body naming the API app, with its secret if it has one.
func (c *Client) app(fields map[string]string) map[string]string {
	fields["client_id"] = c.ID
	if c.Secret != "" {
		fields["client_secret"] = c.Secret
	}
	return fields
}

// AuthorizeBase is where a person signs in to Trakt for the PKCE flow.
const AuthorizeBase = "https://auth.trakt.tv"

// RedirectOOB makes Trakt show the sign-in code for the person to copy.
const RedirectOOB = "urn:ietf:wg:oauth:2.0:oob"

// NewVerifier returns a PKCE code verifier and its S256 challenge.
func NewVerifier() (verifier, challenge string) {
	b := make([]byte, 48)
	rand.Read(b)
	verifier = base64.RawURLEncoding.EncodeToString(b)
	sum := sha256.Sum256([]byte(verifier))
	return verifier, base64.RawURLEncoding.EncodeToString(sum[:])
}

// AuthorizeURL is the page where a person approves the app (PKCE); Trakt
// then shows a code to paste back, which Exchange turns into a token.
func (c *Client) AuthorizeURL(challenge, state string) string {
	base := c.AuthBase
	if base == "" {
		base = AuthorizeBase
	}
	q := url.Values{"response_type": {"code"}, "client_id": {c.ID}, "redirect_uri": {RedirectOOB},
		"code_challenge": {challenge}, "code_challenge_method": {"S256"}, "state": {state}}
	return strings.TrimRight(base, "/") + "/oauth/authorize?" + q.Encode()
}

// Exchange trades the code Trakt showed after sign-in for a token.
func (c *Client) Exchange(ctx context.Context, code, verifier string) (Token, error) {
	var t Token
	_, err := c.do(ctx, "POST", "/oauth/token", "", c.app(map[string]string{
		"code": strings.TrimSpace(code), "code_verifier": verifier, "redirect_uri": RedirectOOB, "grant_type": "authorization_code"}), &t)
	if st := StatusCode(err); st == 400 || st == 401 {
		return t, errors.New("Trakt didn't accept that code; get a new one and paste all of it")
	}
	if err == nil && t.AccessToken == "" {
		err = errors.New("Trakt sent no token")
	}
	return t, err
}

// Error is an answer from Trakt that wasn't a success.
type Error struct {
	Status int
	Body   string
}

func (e *Error) Error() string {
	switch e.Status {
	case 401:
		return "Trakt no longer accepts this link (401); link the account again"
	case 403:
		if strings.Contains(e.Body, "Cloudflare") || strings.Contains(e.Body, "<html") {
			return "Trakt's firewall refused this server (403)"
		}
		return "Trakt refused the API app's client id (403)"
	case 420:
		return "the Trakt account is at its limit (420)"
	case 423:
		return "the Trakt account is locked (423); contact Trakt support"
	case 426:
		return "the Trakt account needs VIP for this (426)"
	case 429:
		return "Trakt asked to slow down (429)"
	}
	if e.Status >= 500 {
		return fmt.Sprintf("Trakt is having trouble (%d)", e.Status)
	}
	b := strings.TrimSpace(e.Body)
	if len(b) > 120 || strings.Contains(b, "<") {
		b = ""
	}
	return strings.TrimSpace(fmt.Sprintf("Trakt answered %d %s", e.Status, b))
}

// StatusCode returns the HTTP status of a Trakt error, or 0.
func StatusCode(err error) int {
	var e *Error
	if errors.As(err, &e) {
		return e.Status
	}
	return 0
}

// do sends one request. token may be empty (device linking). It retries a
// few times when Trakt asks to slow down, waiting as long as it says.
func (c *Client) do(ctx context.Context, method, path, token string, body, out any) (http.Header, error) {
	var payload []byte
	if body != nil {
		var err error
		if payload, err = json.Marshal(body); err != nil {
			return nil, err
		}
	}
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.Base, "/")+path, bytes.NewReader(payload))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("trakt-api-version", "2")
		req.Header.Set("trakt-api-key", c.ID)
		if c.UserAgent != "" {
			req.Header.Set("User-Agent", c.UserAgent)
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := c.HTTP.Do(req)
		if err != nil {
			return nil, fmt.Errorf("could not reach Trakt: %w", err)
		}
		raw, _ := io.ReadAll(io.LimitReader(res.Body, 64<<20))
		res.Body.Close()
		if res.StatusCode == 429 && attempt < 4 {
			wait := c.RetryWait
			if s, err := strconv.Atoi(res.Header.Get("Retry-After")); err == nil && s > 0 && c.RetryWait > 0 {
				wait = time.Duration(min(s, 120)) * time.Second
			}
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(wait):
			}
			continue
		}
		if res.StatusCode < 200 || res.StatusCode > 299 {
			if len(raw) > 2000 {
				raw = raw[:2000]
			}
			return res.Header, &Error{Status: res.StatusCode, Body: string(raw)}
		}
		if out != nil && len(raw) > 0 {
			if err := json.Unmarshal(raw, out); err != nil {
				return res.Header, fmt.Errorf("unexpected answer from Trakt: %w", err)
			}
		}
		return res.Header, nil
	}
}

// DeviceCode is the code a person types at VerificationURL to link an account.
type DeviceCode struct {
	DeviceCode      string `json:"device_code"`
	UserCode        string `json:"user_code"`
	VerificationURL string `json:"verification_url"`
	ExpiresIn       int    `json:"expires_in"`
	Interval        int    `json:"interval"`
}

// Token is an account's access to Trakt.
type Token struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int64  `json:"expires_in"`
	CreatedAt    int64  `json:"created_at"`
}

// ExpiresAt is when the access token stops working (unix seconds).
func (t Token) ExpiresAt() int64 {
	at := t.CreatedAt
	if at == 0 {
		at = time.Now().Unix()
	}
	in := t.ExpiresIn
	if in <= 0 {
		in = 24 * 3600
	}
	return at + in
}

// StartDevice asks Trakt for a code to link an account with.
func (c *Client) StartDevice(ctx context.Context) (DeviceCode, error) {
	var d DeviceCode
	_, err := c.do(ctx, "POST", "/oauth/device/code", "", map[string]string{"client_id": c.ID}, &d)
	if err == nil && (d.DeviceCode == "" || d.UserCode == "") {
		err = errors.New("Trakt sent no code")
	}
	return d, err
}

// Outcomes of PollDevice other than a token.
var (
	ErrPending = errors.New("waiting for the code to be entered")
	ErrDenied  = errors.New("the request was turned down on Trakt")
	ErrExpired = errors.New("the code ran out before it was entered")
)

// PollDevice asks whether the code has been entered yet.
func (c *Client) PollDevice(ctx context.Context, deviceCode string) (Token, error) {
	var t Token
	_, err := c.do(ctx, "POST", "/oauth/device/token", "",
		c.app(map[string]string{"code": deviceCode}), &t)
	switch StatusCode(err) {
	case 400, 429:
		return t, ErrPending
	case 404, 409, 410:
		return t, ErrExpired
	case 418:
		return t, ErrDenied
	}
	if err == nil && t.AccessToken == "" {
		err = errors.New("Trakt sent no token")
	}
	return t, err
}

// Refresh trades a refresh token for a new pair.
func (c *Client) Refresh(ctx context.Context, refresh string) (Token, error) {
	var t Token
	_, err := c.do(ctx, "POST", "/oauth/token", "", c.app(map[string]string{
		"refresh_token": refresh,
		"redirect_uri":  "urn:ietf:wg:oauth:2.0:oob", "grant_type": "refresh_token"}), &t)
	if err == nil && t.AccessToken == "" {
		err = errors.New("Trakt sent no token")
	}
	return t, err
}

// Revoke ends a token, when an account is unlinked.
func (c *Client) Revoke(ctx context.Context, token string) error {
	_, err := c.do(ctx, "POST", "/oauth/revoke", "", c.app(map[string]string{"token": token}), nil)
	return err
}

// Username returns the account's name on Trakt.
func (c *Client) Username(ctx context.Context, token string) (string, error) {
	var out struct {
		User struct {
			Username string `json:"username"`
			Name     string `json:"name"`
		} `json:"user"`
	}
	if _, err := c.do(ctx, "GET", "/users/settings", token, nil, &out); err != nil {
		return "", err
	}
	if out.User.Username != "" {
		return out.User.Username, nil
	}
	return out.User.Name, nil
}

// Activity is when the account's watched films and episodes last changed
// on Trakt, as one string to compare.
func (c *Client) Activity(ctx context.Context, token string) (string, error) {
	var out struct {
		Movies struct {
			WatchedAt string `json:"watched_at"`
		} `json:"movies"`
		Episodes struct {
			WatchedAt string `json:"watched_at"`
		} `json:"episodes"`
	}
	if _, err := c.do(ctx, "GET", "/sync/last_activities", token, nil, &out); err != nil {
		return "", err
	}
	return out.Movies.WatchedAt + "|" + out.Episodes.WatchedAt, nil
}

// IDs are a title's ids on Trakt.
type IDs struct {
	Trakt int64  `json:"trakt,omitempty"`
	TMDB  int64  `json:"tmdb,omitempty"`
	IMDB  string `json:"imdb,omitempty"`
}

// Play is one entry of an account's Trakt history.
type Play struct {
	ID        int64     `json:"id"`
	WatchedAt time.Time `json:"watched_at"`
	Type      string    `json:"type"` // movie | episode
	Movie     *struct {
		IDs IDs `json:"ids"`
	} `json:"movie"`
	Episode *struct {
		Season int `json:"season"`
		Number int `json:"number"`
	} `json:"episode"`
	Show *struct {
		IDs IDs `json:"ids"`
	} `json:"show"`
}

// Key names what was played the same way local items are named (see itemKey);
// "" when Trakt knows no TMDB id for it.
func (p Play) Key() string {
	switch {
	case p.Type == "movie" && p.Movie != nil && p.Movie.IDs.TMDB > 0:
		return movieKey(p.Movie.IDs.TMDB)
	case p.Type == "episode" && p.Episode != nil && p.Show != nil && p.Show.IDs.TMDB > 0:
		return episodeKey(p.Show.IDs.TMDB, p.Episode.Season, p.Episode.Number)
	}
	return ""
}

func movieKey(tmdb int64) string { return fmt.Sprintf("m:%d", tmdb) }
func episodeKey(show int64, season, number int) string {
	return fmt.Sprintf("e:%d:%d:%d", show, season, number)
}

const historyPage = 1000

// History reads the account's plays since a time (zero = all of them),
// page by page.
func (c *Client) History(ctx context.Context, token string, since time.Time, each func([]Play) error) error {
	for page := 1; page <= 2000; page++ {
		path := fmt.Sprintf("/sync/history?page=%d&limit=%d", page, historyPage)
		if !since.IsZero() {
			path += "&start_at=" + since.UTC().Format("2006-01-02T15:04:05.000Z")
		}
		var plays []Play
		h, err := c.do(ctx, "GET", path, token, nil, &plays)
		if err != nil {
			return err
		}
		if len(plays) > 0 {
			if err := each(plays); err != nil {
				return err
			}
		}
		pages, _ := strconv.Atoi(h.Get("X-Pagination-Page-Count"))
		if len(plays) == 0 || (pages > 0 && page >= pages) {
			return nil
		}
	}
	return nil
}

// HistoryMovie, HistoryShow: what AddHistory sends.
type HistoryMovie struct {
	WatchedAt string `json:"watched_at"`
	IDs       IDs    `json:"ids"`
}
type HistoryEpisode struct {
	Number    int    `json:"number"`
	WatchedAt string `json:"watched_at"`
}
type HistorySeason struct {
	Number   int              `json:"number"`
	Episodes []HistoryEpisode `json:"episodes"`
}
type HistoryShow struct {
	IDs     IDs             `json:"ids"`
	Seasons []HistorySeason `json:"seasons"`
}

// HistoryBatch is plays to add to an account's history.
type HistoryBatch struct {
	Movies []HistoryMovie `json:"movies,omitempty"`
	Shows  []HistoryShow  `json:"shows,omitempty"`
}

// HistoryResult is what Trakt did with a batch.
type HistoryResult struct {
	Added struct {
		Movies   int `json:"movies"`
		Episodes int `json:"episodes"`
	} `json:"added"`
	NotFound struct {
		Movies []struct {
			IDs IDs `json:"ids"`
		} `json:"movies"`
		Shows []struct {
			IDs IDs `json:"ids"`
		} `json:"shows"`
	} `json:"not_found"`
}

// AddHistory adds plays, each with its own time, to the account's history.
func (c *Client) AddHistory(ctx context.Context, token string, b HistoryBatch) (HistoryResult, error) {
	var out HistoryResult
	_, err := c.do(ctx, "POST", "/sync/history", token, b, &out)
	return out, err
}

// Titles names whole films and shows by TMDB id.
type Titles struct {
	Movies []TitleRef `json:"movies,omitempty"`
	Shows  []TitleRef `json:"shows,omitempty"`
}

// TitleRef is one film or show.
type TitleRef struct {
	IDs IDs `json:"ids"`
}

// RemoveHistory takes every play of the films and shows out of the
// account's history, and returns how many plays went.
func (c *Client) RemoveHistory(ctx context.Context, token string, t Titles) (int, error) {
	var out struct {
		Deleted struct {
			Movies   int `json:"movies"`
			Episodes int `json:"episodes"`
		} `json:"deleted"`
	}
	_, err := c.do(ctx, "POST", "/sync/history/remove", token, t, &out)
	return out.Deleted.Movies + out.Deleted.Episodes, err
}

// Scrobble is what is playing: a film, or an episode of a show.
type Scrobble struct {
	Movie *struct {
		IDs IDs `json:"ids"`
	} `json:"movie,omitempty"`
	Show *struct {
		IDs IDs `json:"ids"`
	} `json:"show,omitempty"`
	Episode *struct {
		Season int `json:"season"`
		Number int `json:"number"`
	} `json:"episode,omitempty"`
	Progress float64 `json:"progress"`
}

// Scrobble tells Trakt what the account is doing with a title: action is
// start, pause or stop. A stop past 80% adds the play to the history; Trakt
// answers 409 when it already took that play, which is not an error here.
func (c *Client) Scrobble(ctx context.Context, token, action string, s Scrobble) error {
	_, err := c.do(ctx, "POST", "/scrobble/"+action, token, s, nil)
	if StatusCode(err) == 409 {
		return nil
	}
	return err
}
