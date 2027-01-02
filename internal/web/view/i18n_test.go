package view

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode"
)

var printfVerbRe = regexp.MustCompile(`%[ds]`)

func printfVerbs(s string) []string {
	verbs := printfVerbRe.FindAllString(s, -1)
	slices.Sort(verbs)
	return verbs
}

func hasCyrillic(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Cyrillic, r) {
			return true
		}
	}
	return false
}

func TestI18nCompleteness(t *testing.T) {
	for k, ruVal := range ruStrings {
		koVal, ok := koStrings[k]
		if !ok {
			t.Errorf("koStrings missing key %q", k)
			continue
		}
		if strings.TrimSpace(ruVal) == "" {
			t.Errorf("ruStrings[%q] is empty", k)
		}
		if strings.TrimSpace(koVal) == "" {
			t.Errorf("koStrings[%q] is empty", k)
		}
		want := printfVerbs(k)
		if got := printfVerbs(ruVal); !slices.Equal(got, want) {
			t.Errorf("ruStrings[%q] verbs = %v, want %v", k, got, want)
		}
		if got := printfVerbs(koVal); !slices.Equal(got, want) {
			t.Errorf("koStrings[%q] verbs = %v, want %v", k, got, want)
		}
		if hasCyrillic(koVal) {
			t.Errorf("koStrings[%q] contains Cyrillic: %q", k, koVal)
		}
	}
	for k := range koStrings {
		if _, ok := ruStrings[k]; !ok {
			t.Errorf("koStrings has extra key not in ruStrings: %q", k)
		}
	}

	trRe := regexp.MustCompile(`\btr\(ctx,\s*"((?:\\.|[^"\\])*)"\)`)
	goRe := regexp.MustCompile(`\b(?:view\.)?(?:Translate|Format)\([^,]+,\s*"((?:\\.|[^"\\])*)"`)

	templFiles, err := filepath.Glob("*.templ")
	if err != nil {
		t.Fatal(err)
	}
	viewGoFiles, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range viewGoFiles {
		if strings.HasSuffix(path, "_test.go") || strings.HasSuffix(path, "_templ.go") {
			continue
		}
		templFiles = append(templFiles, path)
	}
	for _, path := range templFiles {
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range trRe.FindAllSubmatch(src, -1) {
			key, err := strconv.Unquote(`"` + string(m[1]) + `"`)
			if err != nil {
				t.Fatalf("%s: unquote %q: %v", path, m[1], err)
			}
			if _, ok := ruStrings[key]; !ok {
				t.Errorf("%s: missing in ruStrings: %q", path, key)
			}
			if _, ok := koStrings[key]; !ok {
				t.Errorf("%s: missing in koStrings: %q", path, key)
			}
		}
		for _, m := range goRe.FindAllSubmatch(src, -1) {
			key, err := strconv.Unquote(`"` + string(m[1]) + `"`)
			if err != nil {
				t.Fatalf("%s: unquote %q: %v", path, m[1], err)
			}
			if _, ok := ruStrings[key]; !ok {
				t.Errorf("%s: missing in ruStrings: %q", path, key)
			}
			if _, ok := koStrings[key]; !ok {
				t.Errorf("%s: missing in koStrings: %q", path, key)
			}
		}
	}

	webFiles, err := filepath.Glob("../*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range webFiles {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range goRe.FindAllSubmatch(src, -1) {
			key, err := strconv.Unquote(`"` + string(m[1]) + `"`)
			if err != nil {
				t.Fatalf("%s: unquote %q: %v", path, m[1], err)
			}
			if _, ok := ruStrings[key]; !ok {
				t.Errorf("%s: missing in ruStrings: %q", path, key)
			}
			if _, ok := koStrings[key]; !ok {
				t.Errorf("%s: missing in koStrings: %q", path, key)
			}
		}
	}
}

