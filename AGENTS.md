# pabochan

A server-rendered imageboard. Go standard library HTTP, templ, pgx, plain CSS and native JavaScript modules.

## Commands

- `make generate` after any change in `*.templ`. Generated `*_templ.go` files are not committed.
- `make test` needs `TEST_DATABASE_URL` (README uses `5439`; check `docker ps` if your container uses another port). Each test creates its own database. `TestSlidePresetContract` also needs `node`.
- `make lint` before every commit.

## Layout

- `internal/board`: types, limits, roles and settings. No I/O.
- `internal/store`: all SQL. Rules that need consistent data run in its transactions.
- `internal/posting`: the one path that creates posts, for the site and for Telegram.
- `internal/media`: file checks, metadata removal, thumbnails, compression.
- `internal/telegram`: the bot. Reads `telegram_inbox`, writes from `telegram_outbox`.
- `internal/rooms`: the clock and commands of the video rooms, and the YouTube Data API.
- `internal/releases`: copies the K-pop release calendar from its source on a schedule.
- `internal/kpop`: K-pop catalog, search indexes, and background enrichment sync.
- `internal/kpopmaxxing`: award season schemas, ballots, scoring, layout, Wrapped deck, and snapshots.
- `internal/awards`: joins the store, the catalog and the scoring: season edits, song matches, results and the 2026 import.
- `internal/live`: server-sent events.
- `internal/web`: handlers, `view` templates, `static` assets.
- `internal/web/static/kpopmaxxing/*`: ballot editor, poster renderer, Wrapped player, details filter, and schema builder.
- `internal/web/static/*.js`: `app.js` (posts, forms, menus), `navigation.js` (page changes while a room stays open), `live.js` (live updates), `previews.js` (post previews), `viewer.js` (file viewer), `lens.js` (picture upload to Google Lens), `ui.js` (i18n, storage, dialog and server HTML helpers), `players.js` (embeds), `pickers.js` (icons/stickers/uploads), `reactions.js` (reaction buttons), `rooms.js` (room panel and queue), `roomplayer.js` (the YouTube frame of a room), `roomwindow.js` (a room over the page), `composer.js` (reply window and phone bar), `captcha.js` (the captcha box: show, hide, renew, sound), `menu.js` (popover menus), `movable.js` (dragging a dialog).

## Rules

- Writes that change what a page shows must go through `Store.pagesTx` and name the pages on its `pageTx`: `threads(ids...)` for every changed thread, linked threads too (no ids: nothing changed), `lists()` when only the pages outside threads changed, `board(slug)` for every thread of a board. `everyPage()` drops every page: use it only when the pages cannot be named, and add the reason to `rules_test.go`. A write that names nothing drops every page too. Helpers that take a `*pageTx` name their own pages. A new kind of write also goes into `kinds` in `cache_random_test.go`. Never raise `Store.changes` directly, call `Store.invalidate`. The page cache in `internal/web/cache.go` depends on it.
- Rules about a new post go into `posting.Check`, so the site and Telegram share them. Writes to an open room go through the commands of `rooms.Service`, which update every viewer.
- The app runs as one instance: the page cache, live updates, captchas and rate limiters are in memory.
- Never edit a migration that has been deployed. Add a new one.
- Every new feature that an admin may want to turn off gets a field in `board.Settings` or `store.BridgeOptions`, with a safe default. A `board.Settings` field needs an input named like its JSON key, and a number needs a line in `settingRanges`.
- Pages must work without JavaScript. The CSP forbids inline scripts and styles.
- Never log or store a raw visitor address, and never put the bot token into an error.
- Return `board.Invalid` for mistakes the visitor can fix. Its text is shown as is, or translated via `ruStrings` / `koStrings`.
- The project is in English: code, comments, docs and new interface text, in Telegram too. Russian (`ruStrings`) and Korean (`koStrings`) are optional translations of the pages visitors see: wrap their text in `tr` or `Translate` and add both translations. The staff panel and Telegram are only in English.
- Labels use plain text or `[brackets]`, not emoji.
- Comments take one line and explain why.
