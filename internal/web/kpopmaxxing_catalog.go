package web

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/rawizhere/pabochan/internal/board"
	"github.com/rawizhere/pabochan/internal/kpop"
	"github.com/rawizhere/pabochan/internal/store"
	"github.com/rawizhere/pabochan/internal/web/view"
)

const catalogRowLimit = 100

var (
	kpopEntrySlug = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,95}$`)
	partialDate   = regexp.MustCompile(`^(\d{4}(-\d{2}-\d{2})?)?$`)
	youtubeID     = regexp.MustCompile(`(?:^|v=|youtu\.be/|/shorts/|/embed/)([A-Za-z0-9_-]{11})(?:$|[?&#])`)
	spotifyTrack  = regexp.MustCompile(`(?:^|track[/:])([A-Za-z0-9]{22})(?:$|\?)`)
)

// catalogEntry is one catalog record as a form. Save gets the filled form and the id of an uploaded picture.
type catalogEntry struct {
	ID      string
	Name    string
	Detail  string
	Search  []string
	Manual  bool
	Picture *int64
	Fields  []view.CatalogField
	Save    func(ctx context.Context, f catalogForm) error
}

type catalogForm struct {
	get     func(string) string
	picture *int64
	manual  bool
}

func (f catalogForm) list(name string) []string {
	out := []string{}
	for part := range strings.SplitSeq(f.get(name), ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func (f catalogForm) number(name string) (*int, error) {
	text := f.get(name)
	if text == "" {
		return nil, nil
	}
	n, err := strconv.Atoi(text)
	if err != nil || n < 0 {
		return nil, board.Invalid("Enter a number.")
	}
	return &n, nil
}

func (f catalogForm) slug() (string, error) {
	slug := f.get("slug")
	if !kpopEntrySlug.MatchString(slug) {
		return "", board.Invalid("A slug has lowercase Latin letters, digits, - and _.")
	}
	return slug, nil
}

func (f catalogForm) date(name string) (string, error) {
	text := f.get(name)
	if !partialDate.MatchString(text) {
		return "", board.Invalid("Enter dates as YYYY-MM-DD or YYYY.")
	}
	return text, nil
}

func textField(name, label, value string) view.CatalogField {
	return view.CatalogField{Name: name, Label: label, Value: value}
}

func intText(n *int) string {
	if n == nil {
		return ""
	}
	return strconv.Itoa(*n)
}

// catalogEntries reads one tab of the catalog. The first entry is an empty one, for adding.
func (s *Server) catalogEntries(ctx context.Context, kind string) ([]catalogEntry, error) {
	read, ok := map[string]func(context.Context) ([]catalogEntry, error){
		"artists": s.artistEntries, "agencies": s.agencyEntries, "idols": s.idolEntries, "videos": s.mvEntries, "tracks": s.trackEntries,
	}[kind]
	if !ok {
		return nil, board.ErrNotFound
	}
	entries, err := read(ctx)
	if err != nil {
		return nil, err
	}
	add := entries[0].Save
	entries[0].Save = func(ctx context.Context, f catalogForm) error { // the store would update the entry that has the slug
		for _, e := range entries[1:] {
			if slices.ContainsFunc(e.Fields, func(field view.CatalogField) bool {
				return field.Name == "slug" && field.Value != "" && field.Value == f.get("slug")
			}) {
				return board.Invalid("This slug is taken.")
			}
		}
		return add(ctx, f)
	}
	return entries, nil
}

func (s *Server) artistEntries(ctx context.Context) ([]catalogEntry, error) {
	rows, err := s.Store.ListKpopArtists(ctx)
	if err != nil {
		return nil, err
	}
	names := make(map[int64]string, len(rows))
	for _, a := range rows {
		names[a.ID] = a.Name
	}
	out := make([]catalogEntry, 0, len(rows)+1)
	for _, a := range append([]store.KpopArtist{{Kind: "group", Source: "staff", ManualOverride: true}}, rows...) {
		slug, parent := "", ""
		if a.Slug != nil {
			slug = *a.Slug
		}
		if a.ParentArtistID != nil {
			parent = names[*a.ParentArtistID]
		}
		out = append(out, catalogEntry{
			ID: strconv.FormatInt(a.ID, 10), Name: a.Name, Detail: a.CompanyRaw, Search: append([]string{a.Name, a.NameKO}, a.Aliases...),
			Manual: a.ManualOverride, Picture: a.PhotoFileID,
			Fields: []view.CatalogField{
				{Name: "name", Label: "Name", Value: a.Name, Required: true},
				textField("name_ko", "Korean name", a.NameKO),
				textField("slug", "Slug", slug),
				{Name: "kind", Label: "Kind", Value: a.Kind, Options: store.KpopArtistKinds},
				textField("parent", "Parent group, for a subunit", parent),
				textField("agency", "Agency", a.CompanyRaw),
				textField("debut_date", "Debut (YYYY-MM-DD or YYYY)", cmp.Or(a.DebutDate, intText(a.DebutYear))),
				textField("disbanded_date", "Disbanded (YYYY-MM-DD or YYYY)", a.DisbandedDate),
				textField("generation", "Generation", intText(a.Generation)),
				textField("aliases", "Other names, with commas between them", strings.Join(a.Aliases, ", ")),
				textField("fandom_name", "Fandom", a.Fandom),
				textField("spotify_id", "Spotify artist ID", a.SpotifyID),
				textField("youtube_id", "YouTube channel ID", a.YouTubeID),
				textField("wikidata_id", "Wikidata ID", a.WikidataID),
			},
			Save: func(ctx context.Context, f catalogForm) error { return s.saveArtist(ctx, a, f) },
		})
	}
	return out, nil
}

func (s *Server) saveArtist(ctx context.Context, a store.KpopArtist, f catalogForm) error {
	var err error
	a.Slug = nil
	if f.get("slug") != "" {
		slug, err := f.slug()
		if err != nil {
			return err
		}
		a.Slug = &slug
	}
	if a.DebutDate, err = f.date("debut_date"); err != nil {
		return err
	}
	if a.DisbandedDate, err = f.date("disbanded_date"); err != nil {
		return err
	}
	if a.Generation, err = f.number("generation"); err != nil {
		return err
	}
	if a.Generation == nil && a.DebutDate != "" {
		gen := kpop.Generation(a.DebutDate)
		a.Generation = &gen
	}
	if a.Kind = f.get("kind"); !slices.Contains(store.KpopArtistKinds, a.Kind) {
		return board.Invalid("Unknown kind of artist.")
	}
	cat := s.Kpop.Catalog()
	a.ParentArtistID = nil
	if parent := f.get("parent"); parent != "" {
		p, ok := cat.ResolveArtist(parent)
		if !ok || p.ID == a.ID {
			return board.Invalid("The catalog has no artist " + parent + ".")
		}
		a.ParentArtistID = &p.ID
	}
	a.CompanyRaw, a.AgencyIDs = f.get("agency"), []int64{}
	if ag, ok := cat.ResolveAgency(a.CompanyRaw); ok {
		a.CompanyRaw, a.AgencyIDs = ag.Name, []int64{ag.ID}
	}
	a.Name, a.NameKO, a.Aliases, a.Fandom = f.get("name"), f.get("name_ko"), f.list("aliases"), f.get("fandom_name")
	a.SpotifyID, a.YouTubeID, a.WikidataID = f.get("spotify_id"), f.get("youtube_id"), f.get("wikidata_id")
	a.PhotoFileID, a.ManualOverride = f.picture, f.manual
	if a.ID == 0 {
		_, err := s.Store.UpsertKpopArtist(ctx, a)
		return err
	}
	return s.Store.EditKpopArtist(ctx, a)
}

func (s *Server) agencyEntries(ctx context.Context) ([]catalogEntry, error) {
	rows, err := s.Store.ListKpopAgencies(ctx)
	if err != nil {
		return nil, err
	}
	names := make(map[int64]string, len(rows))
	for _, a := range rows {
		names[a.ID] = a.Name
	}
	out := make([]catalogEntry, 0, len(rows)+1)
	for _, a := range append([]store.KpopAgency{{ManualOverride: true}}, rows...) {
		holding := ""
		if a.HoldingID != nil {
			holding = names[*a.HoldingID]
		}
		out = append(out, catalogEntry{
			ID: strconv.FormatInt(a.ID, 10), Name: a.Name, Detail: holding, Search: append([]string{a.Name}, a.Aliases...),
			Manual: a.ManualOverride, Picture: a.LogoFileID,
			Fields: []view.CatalogField{
				{Name: "name", Label: "Name", Value: a.Name, Required: true},
				{Name: "slug", Label: "Slug", Value: a.Slug, Required: true},
				textField("holding", "Holding", holding),
				textField("aliases", "Other names, with commas between them", strings.Join(a.Aliases, ", ")),
			},
			Save: func(ctx context.Context, f catalogForm) error {
				var err error
				if a.Slug, err = f.slug(); err != nil {
					return err
				}
				a.HoldingID = nil
				if name := f.get("holding"); name != "" {
					h, ok := s.Kpop.Catalog().ResolveAgency(name)
					if !ok || h.ID == a.ID {
						return board.Invalid("The catalog has no agency " + name + ".")
					}
					a.HoldingID = &h.ID
				}
				a.Name, a.Aliases, a.LogoFileID, a.ManualOverride = f.get("name"), f.list("aliases"), f.picture, f.manual
				if a.ID == 0 {
					_, err := s.Store.UpsertKpopAgency(ctx, a)
					return err
				}
				return s.Store.EditKpopAgency(ctx, a)
			},
		})
	}
	return out, nil
}

func (s *Server) idolEntries(ctx context.Context) ([]catalogEntry, error) {
	rows, err := s.Store.ListKpopIdols(ctx)
	if err != nil {
		return nil, err
	}
	cat := s.Kpop.Catalog()
	out := make([]catalogEntry, 0, len(rows)+1)
	for _, i := range append([]store.KpopIdol{{Source: "staff", Profile: json.RawMessage(`{}`), ManualOverride: true}}, rows...) {
		var p kpop.IdolProfile
		if err := json.Unmarshal(i.Profile, &p); err != nil {
			return nil, err
		}
		ids := i.ArtistIDs
		if i.MainArtistID != nil {
			ids = append([]int64{*i.MainArtistID}, ids...)
		}
		var groups []string
		for _, id := range ids {
			if a, ok := cat.ArtistByID(id); ok && !slices.Contains(groups, a.Name) {
				groups = append(groups, a.Name)
			}
		}
		out = append(out, catalogEntry{
			ID: strconv.FormatInt(i.ID, 10), Name: i.Stage, Detail: strings.Join(groups, ", "), Search: append([]string{i.Stage, p.RealName, p.RealNameKO}, p.Aliases...),
			Manual: i.ManualOverride, Picture: i.PhotoFileID,
			Fields: []view.CatalogField{
				{Name: "stage", Label: "Stage name", Value: i.Stage, Required: true},
				{Name: "slug", Label: "Slug", Value: i.Slug, Required: true},
				textField("groups", "Groups, with commas between them, the main one first", strings.Join(groups, ", ")),
				textField("real", "Real name", p.RealName),
				textField("real_ko", "Real name in Korean", p.RealNameKO),
				textField("aliases", "Other names, with commas between them", strings.Join(p.Aliases, ", ")),
				textField("birth", "Born (YYYY-MM-DD or YYYY)", cmp.Or(p.BirthDate, intText(i.BirthYear))),
				textField("country", "Country", p.Country),
				textField("wikidata_id", "Wikidata ID", i.WikidataID),
			},
			Save: func(ctx context.Context, f catalogForm) error { return s.saveIdol(ctx, i, p, f) },
		})
	}
	return out, nil
}

func (s *Server) saveIdol(ctx context.Context, i store.KpopIdol, p kpop.IdolProfile, f catalogForm) error {
	var err error
	if i.Slug, err = f.slug(); err != nil {
		return err
	}
	if p.BirthDate, err = f.date("birth"); err != nil {
		return err
	}
	i.BirthYear, i.MainArtistID, i.ArtistIDs = nil, nil, []int64{}
	if p.BirthDate != "" {
		year, err := strconv.Atoi(p.BirthDate[:4])
		if err != nil {
			return err
		}
		i.BirthYear = &year
	}
	for _, name := range f.list("groups") {
		a, ok := s.Kpop.Catalog().ResolveArtist(name)
		if !ok {
			return board.Invalid("The catalog has no artist " + name + ".")
		}
		if i.MainArtistID == nil {
			i.MainArtistID = &a.ID
		}
		i.ArtistIDs = append(i.ArtistIDs, a.ID)
	}
	p.RealName, p.RealNameKO, p.Aliases, p.Country = f.get("real"), f.get("real_ko"), f.list("aliases"), f.get("country")
	if i.Profile, err = json.Marshal(p); err != nil {
		return err
	}
	i.Stage, i.WikidataID, i.PhotoFileID, i.ManualOverride = f.get("stage"), f.get("wikidata_id"), f.picture, f.manual
	if i.ID == 0 {
		_, err := s.Store.UpsertKpopIdol(ctx, i)
		return err
	}
	return s.Store.EditKpopIdol(ctx, i)
}

func (s *Server) mvEntries(ctx context.Context) ([]catalogEntry, error) {
	rows, err := s.Store.ListKpopMVs(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]catalogEntry, 0, len(rows)+1)
	for _, mv := range append([]store.KpopMV{{Kind: "mv", Day: time.Now().UTC()}}, rows...) {
		out = append(out, catalogEntry{
			ID: strconv.FormatInt(mv.ID, 10), Name: strings.Trim(mv.Artist+" - "+mv.Title, " -"), Detail: mv.Day.Format(time.DateOnly), Search: append([]string{mv.Artist + mv.Title, mv.YouTube}, mv.MVAliases...),
			Manual: mv.PostID == nil, Picture: mv.MVCoverFileID,
			Fields: []view.CatalogField{
				{Name: "artist", Label: "Artist", Value: mv.Artist, Required: true},
				{Name: "title", Label: "Title", Value: mv.Title, Required: true},
				{Name: "youtube", Label: "YouTube link", Value: mv.YouTube, Required: true},
				{Name: "day", Label: "Released", Value: mv.Day.Format(time.DateOnly), Type: "date", Required: true},
				textField("aliases", "Other titles, with commas between them", strings.Join(mv.MVAliases, ", ")),
			},
			Save: func(ctx context.Context, f catalogForm) error {
				video := youtubeID.FindStringSubmatch(f.get("youtube"))
				if video == nil {
					return board.Invalid("Enter a YouTube link.")
				}
				day, err := time.Parse(time.DateOnly, f.get("day"))
				if err != nil {
					return board.Invalid("Enter the release day.")
				}
				if mv.PostID != nil {
					// A calendar check rewrites its own rows, so staff changes go to a copy that wins over them.
					mv.ID, mv.PostID, mv.Position = 0, nil, 0
				}
				mv.ArtistID = nil
				if a, ok := s.Kpop.Catalog().ResolveArtist(f.get("artist")); ok {
					mv.ArtistID = &a.ID
				}
				mv.Artist, mv.Title, mv.YouTube, mv.Day, mv.MVAliases, mv.MVCoverFileID = f.get("artist"), f.get("title"), video[1], day, f.list("aliases"), f.picture
				_, err = s.Store.UpsertKpopMV(ctx, mv)
				return err
			},
		})
	}
	return out, nil
}

func (s *Server) trackEntries(ctx context.Context) ([]catalogEntry, error) {
	rows, err := s.Store.ListKpopTracks(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]catalogEntry, 0, len(rows)+1)
	for _, t := range append([]store.KpopTrack{{ManualOverride: true}}, rows...) {
		uri, plays, detail := "", "", "no plays"
		if t.URI != nil {
			uri = *t.URI
		}
		if t.Plays != nil {
			plays = strconv.FormatInt(*t.Plays, 10)
			detail = plays + " plays, " + strings.TrimSpace(t.PlaysSource+" "+t.PlaysDate)
		}
		out = append(out, catalogEntry{
			ID: cmp.Or(t.SongKey, "0"), Name: strings.Trim(t.Artist+" - "+t.Name, " -"), Detail: detail, Search: []string{t.Artist + t.Name}, Manual: t.ManualOverride,
			Fields: []view.CatalogField{
				{Name: "artist", Label: "Artist", Value: t.Artist, Required: true},
				{Name: "name", Label: "Title", Value: t.Name, Required: true},
				textField("uri", "Spotify link", uri),
				{Name: "plays", Label: "Plays", Value: plays, Type: "number"},
			},
			Save: func(ctx context.Context, f catalogForm) error { return s.saveTrack(ctx, t, f) },
		})
	}
	return out, nil
}

func (s *Server) saveTrack(ctx context.Context, t store.KpopTrack, f catalogForm) error {
	t.Artist, t.Name, t.URI, t.TrackID = f.get("artist"), f.get("name"), nil, ""
	if link := f.get("uri"); link != "" {
		m := spotifyTrack.FindStringSubmatch(link)
		if m == nil {
			return board.Invalid("Enter a Spotify link to a track.")
		}
		uri := "spotify:track:" + m[1]
		t.URI, t.TrackID = &uri, m[1]
	}
	var plays *int64
	if raw := f.get("plays"); raw != "" {
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n < 0 {
			return board.Invalid("Enter a valid play count.")
		}
		plays = &n
	}
	if (plays == nil) != (t.Plays == nil) || plays != nil && *plays != *t.Plays {
		t.Plays, t.PlaysSource, t.PlaysDate = plays, "manual", time.Now().UTC().Format(time.DateOnly)
	}
	t.ManualOverride = f.manual
	if t.SongKey == "" {
		t.SongKey = kpop.TrackKey(s.Kpop.Catalog(), t.Artist, t.Name)
		if slices.ContainsFunc(s.Kpop.Catalog().Tracks(), func(known kpop.Track) bool { return known.SongKey == t.SongKey }) {
			return board.Invalid("The catalog has this song already.")
		}
		return s.Store.UpsertKpopTrack(ctx, t)
	}
	return s.Store.EditKpopTrack(ctx, t)
}

func (s *Server) staffKpopCatalog(w http.ResponseWriter, r *http.Request, v *visitor) error {
	kind := cmp.Or(r.URL.Query().Get("kind"), "artists")
	entries, err := s.catalogEntries(r.Context(), kind)
	if err != nil {
		return err
	}
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	key := kpop.Normalize(query)
	d := view.KpopCatalogData{Kind: kind, Query: query}
	for _, e := range entries[1:] {
		if key != "" && !slices.ContainsFunc(e.Search, func(name string) bool { return strings.Contains(kpop.Normalize(name), key) }) {
			continue
		}
		d.Total++
		if len(d.Rows) < catalogRowLimit {
			d.Rows = append(d.Rows, view.CatalogRow{Link: catalogLink(kind, e.ID), ID: e.ID, Name: e.Name, Detail: e.Detail, Manual: e.Manual})
		}
	}
	return s.show(w, r, http.StatusOK, view.StaffKpopCatalog(s.page(v, "Kpopmaxxing catalog"), d))
}

func catalogLink(kind, id string) string {
	return "/staff/kpopmaxxing/catalog/" + kind + "/" + url.PathEscape(id)
}

func (s *Server) catalogEntry(r *http.Request) (catalogEntry, error) {
	entries, err := s.catalogEntries(r.Context(), r.PathValue("kind"))
	if err != nil {
		return catalogEntry{}, err
	}
	i := slices.IndexFunc(entries, func(e catalogEntry) bool { return e.ID == r.PathValue("id") })
	if i < 0 {
		return catalogEntry{}, board.ErrNotFound
	}
	return entries[i], nil
}

func (s *Server) showCatalogEntry(w http.ResponseWriter, r *http.Request, v *visitor, status int, e catalogEntry, message string) error {
	d := view.KpopCatalogEntry{Kind: r.PathValue("kind"), Link: catalogLink(r.PathValue("kind"), e.ID), Name: cmp.Or(e.Name, "New entry"), Fields: e.Fields, Manual: e.Manual, Message: message}
	if e.Picture != nil {
		files, err := s.Store.FilesByIDs(r.Context(), []int64{*e.Picture})
		if err != nil {
			return err
		}
		if f, ok := files[*e.Picture]; ok {
			d.Picture = "/media/" + f.SourceName()
		}
	}
	return s.show(w, r, status, view.StaffKpopCatalogEntry(s.page(v, "Kpopmaxxing catalog"), d))
}

func (s *Server) staffKpopCatalogEntry(w http.ResponseWriter, r *http.Request, v *visitor) error {
	e, err := s.catalogEntry(r)
	if err != nil {
		return err
	}
	return s.showCatalogEntry(w, r, v, http.StatusOK, e, "")
}

func (s *Server) staffKpopSaveCatalogEntry(w http.ResponseWriter, r *http.Request, v *visitor) error {
	e, err := s.catalogEntry(r)
	if err != nil {
		return err
	}
	if err := s.readUpload(w, r); err != nil {
		return err
	}
	defer func() { _ = r.MultipartForm.RemoveAll() }()
	f := catalogForm{get: func(name string) string { return board.NormalizeLine(r.PostForm.Get(name)) }, picture: e.Picture, manual: checked(r.PostForm, "manual")}
	err = s.saveCatalogEntry(r, e, f)
	if invalid, ok := errors.AsType[board.Invalid](err); ok {
		for i := range e.Fields {
			e.Fields[i].Value = f.get(e.Fields[i].Name)
		}
		e.Manual = f.manual
		return s.showCatalogEntry(w, r, v, http.StatusUnprocessableEntity, e, invalid.Error())
	}
	if err != nil {
		return err
	}
	return seeOther(w, r, fmt.Sprintf("/staff/kpopmaxxing/catalog?kind=%s&q=%s", r.PathValue("kind"), url.QueryEscape(f.get(e.Fields[0].Name))))
}

func (s *Server) saveCatalogEntry(r *http.Request, e catalogEntry, f catalogForm) error {
	for _, field := range e.Fields {
		if field.Required && f.get(field.Name) == "" {
			return board.Invalid(field.Label + ": enter a value.")
		}
	}
	if checked(r.PostForm, "remove_picture") {
		f.picture = nil
	}
	if files := r.MultipartForm.File["picture"]; len(files) > 0 && files[0].Size > 0 {
		src, err := files[0].Open()
		if err != nil {
			return err
		}
		defer func() { _ = src.Close() }()
		staged, err := s.stageImage(r.Context(), src, files[0].Filename)
		if err != nil {
			return err
		}
		defer staged.Discard()
		saved, err := s.saveImage(r.Context(), "", staged)
		if err != nil {
			return err
		}
		f.picture = &saved.FileID
	}
	if err := e.Save(r.Context(), f); err != nil {
		return err
	}
	return s.Kpop.Reload(r.Context())
}

func (s *Server) staffKpopEnrichArtist(w http.ResponseWriter, r *http.Request, _ *visitor) error {
	id, err := strconv.ParseInt(r.PostFormValue("artist_id"), 10, 64)
	if err != nil || id <= 0 {
		return board.Invalid("Invalid artist ID.")
	}
	s.Kpop.ForceEnrichArtist(id)
	return seeOther(w, r, "/staff/kpopmaxxing/catalog?q="+url.QueryEscape(r.PostFormValue("q")))
}
