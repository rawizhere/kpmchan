// Package posting owns every post mutation across the site and Telegram.
package posting

import (
	"cmp"
	"context"
	"errors"
	"io"
	"log/slog"
	"time"

	"github.com/rawizhere/pabochan/internal/board"
	"github.com/rawizhere/pabochan/internal/live"
	"github.com/rawizhere/pabochan/internal/media"
	"github.com/rawizhere/pabochan/internal/store"
)

// mediaBudget is shorter than the upload request, so a visitor sees the reason instead of a broken connection.
const mediaBudget = 6 * time.Minute

type Service struct {
	store   *store.Store
	library *media.Library
	hub     *live.Hub
}

func New(db *store.Store, library *media.Library, hub *live.Hub) *Service {
	return &Service{store: db, library: library, hub: hub}
}

// Upload is a file from Open or a video that the server downloads from URL.
type Upload struct {
	Name    string
	Spoiler bool
	URL     string
	// Rotate turns only a video from URL.
	Rotate int
	Open   func() (io.ReadCloser, error)
}

// Check applies the rules that need no file work, so a visitor hears about them before a captcha is spent. Create runs it too.
func (s *Service) Check(ctx context.Context, n store.NewPost, uploads []Upload) error {
	return s.prepare(ctx, &n, uploads)
}

// Create refuses the whole post if any attachment fails.
func (s *Service) Create(ctx context.Context, n store.NewPost, uploads []Upload) (board.Link, error) {
	return s.create(ctx, n, uploads, nil)
}

// CreateFromChat lets the bot replace a permanent refusal with a note.
func (s *Service) CreateFromChat(ctx context.Context, n store.NewPost, uploads []Upload, note func(string, error) (string, bool)) (board.Link, error) {
	return s.create(ctx, n, uploads, note)
}

func (s *Service) create(ctx context.Context, n store.NewPost, uploads []Upload, note func(string, error) (string, bool)) (board.Link, error) {
	if err := s.prepare(ctx, &n, uploads); err != nil {
		return board.Link{}, err
	}
	mediaCount := countMedia(n, uploads)
	// Chat messages have no deadline: nobody waits for them, and a long album must not be lost.
	if n.Telegram == nil && len(uploads) > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, mediaBudget)
		defer cancel()
	}
	var notes []string
	for _, u := range uploads {
		id, name, err := s.saveFile(ctx, u, n.Telegram != nil)
		if err != nil {
			if errors.Is(err, media.ErrBusy) {
				return board.Link{}, err
			}
			if note != nil {
				if line, ok := note(u.Name, err); ok {
					notes = append(notes, board.NormalizeLine(line))
					mediaCount--
					continue
				}
			}
			return board.Link{}, err
		}
		n.Files = append(n.Files, store.Attachment{FileID: id, Name: name, Spoiler: u.Spoiler})
	}
	if len(notes) > 0 {
		n.Body = board.FitBody(n.Body, notes)
	}
	if note != nil {
		contentCount := mediaCount
		if n.Poll != nil {
			contentCount++
		}
		if err := board.CheckText(n.ThreadID == 0, n.Subject, n.Body, contentCount); err != nil {
			return board.Link{}, err
		}
	}
	id, err := s.store.CreatePost(ctx, n)
	if err != nil {
		return board.Link{}, err
	}
	link := board.Link{PostID: id, ThreadID: cmp.Or(n.ThreadID, id), Board: n.Board}
	if !s.hub.HasSubscribers(link.ThreadID) {
		return link, nil
	}
	post, err := s.store.Post(ctx, id)
	if err != nil {
		slog.ErrorContext(ctx, "read a new post back", "post", id, "err", err)
		return link, nil
	}
	s.hub.Posted(post)
	return link, nil
}

func countMedia(n store.NewPost, uploads []Upload) int {
	if n.StickerID != "" {
		return len(uploads) + 1
	}
	return len(uploads)
}

func (s *Service) prepare(ctx context.Context, n *store.NewPost, uploads []Upload) error {
	settings := s.store.Settings()
	n.Subject, n.Body = board.NormalizeLine(n.Subject), board.NormalizeBody(n.Body)
	if err := board.CheckText(n.ThreadID == 0, n.Subject, n.Body, countMedia(*n, uploads)); err != nil {
		return err
	}
	if settings.Polls {
		var err error
		if n.Body, n.Poll, err = board.ParsePoll(n.Body); err != nil {
			return err
		}
	}
	if err := board.CheckIcon(n.Icon); err != nil {
		return err
	}
	if n.StickerID != "" {
		if n.Telegram == nil && !settings.Stickers {
			return board.Invalid("Stickers are disabled.")
		}
		if _, err := s.store.ActiveSticker(ctx, n.StickerID); err != nil {
			if errors.Is(err, board.ErrNotFound) {
				return board.Invalid("This sticker does not exist.")
			}
			return err
		}
	}
	if n.Telegram != nil {
		return nil
	}
	return s.checkUploads(ctx, n.Board, uploads, settings)
}

