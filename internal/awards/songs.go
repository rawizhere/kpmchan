package awards

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"

	"github.com/rawizhere/pabochan/internal/board"
	"github.com/rawizhere/pabochan/internal/kpop"
	"github.com/rawizhere/pabochan/internal/kpopmaxxing"
	"github.com/rawizhere/pabochan/internal/store"
)

// SongRow is a song or an album from the ballots and what it is on Spotify.
type SongRow struct {
	kpopmaxxing.ExtractedSong
	URI string
	How string
}

// Songs lists everything that the counted ballots of a season name, the most named first.
func Songs(ctx context.Context, db *store.Store, catalog *kpop.Service, se store.KpopSeason) ([]SongRow, error) {
	in, err := db.SeasonInputs(ctx, se.ID)
	if err != nil {
		return nil, err
	}
	sc, err := Schema(se)
	if err != nil {
		return nil, err
	}
	ballots, err := Ballots(in)
	if err != nil {
		return nil, err
	}
	matches := make(map[[2]string]store.KpopSeasonMatch, len(in.Matches))
	for _, m := range in.Matches {
		matches[[2]string{m.Kind, m.Key}] = m
	}
	songs := kpopmaxxing.ExtractSongs(sc, ballots, kpop.NewCatalogAdapter(catalog.Catalog()))
	out := make([]SongRow, len(songs))
	for i, so := range songs {
		m := matches[[2]string{so.Kind(), so.Key}]
		out[i] = SongRow{so, m.URI, m.How}
	}
	return out, nil
}

// MatchSongs looks on Spotify for the songs and albums that have no match yet. It keeps the matches that staff chose.
func MatchSongs(ctx context.Context, db *store.Store, catalog *kpop.Service, se store.KpopSeason) (int, error) {
	spotify, err := catalog.Spotify()
	if err != nil {
		return 0, err
	}
	rows, err := Songs(ctx, db, catalog, se)
	if err != nil {
		return 0, err
	}
	known := knownURIs(catalog)
	look := kpop.NewCatalogAdapter(catalog.Catalog())
	matched := 0
	var failed []error
	for _, row := range rows {
		if row.URI != "" {
			continue
		}
		if uri := known[row.Key]; uri != "" && !row.Album {
			if err := db.UpsertSeasonMatch(ctx, store.KpopSeasonMatch{SeasonID: se.ID, Kind: "song", Key: row.Key, URI: uri}); err != nil {
				return matched, err
			}
			matched++
			continue
		}
		ok, err := findOnSpotify(ctx, db, spotify, look, se.ID, row)
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, kpop.ErrRateLimit) || errors.Is(err, kpop.ErrCircuitOpen) {
				return matched, errors.Join(err, catalog.Reload(ctx))
			}
			slog.WarnContext(ctx, "kpop: match a song", "key", row.Key, "err", err)
			failed = append(failed, fmt.Errorf("%s: %w", row.Key, err))
			continue
		}
		if ok {
			matched++
		}
	}
	if len(failed) > 0 {
		err = fmt.Errorf("%d searches failed, the first: %w", len(failed), failed[0])
	}
	return matched, errors.Join(err, catalog.Reload(ctx))
}

// knownURIs are the tracks that an earlier search or an album already found.
func knownURIs(catalog *kpop.Service) map[string]string {
	known := make(map[string]string)
	for _, t := range catalog.Catalog().Tracks() {
		if t.SpotifyID != "" {
			known[t.SongKey] = trackURI(t.SpotifyID)
		}
	}
	return known
}

func findOnSpotify(ctx context.Context, db *store.Store, spotify *kpop.SpotifyClient, look *kpop.CatalogAdapter, season int64, row SongRow) (bool, error) {
	search := spotify.SearchTracks
	if row.Album {
		search = spotify.SearchAlbums
	}
	found, err := search(ctx, row.Artist+" "+row.Name)
	if err != nil {
		return false, err
	}
	titles := make([]kpopmaxxing.ExtractedSong, len(found))
	for i, t := range found {
		titles[i] = kpopmaxxing.ExtractedSong{Artist: t.Artist, Name: t.Title}
	}
	i := kpopmaxxing.PickTrack(row.ExtractedSong, titles, look)
	if i < 0 {
		return false, nil
	}
	return true, saveMatch(ctx, db, spotify, look, season, row.Kind(), row.Key, found[i], "name")
}

