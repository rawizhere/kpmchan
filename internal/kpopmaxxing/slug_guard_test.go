package kpopmaxxing

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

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

	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read dir: %v", err)
	}
	fset := token.NewFileSet()
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") || name == "migrate2026.go" {
			continue
		}
		file, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			// Allow generic schema enum declarations and English suffix/version keywords.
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
			if forbidden[val] {
				pos := fset.Position(lit.Pos())
				t.Errorf("%s: hardcoded 2026 nomination slug %q found in %s", filepath.Base(pos.Filename), val, pos)
			}
			return true
		})
	}
}
