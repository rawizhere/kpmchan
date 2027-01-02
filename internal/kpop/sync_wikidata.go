package kpop

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	defaultWikidataSPARQL = "https://query.wikidata.org/sparql"
	wikidataTimeout       = 25 * time.Second
)

type WikidataArtist struct {
	QID           string
	Name          string
	NameKO        string
	DebutDate     string
	DisbandedDate string
	RecordLabel   string
	SpotifyID     string
	MusicBrainzID string
	YouTubeID     string
	Fandom        string
}

type WikidataClient struct {
	Endpoint string
	remote   *remote
}

func NewWikidataClient(endpoint string, client *http.Client) *WikidataClient {
	return &WikidataClient{Endpoint: cmp.Or(endpoint, defaultWikidataSPARQL), remote: newRemote(client, wikidataTimeout)}
}

func BuildArtistsSPARQL(qids []string) string {
	var vals strings.Builder
	for _, q := range qids {
		q = strings.TrimSpace(q)
		if q == "" {
			continue
		}
		if vals.Len() > 0 {
			vals.WriteByte(' ')
		}
		vals.WriteString("wd:")
		vals.WriteString(q)
	}
	return fmt.Sprintf(`SELECT ?item ?itemLabel ?nameKO ?inception ?dissolved ?labelLabel ?spotify ?mbid ?youtube ?fandom WHERE {
  VALUES ?item { %s }
  OPTIONAL { ?item rdfs:label ?nameKO . FILTER(LANG(?nameKO) = "ko") }
  OPTIONAL { ?item wdt:P571 ?inception . }
  OPTIONAL { ?item wdt:P576 ?dissolved . }
  OPTIONAL { ?item wdt:P264 ?label . }
  OPTIONAL { ?item wdt:P1902 ?spotify . }
  OPTIONAL { ?item wdt:P434 ?mbid . }
  OPTIONAL { ?item wdt:P2397 ?youtube . }
  OPTIONAL { ?item wdt:P6538 ?fandom . }
  SERVICE wikibase:label { bd:serviceParam wikibase:language "en,ko". }
}`, vals.String())
}

func (w *WikidataClient) FetchArtists(ctx context.Context, qids []string) ([]WikidataArtist, error) {
	if len(qids) == 0 {
		return nil, nil
	}
	params := url.Values{"query": {BuildArtistsSPARQL(qids)}, "format": {"json"}}
	data, err := w.remote.get(ctx, w.Endpoint+"?"+params.Encode(), "application/sparql-results+json")
	if err != nil {
		return nil, err
	}
	return ParseWikidataArtists(data)
}

func ParseWikidataArtists(data []byte) ([]WikidataArtist, error) {
	var resp struct {
		Results struct {
			Bindings []map[string]struct {
				Value string `json:"value"`
			} `json:"bindings"`
		} `json:"results"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, err
	}
	out := make([]WikidataArtist, 0, len(resp.Results.Bindings))
	for _, b := range resp.Results.Bindings {
		uri := b["item"].Value
		qid := uri
		if idx := strings.LastIndexByte(uri, '/'); idx >= 0 {
			qid = uri[idx+1:]
		}
		if qid == "" {
			continue
		}
		out = append(out, WikidataArtist{
			QID:           qid,
			Name:          strings.TrimSpace(b["itemLabel"].Value),
			NameKO:        strings.TrimSpace(b["nameKO"].Value),
			DebutDate:     trimISODate(b["inception"].Value),
			DisbandedDate: trimISODate(b["dissolved"].Value),
			RecordLabel:   strings.TrimSpace(b["labelLabel"].Value),
			SpotifyID:     strings.TrimSpace(b["spotify"].Value),
			MusicBrainzID: strings.TrimSpace(b["mbid"].Value),
			YouTubeID:     strings.TrimSpace(b["youtube"].Value),
			Fandom:        strings.TrimSpace(b["fandom"].Value),
		})
	}
	return out, nil
}

func trimISODate(v string) string {
	v = strings.TrimSpace(v)
	if len(v) >= 10 && v[4] == '-' && v[7] == '-' {
		return v[:10]
	}
	return v
}
