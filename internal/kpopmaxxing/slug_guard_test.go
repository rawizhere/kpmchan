package kpopmaxxing

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

var jsQuotedRE = regexp.MustCompile(`['"]([a-z][a-z0-9-]*)['"]`)

func TestNoHardcodedSeasonSlugs(t *testing.T) {
	forbidden := map[string]bool{
		"albums": true, "titles": true, "mvs": true, "tracks": true,
		"choreo": true, "outfit": true, "idol": true, "group": true,
		"solo": true, "debut": true, "rookie": true, "nugu": true,
		"prettiest": true, "cutest": true, "horniest": true, "sluttiest": true,
		"biases": true, "maknae": true, "stage-queen": true, "tiktok-queen": true,
		"bully": true, "chat-wife": true, "visual": true, "vocal": true,
		"dance": true, "agency-best": true, "agency-worst": true, "fandom": true,
		"event": true, "loss": true, "shame-year": true, "flop": true,
		"shame": true, "no-shame": true, "hate-love": true,
	}

	// These collide with generic AnswerType/LayoutKind/query param names in web/JS.
	webAllowed := map[string]bool{
		"idol": true, "tracks": true, "group": true,
	}

	fset := token.NewFileSet()
	scanGoDir := func(dir string, allowGeneric bool) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("read dir %s: %v", dir, err)
		}
		for _, e := range entries {
			name := e.Name()
			if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") || name == "migrate2026.go" {
				continue
			}
			full := filepath.Join(dir, name)
			file, err := parser.ParseFile(fset, full, nil, 0)
			if err != nil {
				t.Fatalf("parse %s: %v", full, err)
			}
			ast.Inspect(file, func(n ast.Node) bool {
				if vs, ok := n.(*ast.ValueSpec); ok {
					if name == "schema.go" && len(vs.Names) == 1 {
						switch vs.Names[0].Name {
						case "AnswerTypeIdol", "LayoutTracks", "LayoutGroup":
							return false
						}
					}
					if name == "normalize.go" && len(vs.Names) == 1 && vs.Names[0].Name == "agencyTail" {
						return false
					}
				}
				if fd, ok := n.(*ast.FuncDecl); ok && name == "normalize.go" && fd.Name.Name == "CanonicalOriginal" {
					return false
				}
				lit, ok := n.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return true
				}
				val, err := strconv.Unquote(lit.Value)
				if err != nil {
					return true
				}
				if forbidden[val] && (!allowGeneric || !webAllowed[val]) {
					pos := fset.Position(lit.Pos())
					t.Errorf("%s: hardcoded 2026 nomination slug %q found in %s", filepath.Base(pos.Filename), val, pos)
				}
				return true
			})
		}
	}

	scanGoDir(".", false)
	if _, err := os.Stat("../web"); err == nil {
		scanGoDir("../web", true)
	}

	staticDir := filepath.Join("..", "web", "static", "kpopmaxxing")
	if _, err := os.Stat(staticDir); err == nil {
		err := filepath.WalkDir(staticDir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(staticDir, path)
			slash := filepath.ToSlash(rel)
			if d.IsDir() {
				if slash == "slides/seasons" {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".js") && !strings.HasSuffix(path, ".mjs") {
				return nil
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			for _, m := range jsQuotedRE.FindAllStringSubmatch(string(data), -1) {
				if forbidden[m[1]] && !webAllowed[m[1]] {
					t.Errorf("%s: hardcoded 2026 nomination slug %q", slash, m[1])
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", staticDir, err)
		}
	}
}
