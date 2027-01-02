package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/rawizhere/pabochan/internal/config"
	"github.com/rawizhere/pabochan/internal/kpopmaxxing"
	"github.com/rawizhere/pabochan/internal/store"
	"github.com/rawizhere/pabochan/internal/store/storetest"
)

func TestImportUsesStoredSeason(t *testing.T) {
	ctx := t.Context()
	db := storetest.New(t, storetest.Relaxed())
	sc := kpopmaxxing.Build2026Schema()
	sc.Title.En = "Custom season"
	raw, err := json.Marshal(sc)
	if err != nil {
		t.Fatal(err)
	}
	title, err := json.Marshal(sc.Title)
	if err != nil {
		t.Fatal(err)
	}
	id, err := db.CreateSeason(ctx, store.KpopSeason{Slug: sc.Slug, Title: title, Schema: raw, Status: "open", MinFill: 90})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "forms.json")
	if err := os.WriteFile(path, []byte(`{"min_fill":10,"forms":[{"id":"one","state":"{\"texts\":{\"avatar-cap\":\"Test\"}}"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := importKpop2026(ctx, config.Config{}, db, path, ""); err != nil {
			t.Fatal(err)
		}
		snap, err := db.SeasonSnapshot(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		var got kpopmaxxing.SeasonSchema
		if err := json.Unmarshal(snap.SchemaJSON, &got); err != nil {
			t.Fatal(err)
		}
		if got.Title.En != sc.Title.En || got.MinFill != 90 {
			t.Fatalf("import replaced stored rules: %s %d", got.Title.En, got.MinFill)
		}
		rows, err := db.ListSeasonBallots(ctx, id, false)
		if err != nil || len(rows) != 1 {
			t.Fatalf("import: %d ballots, %v", len(rows), err)
		}
	}
}
