package web

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/rawizhere/kpmchan/internal/board"
	"github.com/rawizhere/kpmchan/internal/posting"
	"github.com/rawizhere/kpmchan/internal/store"
	"github.com/rawizhere/kpmchan/internal/web/view"
)

const defaultCategory = "Кейпоп"

func (s *Server) loginPage(w http.ResponseWriter, r *http.Request, v *visitor) error {
	return s.show(w, r, http.StatusOK, view.Login(s.page(v, "Вход"), "", ""))
}

func (s *Server) login(w http.ResponseWriter, r *http.Request, v *visitor) error {
	if !s.logins.allow(v.actor) {
		return tooManyRequests
	}
	name := r.PostFormValue("name")
	token, err := s.Store.Login(r.Context(), name, r.PostFormValue("password"))
	if errors.Is(err, board.ErrForbidden) {
		return s.show(w, r, http.StatusForbidden, view.Login(s.page(v, "Вход"), name, "Неверное имя или пароль."))
	}
	if err != nil {
		return err
	}
	s.setCookie(w, sessionCookie, token, store.SessionLifetime)
	return seeOther(w, r, "/staff")
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request, _ *visitor) error {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return seeOther(w, r, "/")
	}
	if err := s.Store.Logout(r.Context(), c.Value); err != nil {
		return err
	}
	s.setCookie(w, sessionCookie, "", -time.Second)
	return seeOther(w, r, "/")
}

func (s *Server) moderate(w http.ResponseWriter, r *http.Request, v *visitor) error {
	p, err := s.visiblePost(r, v)
	if err != nil {
		return err
	}
	if err := r.ParseForm(); err != nil {
		return err
	}
	f := r.PostForm
	removed, err := s.Posting.Moderate(r.Context(), v.staff, p.ID, store.Verdict{
		Delete:    checked(f, "delete"),
		DeleteAll: checked(f, "delete_all"),
		BanFiles:  checked(f, "ban_files"),
		Global:    checked(f, "global"),
		BanFor:    time.Duration(max(0, number(f, "ban_hours"))) * time.Hour,
		Reason:    board.NormalizeLine(f.Get("reason")),
	})
	if err != nil {
		return err
	}
	if wantsJSON(r) {
		writeJSON(w, r, http.StatusOK, map[string]string{"url": afterRemoval(p, removed)})
		return nil
	}
	return seeOther(w, r, afterRemoval(p, removed))
}

func (s *Server) dismiss(w http.ResponseWriter, r *http.Request, v *visitor) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if err := s.Store.DismissReports(r.Context(), v.staff, id); err != nil {
		return err
	}
	if wantsJSON(r) {
		writeJSON(w, r, http.StatusOK, map[string]string{"message": "Жалобы отклонены"})
		return nil
	}
	return seeOther(w, r, "/staff")
}

func (s *Server) threadFlags(w http.ResponseWriter, r *http.Request, v *visitor) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if err := r.ParseForm(); err != nil {
		return err
	}
	err = s.Store.SetThreadFlags(r.Context(), v.staff, id, checked(r.PostForm, "sticky"), checked(r.PostForm, "locked"))
	if err != nil {
		return err
	}
	if wantsJSON(r) {
		writeJSON(w, r, http.StatusOK, map[string]bool{"reload": true})
		return nil
	}
	return seeOther(w, r, fmt.Sprintf("/posts/%d", id))
}

func (s *Server) reports(w http.ResponseWriter, r *http.Request, v *visitor) error {
	reports, err := s.Store.Reports(r.Context(), v.staff.BoardsWith(board.Janitor))
	if err != nil {
		return err
	}
	return s.show(w, r, http.StatusOK, view.Reports(s.page(v, "Жалобы"), reports))
}

func (s *Server) bans(w http.ResponseWriter, r *http.Request, v *visitor) error {
	bans, err := s.Store.Bans(r.Context(), v.staff.BoardsWith(board.Moderator))
	if err != nil {
		return err
	}
	return s.show(w, r, http.StatusOK, view.Bans(s.page(v, "Баны"), bans))
}

func (s *Server) unban(w http.ResponseWriter, r *http.Request, v *visitor) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if err := s.Store.Unban(r.Context(), v.staff, id); err != nil {
		return err
	}
	return seeOther(w, r, "/staff/bans")
}

