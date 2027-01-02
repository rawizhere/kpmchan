package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/rawizhere/pabochan/internal/config"
)

func TestDetectLang(t *testing.T) {
	cases := []struct {
		name   string
		accept string
		cookie string
		want   string
	}{
		{"ko-KR", "ko-KR", "", "ko"},
		{"ko list", "ko-KR,ko;q=0.9,en-US;q=0.8", "", "ko"},
		{"ru-RU", "ru-RU", "", "ru"},
		{"en-GB", "en-GB", "", "en"},
		{"ja-JP unmatched", "ja-JP", "", "en"},
		{"de-DE unmatched", "de-DE", "", "en"},
		{"be-BY not ru", "be-BY", "", "en"},
		{"kk-KZ not ru", "kk-KZ", "", "en"},
		{"uz-UZ not ru", "uz-UZ", "", "en"},
		{"ky not ru", "ky", "", "en"},
		{"fr then ko", "fr;q=1, ko;q=0.8", "", "ko"},
		{"en lower than ru", "en;q=0.5, ru;q=0.9", "", "ru"},
		{"q=0 excluded", "ko;q=0, ru;q=0.5", "", "ru"},
		{"bad tag does not drop ko", "ko-KR, xx-abc", "", "ko"},
		{"bad tag before ko", "bad_!!, ko;q=0.5", "", "ko"},
		{"und does not override ko", "und, ko;q=0.9", "", "ko"},
		{"und-KR does not infer ko", "und-KR", "", "en"},
		{"underscore tag rejected", "ko_KR", "", "en"},
		{"bare q rejected", "ru;q, ko;q=0.5", "", "ko"},
		{"scientific q rejected", "ru;q=1e0, ko;q=0.5", "", "ko"},
		{"empty", "", "", "en"},
		{"malformed", ";;;not-a-lang===!", "", "en"},
		{"cookie ko overrides en", "en-US", "ko", "ko"},
		{"cookie ru overrides ko", "ko-KR", "ru", "ru"},
		{"cookie en overrides ru", "ru-RU", "en", "en"},
		{"invalid cookie falls back to accept", "ko-KR", "fr", "ko"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			if tc.accept != "" {
				req.Header.Set("Accept-Language", tc.accept)
			}
			if tc.cookie != "" {
				req.AddCookie(&http.Cookie{Name: langCookie, Value: tc.cookie})
			}
			if got := detectLang(req); got != tc.want {
				t.Errorf("detectLang(%q, cookie=%q) = %q, want %q", tc.accept, tc.cookie, got, tc.want)
			}
		})
	}
}

func TestSetLang(t *testing.T) {
	s := &Server{Deps: Deps{Config: config.Config{BaseURL: &url.URL{Scheme: "http"}}}}
	for _, tc := range []struct {
		input string
		want  string
	}{
		{"en", "en"},
		{"ru", "ru"},
		{"ko", "ko"},
		{"jp", "en"},
		{"", "en"},
	} {
		form := url.Values{"lang": {tc.input}, "back": {"/kpop/"}}
		req := httptest.NewRequest(http.MethodPost, "/lang", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		if err := s.setLang(rec, req, nil); err != nil {
			t.Fatalf("setLang(%q) err = %v", tc.input, err)
		}
		res := rec.Result()
		if res.StatusCode != http.StatusSeeOther {
			t.Errorf("setLang(%q) status = %d, want 303", tc.input, res.StatusCode)
		}
		var got string
		for _, c := range res.Cookies() {
			if c.Name == langCookie {
				got = c.Value
			}
		}
		if got != tc.want {
			t.Errorf("setLang(%q) cookie = %q, want %q", tc.input, got, tc.want)
		}
	}
}
