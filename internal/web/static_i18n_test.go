package web

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode"
)

var uiEnImportRE = regexp.MustCompile(`import\s*\{[^}]*\ben\b[^}]*\}\s*from\s*['"]\./ui\.js['"]`)

func TestStaticI18n(t *testing.T) {
	var files []string
	err := filepath.WalkDir("static", func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if strings.HasSuffix(path, ".js") {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no JS files found in static/")
	}

	calls := 0
	for _, file := range files {
		srcBytes, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		src := string(srcBytes)

		if uiEnImportRE.MatchString(src) {
			t.Errorf("%s: still imports en from ./ui.js", file)
		}

		for _, call := range parseTrCalls(src) {
			calls++
			if len(call.args) != 3 {
				t.Errorf("%s:%d: tr() has %d args, want 3: %v", file, call.line, len(call.args), call.args)
				continue
			}
			for i, arg := range call.args {
				if !arg.isString {
					t.Errorf("%s:%d: tr() arg %d is not a string literal: %q", file, call.line, i+1, arg.raw)
					continue
				}
				if strings.TrimSpace(arg.text) == "" {
					t.Errorf("%s:%d: tr() arg %d is empty", file, call.line, i+1)
				}
			}
			if call.args[2].isString && containsCyrillic(call.args[2].text) {
				t.Errorf("%s:%d: tr() ko arg contains Cyrillic: %q", file, call.line, call.args[2].text)
			}
		}
	}

	if calls == 0 {
		t.Fatal("parsed zero tr() calls from static/*.js")
	}
}

type trArg struct {
	raw      string
	text     string
	isString bool
}

type trCall struct {
	line int
	args []trArg
}

func containsCyrillic(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Cyrillic, r) {
			return true
		}
	}
	return false
}

func isIdentByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_' || b == '$'
}

func parseTrCalls(src string) []trCall {
	var calls []trCall
	line := 1
	n := len(src)
	for i := 0; i < n; {
		c := src[i]
		if c == '\n' {
			line++
			i++
			continue
		}
		if c == '/' && i+1 < n && src[i+1] == '/' {
			for i < n && src[i] != '\n' {
				i++
			}
			continue
		}
		if c == '/' && i+1 < n && src[i+1] == '*' {
			i += 2
			for i+1 < n && (src[i] != '*' || src[i+1] != '/') {
				if src[i] == '\n' {
					line++
				}
				i++
			}
			i += 2
			continue
		}
		if c == '\'' || c == '"' || c == '`' {
			end, nl, nested := scanStringLiteralCalls(src, i, line)
			calls = append(calls, nested...)
			line += nl
			i = end
			continue
		}
		if c == 't' && i+1 < n && src[i+1] == 'r' && (i == 0 || (!isIdentByte(src[i-1]) && src[i-1] != '.')) {
			j := i + 2
			for j < n && (src[j] == ' ' || src[j] == '\t') {
				j++
			}
			if j < n && src[j] == '(' {
				callLine := line
				args, end, nl := scanCallArgs(src, j+1)
				line += nl
				i = end
				calls = append(calls, trCall{line: callLine, args: args})
				continue
			}
		}
		i++
	}
	return calls
}

func scanStringLiteralCalls(src string, start, startLine int) (int, int, []trCall) {
	quote := src[start]
	newlines := 0
	var nested []trCall
	i := start + 1
	for i < len(src) {
		c := src[i]
		if c == '\\' {
			if i+1 < len(src) && src[i+1] == '\n' {
				newlines++
			}
			i += 2
			continue
		}
		if c == '\n' {
			newlines++
		}
		if quote == '`' && c == '$' && i+1 < len(src) && src[i+1] == '{' {
			exprStart := i + 2
			exprLine := startLine + newlines
			i += 2
			depth := 1
			for i < len(src) && depth > 0 {
				ch := src[i]
				switch ch {
				case '\n':
					newlines++
				case '\'', '"', '`':
					end, nl := scanStringLiteral(src, i)
					newlines += nl
					i = end
					continue
				case '{':
					depth++
				case '}':
					depth--
				}
				i++
			}
			exprEnd := i - 1
			if exprEnd > exprStart {
				for _, call := range parseTrCalls(src[exprStart:exprEnd]) {
					call.line += exprLine - 1
					nested = append(nested, call)
				}
			}
			continue
		}
		if c == quote {
			return i + 1, newlines, nested
		}
		i++
	}
	return len(src), newlines, nested
}

