package store

import (
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// These functions write past tx. Each one says why cached pages stay right.
var pastTx = map[string]string{
	"tx":                 "it is the rule itself",
	"SaveFile":           "a file shows only after CreatePost",
	"DropUnusedFiles":    "no post has these files",
	"CleanMedia":         "it only delays a retry, cleanFile uses tx",
	"Login":              "sessions are not on cached pages",
	"Logout":             "sessions are not on cached pages",
	"MoveChat":           "chat ids are not on cached pages",
	"SaveUpdates":        "queue",
	"DropUpdates":        "queue",
	"PostponeUpdates":    "queue",
	"FinishDelivery":     "queue",
	"RetryFailed":        "queue",
	"PostponeDelivery":   "queue",
	"PartSent":           "queue",
	"RecordBotReaction":  "only the bot reads it",
	"SetNick":            "used by later posts",
	"DropNick":           "used by later posts",
	"SetIcon":            "used by later posts",
	"GrantPass":          "passes are not on cached pages",
	"Report":             "reports are not on cached pages",
	"SaveSettings":       "raises changes itself",
	"changeBoards":       "raises changes itself",
	"Expire":             "raises changes itself",
	"dropRooms":          "raises changes itself",
	"EndVideo":           "the room panel is not cached",
	"SkipVideo":          "the room panel is not cached",
	"UpVideo":            "the room panel is not cached",
	"ControlRoom":        "the room panel is not cached",
	"RestRoom":           "the room panel is not cached",
	"WakeRoom":           "the room panel is not cached",
	"TouchRooms":         "only upkeep reads it",
	"ClaimRoom":          "the room panel is not cached",
	"txIfChanged":        "raises changes itself",
	"StartReleaseCheck":  "pages read the status on every view",
	"FinishReleaseCheck": "pages read the status on every view",
}

func TestWritesReachThePageCache(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				if sel, ok := n.(*ast.SelectorExpr); ok && writesPastTx(sel) {
					found[fn.Name.Name] = true
				}
				return true
			})
		}
	}
	for _, name := range slices.Sorted(maps.Keys(found)) {
		if pastTx[name] == "" {
			t.Errorf("%s writes without Store.tx. Use tx, or add it to pastTx with the reason.", name)
		}
	}
	for name := range pastTx {
		if !found[name] {
			t.Errorf("%s no longer writes past tx, remove it from pastTx", name)
		}
	}
}

func writesPastTx(sel *ast.SelectorExpr) bool {
	if sel.Sel.Name == "runTx" {
		return true
	}
	pool, ok := sel.X.(*ast.SelectorExpr)
	return ok && pool.Sel.Name == "pool" && slices.Contains([]string{"Exec", "Begin", "BeginTx", "SendBatch", "CopyFrom"}, sel.Sel.Name)
}
