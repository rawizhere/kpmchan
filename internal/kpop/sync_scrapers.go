package kpop

import (
	"bytes"
	"cmp"
	"context"
	"errors"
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
	remote  *remote
}

func NewKastdenClient(baseURL string, client *http.Client) *KastdenClient {
	return &KastdenClient{BaseURL: strings.TrimRight(cmp.Or(baseURL, defaultKastdenBase), "/"), remote: newRemote(client, scraperTimeout)}
}

func (k *KastdenClient) FetchIdolList(ctx context.Context) ([]KastdenIdol, error) {
	data, err := k.remote.get(ctx, k.BaseURL+"/idol/", "")
	if err != nil {
		return nil, err
	}
	return ParseKastdenIdolList(data)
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

var notSlug = regexp.MustCompile(`[^a-z0-9]+`)

type KprofilesClient struct {
	BaseURL string
	remote  *remote
}

func NewKprofilesClient(baseURL string, client *http.Client) *KprofilesClient {
	return &KprofilesClient{BaseURL: strings.TrimRight(cmp.Or(baseURL, defaultKprofilesBase), "/"), remote: newRemote(client, scraperTimeout)}
}

// FetchGroupPhotos finds the page of a group by the two address forms that the site uses.
func (kp *KprofilesClient) FetchGroupPhotos(ctx context.Context, group string) (map[string]string, error) {
	slug := strings.Trim(notSlug.ReplaceAllString(strings.ToLower(group), "-"), "-")
	if slug == "" {
		return nil, nil
	}
	for _, suffix := range []string{"-members-profile/", "-profile/"} {
		data, err := kp.remote.get(ctx, kp.BaseURL+"/"+slug+suffix, "")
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
	return kp.remote.get(ctx, src, "")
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
