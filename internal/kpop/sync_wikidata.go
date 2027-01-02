package kpop

import (
	"context"
	"encoding/json"
	"errors"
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

// ErrWikidataRateLimit is returned when Wikidata responds with HTTP 429.
var ErrWikidataRateLimit = errors.New("kpop: wikidata rate limited")

type WikidataArtist struct {
	QID           string
	Name          string
	NameKO        string
	DebutDate     string
	DisbandedDate string
	SpotifyID     string
	MusicBrainzID string
	YouTubeID     string
	Fandom        string
}

type WikidataClient struct {
	Endpoint  string
	UserAgent string
	client    *http.Client
	breaker   *circuitBreaker
}

func NewWikidataClient(endpoint, userAgent string, client *http.Client) *WikidataClient {
	if endpoint == "" {
		endpoint = defaultWikidataSPARQL
	}
	if userAgent == "" {
		userAgent = defaultUserAgent
	}
	if client == nil {
		client = &http.Client{Timeout: wikidataTimeout}
	}
	return &WikidataClient{
		Endpoint:  endpoint,
		UserAgent: userAgent,
		client:    client,
		breaker:   newCircuitBreaker(),
	}
}

// BuildArtistsSPARQL creates an entity-split SPARQL query with SERVICE wikibase:label last.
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
	return fmt.Sprintf(`SELECT ?item ?itemLabel ?nameKO ?inception ?dissolved ?spotify ?mbid ?youtube ?fandom WHERE {
  VALUES ?item { %s }
  OPTIONAL { ?item rdfs:label ?nameKO . FILTER(LANG(?nameKO) = "ko") }
  OPTIONAL { ?item wdt:P571 ?inception . }
  OPTIONAL { ?item wdt:P576 ?dissolved . }
  OPTIONAL { ?item wdt:P1902 ?spotify . }
  OPTIONAL { ?item wdt:P434 ?mbid . }
  OPTIONAL { ?item wdt:P2397 ?youtube . }
  OPTIONAL { ?item wdt:P6538 ?fandom . }
  SERVICE wikibase:label { bd:serviceParam wikibase:language "en,ko". }
}`, vals.String())
}

// FetchArtists fetches enrichment data for a batch of Wikidata QIDs in one SPARQL call.
func (w *WikidataClient) FetchArtists(ctx context.Context, qids []string) ([]WikidataArtist, error) {
	if len(qids) == 0 {
		return nil, nil
	}
	data, err := w.query(ctx, BuildArtistsSPARQL(qids))
	if err != nil {
		return nil, err
	}
	return ParseWikidataArtists(data)
}

func (w *WikidataClient) query(ctx context.Context, sparql string) ([]byte, error) {
	host := hostOf(w.Endpoint)
	if err := w.breaker.allow(host); err != nil {
		return nil, err
	}
	params := url.Values{"query": {sparql}, "format": {"json"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, w.Endpoint+"?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/sparql-results+json")
	req.Header.Set("User-Agent", w.UserAgent)
	resp, err := w.client.Do(req)
	if err != nil {
		w.breaker.failure(host, 0)
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusTooManyRequests {
		ra := parseRetryAfter(resp.Header.Get("Retry-After"), time.Now())
		if ra == 0 {
			ra = defaultBreakerCooldown
		}
		w.breaker.failure(host, ra)
		return nil, ErrWikidataRateLimit
	}
	if resp.StatusCode != http.StatusOK {
		w.breaker.failure(host, 0)
		return nil, fmt.Errorf("kpop: wikidata status %d", resp.StatusCode)
	}
	data, err := readLimited(resp.Body, maxResponseBytes)
	if err != nil {
		w.breaker.failure(host, 0)
		return nil, err
	}
	w.breaker.success(host)
	return data, nil
}

// ParseWikidataArtists decodes SPARQL JSON bindings into WikidataArtist values.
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
