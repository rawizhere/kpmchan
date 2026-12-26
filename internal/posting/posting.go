// Package posting owns every post mutation across the site and Telegram.
package posting

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/rawizhere/kpmchan/internal/board"
	"github.com/rawizhere/kpmchan/internal/live"
	"github.com/rawizhere/kpmchan/internal/media"
	"github.com/rawizhere/kpmchan/internal/store"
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

type Upload struct {
	Name    string
	Spoiler bool
	Open    func() (io.ReadCloser, error)
}

// Create refuses the whole post if any attachment fails.
func (s *Service) Create(ctx context.Context, n store.NewPost, uploads []Upload) (board.Post, error) {
	return s.create(ctx, n, uploads, nil)
}

// CreateFromChat lets the bot replace a permanent refusal with an updated body.
func (s *Service) CreateFromChat(ctx context.Context, n store.NewPost, uploads []Upload, note func(string, error) (string, bool)) (board.Post, error) {
	return s.create(ctx, n, uploads, note)
}

func (s *Service) create(ctx context.Context, n store.NewPost, uploads []Upload, note func(string, error) (string, bool)) (board.Post, error) {
	n.Subject, n.Body = board.NormalizeLine(n.Subject), board.NormalizeBody(n.Body)
	mediaCount := len(uploads)
	if n.StickerID != "" {
		mediaCount++
	}
	if err := board.CheckText(n.ThreadID == 0, n.Subject, n.Body, mediaCount); err != nil {
		return board.Post{}, err
	}
	if err := board.CheckIcon(n.Icon); err != nil {
		return board.Post{}, err
	}
	if n.StickerID != "" {
		if n.Telegram == nil && !s.store.Settings().Stickers {
			return board.Post{}, board.Invalid("Стикеры выключены.")
		}
		if _, err := s.store.ActiveSticker(ctx, n.StickerID); err != nil {
			if errors.Is(err, board.ErrNotFound) {
				return board.Post{}, board.Invalid("Такого стикера нет.")
			}
			return board.Post{}, err
		}
	}
	if n.Telegram == nil {
		settings := s.store.Settings()
		if !settings.Posting && n.Staff.RoleOn(n.Board) < board.Janitor {
			return board.Post{}, board.Invalid("Постинг временно закрыт.")
		}
		if len(uploads) > 0 {
			if !settings.Uploads {
				return board.Post{}, board.Invalid("Загрузка файлов выключена.")
			}
			if b, err := s.store.Board(ctx, n.Board); err == nil && len(uploads) > b.MaxFiles {
				return board.Post{}, board.Invalid(fmt.Sprintf("Файлов в посте может быть не больше %d.", b.MaxFiles))
			}
		}
	}
	// Chat messages have no deadline: nobody waits for them, and a long album must not be lost.
	if n.Telegram == nil && len(uploads) > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, mediaBudget)
		defer cancel()
	}
	for _, u := range uploads {
		id, name, err := s.saveFile(ctx, u, n.Telegram != nil)
		if err != nil {
			if errors.Is(err, media.ErrBusy) {
				return board.Post{}, err
			}
			if note != nil {
				if body, ok := note(u.Name, err); ok {
					n.Body = board.NormalizeBody(body)
					mediaCount--
					continue
				}
			}
			return board.Post{}, err
		}
		n.Files = append(n.Files, store.Attachment{FileID: id, Name: name, Spoiler: u.Spoiler})
	}
	if note != nil {
		if err := board.CheckText(n.ThreadID == 0, n.Subject, n.Body, mediaCount); err != nil {
			return board.Post{}, err
		}
	}
	id, err := s.store.CreatePost(ctx, n)
	if err != nil {
		return board.Post{}, err
	}
	post, err := s.store.Post(ctx, id)
	if err != nil {
		slog.ErrorContext(ctx, "read a new post back", "post", id, "err", err)
		return board.Post{ID: id, ThreadID: cmp.Or(n.ThreadID, id), Board: n.Board}, nil
	}
	s.hub.Posted(post)
	return post, nil
}

// React toggles a site visitor's reaction and broadcasts the updated post.
func (s *Service) React(ctx context.Context, postID int64, poster []byte, emoji string) (board.Post, error) {
	if err := s.store.React(ctx, postID, poster, emoji); err != nil {
		return board.Post{}, err
	}
	post, err := s.store.Post(ctx, postID)
	if err != nil {
		return board.Post{}, err
	}
	s.hub.Reacted(post)
	return post, nil
}

// ChatReactions applies Telegram chat reactions and broadcasts the updated post.
func (s *Service) ChatReactions(ctx context.Context, chatID, messageID int64, actor []byte, counts map[string]int) error {
	id, err := s.store.ChatReactions(ctx, chatID, messageID, actor, counts)
	if err != nil || id == 0 {
		return err
	}
	post, err := s.store.Post(ctx, id)
	if errors.Is(err, board.ErrNotFound) {
		return nil
	}
	if err == nil {
		s.hub.Reacted(post)
	}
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
		return 0, "", board.Invalid("Обработка файлов занята. Попробуйте позже.")
	}
	return id, name, err
}

func (s *Service) stageFile(ctx context.Context, u Upload, fromTelegram bool) (int64, string, error) {
	settings := s.store.Settings()
	if !settings.Uploads {
		return 0, "", board.Invalid("Загрузка файлов выключена.")
	}
	if fromTelegram && settings.TelegramMaxFileMB > 0 {
		settings.MaxFileMB = settings.TelegramMaxFileMB
	}
	src, err := u.Open()
	if err != nil {
		return 0, "", err
	}
	defer func() { _ = src.Close() }()
	staged, err := s.library.Stage(ctx, src, u.Name, settings)
	if err != nil {
		return 0, "", err
	}
	defer staged.Discard()
	id, err := s.store.SaveFile(ctx, staged.File, staged.Keep)
	return id, staged.File.Name, err
}

func (s *Service) announce(ctx context.Context, removed []store.Removed) {
	for _, r := range removed {
		s.hub.Removed(r.ThreadID, r.PostID)
	}
	if err := s.store.DropUnusedFiles(ctx, s.library.Remove); err != nil {
		slog.ErrorContext(ctx, "drop unused files", "err", err)
	}
}
