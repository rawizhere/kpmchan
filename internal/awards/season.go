// Package awards assembles live ballots and frozen results for the site and importer.
package awards

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"github.com/rawizhere/pabochan/internal/board"
	"github.com/rawizhere/pabochan/internal/kpop"
	"github.com/rawizhere/pabochan/internal/kpopmaxxing"
	"github.com/rawizhere/pabochan/internal/store"
)

// Schema is the nominations of a season. What the season has of its own comes from its row, not from the JSON.
func Schema(se store.KpopSeason) (kpopmaxxing.SeasonSchema, error) {
	var sc kpopmaxxing.SeasonSchema
	if err := json.Unmarshal(se.Schema, &sc); err != nil {
		return sc, err
	}
	sc.SeasonID, sc.Slug, sc.Rev, sc.MinFill = strconv.FormatInt(se.ID, 10), se.Slug, se.SchemaRev, se.MinFill
	sc.Title = kpopmaxxing.LocalizedText{}
	return sc, json.Unmarshal(se.Title, &sc.Title)
}

// Results are the frozen results of a season, or the live ones while nothing is frozen.
func Results(ctx context.Context, db *store.Store, catalog *kpop.Service, se store.KpopSeason, lang string) (*kpopmaxxing.FrozenSnapshot, error) {
	row, err := db.SeasonSnapshot(ctx, se.ID)
	if err == nil {
		return restore(se, row, lang)
	}
	if !errors.Is(err, board.ErrNotFound) || se.PublicResults() {
		return nil, err
	}
	in, err := db.SeasonInputs(ctx, se.ID)
	if err != nil {
		return nil, err
	}
	return build(se, in, catalog.Catalog(), lang)
}

func build(se store.KpopSeason, in store.SeasonInputs, cat *kpop.Catalog, lang string) (*kpopmaxxing.FrozenSnapshot, error) {
	sc, err := Schema(se)
	if err != nil {
		return nil, err
	}
	ballots, err := Ballots(in)
	if err != nil {
		return nil, err
	}
	wrapped, err := score(se, sc, ballots, kpop.NewCatalogAdapterWithMatches(cat, in.Matches))
	if err != nil {
		return nil, err
	}
	return render(se, sc, wrapped, kpopmaxxing.BuildDetails(sc, wrapped), lang)
}

func score(se store.KpopSeason, sc kpopmaxxing.SeasonSchema, ballots []kpopmaxxing.Ballot, cat kpopmaxxing.CatalogLookup) (kpopmaxxing.WrappedResult, error) {
	var cur kpopmaxxing.CurationConfig
	if err := json.Unmarshal(se.Curations, &cur); err != nil {
		return kpopmaxxing.WrappedResult{}, err
	}
	return kpopmaxxing.ComputeWrapped(sc, ballots, cat, cur)
}

// Ballots decodes the stored ballots of a season together with their pictures.
func Ballots(in store.SeasonInputs) ([]kpopmaxxing.Ballot, error) {
	ballots := make([]kpopmaxxing.Ballot, 0, len(in.Ballots))
	for _, r := range in.Ballots {
		b := kpopmaxxing.Ballot{ID: r.PublicID, Excluded: r.Excluded}
		if err := json.Unmarshal(r.State, &b.State); err != nil {
			return nil, fmt.Errorf("ballot %d: %w", r.ID, err)
		}
		if len(in.Files[r.ID]) > 0 {
			b.Images = make(map[string]string)
		}
		for _, f := range in.Files[r.ID] {
			if f.SrcURL != "" {
				b.Images[f.Slot+"-img"] = f.SrcURL
			}
		}
		ballots = append(ballots, b)
	}
	return ballots, nil
}

// Preview renders a season with made-up ballots, so that staff see the slides before anyone votes.
func Preview(se store.KpopSeason, lang string) (*kpopmaxxing.FrozenSnapshot, error) {
	const voters, seed = 40, 1
	sc, err := Schema(se)
	if err != nil {
		return nil, err
	}
	ballots, cat := kpopmaxxing.GenerateSyntheticBallots(sc, voters, seed)
	wrapped, err := score(se, sc, ballots, cat)
	if err != nil {
		return nil, err
	}
	return render(se, sc, wrapped, kpopmaxxing.BuildDetails(sc, wrapped), lang)
}

func restore(se store.KpopSeason, row store.KpopSeasonSnapshot, lang string) (*kpopmaxxing.FrozenSnapshot, error) {
	var sc kpopmaxxing.SeasonSchema
	var w kpopmaxxing.WrappedResult
	var details kpopmaxxing.DetailsView
	if err := json.Unmarshal(row.SchemaJSON, &sc); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(row.WrappedJSON, &w); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(row.DetailsJSON, &details); err != nil {
		return nil, err
	}
	sc.Slug, sc.Rev = se.Slug, se.SchemaRev
	return render(se, sc, w, details, lang)
}

func render(se store.KpopSeason, sc kpopmaxxing.SeasonSchema, w kpopmaxxing.WrappedResult, d kpopmaxxing.DetailsView, lang string) (*kpopmaxxing.FrozenSnapshot, error) {
	if lang == "" {
		lang = "en"
	}
	layout, err := kpopmaxxing.BuildLayout(sc, lang)
	if err != nil {
		return nil, err
	}
	var slides kpopmaxxing.SlidesConfig
	if err := json.Unmarshal(se.SlidesConfig, &slides); err != nil {
		return nil, err
	}
	deck, err := kpopmaxxing.BuildDeck(sc, w, slides, lang)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(se.MusicConfig, &deck.Music); err != nil {
		return nil, err
	}
	return kpopmaxxing.BuildFrozenSnapshot(sc, layout, kpopmaxxing.LocalizeWrapped(sc, w, lang), kpopmaxxing.LocalizeDetails(sc, d, lang), deck, kpopmaxxing.BuildCues(deck))
}

// Save freezes the results and, with publish, shows them to everyone.
func Save(ctx context.Context, db *store.Store, catalog *kpop.Service, se store.KpopSeason, publish bool) (int, error) {
	if catalog == nil {
		return 0, fmt.Errorf("season %s: catalog unavailable", se.Slug)
	}
	sc, err := Schema(se)
	if err != nil {
		return 0, err
	}
	var slides kpopmaxxing.SlidesConfig
	if err := json.Unmarshal(se.SlidesConfig, &slides); err != nil {
		return 0, err
	}
	if err := checkSlides(sc, slides); err != nil {
		return 0, err
	}
	if err := catalog.Reload(ctx); err != nil {
		return 0, err
	}
	cat := catalog.Catalog()
	return db.SaveSeasonSnapshot(ctx, se, publish, func(in store.SeasonInputs) (store.KpopSeasonSnapshot, error) {
		snap, err := build(se, in, cat, "en")
		if err != nil {
			return store.KpopSeasonSnapshot{}, err
		}
		return store.KpopSeasonSnapshot{
			RulesVersion: fmt.Sprintf("rev-%d", se.SchemaRev),
			SchemaJSON:   snap.Schema.Raw, LayoutJSON: snap.Layout.Raw, WrappedJSON: snap.Wrapped.Raw,
			DetailsJSON: snap.Details.Raw, CuesJSON: snap.Cues.Raw,
		}, nil
	})
}
