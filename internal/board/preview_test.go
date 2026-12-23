package board

import "testing"

func TestMediaPreview(t *testing.T) {
	for link, want := range map[string]Preview{
		"https://mobile.twitter.com/user/status/123":                        {"x", "123", false},
		"https://fixupx.com/i/web/status/123":                               {"x", "123", false},
		"https://example.org/user/status/123456789012345":                   {},
		"https://i.imgur.com/abcDE.gifv":                                    {"imgur", "abcDE", true},
		"https://open.spotify.com/intl-en/track/1234567890123456789012":     {"track", "1234567890123456789012", true},
		"https://spoti.fi/example":                                          {Telegram: true},
		"https://youtu.be/dQw4w9WgXcQ?t=42":                                 {"youtube", "dQw4w9WgXcQ", true},
		"https://www.youtube.com/watch?v=dQw4w9WgXcQ":                       {"youtube", "dQw4w9WgXcQ", true},
		"https://open.spotify.com.example.com/track/1234567890123456789012": {},
		"https://user@youtu.be/dQw4w9WgXcQ":                                 {},
	} {
		if got := MediaPreview(link); got != want {
			t.Errorf("%s: %+v", link, got)
		}
	}
}
