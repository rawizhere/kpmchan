package kpop

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
)

const (
	defaultKastdenBase   = "https://selca.kastden.org/noona"
	defaultKprofilesBase = "https://kprofiles.com"
	scraperTimeout       = 20 * time.Second
)

var (
	dateRe     = regexp.MustCompile(`\d{4}(?:-\d\d-\d\d)?`)
	heightCMRe = regexp.MustCompile(`([\d.]+)\s*cm`)
)

type KastdenGroupRef struct {
	Slug      string
	IsSubunit bool
}

type KastdenGroup struct {
	Slug      string
	Name      string
	NameKO    string
	Company   string
	Fandom    string
	Debut     string
	Disbanded string
	Parent    string
	Members   []string
}

type KastdenIdol struct {
	Slug      string
	Stage     string
	GroupSlug string
	Real      string
	RealKO    string
	Birth     string
	HeightCM  float64
	MBTI      string
	Debut     string
	Country   string
	City      string
}

type KastdenClient struct {
	BaseURL string
	client  *http.Client
	breaker *circuitBreaker
}

func NewKastdenClient(baseURL string, client *http.Client) *KastdenClient {
	if baseURL == "" {
		baseURL = defaultKastdenBase
	}
	if client == nil {
		client = &http.Client{Timeout: scraperTimeout}
	}
	return &KastdenClient{
		BaseURL: strings.TrimRight(baseURL, "/"),
		client:  client,
		breaker: newCircuitBreaker(),
	}
}

func (k *KastdenClient) get(ctx context.Context, path string) ([]byte, error) {
	return getWithBreaker(ctx, k.client, k.breaker, k.BaseURL+path, "kastden")
}

func (k *KastdenClient) FetchGroupList(ctx context.Context) ([]KastdenGroupRef, error) {
	data, err := k.get(ctx, "/group/")
	if err != nil {
		return nil, err
	}
	return ParseKastdenGroupList(data)
}

func (k *KastdenClient) FetchGroupPage(ctx context.Context, slug string) (KastdenGroup, error) {
	data, err := k.get(ctx, "/group/"+slug+"/")
	if err != nil {
		return KastdenGroup{}, err
	}
	return ParseKastdenGroupPage(slug, data)
}

func (k *KastdenClient) FetchIdolList(ctx context.Context) ([]KastdenIdol, error) {
	data, err := k.get(ctx, "/idol/")
	if err != nil {
		return nil, err
	}
	return ParseKastdenIdolList(data)
}

func ParseKastdenGroupList(data []byte) ([]KastdenGroupRef, error) {
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	var out []KastdenGroupRef
	seen := make(map[string]struct{})
	doc.Find("table").Each(func(tableIdx int, tbl *goquery.Selection) {
		isSubunit := tableIdx > 0
		tbl.Find("a[href^='/noona/group/']").Each(func(_ int, a *goquery.Selection) {
			href, _ := a.Attr("href")
			slug := slugFromPath(href, "/noona/group/")
			if slug == "" {
				return
			}
			if _, dup := seen[slug]; dup {
				return
			}
			seen[slug] = struct{}{}
			out = append(out, KastdenGroupRef{Slug: slug, IsSubunit: isSubunit})
		})
	})
	return out, nil
}

