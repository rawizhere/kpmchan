# kpmchan

A server-rendered imageboard. Go standard library HTTP, templ, pgx, plain CSS and native JavaScript modules.

## Commands

- `make generate` after any change in `*.templ`. Generated `*_templ.go` files are not committed.
- `make test` needs `TEST_DATABASE_URL` (README uses `5439`; check `docker ps` if your container uses another port). Each test creates its own database.
- `make browser` runs the Chromium tests. Run it after UI, CSS or JS changes. See README for the Playwright setup.
- `make lint` before every commit.

## Layout

- `internal/board`: types, limits, roles and settings. No I/O.
- `internal/store`: all SQL. Rules that need consistent data run in its transactions.
- `internal/posting`: the one path that creates posts, for the site and for Telegram.
- `internal/media`: file checks, metadata removal, thumbnails, compression.
- `internal/telegram`: the bot. Reads `telegram_inbox`, writes from `telegram_outbox`.
- `internal/rooms`: the clock of the video rooms and the YouTube Data API.
- `internal/releases`: copies the K-pop release calendar from its source on a schedule.
- `internal/live`: server-sent events.
- `internal/web`: handlers, `view` templates, `static` assets.
- `internal/web/static/*.js`: `app.js` (posts, forms, menus), `live.js` (live updates), `previews.js` (post previews), `viewer.js` (file viewer), `ui.js` (i18n, storage and dialog helpers), `players.js` (embeds), `pickers.js` (icons/stickers/uploads), `reactions.js` (reaction buttons), `rooms.js` (room player and queue).

## Rules

- Writes that change what a page shows must go through `Store.tx` or raise `Store.changes`. The page cache in `internal/web/cache.go` depends on it.
- The app runs as one instance: the page cache, live updates, captchas and rate limiters are in memory.
- Never edit a migration that has been deployed. Add a new one.
- Every new feature that an admin may want to turn off gets a field in `board.Settings` or `store.BridgeOptions`, with a safe default.
- Pages must work without JavaScript. The CSP forbids inline scripts and styles.
- Never log or store a raw visitor address, and never put the bot token into an error.
- Return `board.Invalid` for mistakes the visitor can fix. Its text is shown as is, in Russian.
- Interface text is in Russian. Code, comments and docs are in English. Comments take one line and explain why.
