# Kpopmaxxing -> Pabochan Integration: Primary-Source Technical Research

Reference baseline:
- `kpopmaxxing` `origin/main` `8977144` (2027-01-02)
- `pabochan` `main` `2e788e2` (2026-12-31, Go `1.27.5`, PostgreSQL, `pgx/v5`, `templ`)
- Issue: [rawizhere/pabochan#47](https://github.com/rawizhere/pabochan/issues/47)

Existing dependencies in `pabochan/go.mod` already cover almost every requirement without adding new packages:
- `net/http.CrossOriginProtection` (Go 1.25+ stdlib)
- `github.com/PuerkitoBio/goquery` (HTML parsing)
- `golang.org/x/text` (`cases.Fold()`, `unicode/norm`)
- `golang.org/x/time/rate` (token bucket rate limiting)
- `golang.org/x/sync/singleflight` (request deduplication)
- `golang.org/x/image` (WebP decoding)
- `golang.org/x/crypto`

---

## 1. PostgreSQL Storage, Multilingual Builder (`EN + RU + KO`), and Catalog Search

### Decision
- **Localized builder fields (`EN + RU + KO`) as `jsonb` maps:** Store `title jsonb NOT NULL` and `placeholder jsonb NOT NULL DEFAULT '{}'` (`{"en": "...", "ru": "...", "ko": "..."}`) on `kpop_seasons`, `kpop_categories`, and `kpop_nominations`, with a `CHECK (title ? 'en' AND length(btrim(title->>'en')) > 0)` constraint. Resolve locales in Go with `lang -> "en" -> first non-empty`.
- **Ballot editor state as `jsonb` without a GIN index:** Keep `kpop_ballots.state jsonb` (matching `theme`, `texts`, `slots`), indexed only by `(season_id, excluded, deleted_at)`. Never query inside `state` with SQL during normal requests; read active ballots in one scan when computing Wrapped, then freeze the result in `kpop_season_snapshots`.
- **Catalog search via in-memory Go index (not `pg_trgm`):** Load `kpop_artists`, `kpop_artist_aliases`, `kpop_idols`, `kpop_agencies`, and `kpop_mvs` into an immutable snapshot behind `atomic.Pointer[Catalog]`, refreshed on sync or Staff edits. Normalize all keys with `norm.NFC` + `cases.Fold()` + `squash()`.

### Rejected alternatives and counterexamples
- **Separate `*_en`, `*_ru`, `*_ko` columns:** Triples column count across 3 tables (9+ text columns per table) and requires schema migrations for every new locale or optional field.
- **PostgreSQL `pg_trgm` GIN index for K-pop autocomplete:**
  - *Counterexample:* `pg_trgm` splits strings into 3-character trigrams ([PostgreSQL `pg_trgm` docs](https://www.postgresql.org/docs/current/pgtrgm.html)). Short K-pop names like `"IU"`, `"V"`, `"CL"`, `"EXO"`, or 2-syllable Hangul names like `"아이"` produce poor or empty trigram matches, and `pg_trgm` cannot express `catalog.py`'s custom `squash()` / `variants()` / `groups_in()` substring rules.
  - Meanwhile, the full K-pop catalog (~1-5K artists, ~10K idols) fits in <5 MB of RAM, answering autocomplete in microseconds with zero DB roundtrips.
- **GIN index on `kpop_ballots.state`:** PostgreSQL JSONB GIN (`jsonb_ops`/`jsonb_path_ops`) slows down every 600 ms autosave write and cannot accelerate scalar `->>` lookups anyway ([PostgreSQL JSONB indexing docs](https://www.postgresql.org/docs/current/datatype-json.html#JSON-INDEXING)).

### Subtracted from `#47`
- Removed per-language columns (`title_en`/`title_ru`/`title_ko`, etc.) in favor of `jsonb` locale maps.
- Removed `kpop_spotify_cache` Postgres table: Pabochan runs as a single Go instance (`AGENTS.md`), so short-lived Spotify search caching belongs in a bounded in-memory TTL map, while durable track/artist metadata stays in `kpop_tracks` and `kpop_artists`.

### Concrete parameters
- Locale codes: `en` (required), `ru`, `ko`.
- Hangul normalization: `golang.org/x/text/unicode/norm.NFC.String(...)` before `cases.Fold().String(...)` so macOS NFD Hangul input matches NFC catalog entries.

---

## 2. Questionnaire Builder Schema Evolution and Locking

### Decision
- **State-gated mutability on `kpop_categories` and `kpop_nominations`:**
  - `draft`: full CRUD, reorder, delete, change `slug`, `answer_type`, `layout_kind`, `slots_count`, `weight`, `sentiment`.
  - `open` / `closed`: edits to localized strings (`en`/`ru`/`ko`), `weight`, `sentiment`, `position`, and `enabled` remain allowed; `slug` and `answer_type` are locked once any non-deleted ballot contains an answer for that nomination (`409 Conflict` with clear Staff error).
  - `published` / `archived`: schema is read-only; full `schema_json` and `wrapped_json` are frozen in `kpop_season_snapshots`.
- **Season cloning (`CloneSeason`):** Deep-copies `kpop_categories` and `kpop_nominations` in one transaction into a new `draft` season with `slides_config` defaults, resetting `published_at` and snapshot rows.

### Rejected alternatives and counterexamples
- **Mutable live schema after publish:**
  - *Counterexample:* Changing a nomination's `weight`, `sentiment`, or an artist's `parent_artist_id` in 2027 would retroactively rewrite 2026 winners and rankings. Storing both `schema_json` and `wrapped_json` in `kpop_season_snapshots` guarantees reproducible historical seasons.
- **Event-sourced / append-only schema versions for every typo fix:** Adds query complexity with no benefit when seasons are discrete annual events with one frozen snapshot at publish time.

### Concrete contracts
- Server validates `state` against the active season's schema on save, ignoring unknown nomination slugs only when migrating legacy data, never dropping saved answers silently when a nomination is toggled `enabled = false`.

---

## 3. Single-Instance Background Automation and External API Resilience

### Decision
Follow Pabochan's existing `internal/releases/releases.go` service pattern (`time.Ticker` + buffered `wake chan struct{}` + `atomic.Bool` running state + `kpop_sync_runs` status table in Postgres), with per-provider rate limiters (`golang.org/x/time/rate`) and circuit breakers:

- **Wikidata SPARQL (`https://query.wikidata.org/sparql`):**
  - Mandatory descriptive `User-Agent` per [Wikimedia User-Agent policy](https://meta.wikimedia.org/wiki/User-Agent_policy) (generic UAs are blocked).
  - Respect HTTP `429` + `Retry-After` ([Wikidata SPARQL API docs](https://www.wikidata.org/wiki/Wikidata:SPARQL_query_service/API)).
  - Split queries by entity type (girl groups, boy groups, soloists) and place `SERVICE wikibase:label` last to stay well under the 30-60s WDQS timeout ([Wikidata Query Optimization](https://www.wikidata.org/wiki/Wikidata:SPARQL_query_service/query_optimization)).
- **MusicBrainz REST API (`https://musicbrainz.org/ws/2/`):**
  - Strict `rate.NewLimiter(rate.Every(1100*time.Millisecond), 1)` (safety margin under the 1 req/sec hard cap in [MusicBrainz Rate Limiting docs](https://musicbrainz.org/doc/MusicBrainz_API/Rate_Limiting)).
  - Descriptive `User-Agent: pabochan/<ver> (<contact-url>)` and `Accept: application/json`; treat `503`/`403` as backoff signals.
- **Spotify Web API:**
  - Respect `429` + `Retry-After` and inspect JSON body for `"reason": "QUOTA_EXCEEDED"` ([Spotify Rate Limits docs](https://developer.spotify.com/documentation/web-api/concepts/rate-limits)). On `QUOTA_EXCEEDED`, trip a long circuit breaker and surface status in Staff instead of retrying.
  - Keep `/v1/search` `limit <= 10` (standard Personal-tier cap).
  - Account for 2025-2026 restrictions: no `audio-features`, `recommendations`, `artist/top-tracks`, or `preview_url`; dev app requires Spotify Premium; playlist updates only target a playlist owned by the authenticated account.
  - Query local `kpop_tracks` + `kpop_mvs` + `releases` first in ballot search so Spotify outages or quotas never break ballot editing.
- **Kworb / StreamClout (`plays.py` -> `internal/kpop/plays.go`) and Kastden / Kprofiles:**
  - Port HTTP fetching + HTML parsing to Go using `github.com/PuerkitoBio/goquery` (already in `go.mod`).
  - Wrap play count fetching behind a `PlaysProvider` interface with per-host circuit breaker, TTL (`kpop_song_plays`), and `manual_override` protection.

### Rejected alternatives and counterexamples
- **PostgreSQL `FOR UPDATE SKIP LOCKED` job queue or Redis/Asynq:**
  - *Counterexample:* Pabochan explicitly runs as a single instance (`AGENTS.md`). Adding a distributed queue or broker adds operational surface and failure modes with zero benefit.
- **Last.fm API for play counts:** Now requires a paid Pro subscription for developer API keys; ListenBrainz is free/open but only tracks ListenBrainz users, not global Spotify streams.

### Subtracted from `#47`
- No external job queue library, no separate cron container, no Python sidecar. All jobs run inside one `kpop.Service` goroutine set with graceful `ctx.Done()` shutdown.

---

## 4. Media, Posters, and `internal/media`

### Decision
- **Slot photos & covers:** Reuse Pabochan's `internal/media` pipeline (`sniff.go`, `strip.go`, `image.go`) for MIME sniffing (JPEG/PNG/GIF/WebP), EXIF/metadata removal, dimension limits, and thumbnail generation. Store files on disk under Pabochan's media directory with metadata rows in `kpop_ballot_images`.
- **Gallery posters (`build_posters.py` replacement):**
  - Client `poster.js` renders 4096px WebP via `canvas.toBlob('image/webp', 0.9)` and uploads to `PUT /kpopmaxxing/{season}/edit/{public_id}/poster`.
  - Server validates WebP magic bytes + `golang.org/x/image/webp.DecodeConfig` (already in `go.mod`) to enforce exact max dimensions (`<= 4096x6144`) and size cap (`<= 5 MB`) without trusting client headers.
  - Staff includes a "Render missing posters" action that runs `galleryPoster` in the admin's browser for ballots lacking a WebP (e.g. no-JS submissions).

### Rejected alternatives and counterexamples
- **Headless Chromium in the Pabochan Docker image:** Adds ~400 MB image bloat, zombie process risk, and 150-400 MB RAM spikes per render.
- **Rewriting `poster.js` in `govips`/`libvips`:** Pulls CGO and `libvips-dev` into a pure-Go/ffmpeg build and creates permanent layout/font drift against the browser editor.
- **`github.com/tdewolff/canvas` in Phase 1:** Pure Go (0 CGO) and capable of WebP export, but unneeded while `poster.js` runs in the browser. Keep it out of `go.mod` unless server-side OG/no-JS posters become a concrete requirement later.

### Subtracted from `#47`
- Zero new image libraries in `go.mod` (reuse `internal/media` + `golang.org/x/image/webp`).

---

## 5. Security, Privacy, CSP, and No-JS Progressive Enhancement

### Decision
- **Split identifier + secret verifier (`public_id` + `edit_secret`):**
  - Per [OWASP Session Management Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/Session_Management_Cheat_Sheet.html), generate a 256-bit `crypto/rand` `edit_secret`, store `SHA-256(edit_secret)` in `kpop_ballots.edit_secret_hash`, and verify with `crypto/subtle.ConstantTimeCompare`. (Do **not** use bcrypt/argon2 for high-entropy bearer tokens — slow KDFs are for low-entropy passwords and add unnecessary CPU load on every 600 ms autosave.)
  - **Preventing URL secret leakage:** On `GET /kpopmaxxing/{season}/edit/s/{secret}`, validate the secret, set an `HttpOnly; Secure; SameSite=Lax; Path=/kpopmaxxing/{season}/edit/{public_id}` session cookie, send `Referrer-Policy: no-referrer` and `Cache-Control: private, no-store`, and `303 See Other` redirect to `/kpopmaxxing/{season}/edit/{public_id}`. Keep the bookmarkable secret link working for returning users (and show a one-time "Copy edit link" button), while all subsequent editor requests, logs, and browser history use `public_id` + cookie.
- **CSRF:** Reuse Pabochan's existing `http.NewCrossOriginProtection()` (`internal/web/server.go:114`, Go 1.25+ stdlib Fetch Metadata `Sec-Fetch-Site` + `Origin` vs `Host` check per [Go `net/http.CrossOriginProtection` docs](https://pkg.go.dev/net/http#CrossOriginProtection)). Works identically for Staff forms and anonymous ballot `POST`/`PUT`/`DELETE` endpoints without per-form CSRF tokens.
- **Strict CSP (`style-src 'self'; script-src 'self'`):**
  - Audit of `kpopmaxxing` `web/*.js` found 68 style mutations (`wrapped.js`: 29, `editor.js`: 26, `wrapped-reveals.js`: 6, `wrapped-issue.js`: 4, `wrapped-details.js`: 2, `player.js`: 1), mostly `el.style.setProperty('--var', value)`.
  - Per [W3C CSP3 `style-src`](https://www.w3.org/TR/CSP3/#directive-style-src) and [MDN CSP `style-src`](https://developer.mozilla.org/en-US/docs/Web/HTTP/Reference/Headers/Content-Security-Policy/style-src), inline `<style>` tags, `style="..."` HTML attributes, and `element.style.cssText` are **blocked** without `'unsafe-inline'`, while direct CSSOM property writes (`element.style.prop = val`, `element.style.setProperty(...)`) are permitted in modern browsers.
  - Action: strip all `<style>` blocks from HTML into external `.css` files, forbid `style="..."` in templ/JS string templates and `.cssText`, and self-host `Unbounded` and `Manrope` fonts under `/static/kpopmaxxing/fonts/` (also satisfies `font-src 'self'`).
- **No-JS fallback:**
  - `/kpopmaxxing/{season}/edit/{public_id}` renders a standard server-side `<form method="POST">` with inputs for every category/nomination (`en`/`ru`/`ko` labels) and `<input type="file">` for slot images; JS progressively upgrades it to the Canvas poster editor.
  - `/kpopmaxxing/{season}/gallery/` and `/kpopmaxxing/{season}/details/` render full HTML tables and poster `<img>` tags on the server.

### Unverified item (requires 15-minute local spike)
- **Cross-browser CSSOM `setProperty('--custom-prop', val)` under strict `style-src 'self'`:** While Chromium and Firefox allow `el.style.setProperty('--x', v)` without `'unsafe-inline'`, Safari WebKit has historically had edge-case differences with CSSOM custom properties.
  - *Spike:* Serve a minimal test page with Pabochan's exact `contentPolicy` header calling `el.style.setProperty('--bg', '#111')` and verify zero CSP violation reports in Chromium, Firefox, and WebKit before porting `wrapped.js`.

---

## 6. Cache Invalidation and HTTP Caching

### Decision
- **`Store.pagesTx` isolation:**
  - Private writes (`SaveBallot`, `PutBallotImage`, `SavePoster`, `UpsertCatalogSync`, `SavePlayCounts`, `SaveSongMatches`) use plain `s.runTx(...)`, never `pagesTx`, and are documented in `internal/store/rules_test.go` (matching `Expire` and `CleanMedia`).
  - Publicly visible writes (`SaveKpopSettings`, `SetSeasonStatus`, `PublishSeason`, `SaveSeasonSchema` when visible) use `s.pagesTx` with `tx.lists()` and are added to `kinds` in `internal/store/cache_random_test.go`.
- **Wrapped computation deduplication:** Wrap live (pre-publish Staff preview) Wrapped calculation in `golang.org/x/sync/singleflight` (already used in `internal/web/cache.go:10`) keyed by `(season_id, ballot_revision)`. After publication, serve directly from `kpop_season_snapshots.wrapped_json` with zero recomputation.
- **HTTP caching headers (matching `internal/web/media_delivery_test.go`):**
  - Frozen `kpop_season_snapshots` JSON & immutable poster files (`poster_{public_id}_v{version}.webp`): `Cache-Control: public, max-age=31536000, immutable` + strong `ETag`.
  - Mutable editor / Staff preview endpoints: `Cache-Control: private, no-store`.
  - Gallery / details HTML before archive: `Cache-Control: private, no-cache` + weak `ETag` (`W/"..."`).

### Rejected alternatives and counterexamples
- **Routing ballot autosaves through `Store.pagesTx`:**
  - *Counterexample:* 20 users editing ballots simultaneously trigger ~30 saves/sec, constantly bumping `Store.changes` and thrashing the entire imageboard HTML fragment cache (`internal/web/cache.go`).

---

## 7. Exact Go vs Python Scoring Parity (`wrapped.py` `8977144`)

### Decision
- **Rounding:** Use `math.RoundToEven` in Go wherever `wrapped.py` uses Python's built-in `round()` (both implement IEEE 754 round-half-to-even).
- **Case folding:** Use `golang.org/x/text/cases.Fold().String(s)` (already in `go.mod`) wherever `wrapped.py` uses `.casefold()` for sort keys, and `strings.EqualFold` for equality checks.
- **Integer division:** `place_points(place, n)` = `100 - (70 * place) / max(n-1, 1)` (identical to Python `//` for non-negative integers `place >= 0`, `n >= 1`).
- **Verification harness:**
  1. Golden parity test (`TestWrappedParity`): run Python `kpopmaxxing` `8977144` once to capture reference JSON for `testdata.forms()`, edge-case fixtures (ties, Cyrillic/Hangul/Latin casefold, `#94` solo/subunit attribution, album track expansion, `DISLIKED`, `min_fill`, 10-answer `pop` cutoff), and an anonymized 2026 dump; assert deep equality in Go with 0 diffs.
  2. Go native fuzzing (`func FuzzScoringInvariants(f *testing.F)`): fuzz random ballot sets to verify invariants (non-negative scores, deterministic ordering, no panics on malformed UTF-8/empty strings, `votes == len(voters)`, `min_fill` monotonic filtering).

### Rejected alternatives and counterexamples
- **`math.Round` + `strings.ToLower`:**
  - *Counterexample:* `round(25 * 50 / 100)` (`12.5`) gives `12` in Python (`RoundToEven`) vs `13` in Go `math.Round`, silently shifting artist rankings and ties. `strings.ToLower("Straße")` != `"strasse"`, whereas `cases.Fold()` matches Python `casefold()`.

---

## 8. Idempotent Migration of Season 2026 and Legacy Redirects

### Decision
- **One-time idempotent Go importer (`internal/kpopmaxxing/migrate2026.go`):**
  - Reads exported JSON (or SQLite dump) from 2026 `forms.db`, `cache.db`, `assets/*.json`, `data/posters/`, `data/tracks/`, `data/outfits.json`, `data/events.json`, `data/slides.json`, `data/music.json`.
  - Uses deterministic `ON CONFLICT DO NOTHING` / upsert keys (`legacy_id`, `slug`, `song_key`) so the import can be re-run safely.
  - Generates fresh `public_id` + `edit_secret_hash` per ballot while keeping `legacy_id` for read-only redirects.
  - Immediately runs `TestWrappedParity` against the imported 2026 season and freezes `kpop_season_snapshots` in `archived` or `published` state.
- **Safe legacy redirects:**
  - `/forms` -> `301 /kpopmaxxing/2026/gallery/`
  - `/wrapped` -> `301 /kpopmaxxing/2026/wrapped/`
  - `/wrapped/details` -> `301 /kpopmaxxing/2026/details/`
  - `/f/{legacy_id}` -> `301 /kpopmaxxing/2026/gallery/#ballot-{public_id}` (read-only view, never grants edit access because 2026 IDs were already made public per `DATA/ids-public`).

### Rejected alternatives and counterexamples
- **Reusing 2026 `form.id` as `edit_secret`:**
  - *Counterexample:* `kpopmaxxing/settings.py` explicitly notes `IDS_PUBLIC`: 2026 form IDs were already exposed in the public gallery. Treating them as edit secrets after migration would let anyone modify 2026 ballots.

---

## Summary of Subtractions & New Dependencies

| Item | Status | Reason |
|---|---|---|
| Separate `*_en`/`*_ru`/`*_ko` DB columns | **Removed** | Replaced with `jsonb` locale maps (`en`/`ru`/`ko` + future locales, 0 migrations) |
| `kpop_spotify_cache` Postgres table | **Removed** | Single Go instance -> bounded in-memory TTL cache |
| `pg_trgm` GIN index on catalog | **Removed** | <5 MB catalog fits in `atomic.Pointer` RAM index; handles 2-char & Hangul queries |
| JSONB GIN index on `kpop_ballots.state` | **Removed** | Hurts 600 ms autosave throughput; never queried via `@>` |
| Headless Chromium / `build_posters.py` | **Removed** | Client `poster.js` WebP upload + Staff in-browser batch fallback |
| `tdewolff/canvas` / `govips` | **Deferred / Removed** | Not needed for Phase 1; 0 new Go deps added |
| External job queue / Python runtime / SQLite | **Removed** | Single-instance `kpop.Service` + PostgreSQL |
| New Go modules needed in `go.mod` | **0** | `goquery`, `x/text`, `x/time`, `x/sync`, `x/image`, `CrossOriginProtection` are already present |
