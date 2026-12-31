package store

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/rawizhere/pabochan/internal/board"
	"github.com/rawizhere/pabochan/internal/markup"
)

const (
	linkedToChat  = `EXISTS (SELECT FROM telegram_bridges WHERE thread_id = t.id AND chat_id IS NOT NULL)`
	threadColumns = `t.id, t.board, %s AS subject, t.sticky, t.locked, t.archived_at, t.post_count, t.file_count, t.bumped_at, ` +
		linkedToChat + ` AS chat,
    EXISTS(SELECT FROM telegram_topics x WHERE x.thread_id=t.id AND x.enabled AND NOT x.broken) AS topic,
    EXISTS(SELECT FROM telegram_bridges b WHERE ` + topicHost + `) AS can_topic`
	postColumns = `p.id, p.thread_id, t.board, %s AS body, p.rolls, p.sage, p.by_op, p.capcode, %s AS author, p.tripcode, p.icon, p.sticker_id, p.source, p.created_at`

	liveThreads = ` FROM threads t JOIN boards b ON b.slug = t.board
		WHERE t.archived_at IS NULL AND (t.board = $1 OR ($1 = 'all' AND NOT b.staff_only AND b.slug <> '` + board.RoomsSlug + `'))`

	// On the merged page a thread pinned on its own board gets no special place.
	threadOrder = ` ORDER BY ($1 <> 'all' AND t.sticky) DESC, t.bumped_at DESC, t.id DESC`
)

// Apply the same visibility rule to old posts, new posts and search matches.
func (s *Store) visibleText(column string) string {
	if s.Settings().MaskMentions {
		return fmt.Sprintf(`CASE WHEN strpos(%[1]s, '@') > 0 THEN mask_mentions(%[1]s) ELSE %[1]s END`, column)
	}
	return column
}

func (s *Store) threadFields() string { return fmt.Sprintf(threadColumns, s.visibleText("t.subject")) }

func (s *Store) postFields() string {
	return fmt.Sprintf(postColumns, s.visibleText("p.body"), s.visibleText("p.author"))
}

// Page is one page of threads with their latest replies.
type Page struct {
	Threads []board.Thread
	Number  int
	Total   int
}

// BoardPage accepts board.All for the merged page. Pages start at 1.
func (s *Store) BoardPage(ctx context.Context, slug string, number int) (Page, error) {
	total, err := value[int](ctx, s.pool, `SELECT count(*)`+liveThreads, slug)
	if err != nil {
		return Page{}, err
	}
	page := Page{Number: number, Total: max(1, (total+board.ThreadsPerPage-1)/board.ThreadsPerPage)}
	if number < 1 || number > page.Total {
		return Page{}, board.ErrNotFound
	}
	page.Threads, err = list[board.Thread](ctx, s.pool, `SELECT `+s.threadFields()+liveThreads+threadOrder+` LIMIT $2 OFFSET $3`,
		slug, board.ThreadsPerPage, (number-1)*board.ThreadsPerPage)
	if err != nil {
		return Page{}, err
	}
	return page, s.fillThreads(ctx, page.Threads, board.PreviewReplies)
}

func (s *Store) Catalog(ctx context.Context, slug string, limit int) ([]board.Card, error) {
	cards, err := list[board.Card](ctx, s.pool, `WITH picked AS (
		SELECT t.*`+liveThreads+threadOrder+` LIMIT $2
	) SELECT `+s.threadFields()+`, `+s.visibleText("p.body")+` AS body
	FROM picked t JOIN posts p ON p.id = t.id`+threadOrder, slug, limit)
	if err != nil || len(cards) == 0 {
		return cards, err
	}
	ids := make([]int64, len(cards))
	index := make(map[int64]*board.Card, len(cards))
	for i := range cards {
		ids[i] = cards[i].ID
		index[ids[i]] = &cards[i]
	}
	covers, err := list[struct {
		PostID int64
		board.File
	}](ctx, s.pool, `SELECT DISTINCT ON (pf.post_id) pf.post_id, `+fileColumns+`, pf.name, pf.spoiler
		FROM post_files pf JOIN files f ON f.id = pf.file_id
		WHERE pf.post_id = ANY($1) ORDER BY pf.post_id, pf.position`, ids)
	if err != nil {
		return nil, err
	}
	for i := range covers {
		index[covers[i].PostID].Cover = &covers[i].File
	}
	return cards, nil
}

