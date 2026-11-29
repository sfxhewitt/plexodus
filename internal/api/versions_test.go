package api

import (
	"testing"

	"github.com/sfxhewitt/plexodus/internal/auth"
)

func TestHDRAndResFromNames(t *testing.T) {
	for _, c := range []struct{ probed, name, want string }{
		{"", "Film (2026) 2160p WEB-DL DV HDR10+ H.265.mkv", "dv"},
		{"", "Film.2026.2160p.DoVi.mkv", "dv"},
		{"", "Film 2026 Dolby Vision.mkv", "dv"},
		{"", "Film.2026.2160p.HDR10Plus.mkv", "hdr10+"},
		{"", "Film.2026.2160p.HDR.mkv", "hdr10"},
		{"", "Film.2026.HLG.mkv", "hlg"},
		{"", "Film.2026.1080p.BluRay.x264.mkv", ""},
		{"", "DVD.Rip.Advert.mkv", ""}, // "dv" only as a word of its own
		{"sdr", "Film.2026.2160p.DV.mkv", "dv"},
		{"sdr", "Film.2026.1080p.mkv", "sdr"},
		{"hdr10", "Film.2026.2160p.DV.mkv", "dv"},
		{"hdr10", "Film.2026.2160p.mkv", "hdr10"},
		{"dv", "Film.mkv", "dv"},
	} {
		if got := hdrOf(c.probed, c.name); got != c.want {
			t.Errorf("hdrOf(%q, %q) = %q, want %q", c.probed, c.name, got, c.want)
		}
	}
	for _, c := range []struct {
		w, h       int
		name, want string
	}{
		{2880, 2160, "x.mkv", "4K"},
		{3840, 1600, "x.mkv", "4K"},
		{1920, 800, "x.mkv", "1080p"},
		{1280, 720, "x.mkv", "720p"},
		{720, 480, "x.mkv", "SD"},
		{0, 0, "Film.2160p.mkv", "4K"},
		{0, 0, "Film UHD.mkv", "4K"},
		{0, 0, "Film.1080p.mkv", "1080p"},
		{0, 0, "Film.mkv", ""},
	} {
		if got := resOf(c.w, c.h, c.name); got != c.want {
			t.Errorf("resOf(%d, %d, %q) = %q, want %q", c.w, c.h, c.name, got, c.want)
		}
	}
}

// A film's page lists its own copies and the same film in another library; an
// episode's the same episode of the same show elsewhere.
func TestItemVersions(t *testing.T) {
	s, admin := testServer(t)
	for _, q := range []string{
		`UPDATE items SET tmdb_id = 949 WHERE id = 10`,
		`INSERT INTO items(id, library_id, kind, guid, title, sort_title, tmdb_id, parent_id, season_number, episode_number, added_at, updated_at) VALUES
			(11, 2, 'movie', 'm11', 'Heat', 'heat', 949, NULL, NULL, NULL, 0, 0),
			(30, 1, 'show', 's30', 'Show', 'show', 77, NULL, NULL, NULL, 0, 0),
			(31, 1, 'season', 's31', 'Season 1', 's1', NULL, 30, 1, NULL, 0, 0),
			(32, 1, 'episode', 's32', 'Pilot', 'pilot', NULL, 31, 1, 1, 0, 0),
			(40, 2, 'show', 's40', 'Show', 'show', 77, NULL, NULL, NULL, 0, 0),
			(41, 2, 'season', 's41', 'Season 1', 's1', NULL, 40, 1, NULL, 0, 0),
			(42, 2, 'episode', 's42', 'Pilot', 'pilot', NULL, 41, 1, 1, 0, 0),
			(43, 2, 'episode', 's43', 'Two', 'two', NULL, 41, 1, 2, 0, 0)`,
		`INSERT INTO media_files(id, item_id, library_id, path, size, mtime, width, height, hdr) VALUES
			(1, 10, 1, '/m/Heat (1995)/Heat.2160p.DV.mkv', 60, 1, 3840, 2160, NULL),
			(2, 10, 1, '/m/Heat (1995)/Heat.1080p.mkv', 10, 1, 1920, 1080, 'sdr'),
			(3, 11, 2, '/a/Heat (1995)/Heat.720p.mkv', 5, 1, NULL, NULL, NULL),
			(4, 20, 2, '/a/Akira/Akira.mkv', 5, 1, NULL, NULL, NULL),
			(5, 32, 1, '/t/Show/S01E01.2160p.HDR.mkv', 20, 1, NULL, NULL, NULL),
			(6, 42, 2, '/a/Show/S01E01.1080p.mkv', 4, 1, NULL, NULL, NULL),
			(7, 43, 2, '/a/Show/S01E02.1080p.mkv', 4, 1, NULL, NULL, NULL)`,
	} {
		if _, err := s.db.W.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	get := func(u auth.User, id string) Detail {
		var d Detail
		call(t, s, u, s.handleItem, "GET", "/api/items/"+id, "", map[string]string{"id": id}, &d)
		return d
	}

	d := get(admin, "10")
	if len(d.Versions) != 3 {
		t.Fatalf("versions = %+v", d.Versions)
	}
	want := []Version{
		{ItemID: 10, FileID: 1, Library: "Movies", Res: "4K", HDR: "dv", Size: 60},
		{ItemID: 10, FileID: 2, Library: "Movies", Res: "1080p", HDR: "sdr", Size: 10},
		{ItemID: 11, FileID: 3, Library: "Anime", Res: "720p", Size: 5},
	}
	for i, w := range want {
		if d.Versions[i] != w {
			t.Errorf("version %d = %+v, want %+v", i, d.Versions[i], w)
		}
	}
	if d.Files[0].HDR != "dv" || d.Files[1].HDR != "sdr" {
		t.Errorf("files hdr = %q %q", d.Files[0].HDR, d.Files[1].HDR)
	}
	// A film with one copy has no list.
	if d := get(admin, "20"); d.Versions != nil {
		t.Errorf("single copy versions = %+v", d.Versions)
	}
	// The same episode in the other library, and only that episode.
	d = get(admin, "32")
	if len(d.Versions) != 2 || d.Versions[0].FileID != 5 || d.Versions[0].HDR != "hdr10" || d.Versions[1].FileID != 6 || d.Versions[1].ItemID != 42 {
		t.Errorf("episode versions = %+v", d.Versions)
	}
	if d := get(admin, "43"); d.Versions != nil {
		t.Errorf("episode two versions = %+v", d.Versions)
	}

	// Someone who can't see the other library isn't offered its copy.
	friend, err := s.auth.CreateUser(t.Context(), "friend", "password123", false)
	if err != nil {
		t.Fatal(err)
	}
	friend.AllLibraries = false
	friend.Libraries = []int64{1}
	if d := get(friend, "10"); len(d.Versions) != 2 {
		t.Errorf("friend versions = %+v", d.Versions)
	}
}
