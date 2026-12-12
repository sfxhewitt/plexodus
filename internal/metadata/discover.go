package metadata

import (
	"context"
	"fmt"
	"net/url"
	"strings"
)

// Found is a film or show on TMDB, as search shows it for titles that
// aren't in the library. Kind is "movie" or "show", like library items.
type Found struct {
	TMDB        int64  `json:"tmdbId"`
	Kind        string `json:"kind"`
	Title       string `json:"title"`
	Year        int    `json:"year,omitempty"`
	ReleaseDate string `json:"releaseDate,omitempty"` // YYYY-MM-DD; empty while unannounced
	Poster      string `json:"poster,omitempty"`
	Overview    string `json:"overview,omitempty"`
}

func dateYear(date string) int {
	y := 0
	if len(date) >= 4 {
		fmt.Sscan(date[:4], &y)
	}
	return y
}

// SearchAll searches films and shows together in one request, best match
// first, unreleased titles included.
func (t *TMDB) SearchAll(ctx context.Context, query string) ([]Found, error) {
	var out struct {
		Results []struct {
			SearchResult
			MediaType string `json:"media_type"`
		} `json:"results"`
	}
	if err := t.get(ctx, "/search/multi", url.Values{"query": {query}, "include_adult": {"false"}}, &out); err != nil {
		return nil, err
	}
	found := []Found{}
	for _, r := range out.Results {
		f := Found{TMDB: r.ID, Title: r.DisplayTitle(), Poster: r.PosterPath, Overview: strings.TrimSpace(r.Overview)}
		switch r.MediaType {
		case "movie":
			f.Kind, f.ReleaseDate = "movie", r.ReleaseDate
		case "tv":
			f.Kind, f.ReleaseDate = "show", r.FirstAirDate
		default: // people
			continue
		}
		if f.TMDB == 0 || f.Title == "" {
			continue
		}
		f.Year = dateYear(f.ReleaseDate)
		found = append(found, f)
	}
	return found, nil
}

// Find looks one film ("movie") or show ("show") up by its TMDB id.
func (t *TMDB) Find(ctx context.Context, kind string, id int64) (*Found, error) {
	if kind == "show" {
		s, err := t.Show(ctx, id)
		if err != nil {
			return nil, err
		}
		return &Found{TMDB: s.ID, Kind: "show", Title: s.Name, Year: dateYear(s.FirstAirDate), ReleaseDate: s.FirstAirDate,
			Poster: s.PosterPath, Overview: strings.TrimSpace(s.Overview)}, nil
	}
	m, err := t.Movie(ctx, id)
	if err != nil {
		return nil, err
	}
	return &Found{TMDB: m.ID, Kind: "movie", Title: m.Title, Year: dateYear(m.ReleaseDate), ReleaseDate: m.ReleaseDate,
		Poster: m.PosterPath, Overview: strings.TrimSpace(m.Overview)}, nil
}