func TestAppCSSI18n(t *testing.T) {
	css, err := os.ReadFile("static/app.css")
	if err != nil {
		t.Fatal(err)
	}
	src := string(css)
	for _, want := range []string{
		`.post.mine .number::after { content: " (You)"; }`,
		`:root[lang="ru"] .post.mine .number::after`,
		`:root[lang="ko"] .post.mine .number::after`,
		`.post.to-me .body .ref.mine-ref::after { content: " (You)"; }`,
		`:root[lang="ru"] .post.to-me .body .ref.mine-ref::after`,
		`:root[lang="ko"] .post.to-me .body .ref.mine-ref::after`,
		`.replies::before { content: "Replies:"; }`,
		`:root[lang="ru"] .replies::before`,
		`:root[lang="ko"] .replies::before`,
	} {
		if !strings.Contains(src, want) {
			t.Errorf("static/app.css missing selector %q", want)
		}
	}
}

func scanStringLiteral(src string, start int) (int, int) {
	quote := src[start]
	newlines := 0
	i := start + 1
	for i < len(src) {
		c := src[i]
		if c == '\\' {
			if i+1 < len(src) && src[i+1] == '\n' {
				newlines++
			}
			i += 2
			continue
		}
		if c == '\n' {
			newlines++
		}
		if quote == '`' && c == '$' && i+1 < len(src) && src[i+1] == '{' {
			i += 2
			depth := 1
			for i < len(src) && depth > 0 {
				ch := src[i]
				switch ch {
				case '\n':
					newlines++
				case '\'', '"', '`':
					end, nl := scanStringLiteral(src, i)
					newlines += nl
					i = end
					continue
				case '{':
					depth++
				case '}':
					depth--
				}
				i++
			}
			continue
		}
		if c == quote {
			return i + 1, newlines
		}
		i++
	}
	return len(src), newlines
}

func scanCallArgs(src string, start int) ([]trArg, int, int) {
	var args []trArg
	newlines := 0
	i := start
	argStart := i
	depth := 1
	for i < len(src) && depth > 0 {
		c := src[i]
		if c == '\n' {
			newlines++
			i++
			continue
		}
		if c == '/' && i+1 < len(src) && src[i+1] == '/' {
			for i < len(src) && src[i] != '\n' {
				i++
			}
			continue
		}
		if c == '/' && i+1 < len(src) && src[i+1] == '*' {
			i += 2
			for i+1 < len(src) && (src[i] != '*' || src[i+1] != '/') {
				if src[i] == '\n' {
					newlines++
				}
				i++
			}
			i += 2
			continue
		}
		if c == '\'' || c == '"' || c == '`' {
			end, nl := scanStringLiteral(src, i)
			newlines += nl
			i = end
			continue
		}
		if c == '(' || c == '[' || c == '{' {
			depth++
			i++
			continue
		}
		if c == ')' || c == ']' || c == '}' {
			depth--
			if depth == 0 {
				raw := strings.TrimSpace(src[argStart:i])
				if raw != "" || len(args) > 0 {
					args = append(args, classifyArg(raw))
				}
				return args, i + 1, newlines
			}
			i++
			continue
		}
		if c == ',' && depth == 1 {
			args = append(args, classifyArg(strings.TrimSpace(src[argStart:i])))
			i++
			argStart = i
			continue
		}
		i++
	}
	return args, len(src), newlines
}

func classifyArg(raw string) trArg {
	if len(raw) >= 2 {
		q := raw[0]
		if (q == '\'' || q == '"' || q == '`') && raw[len(raw)-1] == q {
			return trArg{raw: raw, text: raw[1 : len(raw)-1], isString: true}
		}
	}
	return trArg{raw: raw}
}
