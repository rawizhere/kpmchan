package rooms

import (
	"errors"
	"fmt"
	"testing"

	"github.com/rawizhere/kpmchan/internal/board"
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
		"broken":       {`<html>`, youtubeDown},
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