func TestI18nHelpers(t *testing.T) {
	ctxEN := WithLang(context.Background(), "en")
	ctxRU := WithLang(context.Background(), "ru")
	ctxKO := WithLang(context.Background(), "ko")
	ctxBad := WithLang(context.Background(), "ja")

	if got := LangOf(ctxEN); got != "en" {
		t.Errorf("LangOf(en) = %q", got)
	}
	if got := LangOf(ctxRU); got != "ru" {
		t.Errorf("LangOf(ru) = %q", got)
	}
	if got := LangOf(ctxKO); got != "ko" {
		t.Errorf("LangOf(ko) = %q", got)
	}
	if got := LangOf(ctxBad); got != "en" {
		t.Errorf("LangOf(ja) = %q, want en", got)
	}

	for _, tc := range []struct {
		bytes int64
		en    string
		ru    string
		ko    string
	}{
		{2048, "2 KB", "2 КБ", "2 KB"},
		{2 << 20, "2.0 MB", "2,0 МБ", "2.0 MB"},
	} {
		if got := fileSizeLang(ctxEN, tc.bytes); got != tc.en || hasCyrillic(got) {
			t.Errorf("fileSizeLang(en, %d) = %q, want %q", tc.bytes, got, tc.en)
		}
		if got := fileSizeLang(ctxRU, tc.bytes); got != tc.ru {
			t.Errorf("fileSizeLang(ru, %d) = %q, want %q", tc.bytes, got, tc.ru)
		}
		if got := fileSizeLang(ctxKO, tc.bytes); got != tc.ko || hasCyrillic(got) {
			t.Errorf("fileSizeLang(ko, %d) = %q, want %q", tc.bytes, got, tc.ko)
		}
	}

	for _, tc := range []struct {
		n   int
		one string
		en  string
		ru  string
		ko  string
	}{
		{1, "minute", "1 minute", "1 минута", "1분"},
		{15, "minute", "15 minutes", "15 минут", "15분"},
		{1, "hour", "1 hour", "1 час", "1시간"},
		{2, "vote", "2 votes", "2 голоса", "2표"},
		{5, "vote", "5 votes", "5 голосов", "5표"},
	} {
		if got := plural(ctxEN, tc.n, tc.one); got != tc.en || hasCyrillic(got) {
			t.Errorf("plural(en, %d, %q) = %q, want %q", tc.n, tc.one, got, tc.en)
		}
		if got := plural(ctxRU, tc.n, tc.one); got != tc.ru {
			t.Errorf("plural(ru, %d, %q) = %q, want %q", tc.n, tc.one, got, tc.ru)
		}
		if got := plural(ctxKO, tc.n, tc.one); got != tc.ko || hasCyrillic(got) {
			t.Errorf("plural(ko, %d, %q) = %q, want %q", tc.n, tc.one, got, tc.ko)
		}
	}

	day := time.Date(2027, time.March, 15, 18, 0, 0, 0, time.UTC)
	if got := monthName(ctxEN, day.Month()); got != "March" {
		t.Errorf("monthName(en) = %q", got)
	}
	if got := monthName(ctxRU, day.Month()); got != "Март" {
		t.Errorf("monthName(ru) = %q", got)
	}
	if got := monthName(ctxKO, day.Month()); got != "3월" || hasCyrillic(got) {
		t.Errorf("monthName(ko) = %q", got)
	}
	if got := dayName(ctxEN, day, true); got != "March 15, 2027, Monday" {
		t.Errorf("dayName(en, year) = %q", got)
	}
	if got := dayName(ctxRU, day, true); got != "15 марта 2027, понедельник" {
		t.Errorf("dayName(ru, year) = %q", got)
	}
	if got := dayName(ctxKO, day, true); got != "2027년 3월 15일 월요일" || hasCyrillic(got) {
		t.Errorf("dayName(ko, year) = %q", got)
	}
	if got := dayName(ctxKO, day, false); got != "3월 15일 월요일" || hasCyrillic(got) {
		t.Errorf("dayName(ko, no year) = %q", got)
	}

	var buf bytes.Buffer
	if err := stamp(day, time.UTC).Render(ctxKO, &buf); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "월") || hasCyrillic(buf.String()) {
		t.Errorf("stamp(ko) = %q, want Korean weekday", buf.String())
	}

	ban := "You are banned until 01.01.2027 00:00 UTC. Reason: spam"
	if got := Translate("en", ban); got != ban || hasCyrillic(got) {
		t.Errorf("Translate(en, ban) = %q", got)
	}
	if got := Translate("ru", ban); !strings.Contains(got, "Вы забанены до") {
		t.Errorf("Translate(ru, ban) = %q", got)
	}
	if got := plural(ctxKO, 5, "reply"); got != "답글 5개" {
		t.Errorf("plural(ko, 5, reply) = %q, want %q", got, "답글 5개")
	}
	if got := omittedReplies(ctxKO, 5); got != "답글 5개 생략됨" {
		t.Errorf("omittedReplies(ko, 5) = %q, want %q", got, "답글 5개 생략됨")
	}
	if got := Translate("ko", ban); got != "01.01.2027 00:00 UTC까지 이용이 제한되었습니다. 사유: spam" {
		t.Errorf("Translate(ko, ban) = %q", got)
	}
}
