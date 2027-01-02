package kpop

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestParseWikidataArtistsAndSPARQL(t *testing.T) {
	q := BuildArtistsSPARQL([]string{"Q100188743", "Q111608804"})
	if !strings.Contains(q, "wd:Q100188743 wd:Q111608804") {
		t.Fatalf("unexpected VALUES clause: %s", q)
	}
	if strings.LastIndex(q, "SERVICE wikibase:label") < strings.LastIndex(q, "OPTIONAL") {
		t.Fatalf("SERVICE wikibase:label must appear last: %s", q)
	}

	raw := `{
		"results": {
			"bindings": [{
				"item": {"value": "http://www.wikidata.org/entity/Q100188743"},
				"itemLabel": {"value": "aespa"},
				"nameKO": {"value": "에스파"},
				"inception": {"value": "2020-11-17T00:00:00Z"},
				"spotify": {"value": "6YVMFz59CuY7ngCxTxjpxE"},
				"mbid": {"value": "b51c672b-85e0-48fe-8648-470a2422229f"},
				"youtube": {"value": "UC9GtSLJjfK4s2z7K3N4kP3Q"},
				"fandom": {"value": "MY"}
			}]
		}
	}`
	got, err := ParseWikidataArtists([]byte(raw))
	if err != nil {
		t.Fatalf("ParseWikidataArtists: %v", err)
	}
	if len(got) != 1 || got[0].QID != "Q100188743" || got[0].DebutDate != "2020-11-17" || got[0].Fandom != "MY" {
		t.Fatalf("unexpected wikidata parse: %+v", got)
	}
}