// saveMatch also remembers the tracks, so that the next play check counts them.
func saveMatch(ctx context.Context, db *store.Store, spotify *kpop.SpotifyClient, look *kpop.CatalogAdapter, season int64, kind, key string, hit kpop.Track, how string) error {
	m := store.KpopSeasonMatch{SeasonID: season, Kind: kind, Key: key, How: how}
	if kind == "song" {
		m.URI = trackURI(hit.SpotifyID)
		if err := saveTrack(ctx, db, key, hit); err != nil {
			return err
		}
		return db.UpsertSeasonMatch(ctx, m)
	}
	m.URI = "spotify:album:" + hit.SpotifyID
	tracks, err := spotify.FetchAlbumTracks(ctx, hit.SpotifyID)
	if err != nil {
		return err
	}
	list := make([]kpopmaxxing.AlbumTrack, len(tracks))
	for i, t := range tracks {
		list[i] = kpopmaxxing.AlbumTrack{Artist: t.Artist, Name: t.Title, URI: trackURI(t.SpotifyID)}
		trackKey, _, _ := kpopmaxxing.SplitSong(t.Artist, t.Title, look)
		if err := saveTrack(ctx, db, trackKey, t); err != nil {
			return err
		}
	}
	if m.Tracks, err = json.Marshal(list); err != nil {
		return err
	}
	return db.UpsertSeasonMatch(ctx, m)
}

func saveTrack(ctx context.Context, db *store.Store, key string, t kpop.Track) error {
	uri := trackURI(t.SpotifyID)
	return db.UpsertKpopTrack(ctx, store.KpopTrack{SongKey: key, URI: &uri, TrackID: t.SpotifyID, Artist: t.Artist, Name: t.Title, ArtistIDs: t.ArtistIDs})
}

func trackURI(id string) string { return "spotify:track:" + id }

var spotifyLink = regexp.MustCompile(`^(?:https://open\.spotify\.com/(?:intl-[a-z]+/)?|spotify:)(track|album)[/:]([A-Za-z0-9]{22})(?:\?.*)?$`)

// SetMatch is a match that staff chose. An empty link removes the match, and the next search may fill it again.
func SetMatch(ctx context.Context, db *store.Store, catalog *kpop.Service, se store.KpopSeason, kind, key, link string) error {
	if err := setMatch(ctx, db, catalog, se, kind, key, strings.TrimSpace(link)); err != nil {
		return err
	}
	return catalog.Reload(ctx)
}

func setMatch(ctx context.Context, db *store.Store, catalog *kpop.Service, se store.KpopSeason, kind, key, link string) error {
	if link == "" {
		return db.DeleteSeasonMatch(ctx, se.ID, kind, key)
	}
	want := map[string]string{"song": "track", "album": "album"}[kind]
	m := spotifyLink.FindStringSubmatch(link)
	if m == nil || want == "" || m[1] != want {
		return board.Invalid("Enter a Spotify link to a track for a song, or to an album for an album.")
	}
	rows, err := Songs(ctx, db, catalog, se)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if row.Kind() != kind || row.Key != key {
			continue
		}
		hit := kpop.Track{SpotifyID: m[2], Artist: row.Artist, Title: row.Name}
		if kind == "song" {
			return saveMatch(ctx, db, nil, nil, se.ID, kind, key, hit, "manual")
		}
		spotify, err := catalog.Spotify()
		if err != nil {
			return err
		}
		return saveMatch(ctx, db, spotify, kpop.NewCatalogAdapter(catalog.Catalog()), se.ID, kind, key, hit, "manual")
	}
	return board.Invalid("No counted ballot names this song.")
}

// FillPlaylist replaces the Spotify playlist of a season with its matched songs, the winner first. Frozen results keep their order.
func FillPlaylist(ctx context.Context, db *store.Store, catalog *kpop.Service, se store.KpopSeason) (int, error) {
	spotify, err := catalog.Spotify()
	if err != nil {
		return 0, err
	}
	results, err := Results(ctx, db, catalog, se, "en")
	if err != nil {
		return 0, err
	}
	in, err := db.SeasonInputs(ctx, se.ID)
	if err != nil {
		return 0, err
	}
	uris, look := knownURIs(catalog), kpop.NewCatalogAdapterWithMatches(catalog.Catalog(), in.Matches)
	for _, m := range in.Matches {
		for _, t := range look.AlbumTracks(m.Key) {
			if key, _, _ := kpopmaxxing.SplitSong(t.Artist, t.Name, look); t.URI != "" {
				uris[key] = t.URI
			}
		}
	}
	for _, m := range in.Matches { // a match of the song itself wins
		if m.Kind == "song" && m.URI != "" {
			uris[m.Key] = m.URI
		}
	}
	list := kpopmaxxing.BuildPlaylist(uris, results.Results.Songs)
	if len(list) == 0 {
		return 0, board.Invalid("No song has a match on Spotify yet.")
	}
	return len(list), spotify.ReplacePlaylistItems(ctx, se.PlaylistID, list)
}
