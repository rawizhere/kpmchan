package web

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/rawizhere/pabochan/internal/board"
	"github.com/rawizhere/pabochan/internal/posting"
	"github.com/rawizhere/pabochan/internal/store"
	"github.com/rawizhere/pabochan/internal/web/view"
)

func (s *Server) loginPage(w http.ResponseWriter, r *http.Request, v *visitor) error {
	return s.show(w, r, http.StatusOK, view.Login(s.page(v, "Sign in"), "", ""))
}

func (s *Server) login(w http.ResponseWriter, r *http.Request, v *visitor) error {
	if !s.logins.allow(v.actor) {
		return tooManyRequests
	}
	name := r.PostFormValue("name")
	token, err := s.Store.Login(r.Context(), name, r.PostFormValue("password"))
	if errors.Is(err, board.ErrForbidden) {
		return s.show(w, r, http.StatusForbidden, view.Login(s.page(v, "Sign in"), name, "Wrong name or password."))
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
	p, _, err := s.postTarget(r, v)
	if err != nil {
		return err
	}
	if err := r.ParseForm(); err != nil {
		return err
	}
	f := r.PostForm
	removed, err := s.Posting.Moderate(r.Context(), v.staff, p.PostID, store.Verdict{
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
	if checked(f, "ban_files") { // the kpop catalog may show one of them
		if err := s.Kpop.Reload(r.Context()); err != nil {
			return err
		}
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
		writeJSON(w, r, http.StatusOK, map[string]string{"message": "Reports dismissed"})
		return nil
	}
	return seeOther(w, r, "/staff")
}

func (s *Server) threadTopic(w http.ResponseWriter, r *http.Request, v *visitor) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	t, err := s.Store.ThreadInfo(r.Context(), id)
	if err != nil {
		return err
	}
	if v.staff.RoleOn(t.Board) < board.Moderator {
		return board.ErrForbidden
	}
	if s.Topics == nil {
		return board.Invalid("The Telegram bot is not connected.")
	}
	if err = s.Topics.SetTopic(r.Context(), v.staff, id, r.PostFormValue("topic") == "1"); err != nil {
		return err
	}
	if wantsJSON(r) {
		writeJSON(w, r, http.StatusOK, map[string]bool{"reload": true})
		return nil
	}
	if slug := r.PostFormValue("panel"); v.staff.IsAdmin && slug != "" {
		return seeOther(w, r, "/staff/boards/"+url.PathEscape(slug))
	}
	return seeOther(w, r, view.ThreadPath(t, 0))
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
	return s.show(w, r, http.StatusOK, view.Reports(s.page(v, "Reports"), reports))
}

func (s *Server) bans(w http.ResponseWriter, r *http.Request, v *visitor) error {
	bans, err := s.Store.Bans(r.Context(), v.staff.BoardsWith(board.Moderator))
	if err != nil {
		return err
	}
	return s.show(w, r, http.StatusOK, view.Bans(s.page(v, "Bans"), bans))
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
	return s.show(w, r, http.StatusOK, view.ModLog(s.page(v, "Log"), entries))
}

func (s *Server) staffBoards(w http.ResponseWriter, r *http.Request, v *visitor) error {
	blank := board.Board{Accent: board.Accents[0], BumpLimit: 500, ThreadLimit: 100, MaxFiles: board.MaxFiles}
	return s.show(w, r, http.StatusOK, view.StaffBoards(s.page(v, "Boards"), blank))
}

func boardFromForm(slug string, f url.Values) board.Board {
	return board.Board{
		Slug: slug, Title: f.Get("title"), Description: f.Get("description"),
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
		if v.staff.IsAdmin {
			if tg.Topics, err = s.Store.Topics(r.Context(), b.Slug); err != nil {
				return err
			}
		}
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
	threads, rooms := checked(f, "thread_topics"), checked(f, "room_topics")
	if threads || rooms {
		b, err := s.Store.Bridge(r.Context(), slug)
		if err != nil {
			return err
		}
		if b.ChatID == nil || b.TopicID != 0 || s.Topics == nil {
			return board.Invalid("Link the bot to the General topic of the Telegram group.")
		}
		if (threads && !b.ThreadTopics) || (rooms && !b.RoomTopics) {
			if err = s.Topics.CheckForum(r.Context(), *b.ChatID); err != nil {
				return err
			}
		}
	}
	err := s.Store.SetBridgeOptions(r.Context(), v.staff, slug, store.BridgeOptions{
		ThreadTopics: threads, RoomTopics: rooms, NowWatching: checked(f, "now_watching"),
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
	if err := s.readUpload(w, r); err != nil {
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
	return s.show(w, r, http.StatusOK, view.Settings(s.page(v, "Settings"), s.Store.Settings(), ""))
}

func (s *Server) saveSettings(w http.ResponseWriter, r *http.Request, v *visitor) error {
	if err := r.ParseForm(); err != nil {
		return err
	}
	var next board.Settings
	board.ReadForm(r.PostForm.Get, &next)
	var err error
	if next.Rooms && !s.Rooms.Ready() {
		err = board.Invalid("Rooms need a YouTube Data API key. Set YOUTUBE_API_KEY and restart the site.")
	} else {
		err = s.Store.SaveSiteSettings(r.Context(), v.staff, next)
	}
	if invalid, ok := errors.AsType[board.Invalid](err); ok {
		return s.show(w, r, http.StatusUnprocessableEntity, view.Settings(s.page(v, "Settings"), next, invalid.Error()))
	}
	if err != nil {
		return err
	}
	return seeOther(w, r, "/staff/settings")
}

func (s *Server) syncStickers(w http.ResponseWriter, r *http.Request, v *visitor) error {
	settings := s.Store.Settings()
	if s.SyncStickers == nil || settings.StickerPack == "" {
		return s.show(w, r, http.StatusUnprocessableEntity, view.Settings(s.page(v, "Settings"), settings, "The bot is not connected, or the sticker pack name is empty."))
	}
	// The first sync of a pack downloads every sticker.
	if err := keepOpen(w, processTimeout); err != nil {
		return err
	}
	if _, err := s.SyncStickers(r.Context(), settings.StickerPack); err != nil {
		return s.show(w, r, http.StatusUnprocessableEntity, view.Settings(s.page(v, "Settings"), settings, "Could not load the sticker pack: "+err.Error()))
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
	return s.show(w, r, status, view.Accounts(s.page(v, "Team"), staff, message))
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