// openingAnd selects the opening post of each listed thread and the replies that the clause picks.
func (s *Store) openingAnd(clause string) string {
	return `SELECT ` + s.postFields() + ` FROM threads t CROSS JOIN LATERAL (
			(SELECT * FROM posts WHERE id = t.id)
			UNION ALL
			(SELECT * FROM posts WHERE thread_id = t.id AND id <> t.id ` + clause + `)
		) p WHERE t.id = ANY($1) ORDER BY p.id`
}

// fillThreads loads the opening post and the last replies of each thread.
func (s *Store) fillThreads(ctx context.Context, threads []board.Thread, replies int) error {
	if len(threads) == 0 {
		return nil
	}
	ids := make([]int64, len(threads))
	index := make(map[int64]int, len(threads))
	for i, t := range threads {
		ids[i] = t.ID
		index[t.ID] = i
	}
	posts, err := list[board.Post](ctx, s.pool, s.openingAnd(`ORDER BY id DESC LIMIT $2`), ids, replies)
	if err != nil {
		return err
	}
	if err := s.fillPosts(ctx, posts); err != nil {
		return err
	}
	for _, p := range posts {
		t := &threads[index[p.ThreadID]]
		t.Posts = append(t.Posts, p)
	}
	return nil
}

// ThreadInfo returns a thread without its posts.
func (s *Store) ThreadInfo(ctx context.Context, id int64) (board.Thread, error) {
	return one[board.Thread](ctx, s.pool, `SELECT `+s.threadFields()+` FROM threads t WHERE t.id = $1`, id)
}

// ThreadPage returns the OP and one reply page (page 0 holds newest replies; older pages count from oldest).
func (s *Store) ThreadPage(ctx context.Context, id int64, number, size int) (board.Thread, error) {
	t, err := s.ThreadInfo(ctx, id)
	if err != nil {
		return t, err
	}
	if number < 0 || number > t.Pages(size) {
		return t, board.ErrNotFound
	}
	clause := "ORDER BY id DESC LIMIT $2"
	args := []any{[]int64{id}, size}
	if number > 0 {
		clause = "ORDER BY id LIMIT $2 OFFSET $3"
		args = append(args, (number-1)*size)
	}
	rows, err := s.pool.Query(ctx, s.openingAnd(clause), args...)
	if err != nil {
		return t, err
	}
	posts := make([]board.Post, 0, min(t.PostCount, size+1))
	t.Posts, err = pgx.AppendRows(posts, rows, pgx.RowToStructByName[board.Post])
	if err != nil {
		return t, err
	}
	return t, s.fillPosts(ctx, t.Posts)
}

// PageOf returns the page of ThreadPage that shows the post.
func (s *Store) PageOf(ctx context.Context, threadID, postID int64, size int) (int, error) {
	place, err := one[struct {
		Before, After int
		Found         bool
	}](ctx, s.pool, `SELECT count(*) FILTER (WHERE id < $2 AND id <> $1) AS before, count(*) FILTER (WHERE id > $2) AS after,
		coalesce(bool_or(id = $2), false) AS found FROM posts WHERE thread_id = $1`, threadID, postID)
	switch {
	case err != nil:
		return 0, err
	case !place.Found:
		return 0, board.ErrNotFound
	case postID == threadID || place.After < size:
		return 0, nil
	}
	return place.Before/size + 1, nil
}

// PostsAfter returns the next posts of a thread with a number above after.
func (s *Store) PostsAfter(ctx context.Context, threadID, after int64, limit int) ([]board.Post, error) {
	posts, err := list[board.Post](ctx, s.pool, `SELECT `+s.postFields()+` FROM posts p JOIN threads t ON t.id = p.thread_id
		WHERE p.thread_id = $1 AND p.id > $2 ORDER BY p.id LIMIT $3`, threadID, after, limit)
	if err != nil {
		return nil, err
	}
	return posts, s.fillPosts(ctx, posts)
}

func (s *Store) PostLink(ctx context.Context, id int64) (board.Link, error) {
	return one[board.Link](ctx, s.pool, `SELECT p.id AS post_id, p.thread_id, t.board
		FROM posts p JOIN threads t ON t.id = p.thread_id WHERE p.id = $1`, id)
}

