package metadata

import (
	"context"
	"log"
	"regexp"
	"strings"
	"unicode"
)

// Shows that share a name. "I'm a Celebrity... Get Me Out of Here!" is a
// British show and an Australian one, and TMDB lists them under the same
// title, so the first search result is a coin toss. Among results with the
// same name the pick is the one that has the seasons and episodes found on
// disk; if that doesn't settle it, the one from the server's country
// (Agent.Country), or from the country named on the folder ("Show (UK)").

var reCountryTag = regexp.MustCompile(`(?i)\s*\((UK|GB|US|USA|AU|AUS|NZ|CA|IE)\)\s*$`)

var countryCodes = map[string]string{"UK": "GB", "USA": "US", "AUS": "AU"}

// splitCountryTag takes "The Office (US)" apart into "The Office" and "US".
func splitCountryTag(title string) (string, string) {
	m := reCountryTag.FindStringSubmatch(title)
	if m == nil {
		return title, ""
	}
	rest := strings.TrimSpace(title[:len(title)-len(m[0])])
	if rest == "" {
		return title, ""
	}
	c := strings.ToUpper(m[1])
	if full, ok := countryCodes[c]; ok {
		c = full
	}
	return rest, c
}

// normName reduces a title to its letters and digits, so punctuation and
// spacing ("Celebrity... Get" / "Celebrity...Get") don't matter.
func normName(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// sameNamed returns the results called name, in TMDB's order.
func sameNamed(results []SearchResult, name string) []SearchResult {
	n := normName(name)
	var out []SearchResult
	for _, r := range results {
		if n != "" && (normName(r.Name) == n || normName(r.OriginalName) == n) {
			out = append(out, r)
			if len(out) == 5 {
				break
			}
		}
	}
	return out
}

type diskSeason struct{ number, lastEpisode int }

func (a *Agent) diskSeasons(ctx context.Context, showID int64) []diskSeason {
	rows, err := a.db.R.QueryContext(ctx, `SELECT s.season_number, COALESCE(MAX(e.episode_number), 0)
		FROM items s LEFT JOIN items e ON e.parent_id = s.id AND e.kind = 'episode'
		WHERE s.parent_id = ? AND s.kind = 'season' AND s.season_number > 0 GROUP BY s.id`, showID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []diskSeason
	for rows.Next() {
		var d diskSeason
		rows.Scan(&d.number, &d.lastEpisode)
		out = append(out, d)
	}
	return out
}

func hasCountry(cs []string, c string) bool {
	for _, x := range cs {
		if strings.EqualFold(x, c) {
			return true
		}
	}
	return false
}

// pickShow chooses between the search results called name for the show
// item itemID. With fewer than two of them it is TMDB's first result.
func (a *Agent) pickShow(ctx context.Context, itemID int64, results []SearchResult, name, country string) int64 {
	group := sameNamed(results, name)
	if len(group) < 2 {
		return results[0].ID
	}
	disk := a.diskSeasons(ctx, itemID)
	t := a.TMDB()
	best, bestFit, bestHome := group[0].ID, -1, false
	for _, c := range group {
		fit, origin := 0, c.OriginCountry
		if len(disk) > 0 {
			d, err := t.Show(ctx, c.ID)
			if err != nil {
				continue
			}
			if len(d.OriginCountry) > 0 {
				origin = d.OriginCountry
			}
			episodes := map[int]int{}
			for _, s := range d.Seasons {
				episodes[s.SeasonNumber] = s.EpisodeCount
			}
			for _, s := range disk {
				if n, ok := episodes[s.number]; ok {
					fit++
					if n >= s.lastEpisode {
						fit++
					}
				}
			}
		}
		home := country != "" && hasCountry(origin, country)
		if fit > bestFit || (fit == bestFit && home && !bestHome) {
			best, bestFit, bestHome = c.ID, fit, home
		}
	}
	return best
}

const sameNameSetting = "same_name_rematch_v1"

// rematchSameName runs once on a library that was matched before pickShow
// existed: shows that took TMDB's first result are looked at again, and
// moved when another show of the same name fits better. Shows matched by
// hand or copied from Plex are left alone, except in a recordings library,
// which holds what was broadcast here whatever Plex made of the name.
func (a *Agent) rematchSameName(ctx context.Context) int {
	if a.db.Setting(ctx, sameNameSetting) != "" {
		return 0
	}
	rows, err := a.db.R.QueryContext(ctx, `SELECT i.id, i.title, i.tmdb_id FROM items i
		JOIN libraries l ON l.id = i.library_id
		WHERE i.kind = 'show' AND i.meta_state = 'matched' AND i.tmdb_id IS NOT NULL AND i.match_manual = 0
			AND (l.name LIKE '%record%' OR NOT EXISTS (SELECT 1 FROM plex_links p WHERE p.item_id = i.id))`)
	if err != nil {
		log.Printf("metadata: same-name rematch: %v", err)
		return 0
	}
	type show struct {
		id, tmdb int64
		title    string
	}
	var shows []show
	for rows.Next() {
		var s show
		rows.Scan(&s.id, &s.title, &s.tmdb)
		shows = append(shows, s)
	}
	rows.Close()

	t := a.TMDB()
	moved := 0
	for _, s := range shows {
		if ctx.Err() != nil {
			return moved // not finished: starts again next time
		}
		results, err := t.Search(ctx, "tv", s.title, 0)
		if err != nil {
			continue
		}
		group := sameNamed(results, s.title)
		current := false
		for _, r := range group {
			current = current || r.ID == s.tmdb
		}
		if len(group) < 2 || !current {
			continue
		}
		pick := a.pickShow(ctx, s.id, group, s.title, a.Country)
		if pick == s.tmdb {
			continue
		}
		if err := a.Apply(ctx, s.id, "show", pick); err != nil {
			log.Printf("metadata: same-name rematch %q: %v", s.title, err)
			continue
		}
		log.Printf("metadata: same-name rematch: %q moved from TMDB %d to %d", s.title, s.tmdb, pick)
		moved++
	}
	if ctx.Err() != nil {
		return moved
	}
	if err := a.db.SetSetting(ctx, sameNameSetting, "1"); err != nil {
		log.Printf("metadata: same-name rematch: %v", err)
	}
	log.Printf("metadata: same-name rematch: looked at %d shows, moved %d", len(shows), moved)
	if moved > 0 && a.OnRematch != nil {
		a.OnRematch()
	}
	return moved
}
