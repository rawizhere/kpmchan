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
	"publishTx":          "it is the rule itself",
	"CreateAccount":      "accounts are not on cached pages",
	"SetPassword":        "accounts are not on cached pages",
	"SetRole":            "accounts are not on cached pages",
	"DeleteAccount":      "accounts are not on cached pages",
	"DismissReports":     "reports are not on cached pages",
	"Unban":              "bans are not on cached pages",
	"ReplaceStickers":    "posts keep only the sticker id",
	"queueUnusedFiles":   "no post has these files",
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
	"Expire":             "it only forgets private data, dropOldThreads uses txIfChanged",
	"EndVideo":           "the room panel is not cached",
	"AddVideo":           "the room panel is not cached",
	"AddPlaylist":        "the room panel is not cached",
	"ClearQueue":         "the room panel is not cached",
	"ShuffleOwnVideos":   "the room panel is not cached",
	"MoveVideo":          "the room panel is not cached",
	"SkipVideo":          "the room panel is not cached",
	"UpVideo":            "the room panel is not cached",
	"ControlRoom":        "the room panel is not cached",
	"RestRoom":           "the room panel is not cached",
	"WakeRoom":           "the room panel is not cached",
	"TouchRooms":         "only upkeep reads it",
	"SaveWidget":         "only the bot reads it",
	"txIfChanged":        "raises changes itself",
	"StartReleaseCheck":  "pages read the status on every view",
	"FinishReleaseCheck": "pages read the status on every view",
}

// These functions drop every cached page. Each one says why it cannot name the changed threads.
var dropsAllPages = map[string]string{
	"tx":               "it is the rule itself",
	"changeBoards":     "names, access and limits of a board are on all its threads and in the menu",
	"saveSettings":     "settings change the text and the buttons of every post",
	"LinkChat":         "every thread of the board may get a topic button",
	"SetBridgeOptions": "every thread of the board may gain or lose a topic and its button",
	"Unlink":           "every thread of the board may lose a topic and its button",
}

func TestWritesReachThePageCache(t *testing.T) {
	past, all, raises := map[string]bool{}, map[string]bool{}, map[string]bool{}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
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
				sel, ok := n.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				if writesPastTx(sel) {
					past[fn.Name.Name] = true
				}
				if sel.Sel.Name == "tx" || sel.Sel.Name == "publishTx" {
					all[fn.Name.Name] = true
				}
				if changes, ok := sel.X.(*ast.SelectorExpr); ok && changes.Sel.Name == "changes" && sel.Sel.Name != "Load" {
					raises[fn.Name.Name] = true
				}
				return true
			})
		}
	}
	same(t, "pastTx", past, pastTx)
	same(t, "dropsAllPages", all, dropsAllPages)
	same(t, "the only function that raises changes", raises, map[string]string{"invalidate": "it is the rule itself"})
}

func same(t *testing.T, list string, found map[string]bool, allowed map[string]string) {
	t.Helper()
	for _, name := range slices.Sorted(maps.Keys(found)) {
		if allowed[name] == "" {
			t.Errorf("%s is not in %s. Use threadsTx, or add it there with the reason.", name, list)
		}
	}
	for name := range allowed {
		if !found[name] {
			t.Errorf("%s no longer belongs in %s, remove it", name, list)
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