func (s *Store) Post(ctx context.Context, id int64) (board.Post, error) {
	p, err := one[board.Post](ctx, s.pool, `SELECT `+s.postFields()+` FROM posts p JOIN threads t ON t.id = p.thread_id
		WHERE p.id = $1`, id)
	if err != nil {
		return p, err
	}
	posts := []board.Post{p}
	err = s.fillPosts(ctx, posts)
	return posts[0], err
}

// fillPosts loads related rows in batches.
func (s *Store) fillPosts(ctx context.Context, posts []board.Post) error {
	if len(posts) == 0 {
		return nil
	}
	ids := make([]int64, len(posts))
	index := make(map[int64]*board.Post, len(posts))
	for i := range posts {
		ids[i] = posts[i].ID
		index[ids[i]] = &posts[i]
	}

	if err := s.fillReactionsAndPolls(ctx, ids, index); err != nil {
		return err
	}
	files, err := list[struct {
		PostID int64
		board.File
	}](ctx, s.pool, `SELECT pf.post_id, `+fileColumns+`, pf.name, pf.spoiler
		FROM post_files pf JOIN files f ON f.id = pf.file_id WHERE pf.post_id = ANY($1) ORDER BY pf.post_id, pf.position`, ids)
	if err != nil {
		return err
	}
	for _, f := range files {
		p := index[f.PostID]
		p.Files = append(p.Files, f.File)
	}

	return s.fillLinks(ctx, ids, index)
}

