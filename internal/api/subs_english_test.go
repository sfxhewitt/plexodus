package api

import (
	"reflect"
	"testing"

	"github.com/sfxhewitt/plexodus/internal/subs"
)

func TestEnglishTracks(t *testing.T) {
	ids := func(ts []subs.Track) []string {
		out := []string{}
		for _, t := range ts {
			out = append(out, t.ID)
		}
		return out
	}
	cases := []struct {
		name     string
		in       []subs.Track
		want     []string
		embedded []bool
	}{
		{"English and English forced only", []subs.Track{
			{ID: "s2", Language: "eng"}, {ID: "s3", Language: "eng", Forced: true}, {ID: "s4", Language: "spa"},
			{ID: "s5", Language: "fre", Forced: true}, {ID: "s6", Language: "en-GB"}, {ID: "s7"},
			{ID: "x0", Language: "de", External: true}, {ID: "x1", Language: "en", External: true}, {ID: "x2", External: true},
		}, []string{"s2", "s3", "s6", "x1", "x2"}, []bool{true, true, false, false, true, false}},
		{"unlabelled track kept when nothing is English", []subs.Track{
			{ID: "s2"}, {ID: "s3", Language: "ger"},
		}, []string{"s2"}, []bool{true, false}},
		{"named English with no language tag", []subs.Track{
			{ID: "s2", Language: "und", Title: "English SDH"}, {ID: "s3", Title: "Commentary"},
		}, []string{"s2"}, []bool{true, false}},
		{"only other languages: nothing but the download", []subs.Track{
			{ID: "s2", Language: "jpn"}, {ID: "o0", Language: "eng", External: true, Online: true},
		}, []string{"o0"}, []bool{false}},
		{"no tracks", nil, []string{}, []bool{}},
	}
	for _, c := range cases {
		got, emb := englishTracks(c.in)
		if !reflect.DeepEqual(ids(got), c.want) || !reflect.DeepEqual(emb, c.embedded) {
			t.Errorf("%s: got %v %v, want %v %v", c.name, ids(got), emb, c.want, c.embedded)
		}
	}
}