func (s *Server) modLog(w http.ResponseWriter, r *http.Request, v *visitor) error {
	entries, err := s.Store.ModLog(r.Context(), v.staff.BoardsWith(board.Janitor))
	if err != nil {
		return err
	}
	return s.show(w, r, http.StatusOK, view.ModLog(s.page(v, "Журнал"), entries))
}

func (s *Server) staffBoards(w http.ResponseWriter, r *http.Request, v *visitor) error {
	blank := board.Board{Category: defaultCategory, Accent: board.Accents[0], BumpLimit: 500, ThreadLimit: 100, MaxFiles: board.MaxFiles}
	return s.show(w, r, http.StatusOK, view.StaffBoards(s.page(v, "Доски"), blank))
}

func boardFromForm(slug string, f url.Values) board.Board {
	return board.Board{
		Slug: slug, Title: f.Get("title"), Description: f.Get("description"), Category: f.Get("category"),
		Position: number(f, "position"), Accent: f.Get("accent"), BumpLimit: number(f, "bump_limit"),
		ThreadLimit: number(f, "thread_limit"), MaxFiles: number(f, "max_files"),
		NSFW: checked(f, "nsfw"), ReadOnly: checked(f, "read_only"), StaffOnly: checked(f, "staff_only"),
	}
}

func (s *Server) createBoard(w http.ResponseWriter, r *http.Request, v *visitor) error {
	if err := r.ParseForm(); err != nil {
		return err
	}
	b := boardFromForm(r.PostForm.Get("slug"), r.PostForm)
	if err := s.Store.CreateBoard(r.Context(), v.staff, b); err != nil {
		return err
	}
	return seeOther(w, r, "/staff/boards/"+b.Slug)
}

func (s *Server) ownedBoard(r *http.Request, v *visitor) (board.Board, error) {
	if r.PathValue("slug") == board.RoomsSlug {
		return board.Board{}, board.ErrNotFound
	}
	b, err := s.findBoard(v, r.PathValue("slug"))
	if err == nil && v.staff.RoleOn(b.Slug) < board.Owner {
		err = board.ErrForbidden
	}
	return b, err
}

func (s *Server) staffBoard(w http.ResponseWriter, r *http.Request, v *visitor) error {
	b, err := s.ownedBoard(r, v)
	if err != nil {
		return err
	}
	return s.showStaffBoard(w, r, v, b, "", "")
}

func (s *Server) showStaffBoard(w http.ResponseWriter, r *http.Request, v *visitor, b board.Board, message, code string) error {
	tg := view.Telegram{
		HasToken: s.Config.TelegramToken != "", Mode: s.Store.Settings().Telegram, BotName: s.BotName(), Code: code,
	}
	bridge, err := s.Store.Bridge(r.Context(), b.Slug)
	switch {
	case err == nil:
		tg.Bridge = &bridge
		if bridge.ThreadID != nil {
			if t, err := s.Store.ThreadInfo(r.Context(), *bridge.ThreadID); err == nil {
				tg.ChatThread = &t
			}
			if op, err := s.Store.Post(r.Context(), *bridge.ThreadID); err == nil {
				tg.ChatOP = &op
			}
		}
	case !errors.Is(err, board.ErrNotFound):
		return err
	}
	if tg.Pinned, err = s.Store.PinnedThreads(r.Context(), b.Slug); err != nil {
		return err
	}
	if tg.Queue, err = s.Store.TelegramQueue(r.Context()); err != nil {
		return err
	}
	status := http.StatusOK
	if message != "" {
		status = http.StatusUnprocessableEntity
	}
	return s.show(w, r, status, view.StaffBoard(s.page(v, "/"+b.Slug+"/"), b, message, tg))
}

func (s *Server) updateBoard(w http.ResponseWriter, r *http.Request, v *visitor) error {
	old, err := s.ownedBoard(r, v)
	if err != nil {
		return err
	}
	if err := r.ParseForm(); err != nil {
		return err
	}
	b := boardFromForm(old.Slug, r.PostForm)
	err = s.Store.UpdateBoard(r.Context(), v.staff, b)
	if invalid, ok := errors.AsType[board.Invalid](err); ok {
		return s.showStaffBoard(w, r, v, b, invalid.Error(), "")
	}
	if err != nil {
		return err
	}
	return seeOther(w, r, "/staff/boards/"+b.Slug)
}

