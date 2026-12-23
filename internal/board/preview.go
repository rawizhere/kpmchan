package board

import (
	"net/url"
	"regexp"
	"strings"
)

const (
	spotifyCode = `[a-zA-Z0-9]{22}`
	imgurCode   = `[a-zA-Z0-9]{5,12}`
	statusCode  = `[1-9]\d{0,19}`
)

var (
	spotifyID   = regexp.MustCompile("^" + spotifyCode + "$")
	imgurID     = regexp.MustCompile("^" + imgurCode + "$")
	statusID    = regexp.MustCompile("^" + statusCode + "$")
	youtubeID   = regexp.MustCompile(`^[a-zA-Z0-9_-]{11}$`)
	youtubePath = regexp.MustCompile(`^/(?:shorts|embed|live)/([^/]+)/?$`)
	spotifyPath = regexp.MustCompile(`^/(?:intl-[a-z-]+/)?(?:embed/)?(track|album|playlist)/(` + spotifyCode + `)/?$`)
	imgurPath   = regexp.MustCompile(`^/(` + imgurCode + `)(?:\.(?:jpg|jpeg|png|gif|gifv|mp4))?/?$`)
	xHost       = regexp.MustCompile(`^(?:(?:www|mobile|m|g|d|c)\.)?(?:x|twitter|fxtwitter|fixupx|vxtwitter|fixvx|twittpr)\.com$`)
	xPath       = regexp.MustCompile(`^/(?:[A-Za-z0-9_]{1,15}|i/web)/status/(` + statusCode + `)/?$`)
)

// Preview separates local player IDs from links Telegram can expand itself.
type Preview struct {
	Kind, ID string
	Telegram bool
}

func ValidPlayerID(kind, id string) bool {
	switch kind {
	case "x":
		return statusID.MatchString(id)
	case "imgur":
		return imgurID.MatchString(id)
	case "youtube":
		return youtubeID.MatchString(id)
	case "track", "album", "playlist":
		return spotifyID.MatchString(id)
	}
	return false
}

func MediaPreview(raw string) Preview {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Port() != "" || (u.Scheme != "https" && u.Scheme != "http") {
		return Preview{}
	}
	host := strings.ToLower(u.Hostname())
	path := u.EscapedPath()
	switch host {
	case "spotify.link", "spotify.app.link", "spoti.fi":
		return Preview{Telegram: true}
	case "open.spotify.com":
		if m := spotifyPath.FindStringSubmatch(path); m != nil {
			return Preview{m[1], m[2], true}
		}
	case "imgur.com", "www.imgur.com", "m.imgur.com", "i.imgur.com":
		if m := imgurPath.FindStringSubmatch(path); m != nil {
			return Preview{"imgur", m[1], true}
		}
	case "youtube.com", "www.youtube.com", "m.youtube.com", "music.youtube.com", "www.youtube-nocookie.com", "youtu.be":
		var id string
		if host == "youtu.be" {
			id = strings.TrimSuffix(strings.TrimPrefix(path, "/"), "/")
		} else if path == "/watch" {
			id = u.Query().Get("v")
		} else if m := youtubePath.FindStringSubmatch(path); m != nil {
			id = m[1]
		}
		if youtubeID.MatchString(id) {
			return Preview{"youtube", id, true}
		}
	default:
		if xHost.MatchString(host) {
			if m := xPath.FindStringSubmatch(path); m != nil {
				return Preview{"x", m[1], false}
			}
		}
	}
	return Preview{}
}
