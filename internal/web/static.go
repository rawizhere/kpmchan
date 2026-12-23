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

// All relative module imports share the entry point's version directory.
func scriptURL() string {
	names, err := fs.Glob(assets, "static/*.js")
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

func staticIcon(w http.ResponseWriter, r *http.Request) {
	serveStatic(w, r, "static/icons/"+r.PathValue("name"))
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
	_, _ = w.Write([]byte("User-agent: *\nDisallow: /posts/\nDisallow: /staff\nDisallow: /captcha/\nDisallow: /events/\nDisallow: /*?post=\n\nUser-agent: GPTBot\nUser-agent: ClaudeBot\nUser-agent: anthropic-ai\nUser-agent: CCBot\nUser-agent: Google-Extended\nUser-agent: Bytespider\nUser-agent: PerplexityBot\nUser-agent: Amazonbot\nDisallow: /\n"))
}