func (s *Server) telegramCode(w http.ResponseWriter, r *http.Request, v *visitor) error {
	b, err := s.ownedBoard(r, v)
	if err != nil {
		return err
	}
	if b.StaffOnly || s.BotName() == "" {
		return board.ErrForbidden
	}
	code, err := s.Store.NewLinkCode(r.Context(), v.staff, b.Slug, chosenThread(r.PostFormValue("thread")))
	if err != nil {
		return err
	}
	return s.showStaffBoard(w, r, v, b, "", code)
}

// chosenThread returns nil for "start a new one".
func chosenThread(field string) *int64 {
	id, err := strconv.ParseInt(field, 10, 64)
	if err != nil || id == 0 {
		return nil
	}
	return &id
}

func (s *Server) telegramOptions(w http.ResponseWriter, r *http.Request, v *visitor) error {
	slug := r.PathValue("slug")
	if err := r.ParseForm(); err != nil {
		return err
	}
	f := r.PostForm
	err := s.Store.SetBridgeOptions(r.Context(), v.staff, slug, store.BridgeOptions{
		ThreadID: chosenThread(f.Get("thread")),
		ToChat:   store.BridgeScope(f.Get("to_chat")), ToBoard: checked(f, "to_board"),
		NewThreads: checked(f, "new_threads"), ShowNames: checked(f, "show_names"),
		Media: store.BridgeMedia(f.Get("media")), Originals: checked(f, "originals"),
	})
	if err != nil {
		return err
	}
	return seeOther(w, r, "/staff/boards/"+slug)
}

func (s *Server) updateChatThread(w http.ResponseWriter, r *http.Request, v *visitor) error {
	b, err := s.ownedBoard(r, v)
	if err != nil {
		return err
	}
	bridge, err := s.Store.Bridge(r.Context(), b.Slug)
	if err != nil || bridge.ThreadID == nil {
		return board.ErrNotFound
	}
	if err := readUpload(w, r); err != nil {
		return err
	}
	defer func() { _ = r.MultipartForm.RemoveAll() }()
	var upload *posting.Upload
	if files := r.MultipartForm.File["file"]; len(files) > 0 {
		upload = &posting.Upload{Name: files[0].Filename, Open: opener(files[0])}
	}
	err = s.Posting.UpdateThreadOP(r.Context(), v.staff, b.Slug, *bridge.ThreadID,
		r.PostFormValue("subject"), r.PostFormValue("body"), upload, checked(r.PostForm, "remove_file"))
	if invalid, ok := errors.AsType[board.Invalid](err); ok {
		return s.showStaffBoard(w, r, v, b, invalid.Error(), "")
	}
	if err != nil {
		return err
	}
	return seeOther(w, r, "/staff/boards/"+b.Slug)
}

func (s *Server) telegramUnlink(w http.ResponseWriter, r *http.Request, v *visitor) error {
	slug := r.PathValue("slug")
	if err := s.Store.Unlink(r.Context(), v.staff, slug); err != nil {
		return err
	}
	return seeOther(w, r, "/staff/boards/"+slug)
}

func (s *Server) telegramRetry(w http.ResponseWriter, r *http.Request, _ *visitor) error {
	if err := s.Store.RetryFailed(r.Context()); err != nil {
		return err
	}
	return seeOther(w, r, "/staff/boards")
}

func (s *Server) settings(w http.ResponseWriter, r *http.Request, v *visitor) error {
	return s.show(w, r, http.StatusOK, view.Settings(s.page(v, "Настройки"), s.Store.Settings(), ""))
}