func ParseKastdenGroupPage(slug string, data []byte) (KastdenGroup, error) {
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(data))
	if err != nil {
		return KastdenGroup{}, err
	}
	info := make(map[string]string)
	doc.Find("tr").Each(func(_ int, tr *goquery.Selection) {
		tds := tr.Find("td")
		if tds.Length() >= 2 {
			k := strings.TrimSpace(tds.Eq(0).Text())
			v := strings.TrimSpace(tds.Eq(1).Text())
			if k != "" && v != "" {
				info[k] = v
			}
		}
	})
	g := KastdenGroup{
		Slug:      slug,
		Name:      info["Display name (romanized)"],
		NameKO:    info["Display name (original)"],
		Company:   info["Company"],
		Fandom:    info["Fandom"],
		Debut:     dateRe.FindString(info["Debut date"]),
		Disbanded: dateRe.FindString(info["Disbandment date"]),
	}
	seenMembers := make(map[string]struct{})
	doc.Find("h2").Each(func(_ int, h *goquery.Selection) {
		heading := strings.TrimSpace(h.Text())
		for sib := h.Next(); sib.Length() > 0 && !sib.Is("h2"); sib = sib.Next() {
			if strings.HasPrefix(heading, "Main group") && g.Parent == "" {
				sib.Find("a[href^='/noona/group/']").Each(func(_ int, a *goquery.Selection) {
					if g.Parent == "" {
						href, _ := a.Attr("href")
						g.Parent = slugFromPath(href, "/noona/group/")
					}
				})
			}
			if strings.HasPrefix(heading, "Members") {
				sib.Find("a[href^='/noona/idol/']").Each(func(_ int, a *goquery.Selection) {
					href, _ := a.Attr("href")
					ms := slugFromPath(href, "/noona/idol/")
					if ms == "" {
						return
					}
					if _, dup := seenMembers[ms]; dup {
						return
					}
					seenMembers[ms] = struct{}{}
					g.Members = append(g.Members, ms)
				})
			}
		}
	})
	return g, nil
}

func ParseKastdenIdolList(data []byte) ([]KastdenIdol, error) {
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	var out []KastdenIdol
	doc.Find("tr").Each(func(_ int, tr *goquery.Selection) {
		tds := tr.Find("td")
		if tds.Length() < 9 {
			return
		}
		idolLink := tds.Eq(0).Find("a[href^='/noona/idol/']").First()
		if idolLink.Length() == 0 {
			return
		}
		href, _ := idolLink.Attr("href")
		slug := slugFromPath(href, "/noona/idol/")
		if slug == "" {
			return
		}
		groupHref, _ := tds.Eq(0).Find("a[href^='/noona/group/']").First().Attr("href")
		var realName, realKO string
		tds.Eq(1).Find("span.nobr").Each(func(i int, sp *goquery.Selection) {
			txt := strings.TrimSpace(sp.Text())
			switch i {
			case 0:
				realName = txt
			case 1:
				realKO = strings.Trim(txt, "()")
			}
		})
		var height float64
		if m := heightCMRe.FindStringSubmatch(tds.Eq(3).Text()); len(m) == 2 {
			height, _ = strconv.ParseFloat(m[1], 64)
		}
		country, _ := tds.Eq(8).Find("[title]").First().Attr("title")
		out = append(out, KastdenIdol{
			Slug:      slug,
			Stage:     strings.TrimSpace(idolLink.Text()),
			GroupSlug: slugFromPath(groupHref, "/noona/group/"),
			Real:      realName,
			RealKO:    realKO,
			Birth:     dateRe.FindString(tds.Eq(2).Text()),
			HeightCM:  height,
			MBTI:      strings.TrimSpace(tds.Eq(6).Text()),
			Debut:     dateRe.FindString(tds.Eq(7).Text()),
			Country:   strings.TrimSpace(country),
			City:      strings.TrimSpace(tds.Eq(8).Text()),
		})
	})
	return out, nil
}

var (
	notSlug   = regexp.MustCompile(`[^a-z0-9]+`)
	errNoPage = errors.New("kpop: no such page")
)

type KprofilesClient struct {
	BaseURL string
	client  *http.Client
	breaker *circuitBreaker
}

func NewKprofilesClient(baseURL string, client *http.Client) *KprofilesClient {
	if baseURL == "" {
		baseURL = defaultKprofilesBase
	}
	if client == nil {
		client = &http.Client{Timeout: scraperTimeout}
	}
	return &KprofilesClient{
		BaseURL: strings.TrimRight(baseURL, "/"),
		client:  client,
		breaker: newCircuitBreaker(),
	}
}

