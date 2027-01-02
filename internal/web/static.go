package web

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"net/http"
)

//go:embed static
var assets embed.FS

func assetURL(name string) string {
	data, err := assets.ReadFile("static/" + name)
	if err != nil {
		panic(err)
	}
	sum := sha256.Sum256(data)
	return "/static/" + name + "?v=" + hex.EncodeToString(sum[:6])
}

// hasKpopStory tells whether a season plays its own story. Other seasons use the shared slides.
func hasKpopStory(slug string) bool {
	for _, name := range []string{"story.js", "story.css"} {
		if _, err := fs.Stat(assets, "static/kpopmaxxing/slides/seasons/"+slug+"/"+name); err != nil {
			return false
		}
	}
	return true
}

// Relative imports, fonts and pictures share the entry point's version directory, so its hash covers every kpopmaxxing file.
func scriptURL() string {
	names, err := fs.Glob(assets, "static/*.js")
	if err != nil {
		panic(err)
	}
	err = fs.WalkDir(assets, "static/kpopmaxxing", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		names = append(names, path)
		return nil
	})
	if err != nil {
		panic(err)
	}
	h := sha256.New()
	for _, name := range names {
		data, err := assets.ReadFile(name)
		if err != nil {
			panic(err)
		}
		h.Write([]byte(name))
		h.Write(data)
	}
	return "/static/js/" + hex.EncodeToString(h.Sum(nil)[:6]) + "/app.js"
}

// static caches forever, because assetURL changes with the content.
func static(w http.ResponseWriter, r *http.Request) {
	serveStatic(w, r, "static/"+r.PathValue("name"))
}

func staticKpopmaxxing(w http.ResponseWriter, r *http.Request) {
	rel := r.PathValue("name")
	if !fs.ValidPath(rel) {
		http.NotFound(w, r)
		return
	}
	serveStatic(w, r, "static/kpopmaxxing/"+rel)
}

var iconETags = loadIconETags()

func loadIconETags() map[string]string {
	names, err := fs.Glob(assets, "static/icons/*")
	if err != nil {
		panic(err)
	}
	tags := make(map[string]string, len(names))
	for _, name := range names {
		data, err := assets.ReadFile(name)
		if err != nil {
			panic(err)
		}
		sum := sha256.Sum256(data)
		tags[name] = `"` + hex.EncodeToString(sum[:16]) + `"`
	}
	return tags
}

func staticIcon(w http.ResponseWriter, r *http.Request) {
	name := "static/icons/" + r.PathValue("name")
	etag, ok := iconETags[name]
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "public, max-age=86400")
	http.ServeFileFS(w, r, assets, name)
}

func serveStatic(w http.ResponseWriter, r *http.Request, name string) {
	if _, err := assets.Open(name); err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	http.ServeFileFS(w, r, assets, name)
}

func robots(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.Header().Set("CDN-Cache-Control", "public, max-age=3600")
	_, _ = w.Write([]byte("User-agent: *\nDisallow: /posts/\nDisallow: /staff\nDisallow: /captcha/\nDisallow: /events/\nDisallow: /media/yandex/\nDisallow: /*?post=\n\nUser-agent: GPTBot\nUser-agent: ClaudeBot\nUser-agent: anthropic-ai\nUser-agent: CCBot\nUser-agent: Google-Extended\nUser-agent: Bytespider\nUser-agent: PerplexityBot\nUser-agent: Amazonbot\nDisallow: /\n"))
}

func (s *Server) favicon(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "public, max-age=86400")
	http.Redirect(w, r, s.site.Icon, http.StatusMovedPermanently)
}
