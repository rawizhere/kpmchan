package web

import (
	"bytes"
	"io"
	"net/http"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func fakeResponse(status int, body []byte) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(bytes.NewReader(body)), Header: http.Header{}}
}

func TestPlayerSources(t *testing.T) {
	for _, c := range []struct {
		kind, id string
		ok       bool
	}{
		{"youtube", "ArmDp-zijuc", true},
		{"imgur", "2jwGZEE", true},
		{"imgur", "a/album", false},
		{"track", "4cOdK2wGLETKBW3PvgPWqT", true},
		{"youtube", "https://example.com", false},
		{"album", "../track/0000000000000000000000", false},
		{"podcast", "4cOdK2wGLETKBW3PvgPWqT", false},
	} {
		if (metadataURL(c.kind, c.id) != "") != c.ok {
			t.Errorf("%s %s", c.kind, c.id)
		}
	}
	for _, raw := range []string{"https://i.ytimg.com.evil.example/vi/ArmDp-zijuc/hqdefault.jpg", "https://i.scdn.co/image/../test", "http://localhost/image/abc"} {
		if coverURL.MatchString(raw) {
			t.Errorf("accepted %q", raw)
		}
	}
}

func TestPreviewFetch(t *testing.T) {
	jpeg := []byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00, 0x01}
	responses := map[string]*http.Response{
		"https://api.fxtwitter.com/status/123": fakeResponse(http.StatusOK, []byte(
			`{"tweet":{"id":"123","text":" clip ","author":{"screen_name":"name"},"media":{"all":[{"type":"video","duration":17.74,"url":"https://video.twimg.com/amplify_video/123/vid/avc1/576x768/test.mp4?tag=29","thumbnail_url":"https://pbs.twimg.com/amplify_video_thumb/123/img/test.jpg"}]}}}`,
		)),
		"https://pbs.twimg.com/amplify_video_thumb/123/img/test.jpg": fakeResponse(http.StatusOK, jpeg),
		"https://api.fxtwitter.com/status/124": fakeResponse(http.StatusOK, []byte(
			`{"tweet":{"id":"124","text":"photo","author":{"screen_name":"name"},"media":{"all":[{"type":"photo","url":"https://pbs.twimg.com/media/Abc123.jpg?name=orig"}]}}}`,
		)),
		"https://pbs.twimg.com/media/Abc123.jpg?name=small": fakeResponse(http.StatusOK, jpeg),
		"https://api.fxtwitter.com/status/125": fakeResponse(http.StatusOK, []byte(
			`{"tweet":{"id":"125","author":{"screen_name":"name"},"possibly_sensitive":true}}`,
		)),
		"https://api.fxtwitter.com/status/126": fakeResponse(http.StatusOK, []byte(
			`{"tweet":{"id":"999","author":{"screen_name":"name"}}}`,
		)),
		"https://i.imgur.com/2jwGZEE.jpg": fakeResponse(http.StatusOK, jpeg),
		"https://i.imgur.com/2jwGZEE.mp4": {StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(nil)), Header: http.Header{"Content-Type": {"video/mp4"}}},
	}
	f := previewFetcher{client: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if resp, ok := responses[r.URL.String()]; ok {
			return resp, nil
		}
		return fakeResponse(http.StatusNotFound, nil), nil
	})}}

	info, ok := f.fetch(t.Context(), "x", "123")
	if !ok || info.Duration != 18 || info.Author != "@name" || info.Title != "clip" || info.Video == "" || !bytes.Equal(info.Cover, jpeg) || info.Thumbnail != "" {
		t.Fatalf("video preview: ok=%v info=%+v", ok, info)
	}
	info, ok = f.fetch(t.Context(), "x", "124")
	if !ok || !bytes.Equal(info.Cover, jpeg) {
		t.Fatalf("photo preview with ?name=orig -> ?name=small: ok=%v cover=%d", ok, len(info.Cover))
	}
	if _, ok = f.fetch(t.Context(), "x", "125"); ok {
		t.Fatal("accepted sensitive preview")
	}
	if _, ok = f.fetch(t.Context(), "x", "126"); ok {
		t.Fatal("accepted mismatched status id")
	}
	if tweetVideo.MatchString("https://video.twimg.com.example.com/amplify_video/test.mp4") || tweetImage.MatchString("https://example.com/media/test.jpg") {
		t.Fatal("unexpected media host")
	}
	info, ok = f.fetch(t.Context(), "imgur", "2jwGZEE")
	if !ok || info.Author != "Imgur" || info.Video != "https://i.imgur.com/2jwGZEE.mp4" || !bytes.Equal(info.Cover, jpeg) {
		t.Fatalf("imgur preview: ok=%v info=%+v", ok, info)
	}
}
