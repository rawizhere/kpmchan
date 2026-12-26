package releases

import (
	"testing"
	"time"
)

func block(key, value, lines string) string {
	out := `<div><div><div class="gspb_text">` + key + `</div></div><div><div><span class="gspb_meta_value">` + value + `</span></div></div>`
	if lines != "" {
		out += `<div><div class="gspb_text">` + lines + `</div></div>`
	}
	return out + `</div>`
}

func TestParse(t *testing.T) {
	type want struct{ day, at, artist, kind, title, track string }
	for name, c := range map[string]struct {
		title, content, excerpt string
		want                    []want
	}{
		"blocks": {
			"ATEEZ 15th Mini Album – GOLDEN HOUR (2026)",
			block("Artist", "ATEEZ", "") + block("Release Date", "November 13, 2026 · Friday · 2 PM KST", "") +
				block("Album", "15th Mini Album – GOLDEN HOUR", "") + block("Tracklist", "Title – “Up”", ""),
			"",
			[]want{{"2026-11-13", "05:00", "ATEEZ", "15th Mini Album", "GOLDEN HOUR", "Up"}},
		},
		"hour only in the excerpt": {
			"YVES 5th EP – Cute (2026)", block("Artist", "YVES", "") + block("Release Date", "November 20, 2026", "") + block("Album", "5th EP – Cute", ""),
			"<p>November 20, 2026 · Friday · 12 AM KST</p>",
			[]want{{"2026-11-20", "15:00", "YVES", "5th EP", "Cute", ""}},
		},
		"no hour": {
			"YVES 5th EP – Cute (2026)", block("Artist", "YVES", "") + block("Release Date", "November 20, 2026", "") + block("Album", "5th EP – Cute", ""), "",
			[]want{{"2026-11-20", "", "YVES", "5th EP", "Cute", ""}},
		},
		"table with two dates": {
			"IVE 2nd Album – Wave (2025)", `<table><tr><td>Artist</td><td>IVE</td></tr><tr><td>Album</td><td>2nd Album – Wave</td></tr>
				<tr><td>Title Track</td><td>“Sea”</td></tr><tr><td>Pre-release</td><td>August 25, 2025 at 6 PM KST</td></tr>
				<tr><td>Release Date</td><td>September 1, 2025 at 18:00 JST</td></tr></table>`, "",
			[]want{{"2025-08-25", "09:00", "IVE", "Pre-release", "Wave", ""}, {"2025-09-01", "09:00", "IVE", "2nd Album", "Wave", "Sea"}},
		},
		"extra date next to the album": {
			"TXT 9th Mini Album – STORM (2026)",
			block("Artist", "TXT", "") + block("Release Date", "November 16, 2026 · 6 PM KST", "") +
				block("Album", "9th Mini Album – STORM", "") + block("Release", "", "November 2, 2026 at 6 PM KST<br>Pre-release “Bite”"),
			"",
			[]want{{"2026-11-16", "09:00", "TXT", "9th Mini Album", "STORM", ""}, {"2026-11-02", "09:00", "TXT", "STORM", "Pre-release “Bite”", ""}},
		},
		"only the excerpt": {
			"CL Digital Single – ICONIC (2026)", "<p>Soon.</p>", "<p>November 20, 2026 · 1 PM ET</p>",
			[]want{{"2026-11-20", "18:00", "CL Digital Single", "", "ICONIC", ""}},
		},
		"no date": {"CL – ICONIC (2026)", "<p>Soon.</p>", "", nil},
	} {
		t.Run(name, func(t *testing.T) {
			got := parse(c.title, c.content, c.excerpt)
			if len(got) != len(c.want) {
				t.Fatalf("got %+v", got)
			}
			for i, r := range got {
				at := ""
				if r.At != nil {
					at = r.At.Format("15:04")
				}
				if g := (want{r.Day.Format(time.DateOnly), at, r.Artist, r.Kind, r.Title, r.Track}); g != c.want[i] {
					t.Errorf("got %+v, want %+v", g, c.want[i])
				}
			}
		})
	}
}