func (s *Store) fillLinks(ctx context.Context, ids []int64, posts map[int64]*board.Post) error {
	rows, err := s.pool.Query(ctx, `
		WITH links AS (
			SELECT source AS owner, target AS other, false AS reply FROM post_links WHERE source = ANY($1)
			UNION ALL
			SELECT target, source, true FROM post_links WHERE target = ANY($1)
		)
		SELECT l.owner, l.reply, p.id, p.thread_id, t.board, b.staff_only
		FROM links l JOIN posts p ON p.id = l.other
		JOIN threads t ON t.id = p.thread_id JOIN boards b ON b.slug = t.board
		ORDER BY p.id`, pgx.QueryExecModeExec, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	var owner int64
	var reply, staffOnly bool
	var link board.Link
	for rows.Next() {
		if err := rows.Scan(&owner, &reply, &link.PostID, &link.ThreadID, &link.Board, &staffOnly); err != nil {
			return err
		}
		post := posts[owner]
		if staffOnly && post.Board != link.Board {
			continue
		}
		if reply {
			post.Replies = append(post.Replies, link)
			continue
		}
		if post.Links == nil {
			post.Links = make(map[int64]board.Link)
		}
		post.Links[link.PostID] = link
	}
	return rows.Err()
}

var escapeLike = strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`)

// Search limits each index scan separately so a popular title cannot crowd out replies.
func (s *Store) Search(ctx context.Context, slug string, threadID, before int64, query string) ([]board.SearchHit, error) {
	body, subject := s.visibleText("p.body"), s.visibleText("t.subject")
	match := func(raw, visible string) string {
		filter := "lower(" + visible + ") LIKE lower($4)"
		// Masking can introduce stars. Other matches must also exist in the indexed source.
		if raw != visible && !strings.Contains(query, "*") {
			filter = "lower(" + raw + ") LIKE lower($4) AND (strpos(" + raw + ", '@')=0 OR " + filter + ")"
		}
		return filter
	}
	const scope = ` JOIN boards b ON b.slug=t.board
 WHERE (($1='all' AND NOT b.staff_only AND b.slug<>'` + board.RoomsSlug + `') OR t.board=$1)
   AND ($2::bigint=0 OR t.id=$2) AND `
	const tail = ` ORDER BY p.id DESC LIMIT $5`
	return list[board.SearchHit](ctx, s.pool, `WITH hits AS (
 (SELECT p.id FROM posts p JOIN threads t ON t.id=p.thread_id`+scope+`
   ($3::bigint=0 OR p.id<$3) AND `+match("p.body", body)+tail+`)
 UNION
 (SELECT t.id FROM threads t`+scope+`
   ($3::bigint=0 OR t.id<$3) AND `+match("t.subject", subject)+` ORDER BY t.id DESC LIMIT $5)
 )
 SELECT p.id AS post_id, p.thread_id, t.board, `+subject+` AS subject, `+body+` AS body, p.created_at
 FROM hits JOIN posts p USING(id) JOIN threads t ON t.id=p.thread_id`+tail,
		pgx.QueryExecModeExec, slug, threadID, before, "%"+escapeLike.Replace(query)+"%", board.SearchPageSize+1)
}

// UpdateThreadOP updates a thread's subject, opening post body and optional cover file.
func (s *Store) UpdateThreadOP(ctx context.Context, by *board.Staff, slug string, threadID int64, subject, body string, file *Attachment, removeFiles bool) error {
	return s.threadsTx(ctx, func(tx pgx.Tx) ([]int64, error) {
		changed := []int64{threadID}
		if err := mustAffect(tx.Exec(ctx, `UPDATE threads SET subject = CASE WHEN `+s.visibleText("subject")+` = $3 THEN subject ELSE $3 END WHERE id = $1 AND board = $2`, threadID, slug, subject)); err != nil {
			return nil, err
		}
		old, err := one[struct {
			Body  string
			Rolls []int32
			Media int
		}](ctx, tx, `SELECT `+s.visibleText("body")+` AS body, rolls,
 (sticker_id <> '')::int + CASE WHEN $2 THEN 1 WHEN $3 THEN 0 ELSE (SELECT count(*) FROM post_files WHERE post_id=$1) END AS media
 FROM posts WHERE id=$1 FOR UPDATE`, threadID, file != nil, removeFiles)
		if err != nil {
			return nil, err
		}
		if err := board.CheckText(true, subject, body, old.Media); err != nil {
			return nil, err
		}
		if old.Body != body {
			nodes := markup.Parse(body)
			rolls := markup.EditRolls(nodes, old.Body, old.Rolls)
			if _, err := tx.Exec(ctx, `UPDATE posts SET body=$2, rolls=$3 WHERE id=$1`, threadID, body, rolls); err != nil {
				return nil, err
			}
			unlinked, err := column[int64](ctx, tx, `WITH gone AS (DELETE FROM post_links WHERE source=$1 RETURNING target)
				SELECT DISTINCT p.thread_id FROM gone JOIN posts p ON p.id = gone.target`, threadID)
			if err != nil {
				return nil, err
			}
			linked, err := writeLinks(ctx, tx, threadID, slug, nodes)
			if err != nil {
				return nil, err
			}
			changed = append(append(changed, unlinked...), linked...)
		}
		if file != nil || removeFiles {
			if _, err := tx.Exec(ctx, `DELETE FROM post_files WHERE post_id = $1`, threadID); err != nil {
				return nil, err
			}
			if file != nil {
				if err := attachFiles(ctx, tx, threadID, []Attachment{*file}, s.Settings().SimilarBans); err != nil {
					return nil, err
				}
			}
			if _, err := tx.Exec(ctx, `UPDATE threads SET file_count = (SELECT count(*) FROM post_files pf JOIN posts p ON p.id = pf.post_id WHERE p.thread_id = $1) WHERE id = $1`, threadID); err != nil {
				return nil, err
			}
		}
		return changed, logAction(ctx, tx, by, "Chat thread appearance", &slug, &threadID, subject)
	})
}

// ThreadState only returns posts still present in this thread.
func (s *Store) ThreadState(ctx context.Context, thread int64, want []int64) (map[int64]*board.Post, error) {
	rows, err := list[struct{ ID int64 }](ctx, s.pool, "SELECT id FROM posts WHERE thread_id=$1 AND id=ANY($2)", thread, want)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(rows))
	index := make(map[int64]*board.Post, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
		index[r.ID] = &board.Post{ID: r.ID}
	}
	if len(ids) == 0 {
		return index, nil
	}
	return index, s.fillReactionsAndPolls(ctx, ids, index)
}

func (s *Store) fillReactionsAndPolls(ctx context.Context, ids []int64, index map[int64]*board.Post) error {
	if s.Settings().Reactions {
		counts, err := reactionCounts(ctx, s.pool, ids)
		if err != nil {
			return err
		}
		for _, p := range index {
			p.ReactionsEnabled = true
		}
		for _, c := range counts {
			p := index[c.PostID]
			p.Reactions = append(p.Reactions, c)
		}
	}
	if s.Settings().Polls {
		polls, err := s.loadPolls(ctx, s.pool, ids)
		if err != nil {
			return err
		}
		for postID, poll := range polls {
			index[postID].Poll = poll
		}
	}
	return nil
}