// FetchGroupPhotos finds the page of a group by the two address forms that the site uses.
func (kp *KprofilesClient) FetchGroupPhotos(ctx context.Context, group string) (map[string]string, error) {
	slug := strings.Trim(notSlug.ReplaceAllString(strings.ToLower(group), "-"), "-")
	if slug == "" {
		return nil, nil
	}
	for _, suffix := range []string{"-members-profile/", "-profile/"} {
		data, err := getWithBreaker(ctx, kp.client, kp.breaker, kp.BaseURL+"/"+slug+suffix, "kprofiles")
		if errors.Is(err, errNoPage) {
			continue
		}
		if err != nil {
			return nil, err
		}
		return ParseKprofilesGroupPhotos(data)
	}
	return nil, nil
}

func (kp *KprofilesClient) FetchPhoto(ctx context.Context, src string) ([]byte, error) {
	return getWithBreaker(ctx, kp.client, kp.breaker, src, "kprofiles")
}

var (
	uploadedPhoto  = regexp.MustCompile(`<img[^>]* src="(https://kprofiles\.com/wp-content/uploads/[^"]+\.(?:jpe?g|png|webp))"[^>]*>`)
	lineTag        = regexp.MustCompile(`</?(?:br|p|div)\b[^>]*>`)
	anyTag         = regexp.MustCompile(`<[^>]*>`)
	photoThenStage = regexp.MustCompile(`\x00([^\x00]+)\x00\s*Stage Name:\s*([^(/\n]+)`)
	nameThenPhoto  = regexp.MustCompile(`([^\n\x00]{2,40})\n?\x00([^\x00]+)\x00`)
)

// ParseKprofilesGroupPhotos maps normalized stage names to photo addresses.
// Members often share one paragraph, so it reads the page as text with photo addresses between zero bytes.
func ParseKprofilesGroupPhotos(data []byte) (map[string]string, error) {
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	entry := doc.Find(".entry-content").First()
	if entry.Length() == 0 {
		entry = doc.Selection
	}
	page, err := entry.Html()
	if err != nil {
		return nil, err
	}
	page = uploadedPhoto.ReplaceAllString(strings.ReplaceAll(page, "\n", ""), "\x00$1\x00")
	page = anyTag.ReplaceAllString(lineTag.ReplaceAllString(page, "\n"), "")
	page = strings.ReplaceAll(html.UnescapeString(page), "\u00a0", " ")
	out := make(map[string]string)
	add := func(name, src string) {
		if key := Normalize(name); key != "" && out[key] == "" {
			out[key] = src
		}
	}
	for _, m := range photoThenStage.FindAllStringSubmatch(page, -1) {
		add(m[2], m[1])
	}
	for _, m := range nameThenPhoto.FindAllStringSubmatch(page, -1) {
		add(m[1], m[2])
	}
	return out, nil
}

func slugFromPath(href, prefix string) string {
	if !strings.HasPrefix(href, prefix) {
		return ""
	}
	rest := strings.TrimPrefix(href, prefix)
	slug, _, _ := strings.Cut(rest, "/")
	return strings.TrimSpace(slug)
}

func getWithBreaker(ctx context.Context, client *http.Client, cb *circuitBreaker, fullURL, label string) ([]byte, error) {
	host := hostOf(fullURL)
	if err := cb.allow(host); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fullURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", defaultUserAgent)
	resp, err := client.Do(req)
	if err != nil {
		cb.failure(host)
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusTooManyRequests {
		ra := parseRetryAfter(resp.Header.Get("Retry-After"), time.Now())
		cb.openFor(host, ra)
		return nil, fmt.Errorf("kpop: %s status 429", label)
	}
	if resp.StatusCode == http.StatusNotFound {
		cb.success(host)
		return nil, fmt.Errorf("%w: %s", errNoPage, label)
	}
	if resp.StatusCode != http.StatusOK {
		cb.failure(host)
		return nil, fmt.Errorf("kpop: %s status %d", label, resp.StatusCode)
	}
	data, err := readLimited(resp.Body, maxResponseBytes)
	if err != nil {
		cb.failure(host)
		return nil, err
	}
	cb.success(host)
	return data, nil
}
