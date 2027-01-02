# pabochan

An anonymous imageboard. One Go binary, PostgreSQL and ffmpeg.

- Threads with pictures, video and audio, live updates, a catalog and archives. Reading, posting and reacting work without JavaScript.
- Long threads open on the newest replies. The number is a setting, and earlier replies load in place or by page.
- Reports, bans, file bans that can also catch similar pictures, board roles and a moderation log. Visitor addresses are stored only as keyed hashes, and [most of them expire](#what-is-stored-about-visitors).
- A two-way Telegram bridge: a chat and a board share posts, media and replies.
- [Rooms](#rooms) to watch YouTube together: a shared queue, a player in step for everybody and a chat. Off by default.
- An optional K-pop release calendar at `/releases/` with filters by artist, month and year. It copies dates, hours and covers from kpopofficial.com, and an admin picks the artists.
- [Kpopmaxxing](#kpopmaxxing), yearly K-pop awards: visitors fill in a ballot and get a poster, and the site shows the results as slides and tables. Off by default.
- Optional names with classic 4chan/2ch tripcodes (`#password`) and site-salted secure tripcodes (`##password`, backed by `SECRET`).
- A captcha without third parties. In the adaptive mode, on by default, only suspicious visitors get it, and everybody does during a distributed attack.
- Settings for posting, captcha, files, compression and Telegram change in the admin panel without a restart.

## Run

```sh
cp .env.example .env    # fill in SECRET and POSTGRES_PASSWORD
docker compose run --rm app admin yourname
docker compose up -d
```

The site opens at http://localhost:8080, the admin panel at `/staff`. A new site has no boards, create them at `/staff/boards`.

Compose publishes the port only on localhost. Put a reverse proxy with HTTPS in front, then set `BASE_URL` and `TRUSTED_PROXIES`. The proxy must allow request bodies up to 95 MB, the limit for one post, and must not buffer `/events/`.

For video uploads by URL, run `docker compose build --build-arg WITH_YTDLP=1 app` before starting the app and enable URL uploads in the admin panel. Repeat the build flag on upgrades. The default image omits yt-dlp and its runtime dependencies.

## Back up

```sh
scripts/backup.sh /path/to/backups
scripts/restore-check.sh /path/to/backups/20261226T043000Z
```

`backup.sh` saves the database and the files of the running site into a new folder and prints its path. It restores the dump into a temporary PostgreSQL 18 container before publishing a snapshot or rotating older ones. Allow disk space and time for a full restore. A failed check leaves earlier snapshots in place. It keeps the last 14 folders, and `KEEP=30` changes that. Unchanged files are hard links, so a daily copy costs only the new files. A file deleted from the site stays in older copies until they are removed.

`restore-check.sh` restores the copy into a temporary PostgreSQL and checks the SHA-256 of every original in the files table and verifies that each listed thumbnail exists and is nonempty. New snapshots include a thumbnail checksum list from the running site. The check uses `sha256sum` to detect changes since copying. Older snapshots only get the presence and size check for thumbnails. Stickers and calendar covers are outside this check. Run it from time to time, because a backup that was never restored may not work.

Copy the folder to another machine with a tool that keeps hard links, such as `rsync -aH`. Keep `.env` in a safe place too: bans, author keys and tripcodes depend on `SECRET`.

To restore, start an empty stack and load the copy into it:

```sh
docker compose up -d --wait db
docker compose exec -T db pg_restore -U chan -d chan --clean --if-exists < COPY/db.dump
tar -C COPY/data -cf - . | docker compose run --rm -T --entrypoint tar app -C /data -xf -
docker compose up -d
```

## What is stored about visitors

Addresses, cookies and Telegram accounts are stored only as hashes keyed with `SECRET`.

| Hash | Of | Kept |
| --- | --- | --- |
| Post author | address, cookie or Telegram account | 7 days |
| Reporter | address | 7 days, or until the report is handled |
| Posting pace | address or Telegram account | 1 day |
| Solved captcha | cookie | 24 hours by default (configurable up to 7 days) |
| Ban | address or Telegram account | until it expires or is lifted |
| Room host | cookie | as long as the room |
| Video added to a room | address and cookie | up to 7 days |
| Room vote | address | until the video ends |
| Reaction | cookie or Telegram account | as long as the reaction |
| Chat nick | Telegram account | until `/nick -` |
| Kpopmaxxing ballot | the random secret in its private link | as long as the ballot |

With the adaptive captcha on, the memory of the app also holds hashes of the address, its network (/24 or /48), the cookie and the text of recent posts, for 15 minutes at most. They are gone after a restart.

A chat message waits in the queue with its sender as Telegram sent it. It leaves the queue once it is on the board. A message that failed ten times stays for 30 days so an admin can retry it.

Backups keep all of this until the copy itself is removed.

## Kpopmaxxing

Turn the section on in the admin panel, under Kpopmaxxing. A season starts as a draft: copy an earlier one or build its nominations, open it for ballots, close it, then freeze and publish the results. Publishing shows the frozen results as they are; unfreeze a closed season to count it again. `SPOTIFY_CLIENT_ID` and `SPOTIFY_CLIENT_SECRET` turn on song matches, and `SPOTIFY_REFRESH_TOKEN` lets the site fill a playlist.

The 2026 season comes from the older standalone app. Export it there with `scripts/export-kpop-2026.py`, which explains how to run it, then import the folder. A second import adds only what is missing and counts the results again. Turn on the release calendar and let it finish a check before the first import, because the import joins the artists that the calendar already has. Restart a running site after an import, so that it reads the new catalog.

```sh
docker compose run --rm -v /path/to/export:/import:ro app kpop-import-2026 /import/season.json /import/files
```

## Rooms

Visitors open rooms at `/rooms/`, add YouTube links and watch them at the same time. Nobody needs an account. The server keeps the time, so everybody sees the same moment of the video, and the queue goes round between the people who add videos.

1. Create a YouTube Data API v3 key in the Google Cloud console and put it into `YOUTUBE_API_KEY`. The site uses it to check the title, the length and whether the video may play on other sites.
2. Restart the site and turn rooms on in the admin panel, in the site settings.

The visitor who opened a room can pause, rewind and skip. They can also change the room settings or archive the room. This works only from the browser that opened it. Others vote to skip.

An archived room stays in the list with its chat and videos until a moderator deletes it. Nobody can write there or add videos.

An open room where nothing plays and nobody writes moves to the archive after 7 days. The settings change that time, from 1 hour to 30 days. The shared room always stays. Staff can connect an open room to a Telegram forum topic.

## Telegram

1. Create a bot with @BotFather, turn its privacy mode off with `/setprivacy`, and put the token into `TELEGRAM_BOT_TOKEN`.
2. Add the bot to a group as an admin that can delete messages. Without that right it cannot remove its copies older than 48 hours.
3. Open the board in the admin panel, get a code and send `/link@your_bot CODE` to the group.

**The shared thread.** Each linked chat has one pinned thread on the board. Pick an existing thread in the board settings, or let the bot create one. It never goes to the archive. When a moderator deletes it, the next chat message starts a new one. When a moderator locks it, visitors can only read it, and chat messages still arrive.

**Forum topics.** Enable topics in the group and grant the bot permission to manage them. Use the existing General bridge or link the board from General. In the board’s Telegram settings, enable thread topics, room topics or both. Only one group can host rooms. Moderators can then select a topic in the opening post’s menu or the room header. The bot creates the topic and sends the opening post. Earlier replies stay on the site. Messages from unrelated topics stay in Telegram.

Turning off a topic closes it and keeps its history. Turning it back on reopens it. Locking, archiving or deleting the thread closes the topic. The board settings list linked topics and flag delivery failures. Pin topics manually in Telegram.

Enable “Now watching” to pin one message in the shared room’s topic. The bot edits it to show the current video, its length and the queue, and sends no message for each video. Pinning needs the right to pin messages. If someone deletes the message, the bot sends a new one at the next change.

**Reactions.** Telegram allows one reaction per bot per message. The bot uses the most popular supported board emoji on the first linked message and clears it when the last eligible vote is removed. Telegram votes stay out of this choice. The skull emoji stays on the board. Turn off outgoing reactions in the site settings to keep receiving reactions from Telegram only.

**Link previews.** Telegram gets the first visible YouTube, Spotify or Imgur URL as the preview target. Admins can disable Telegram previews separately from web players. The board also supports X links. If the post also has uploads, the bot sends them after the text so Telegram can show the preview.

**Replies.** A reply in the chat becomes `>>123` on the board. A board post can answer several posts at once, and it still becomes one chat message. That message replies to the first answered post that the chat has and quotes the others above their answers, up to five in a row. Posts that the chat has not seen are quoted too. Quotes link to the chat message in supergroups and to the board otherwise. Numbers inside a sentence stay and become links. Telegram refuses links to `localhost`, so without a domain in `BASE_URL` quotes and numbers stay plain text.

**Names.** `/nick Name` signs the later posts of a chat member on the board, in every linked chat. `/nick Name#password` (or `Name##password` for a site-salted secure tripcode) adds a tripcode and works only in a private chat with the bot, because a group would see the password. The same password gives the same tripcode on the site. `/nick -` removes the nick. Board posts carry their name and tripcode to the chat.

**What goes to the chat.** By default, posts from the shared thread and from threads opened in the chat. The board settings can limit this to answers to chat messages, or extend it to all threads.

**Other threads.** `/thread Subject` with text or media opens a separate thread. Replies to its messages go to that thread.

**Delivery.** Messages are saved in PostgreSQL before they are confirmed, in both directions, and are retried after failures. If the server dies between sending a post and recording it, the chat can get a second copy. Deleting a post on the board deletes its copy in the chat. Edits and deletions made in Telegram do not reach the board.

**Limits.** Telegram lets bots download files up to 20 MB and upload up to 50 MB. A file above the limit becomes a note on the board or a link in the chat. A local Bot API server in `TELEGRAM_API_URL` raises the download limit.

## Develop

You need Go 1.27, ffmpeg, golangci-lint and PostgreSQL 18 with pg_trgm. The migration enables the extension. On managed databases, ask the database owner to enable it if the app role lacks permission.

```sh
make dev ARGS="admin yourname"
make dev
```

The first command creates an admin and asks for a password, run it once. `make dev` starts PostgreSQL in Docker on port 5440 and serves the site at http://127.0.0.1:8080. It works without `.env`. All checkouts share this database and the files in `~/.cache/pabochan-dev`. A new database has no boards, create them at `/staff/boards`.

```sh
docker run -d --name chan-test-db -e POSTGRES_PASSWORD=test -p 127.0.0.1:5439:5432 postgres:18-alpine
export TEST_DATABASE_URL='postgres://postgres:test@127.0.0.1:5439/postgres?sslmode=disable'
make test lint
```

`make run` needs `DATABASE_URL` in `.env`. The code layout and rules are in [AGENTS.md](AGENTS.md).

The interface font is [Google Sans](https://github.com/googlefonts/googlesans) under the [SIL Open Font License](internal/web/static/google-sans-license.txt). The 2026 Wrapped uses Unbounded, Manrope and Playfair Display under the [same license](internal/web/static/kpopmaxxing/slides/seasons/2026/fonts/license.txt).

## License

[AGPL-3.0](LICENSE)