func TestWikidata429CircuitBreaker(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.Header().Set("Retry-After", "60")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()

	wd := NewWikidataClient(srv.URL, "test-agent", srv.Client())
	if _, err := wd.FetchArtists(context.Background(), []string{"Q1"}); !errors.Is(err, ErrWikidataRateLimit) {
		t.Fatalf("expected ErrWikidataRateLimit, got %v", err)
	}
	if _, err := wd.FetchArtists(context.Background(), []string{"Q2"}); !errors.Is(err, ErrCircuitOpen) {
		t.Fatalf("expected ErrCircuitOpen, got %v", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("expected breaker to short-circuit second request, hits=%d", hits.Load())
	}
}

func TestParseMusicBrainzArtist(t *testing.T) {
	raw := `{
		"id": "b51c672b-85e0-48fe-8648-470a2422229f",
		"name": "aespa",
		"country": "KR",
		"life-span": {"begin": "2020-11-17"},
		"aliases": [{"name": "에스파"}, {"name": "aespa"}],
		"relations": [
			{"type": "wikidata", "url": {"resource": "https://www.wikidata.org/wiki/Q100188743"}},
			{"type": "free streaming", "url": {"resource": "https://open.spotify.com/artist/6YVMFz59CuY7ngCxTxjpxE?si=abc"}},
			{"type": "youtube", "url": {"resource": "https://www.youtube.com/channel/UC9GtSLJjfK4s2z7K3N4kP3Q"}}
		]
	}`
	got, err := ParseMusicBrainzArtist([]byte(raw))
	if err != nil {
		t.Fatalf("ParseMusicBrainzArtist: %v", err)
	}
	if got.WikidataID != "Q100188743" || got.SpotifyID != "6YVMFz59CuY7ngCxTxjpxE" || got.YouTubeID != "UC9GtSLJjfK4s2z7K3N4kP3Q" {
		t.Fatalf("unexpected relations: %+v", got)
	}
	if len(got.Aliases) != 1 || got.Aliases[0] != "에스파" {
		t.Fatalf("unexpected aliases: %+v", got.Aliases)
	}
}

func TestParseKastdenFixtures(t *testing.T) {
	listHTML := `
	<table><tr><td><a href="/noona/group/aespa/">aespa</a></td></tr></table>
	<table><tr><td><a href="/noona/group/got-the-beat/">GOT the beat</a></td></tr></table>`
	refs, err := ParseKastdenGroupList([]byte(listHTML))
	if err != nil || len(refs) != 2 || refs[0].IsSubunit || !refs[1].IsSubunit {
		t.Fatalf("ParseKastdenGroupList: %+v, err=%v", refs, err)
	}

	pageHTML := `
	<table>
		<tr><td>Display name (romanized)</td><td>aespa</td></tr>
		<tr><td>Display name (original)</td><td>에스파</td></tr>
		<tr><td>Company</td><td>SM Entertainment</td></tr>
		<tr><td>Fandom</td><td>MY</td></tr>
		<tr><td>Debut date</td><td>2020-11-17</td></tr>
	</table>
	<h2>Members</h2>
	<div><a href="/noona/idol/aespa_karina/">Karina</a><a href="/noona/idol/aespa_winter/">Winter</a></div>`
	g, err := ParseKastdenGroupPage("aespa", []byte(pageHTML))
	if err != nil || g.Name != "aespa" || g.NameKO != "에스파" || g.Debut != "2020-11-17" || len(g.Members) != 2 {
		t.Fatalf("ParseKastdenGroupPage: %+v, err=%v", g, err)
	}

	idolHTML := `<table><tr>
		<td><a href="/noona/idol/aespa_karina/">Karina</a> (<a href="/noona/group/aespa/">aespa</a>)</td>
		<td><span class="nobr">Yu Jimin</span> <span class="nobr">(유지민)</span></td>
		<td>2000-04-11</td><td>168 cm</td><td>B</td><td></td><td>ENFP</td><td>2020-11-17</td>
		<td><span title="South Korea">Seongnam</span></td>
	</tr></table>`
	idols, err := ParseKastdenIdolList([]byte(idolHTML))
	if err != nil || len(idols) != 1 || idols[0].Stage != "Karina" || idols[0].HeightCM != 168 || idols[0].Country != "South Korea" {
		t.Fatalf("ParseKastdenIdolList: %+v, err=%v", idols, err)
	}
}

func TestParseKprofilesAndPlaysFixtures(t *testing.T) {
	kpHTML := `<div class="entry-content">
		<p><b>KARINA<br /></b><img src="https://kprofiles.com/wp-content/uploads/2024/01/karina.jpg" /><br />
		<span>Stage Name:</span><span> KARINA (카리나)<br /></span>Birth Name: Yu Ji-min<br /><b>GISELLE<br /></b>
		<img src="https://kprofiles.com/wp-content/uploads/2024/01/giselle.jpg" /><br /><span>Stage Name:</span> GISELLE (지젤)</p>
		<strong>Winter</strong><img src="https://kprofiles.com/wp-content/uploads/2024/01/winter.webp" />
	</div>`
	photos, err := ParseKprofilesGroupPhotos([]byte(kpHTML))
	if err != nil || photos["karina"] == "" || photos["winter"] == "" || !strings.HasSuffix(photos["giselle"], "giselle.jpg") {
		t.Fatalf("ParseKprofilesGroupPhotos: %+v, err=%v", photos, err)
	}

	kworbHTML := `<table><tbody>
		<tr><td>BLACKPINK</td><td>13,500,000,000</td><td>6,200,000</td></tr>
		<tr><td>aespa</td><td>3,100,000,000</td><td>4,100,000</td></tr>
	</tbody></table>`
	kw, err := ParseKworbHTML([]byte(kworbHTML))
	if err != nil || len(kw) != 2 || kw[0].TotalPlays != 13500000000 || kw[1].DailyPlays != 4100000 {
		t.Fatalf("ParseKworbHTML: %+v, err=%v", kw, err)
	}

	songs, err := ParseKworbSongs([]byte(`Last updated: 2027/01/01<br><table>
		<tr><td class="text"><div><a href="https://open.spotify.com/track/5XWlyfo0kZ8LF7VSyfS4Ew" target="_blank">Drama</a></div></td><td>531,027,360</td><td>284,577</td></tr>
	</table>`))
	if err != nil || len(songs) != 1 || songs[0] != (SongPlay{TrackID: "5XWlyfo0kZ8LF7VSyfS4Ew", Title: "Drama", Plays: 531027360, Source: "kworb.net", Date: "2027-01-01"}) {
		t.Fatalf("ParseKworbSongs: %+v, err=%v", songs, err)
	}

	scJSON := `{"artists":[{"name":"aespa","monthly_listeners":12000000,"total_streams":3100000000,"daily_streams":4100000}]}`
	sc, err := ParseStreamCloutJSON([]byte(scJSON))
	if err != nil || len(sc) != 1 || sc[0].MonthlyPlays != 12000000 {
		t.Fatalf("ParseStreamCloutJSON: %+v, err=%v", sc, err)
	}
}

func TestSpotifySearchAndPlaylistBatching(t *testing.T) {
	var methods []string
	var batchSizes []int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/token":
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok", "expires_in": 3600})
		case "/v1/search":
			kind := r.URL.Query().Get("type")
			_, _ = w.Write([]byte(`{"` + kind + `s":{"items":[{"id":"s1","name":"Supernova","artists":[{"id":"a1","name":"aespa"},{"id":"a2","name":"nævis"}]}]}}`))
		case "/v1/playlists/pl1/items":
			methods = append(methods, r.Method)
			var body struct {
				URIs []string `json:"uris"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			batchSizes = append(batchSizes, len(body.URIs))
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	defer srv.Close()

	sp := NewSpotifyClient(SpotifyConfig{
		ClientID:     "id",
		ClientSecret: "secret",
		APIBase:      srv.URL,
		TokenURL:     srv.URL + "/api/token",
		HTTPClient:   srv.Client(),
	})

	for _, search := range []func(context.Context, string) ([]Track, error){sp.SearchTracks, sp.SearchAlbums} {
		found, err := search(t.Context(), "aespa Supernova")
		if err != nil || len(found) != 1 || found[0].SpotifyID != "s1" || found[0].Artist != "aespa, nævis" || len(found[0].ArtistIDs) != 2 {
			t.Fatalf("search = %+v, %v", found, err)
		}
	}

	uris := make([]string, 150)
	for i := range uris {
		uris[i] = "spotify:track:x"
	}
	if err := sp.ReplacePlaylistItems(context.Background(), "pl1", uris); err != nil {
		t.Fatalf("ReplacePlaylistItems: %v", err)
	}
	if len(methods) != 2 || methods[0] != http.MethodPut || methods[1] != http.MethodPost || batchSizes[0] != 100 || batchSizes[1] != 50 {
		t.Fatalf("unexpected playlist batching: methods=%v sizes=%v", methods, batchSizes)
	}
}