func (s *Server) saveSettings(w http.ResponseWriter, r *http.Request, v *visitor) error {
	if err := r.ParseForm(); err != nil {
		return err
	}
	f := r.PostForm
	next := board.Settings{
		Posting: checked(f, "posting"), Names: checked(f, "names"), MaskMentions: checked(f, "mask_mentions"), Icons: checked(f, "icons"),
		Stickers: checked(f, "stickers"), StickerPack: board.NormalizeLine(f.Get("sticker_pack")),
		Captcha: checked(f, "captcha"), PassCredits: number(f, "pass_credits"),
		ThreadInterval: number(f, "thread_interval"), ReplyInterval: number(f, "reply_interval"),
		Uploads: checked(f, "uploads"), AudioVideo: checked(f, "audio_video"), MaxFileMB: number(f, "max_file_mb"),
		TelegramMaxFileMB: number(f, "telegram_max_file_mb"),
		SimilarBans:       checked(f, "similar_bans"),
		CompressImages:    checked(f, "compress_images"), MaxImageSide: number(f, "max_image_side"),
		ImageQuality: number(f, "image_quality"), CompressVideo: checked(f, "compress_video"),
		MaxVideoSide: number(f, "max_video_side"), Live: checked(f, "live"), Reactions: checked(f, "reactions"),
		ChatReactions:    checked(f, "chat_reactions"),
		TelegramPreviews: checked(f, "telegram_previews"),
		Players:          checked(f, "players"), Search: checked(f, "search"), ChatFeed: checked(f, "chat_feed"), ThreadTail: number(f, "thread_tail"),
		Rooms: checked(f, "rooms"), RoomHours: number(f, "room_hours"),
		Telegram: board.TelegramMode(f.Get("telegram")), ReleaseSettings: s.Store.Settings().ReleaseSettings,
	}
	var err error
	if next.Rooms && !s.Rooms.Ready() {
		err = board.Invalid("Комнатам нужен ключ YouTube Data API. Укажите его в YOUTUBE_API_KEY и перезапустите сайт.")
	} else {
		err = s.Store.SaveSettings(r.Context(), v.staff, next)
	}
	if invalid, ok := errors.AsType[board.Invalid](err); ok {
		return s.show(w, r, http.StatusUnprocessableEntity, view.Settings(s.page(v, "Настройки"), next, invalid.Error()))
	}
	if err != nil {
		return err
	}
	return seeOther(w, r, "/staff/settings")
}

func (s *Server) syncStickers(w http.ResponseWriter, r *http.Request, v *visitor) error {
	settings := s.Store.Settings()
	if s.SyncStickers == nil || settings.StickerPack == "" {
		return s.show(w, r, http.StatusUnprocessableEntity, view.Settings(s.page(v, "Настройки"), settings, "Бот не подключён или не указано имя стикерпака."))
	}
	// The first sync of a pack downloads every sticker.
	if err := keepOpen(w, processTimeout); err != nil {
		return err
	}
	if _, err := s.SyncStickers(r.Context(), settings.StickerPack); err != nil {
		return s.show(w, r, http.StatusUnprocessableEntity, view.Settings(s.page(v, "Настройки"), settings, "Не удалось загрузить стикерпак: "+err.Error()))
	}
	return seeOther(w, r, "/staff/settings")
}

func (s *Server) accounts(w http.ResponseWriter, r *http.Request, v *visitor) error {
	return s.showAccounts(w, r, v, "")
}

func (s *Server) showAccounts(w http.ResponseWriter, r *http.Request, v *visitor, message string) error {
	staff, err := s.Store.AllStaff(r.Context())
	if err != nil {
		return err
	}
	status := http.StatusOK
	if message != "" {
		status = http.StatusUnprocessableEntity
	}
	return s.show(w, r, status, view.Accounts(s.page(v, "Команда"), staff, message))
}

func (s *Server) createAccount(w http.ResponseWriter, r *http.Request, v *visitor) error {
	err := s.Store.CreateAccount(r.Context(), v.staff, r.PostFormValue("name"), r.PostFormValue("password"), false)
	if invalid, ok := errors.AsType[board.Invalid](err); ok {
		return s.showAccounts(w, r, v, invalid.Error())
	}
	if err != nil {
		return err
	}
	return seeOther(w, r, "/staff/accounts")
}

func (s *Server) setRole(w http.ResponseWriter, r *http.Request, v *visitor) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if err := r.ParseForm(); err != nil {
		return err
	}
	role := board.Role(number(r.PostForm, "role"))
	if err := s.Store.SetRole(r.Context(), v.staff, id, r.PostForm.Get("board"), role); err != nil {
		return err
	}
	return seeOther(w, r, "/staff/accounts")
}

func (s *Server) deleteAccount(w http.ResponseWriter, r *http.Request, v *visitor) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if err := s.Store.DeleteAccount(r.Context(), v.staff, id); err != nil {
		return err
	}
	return seeOther(w, r, "/staff/accounts")
}
