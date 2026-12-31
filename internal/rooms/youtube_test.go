package rooms

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/rawizhere/pabochan/internal/board"
)

func TestParseVideo(t *testing.T) {
	answer := func(live, duration, rating string, embed bool, privacy string) string {
		return fmt.Sprintf(`{"items":[{"id":"aaaaaaaaaaa","snippet":{"title":" A  song ","liveBroadcastContent":%q},
			"contentDetails":{"duration":%q,"contentRating":{"ytRating":%q}},"status":{"embeddable":%t,"privacyStatus":%q}}]}`,
			live, duration, rating, embed, privacy)
	}
	for name, c := range map[string]struct {
		data string
		want error
	}{
		"good":         {answer("none", "P1DT1H3M20S", "", true, "public"), nil},
		"unlisted":     {answer("none", "P1DT1H3M20S", "", true, "unlisted"), nil},
		"missing":      {`{"items":[]}`, videoMissing},
		"private":      {answer("none", "PT3M20S", "", true, "private"), videoMissing},
		"no embedding": {answer("none", "PT3M20S", "", false, "public"), videoNoEmbed},
		"age":          {answer("none", "PT3M20S", "ytAgeRestricted", true, "public"), videoAgeLimited},
		"live":         {answer("live", "P0D", "", true, "public"), videoLive},
		"broken":       {`<html>`, ErrYouTubeDown},
	} {
		v, err := parseVideo([]byte(c.data), "aaaaaaaaaaa")
		if !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
		if want := (board.Video{Video: "aaaaaaaaaaa", Title: "A song", Seconds: 90200}); c.want == nil && v != want {
			t.Errorf("%s: %+v", name, v)
		}
	}
}

func TestParseSearch(t *testing.T) {
	data := `{"items":[
		{"id":{"videoId":"aaaaaaaaaaa"},"snippet":{"title":"Rock &amp; &#39;Roll&#39;","channelTitle":"SMTOWN"}},
		{"id":{"videoId":"bad"},"snippet":{"title":"Ignored"}},
		{"id":{"videoId":"bbbbbbbbbbb"},"snippet":{"title":"  Second  video ","channelTitle":"HYBE &amp; Co"}}
	]}`
	got, err := parseSearch([]byte(data))
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(got) != 2 || got[0].Video != "aaaaaaaaaaa" || got[0].Title != "Rock & 'Roll'" || got[0].Channel != "SMTOWN" ||
		got[1].Video != "bbbbbbbbbbb" || got[1].Title != "Second video" || got[1].Channel != "HYBE & Co" {
		t.Fatalf("got %+v", got)
	}
	if _, err := parseSearch([]byte(`<html>`)); !errors.Is(err, ErrYouTubeDown) {
		t.Errorf("broken json: %v", err)
	}
}

func TestParsePlaylist(t *testing.T) {
	ids, next, err := parsePlaylistPage([]byte(`{"nextPageToken":"page2","items":[
		{"contentDetails":{"videoId":"aaaaaaaaaaa"}},
		{"contentDetails":{"videoId":"bad"}},
		{"contentDetails":{"videoId":"bbbbbbbbbbb"}}
	]}`))
	if err != nil {
		t.Fatalf("playlist page: %v", err)
	}
	if next != "page2" || len(ids) != 2 || ids[0] != "aaaaaaaaaaa" || ids[1] != "bbbbbbbbbbb" {
		t.Fatalf("ids %+v next %q", ids, next)
	}
	vdata := `{"items":[
		{"id":"bbbbbbbbbbb","snippet":{"title":"Second","channelTitle":"HYBE","liveBroadcastContent":"none"},"contentDetails":{"duration":"PT3M"},"status":{"embeddable":true,"privacyStatus":"public"}},
		{"id":"aaaaaaaaaaa","snippet":{"title":"First","channelTitle":"SMTOWN","liveBroadcastContent":"none"},"contentDetails":{"duration":"PT2M10S"},"status":{"embeddable":true,"privacyStatus":"public"}},
		{"id":"ccccccccccc","snippet":{"title":"Blocked","liveBroadcastContent":"none"},"contentDetails":{"duration":"PT1M"},"status":{"embeddable":false,"privacyStatus":"public"}}
	]}`
	got, err := parseVideos([]byte(vdata), []string{"aaaaaaaaaaa", "ccccccccccc", "bbbbbbbbbbb"})
	if err != nil {
		t.Fatalf("parse videos: %v", err)
	}
	if len(got) != 2 || got[0].Video != "aaaaaaaaaaa" || got[0].Seconds != 130 || got[0].Channel != "SMTOWN" ||
		got[1].Video != "bbbbbbbbbbb" || got[1].Seconds != 180 || got[1].Channel != "HYBE" {
		t.Fatalf("got %+v", got)
	}
	if r := youtubeErrorReason([]byte(`{"error":{"errors":[{"reason":"quotaExceeded"}]}}`)); r != "quotaExceeded" {
		t.Errorf("quota reason: %q", r)
	}
	if r := youtubeErrorReason([]byte(`{"error":{"errors":[{"reason":"playlistItemsNotAccessible"}]}}`)); r != "playlistItemsNotAccessible" {
		t.Errorf("private reason: %q", r)
	}
}

func BenchmarkParseVideos(b *testing.B) {
	ids, items := make([]string, 50), make([]string, 50)
	for i := range ids {
		ids[i] = fmt.Sprintf("%011d", i)
		items[i] = fmt.Sprintf(`{"id":%q,"snippet":{"title":"Song","liveBroadcastContent":"none"},"contentDetails":{"duration":"PT3M20S"},"status":{"embeddable":true,"privacyStatus":"public"}}`, ids[i])
	}
	data := []byte(`{"items":[` + strings.Join(items, ",") + `]}`)
	for b.Loop() {
		if videos, err := parseVideos(data, ids); err != nil || len(videos) != len(ids) {
			b.Fatal(len(videos), err)
		}
	}
}
