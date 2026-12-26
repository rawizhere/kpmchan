package store

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/rawizhere/kpmchan/internal/board"
	"github.com/rawizhere/kpmchan/internal/markup"
)

const (
	linkedToChat  = `EXISTS (SELECT FROM telegram_bridges WHERE thread_id = t.id AND chat_id IS NOT NULL)`
	threadColumns = `t.id, t.board, %s AS subject, t.sticky, t.locked, t.archived_at, t.post_count, t.file_count, t.bumped_at, ` +
		linkedToChat + ` AS chat`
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

// Catalog returns threads with only their opening posts.
func (s *Store) Catalog(ctx context.Context, slug string, limit int) ([]board.Thread, error) {
	threads, err := list[board.Thread](ctx, s.pool, `SELECT `+s.threadFields()+liveThreads+threadOrder+` LIMIT $2`,
		slug, limit)
	if err != nil {
		return nil, err
	}
	return threads, s.fillThreads(ctx, threads, 0)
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
	if number == 0 {
		threads := []board.Thread{t}
		err = s.fillThreads(ctx, threads, size)
		return threads[0], err
	}
	t.Posts, err = list[board.Post](ctx, s.pool, s.openingAnd(`ORDER BY id LIMIT $2 OFFSET $3`), []int64{id}, size, (number-1)*size)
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

	if s.Settings().Reactions {
		counts, err := reactionCounts(ctx, s.pool, ids)
		if err != nil {
			return err
		}
		for i := range posts {
			posts[i].ReactionsEnabled = true
		}
		for _, c := range counts {
			p := index[c.PostID]
			p.Reactions = append(p.Reactions, c)
		}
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

	type link struct {
		Owner int64
		board.Link
	}
	links, err := list[link](ctx, s.pool, `SELECT l.source AS owner, p.id AS post_id, p.thread_id, t.board
		FROM post_links l JOIN posts p ON p.id = l.target JOIN threads t ON t.id = p.thread_id
		JOIN boards b ON b.slug = t.board JOIN posts own ON own.id = l.source JOIN threads ot ON ot.id = own.thread_id
		WHERE l.source = ANY($1) AND (NOT b.staff_only OR t.board = ot.board)`, ids)
	if err != nil {
		return err
	}
	for _, l := range links {
		p := index[l.Owner]
		if p.Links == nil {
			p.Links = map[int64]board.Link{}
		}
		p.Links[l.PostID] = l.Link
	}

	replies, err := list[link](ctx, s.pool, `SELECT l.target AS owner, p.id AS post_id, p.thread_id, t.board
		FROM post_links l JOIN posts p ON p.id = l.source JOIN threads t ON t.id = p.thread_id
		JOIN boards b ON b.slug = t.board JOIN posts own ON own.id = l.target JOIN threads ot ON ot.id = own.thread_id
		WHERE l.target = ANY($1) AND (NOT b.staff_only OR t.board = ot.board) ORDER BY p.id`, ids)
	if err != nil {
		return err
	}
	for _, l := range replies {
		p := index[l.Owner]
		p.Replies = append(p.Replies, l.Link)
	}
	return nil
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
	const scope = ` FROM posts p JOIN threads t ON t.id=p.thread_id JOIN boards b ON b.slug=t.board
 WHERE (($1='all' AND NOT b.staff_only AND b.slug<>'` + board.RoomsSlug + `') OR t.board=$1)
   AND ($2::bigint=0 OR t.id=$2) AND ($3::bigint=0 OR p.id<$3) AND `
	const tail = ` ORDER BY p.id DESC LIMIT $5`
	return list[board.SearchHit](ctx, s.pool, `WITH hits AS (
 (SELECT p.id`+scope+match("p.body", body)+tail+`)
 UNION
 (SELECT p.id`+scope+`p.id=t.id AND `+match("t.subject", subject)+tail+`)
 )
 SELECT p.id AS post_id, p.thread_id, t.board, `+subject+` AS subject, `+body+` AS body, p.created_at
 FROM hits JOIN posts p USING(id) JOIN threads t ON t.id=p.thread_id`+tail,
		pgx.QueryExecModeExec, slug, threadID, before, "%"+escapeLike.Replace(query)+"%", board.SearchPageSize+1)
}

// UpdateThreadOP updates a thread's subject, opening post body and optional cover file.
func (s *Store) UpdateThreadOP(ctx context.Context, by *board.Staff, slug string, threadID int64, subject, body string, file *Attachment, removeFiles bool) error {
	return s.tx(ctx, func(tx pgx.Tx) error {
		if err := mustAffect(tx.Exec(ctx, `UPDATE threads SET subject = CASE WHEN `+s.visibleText("subject")+` = $3 THEN subject ELSE $3 END WHERE id = $1 AND board = $2`, threadID, slug, subject)); err != nil {
			return err
		}
		old, err := one[struct {
			Body  string
			Rolls []int32
			Media int
		}](ctx, tx, `SELECT `+s.visibleText("body")+` AS body, rolls,
 (sticker_id <> '')::int + CASE WHEN $2 THEN 1 WHEN $3 THEN 0 ELSE (SELECT count(*) FROM post_files WHERE post_id=$1) END AS media
 FROM posts WHERE id=$1 FOR UPDATE`, threadID, file != nil, removeFiles)
		if err != nil {
			return err
		}
		if err := board.CheckText(true, subject, body, old.Media); err != nil {
			return err
		}
		if old.Body != body {
			nodes := markup.Parse(body)
			rolls := markup.EditRolls(nodes, old.Body, old.Rolls)
			if _, err := tx.Exec(ctx, `UPDATE posts SET body=$2, rolls=$3 WHERE id=$1`, threadID, body, rolls); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `DELETE FROM post_links WHERE source=$1`, threadID); err != nil {
				return err
			}
			if err := writeLinks(ctx, tx, threadID, slug, nodes); err != nil {
				return err
			}
		}
		if file != nil || removeFiles {
			if _, err := tx.Exec(ctx, `DELETE FROM post_files WHERE post_id = $1`, threadID); err != nil {
				return err
			}
			if file != nil {
				if err := attachFiles(ctx, tx, threadID, []Attachment{*file}, s.Settings().SimilarBans); err != nil {
					return err
				}
			}
			if _, err := tx.Exec(ctx, `UPDATE threads SET file_count = (SELECT count(*) FROM post_files pf JOIN posts p ON p.id = pf.post_id WHERE p.thread_id = $1) WHERE id = $1`, threadID); err != nil {
				return err
			}
		}
		return logAction(ctx, tx, by, "Оформление треда чата", &slug, &threadID, subject)
	})
}