func (s *Service) checkUploads(ctx context.Context, slug string, uploads []Upload, settings board.Settings) error {
	if len(uploads) == 0 {
		return nil
	}
	if !settings.Uploads {
		return board.Invalid("File uploads are disabled.")
	}
	if b, err := s.store.Board(ctx, slug); err == nil && len(uploads) > b.MaxFiles {
		return board.Limit("You can attach up to %d files per post.", b.MaxFiles)
	}
	for _, u := range uploads {
		if u.URL == "" {
			continue
		}
		if !settings.URLUploads {
			return board.Invalid("Video uploads by link are disabled.")
		}
		if !settings.AudioVideo {
			return board.Invalid("Video and audio are disabled. You can attach only pictures.")
		}
		if err := media.CheckVideoURL(u.URL, u.Rotate); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) React(ctx context.Context, post board.Link, poster []byte, emoji string) ([]board.Reaction, error) {
	if err := s.store.React(ctx, post.PostID, poster, emoji); err != nil {
		return nil, err
	}
	return s.broadcastReactions(ctx, post)
}

func (s *Service) broadcastReactions(ctx context.Context, post board.Link) ([]board.Reaction, error) {
	counts, err := s.store.Reactions(ctx, post.PostID)
	if err == nil {
		s.hub.Reacted(post, counts)
	}
	return counts, err
}

func (s *Service) VotePoll(ctx context.Context, post board.Link, optionID int64, actor []byte) (*board.Poll, error) {
	if err := s.store.VotePoll(ctx, post.PostID, optionID, actor); err != nil {
		return nil, err
	}
	poll, err := s.store.Poll(ctx, post.PostID)
	if err == nil {
		s.hub.PollVoted(post, poll)
	}
	return poll, err
}

func (s *Service) ChatReactions(ctx context.Context, chatID, messageID int64, actor []byte, counts map[string]int) error {
	post, err := s.store.ChatReactions(ctx, chatID, messageID, actor, counts)
	if err != nil || !s.hub.HasSubscribers(post.ThreadID) {
		return err
	}
	_, err = s.broadcastReactions(ctx, post)
	return err
}

// DeleteOwn removes a visitor's own post and broadcasts the removal.
func (s *Service) DeleteOwn(ctx context.Context, postID int64, poster []byte) ([]store.Removed, error) {
	removed, err := s.store.DeleteOwn(ctx, postID, poster)
	if err != nil {
		return nil, err
	}
	s.announce(context.WithoutCancel(ctx), removed)
	return removed, nil
}

// Moderate applies a staff verdict and broadcasts any removed posts.
func (s *Service) Moderate(ctx context.Context, by *board.Staff, postID int64, v store.Verdict) ([]store.Removed, error) {
	removed, err := s.store.Moderate(ctx, by, postID, v)
	if err != nil {
		return nil, err
	}
	s.announce(context.WithoutCancel(ctx), removed)
	return removed, nil
}

// UpdateThreadOP edits the subject, opening text and optional cover image of a thread.
func (s *Service) UpdateThreadOP(ctx context.Context, by *board.Staff, slug string, threadID int64, subject, body string, upload *Upload, removeFiles bool) error {
	subject, body = board.NormalizeLine(subject), board.NormalizeBody(body)
	var att *store.Attachment
	if upload != nil {
		uploadCtx, cancel := context.WithTimeout(ctx, mediaBudget)
		defer cancel()
		id, name, err := s.saveFile(uploadCtx, *upload, false)
		if err != nil {
			return err
		}
		att = &store.Attachment{FileID: id, Name: name}
	}
	if err := s.store.UpdateThreadOP(ctx, by, slug, threadID, subject, body, att, removeFiles); err != nil {
		return err
	}
	if att != nil || removeFiles {
		if err := s.store.DropUnusedFiles(context.WithoutCancel(ctx), s.library.Remove); err != nil {
			slog.ErrorContext(ctx, "drop unused files", "err", err)
		}
	}
	return nil
}

func (s *Service) saveFile(ctx context.Context, u Upload, fromTelegram bool) (int64, string, error) {
	id, name, err := s.stageFile(ctx, u, fromTelegram)
	if !fromTelegram && (errors.Is(err, media.ErrBusy) || errors.Is(ctx.Err(), context.DeadlineExceeded)) {
		return 0, "", board.Invalid("File processing is busy. Try again later.")
	}
	return id, name, err
}

func (s *Service) stageFile(ctx context.Context, u Upload, fromTelegram bool) (int64, string, error) {
	settings := s.store.Settings()
	if !settings.Uploads {
		return 0, "", board.Invalid("File uploads are disabled.")
	}
	if fromTelegram && settings.TelegramMaxFileMB > 0 {
		settings.MaxFileMB = settings.TelegramMaxFileMB
	}
	staged, err := s.stageUpload(ctx, u, settings)
	if err != nil {
		return 0, "", err
	}
	defer staged.Discard()
	id, err := s.store.SaveFile(ctx, staged.File, staged.Keep)
	return id, staged.File.Name, err
}

func (s *Service) stageUpload(ctx context.Context, u Upload, settings board.Settings) (*media.Staged, error) {
	if u.URL != "" {
		return s.library.StageURL(ctx, u.URL, u.Rotate, settings)
	}
	src, err := u.Open()
	if err != nil {
		return nil, err
	}
	defer func() { _ = src.Close() }()
	return s.library.Stage(ctx, src, u.Name, settings)
}

func (s *Service) announce(ctx context.Context, removed []store.Removed) {
	for _, r := range removed {
		s.hub.Removed(r.ThreadID, r.PostID)
	}
	if err := s.store.DropUnusedFiles(ctx, s.library.Remove); err != nil {
		slog.ErrorContext(ctx, "drop unused files", "err", err)
	}
}
