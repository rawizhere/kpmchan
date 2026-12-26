# kpmchan

An anonymous imageboard. One Go binary, PostgreSQL and ffmpeg.

- Threads with pictures, video and audio, live updates, a catalog and archives. Reading, posting and reacting work without JavaScript.
- Long threads open on the newest replies. The number is a setting, and earlier replies load in place or by page.
- Reports, bans, file bans that can also catch similar pictures, board roles and a moderation log. Visitor addresses are stored only as keyed hashes, and [most of them expire](#what-is-stored-about-visitors).
- A two-way Telegram bridge: a chat and a board share posts, media and replies.
- [Rooms](#rooms) to watch YouTube together: a shared queue, a player in step for everybody and a chat. Off by default.
- An optional K-pop release calendar at `/releases/` with filters by artist, month and year. It copies dates, hours and covers from kpopofficial.com, and an admin picks the artists.
- Optional names with tripcodes. They depend on `SECRET`, so a new secret changes all tripcodes.
- Settings for posting, captcha, files, compression and Telegram change in the admin panel without a restart.

## Run

```sh
cp .env.example .env    # fill in SECRET and POSTGRES_PASSWORD
docker compose run --rm app boards
docker compose run --rm app admin yourname
docker compose up -d
```

The site opens at http://localhost:8080, the admin panel at `/staff`. `boards` creates a starting set of boards and can be skipped. The running site reads the board list at start, so restart it if you run `boards` later.

Compose publishes the port only on localhost. Put a reverse proxy with HTTPS in front, then set `BASE_URL` and `TRUSTED_PROXIES`. The proxy must allow request bodies up to 95 MB, the limit for one post, and must not buffer `/events/`.

## Back up

```sh
scripts/backup.sh /path/to/backups
scripts/restore-check.sh /path/to/backups/20261226T043000Z
```

`backup.sh` saves the database and the files of the running site into a new folder and prints its path. It keeps the last 14 folders, and `KEEP=30` changes that. Unchanged files are hard links, so a daily copy costs only the new files. A file deleted from the site stays in older copies until they are removed.

`restore-check.sh` restores the copy into a temporary PostgreSQL and checks that every file is present and undamaged. Run it from time to time, because a backup that was never restored may not work.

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
| Solved captcha | cookie | 12 hours |
| Ban | address or Telegram account | until it expires or is lifted |
| Room host | cookie | as long as the room |
| Video added to a room | address and cookie | up to 7 days |
| Room vote | address | until the video ends |
| Reaction | cookie or Telegram account | as long as the reaction |
| Chat nick | Telegram account | until `/nick -` |

A chat message waits in the queue with its sender as Telegram sent it. It leaves the queue once it is on the board. A message that failed ten times stays for 30 days so an admin can retry it.

Backups keep all of this until the copy itself is removed.

## Rooms

Visitors open rooms at `/rooms/`, add YouTube links and watch them at the same time. Nobody needs an account. The server keeps the time, so everybody sees the same moment of the video, and the queue goes round between the people who add videos.

1. Create a YouTube Data API v3 key in the Google Cloud console and put it into `YOUTUBE_API_KEY`. The site uses it to check the title, the length and whether the video may play on other sites.
2. Restart the site and turn rooms on in the admin panel, in the site settings.

The visitor who opened a room can pause, rewind and skip. A name with a password, `Name#password`, lets them do it from another browser too. Others vote to skip.

A room where nothing plays and nobody writes is deleted with its chat after 24 hours. The settings change that time, from 1 hour to 30 days. The shared room always stays. Rooms have no link to Telegram.

## Telegram

1. Create a bot with @BotFather, turn its privacy mode off with `/setprivacy`, and put the token into `TELEGRAM_BOT_TOKEN`.
2. Add the bot to a group as an admin that can delete messages. Without that right it cannot remove its copies older than 48 hours.
3. Open the board in the admin panel, get a code and send `/link@your_bot CODE` to the group.

**The shared thread.** Each linked chat has one pinned thread on the board. Pick an existing thread in the board settings, or let the bot create one. It never goes to the archive. When a moderator deletes it, the next chat message starts a new one. When a moderator locks it, visitors can only read it, and chat messages still arrive.

**Reactions.** Telegram allows one reaction per bot per message. The bot uses the most popular supported board emoji on the first linked message and clears it when the last eligible vote is removed. Telegram votes stay out of this choice. The skull emoji stays on the board. Turn off outgoing reactions in the site settings to keep receiving reactions from Telegram only.

**Link previews.** Telegram gets the first visible YouTube, Spotify or Imgur URL as the preview target. Admins can disable Telegram previews separately from web players. The board also supports X links. If the post also has uploads, the bot sends them after the text so Telegram can show the preview.

**Replies.** A reply in the chat becomes `>>123` on the board. A board post can answer several posts at once, and it still becomes one chat message. That message replies to the first answered post that the chat has and quotes the others above their answers, up to five in a row. Posts that the chat has not seen are quoted too. Quotes link to the chat message in supergroups and to the board otherwise. Numbers inside a sentence stay and become links. Telegram refuses links to `localhost`, so without a domain in `BASE_URL` quotes and numbers stay plain text.

**Names.** `/nick Name` signs the later posts of a chat member on the board, in every linked chat. `/nick Name#password` adds a tripcode and works only in a private chat with the bot, because a group would see the password. The same password gives the same tripcode on the site. `/nick -` removes the nick. Board posts carry their name and tripcode to the chat.

**What goes to the chat.** By default, posts from the shared thread and from threads opened in the chat. The board settings can limit this to answers to chat messages, or extend it to all threads.

**Other threads.** `/thread Subject` with text or media opens a separate thread. Replies to its messages go to that thread.

**Delivery.** Messages are saved in PostgreSQL before they are confirmed, in both directions, and are retried after failures. If the server dies between sending a post and recording it, the chat can get a second copy. Deleting a post on the board deletes its copy in the chat. Edits and deletions made in Telegram do not reach the board.

**Limits.** Telegram lets bots download files up to 20 MB and upload up to 50 MB. A file above the limit becomes a note on the board or a link in the chat. A local Bot API server in `TELEGRAM_API_URL` raises the download limit.

## Develop

You need Go 1.27, ffmpeg, golangci-lint and PostgreSQL 18 with pg_trgm. The migration enables the extension. On managed databases, ask the database owner to enable it if the app role lacks permission.

```sh
docker run -d --name chan-test-db -e POSTGRES_PASSWORD=test -p 127.0.0.1:5439:5432 postgres:18-alpine
export TEST_DATABASE_URL='postgres://postgres:test@127.0.0.1:5439/postgres?sslmode=disable'
make test lint
```

The browser tests use Node.js 24 and Chromium. Run them with the same test database.

```sh
(cd internal/web/browser && npm ci && npx playwright install chromium --only-shell)
make browser
```

`make run` needs `DATABASE_URL` in `.env`. The code layout and rules are in [AGENTS.md](AGENTS.md).

The heading font is a subset of [Handjet](https://github.com/rosettatype/Handjet) under the [SIL Open Font License](internal/web/static/handjet-license.txt).

## License

[AGPL-3.0](LICENSE)
