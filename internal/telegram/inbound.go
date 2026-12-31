package telegram

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os/exec"
	"strings"

	"github.com/rawizhere/pabochan/internal/board"
	"github.com/rawizhere/pabochan/internal/posting"
	"github.com/rawizhere/pabochan/internal/store"
)

const (
	maxChatName = 64
	errSkipped  = board.Invalid("The bridge does not send such files.")
)

func (b *Bot) receiveDue(ctx context.Context, l *lanes) error {
	taken := l.taken()
	groups, err := b.Store.DueUpdates(ctx)
	for _, g := range groups {
		if !taken[g[0].ChatID] {
			l.start(g[0].ChatID, func() { b.receive(ctx, g) })
		}
	}
	return err
}

// receive handles one message or one album. Rows leave the inbox only when they are published or need no post.
func (b *Bot) receive(ctx context.Context, group []store.Update) {
	ids := make([]int64, len(group))
	for i, u := range group {
		ids[i] = u.UpdateID
	}
	published, err := b.publish(ctx, group, ids)
	if published || ctx.Err() != nil {
		return
	}
	if err != nil && !settled(err) {
		slog.WarnContext(ctx, "telegram: chat message", "updates", ids, "err", err)
		err = b.Store.PostponeUpdates(ctx, ids, plan(err, group[0].Attempts))
	} else {
		err = b.Store.DropUpdates(ctx, ids)
	}
	if err != nil && ctx.Err() == nil {
		slog.ErrorContext(ctx, "telegram: update the inbox", "updates", ids, "err", err)
		pause(ctx, retryDelay(err, 0))
	}
}

// settled reports errors that another try cannot change.
func settled(err error) bool {
	_, banned := errors.AsType[board.Banned](err)
	return banned || errors.Is(err, board.ErrDuplicate) || errors.Is(err, board.ErrForbidden)
}

// publish returns true when a post was created, which also clears the inbox rows.
func (b *Bot) publish(ctx context.Context, group []store.Update, ids []int64) (bool, error) {
	messages := make([]*message, 0, len(group))
	for _, raw := range group {
		var u update
		if err := json.Unmarshal(raw.Payload, &u); err != nil {
			return false, err
		}
		if u.Reaction != nil {
			return false, b.receiveReactions(ctx, u.Reaction, false)
		}
		if u.Counts != nil {
			return false, b.receiveReactions(ctx, u.Counts, true)
		}
		messages = append(messages, u.Message)
	}
	// The row knows the current chat id even after the group became a supergroup.
	chatID, first := group[0].ChatID, messages[0]
	if !first.fromPerson() {
		return false, nil
	}
	var name, argument string
	if first.ForwardOrigin == nil {
		name, argument = first.command(b.Name())
		if name == "/link" {
			return false, b.link(ctx, chatID, first, argument)
		}
		if name == "/nick" || name == "/start" && first.Chat.Type == "private" {
			return false, b.nick(ctx, chatID, first, argument)
		}
		if name == "/icon" {
			return false, b.icon(ctx, chatID, first, argument)
		}
	}
	ownThread := name == "/thread"
	if first.ForwardOrigin == nil && !ownThread && isForeignCommand(first) {
		return false, nil
	}
	bridge, err := b.Store.BridgeByChat(ctx, chatID, first.topic())
	if errors.Is(err, board.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if bridge.Board == board.RoomsSlug && !b.Store.Settings().Rooms {
		return false, nil
	}
	if !bridge.ToBoard {
		return false, nil
	}
	if ownThread && bridge.DedicatedThreadID != 0 {
		return false, b.say(ctx, chatID, first, "You can create threads in the General chat.")
	}
	if ownThread {
		return b.openThread(ctx, chatID, bridge, messages, ids, argument)
	}
	text, uploads, stickerID, err := b.content(ctx, messages, bridge.Media)
	if err != nil {
		return false, err
	}
	if text.formatted == "" && len(uploads) == 0 && stickerID == "" {
		return false, nil
	}
	return b.create(ctx, chatID, bridge, messages, ids, text, uploads, stickerID)
}

// openThread answers in the chat, because nobody would notice a refused command otherwise.
func (b *Bot) openThread(ctx context.Context, chatID int64, bridge store.Bridge, messages []*message, ids []int64, argument string) (bool, error) {
	first := messages[0]
	subject := board.CutSubject(board.NormalizeLine(argument))
	switch {
	case !bridge.NewThreads:
		return false, b.say(ctx, chatID, first, "Creating threads from the chat is off.")
	case subject == "":
		return false, b.say(ctx, chatID, first, "Write a subject: /thread Subject. The thread text starts on a new line.")
	}
	messages = append([]*message{first.withoutFirstLine()}, messages[1:]...)
	text, uploads, stickerID, err := b.content(ctx, messages, bridge.Media)
	if err != nil {
		return false, err
	}
	if text.formatted == "" && len(uploads) == 0 && stickerID == "" {
		text.add(subject, subject)
	}
	post, err := b.draft(ctx, chatID, bridge, messages, ids)
	if err != nil {
		return false, err
	}
	post.Subject, post.StickerID, post.Telegram.OwnThread = subject, stickerID, true
	created, err := b.save(ctx, post, text, forwardPrefix(messages[0], bridge.ShowNames), uploads)
	if fast, ok := errors.AsType[board.TooFast](err); ok {
		return false, b.say(ctx, chatID, first, "The thread was not created. "+fast.Error())
	}
	if err != nil {
		return false, err
	}
	url := b.postURL(created)
	return true, b.say(ctx, chatID, first, "Thread created: "+url+"\nTo write in it, reply to the message with the command.")
}

// isForeignCommand skips commands for other bots. The board has its own /roll and /flip.
func isForeignCommand(m *message) bool {
	if len(m.Entities) == 0 || m.Entities[0].Type != "bot_command" || m.Entities[0].Offset != 0 {
		return false
	}
	return !strings.HasPrefix(m.Text, "/roll ") && !strings.HasPrefix(m.Text, "/flip ")
}

func (b *Bot) create(ctx context.Context, chatID int64, bridge store.Bridge, messages []*message, ids []int64,
	text content, uploads []posting.Upload, stickerID string,
) (bool, error) {
	threadID, answered, err := b.destination(ctx, chatID, bridge, messages[0])
	if err != nil {
		return false, err
	}
	post, err := b.draft(ctx, chatID, bridge, messages, ids)
	if err != nil {
		return false, err
	}
	post.StickerID = stickerID
	post.ThreadID = threadID
	_, err = b.save(ctx, post, text, replyPrefix(answered, messages[0])+forwardPrefix(messages[0], bridge.ShowNames), uploads)
	if bridge.DedicatedThreadID != 0 && (permanent(err) || errors.Is(err, board.ErrNotFound)) {
		return false, nil
	}
	return err == nil, err
}

func (b *Bot) draft(ctx context.Context, chatID int64, bridge store.Bridge, messages []*message, ids []int64) (store.NewPost, error) {
	sender, name := messages[0].sender()
	origin := &store.TelegramOrigin{ChatID: chatID, UpdateIDs: ids, TopicID: messages[0].topic(), Dedicated: bridge.DedicatedThreadID != 0}
	for _, m := range messages {
		origin.MessageIDs = append(origin.MessageIDs, m.ID)
	}
	post := store.NewPost{Board: bridge.Board, Actor: b.Hasher.Telegram(sender), Telegram: origin}
	settings := b.Store.Settings()
	var hasNick bool
	if settings.Names || settings.Icons {
		nick, err := b.Store.Nick(ctx, post.Actor)
		if err == nil {
			if settings.Icons {
				post.Icon = nick.Icon
			}
			if settings.Names && (nick.Name != "" || nick.Tripcode != "") {
				post.Author, post.Tripcode = nick.Name, nick.Tripcode
				hasNick = true
			}
		} else if !errors.Is(err, board.ErrNotFound) {
			return post, err
		}
	}
	if !hasNick && bridge.ShowNames {
		author := []rune(board.NormalizeLine(name))
		post.Author = string(author[:min(len(author), maxChatName)])
	}
	return post, nil
}

// save replaces every refused file with a note, so the rest of the message still gets through.
func (b *Bot) save(ctx context.Context, post store.NewPost, text content, prefix string, uploads []posting.Upload) (board.Link, error) {
	post.Body = text.fit(prefix)
	return b.Posting.CreateFromChat(ctx, post, uploads, func(name string, err error) (string, bool) {
		if !permanent(err) {
			return "", false
		}
		return fileNote(name, err), true
	})
}

// permanent means the file itself is the problem, so the post goes out with a note instead of it.
func permanent(err error) bool {
	_, invalid := errors.AsType[board.Invalid](err)
	return invalid || refused(err)
}

// destination finds the thread for a message: the one that the chat shares, or a separate thread that it answers.
func (b *Bot) destination(ctx context.Context, chatID int64, bridge store.Bridge, m *message) (threadID, answered int64, err error) {
	if m.ReplyTo != nil && m.ReplyTo.ID != m.topic() {
		post, err := b.Store.PostByMessage(ctx, chatID, m.ReplyTo.ID)
		if err != nil && !errors.Is(err, board.ErrNotFound) {
			return 0, 0, err
		}
		if err == nil && post.Board == bridge.Board {
			answered = post.PostID
			if follow, err := b.follows(ctx, bridge, post.ThreadID); err != nil || follow {
				return post.ThreadID, answered, err
			}
		}
	}
	if bridge.DedicatedThreadID != 0 {
		return bridge.DedicatedThreadID, answered, nil
	}
	threadID, err = b.Store.ChatThread(ctx, bridge.Board)
	return threadID, answered, err
}

// follows picks the threads that take answers from the chat. One started from the chat takes them even if its own posts stay on the board.
func (b *Bot) follows(ctx context.Context, bridge store.Bridge, threadID int64) (bool, error) {
	if bridge.DedicatedThreadID != 0 {
		return false, nil
	}
	t, err := b.Store.ThreadInfo(ctx, threadID)
	if err != nil || t.Closed() || t.Topic || bridge.IsCommon(threadID) {
		return false, err
	}
	if bridge.ToChat == store.ScopeAll {
		return true, nil
	}
	op, err := b.Store.Post(ctx, threadID)
	return op.Source == board.SourceTelegram, err
}

func replyPrefix(answered int64, m *message) string {
	if answered == 0 {
		return ""
	}
	prefix := fmt.Sprintf(">>%d\n", answered)
	if m.Quote != nil && m.Quote.Manual {
		prefix += ">" + strings.ReplaceAll(m.Quote.Text, "\n", "\n>") + "\n"
	}
	return prefix
}

func forwardPrefix(m *message, showNames bool) string {
	f := m.ForwardOrigin
	if f == nil {
		return ""
	}
	var label, link string
	switch f.Type {
	case "channel":
		if f.Chat != nil {
			label = board.NormalizeLine(f.Chat.Title)
			if f.Chat.Username != "" && f.MessageID > 0 {
				link = fmt.Sprintf("https://t.me/%s/%d", f.Chat.Username, f.MessageID)
			}
		}
	case "chat":
		if f.SenderChat != nil {
			label = board.NormalizeLine(f.SenderChat.Title)
		}
	case "user":
		if f.SenderUser != nil {
			label = board.NormalizeLine(f.SenderUser.displayName())
			if !showNames && !f.SenderUser.IsBot {
				label = maskName(label)
			}
		}
	case "hidden_user":
		label = board.NormalizeLine(f.SenderUserName)
		if !showNames {
			label = maskName(label)
		}
	}
	label = strings.ReplaceAll(label, ">>", "> >")
	if label == "" {
		return "[Forwarded]\n"
	}
	if link != "" {
		return fmt.Sprintf("[Forwarded from %s] %s\n", label, link)
	}
	return fmt.Sprintf("[Forwarded from %s]\n", label)
}

func maskName(name string) string {
	words := strings.Fields(name)
	for i, w := range words {
		r := []rune(w)
		switch {
		case len(r) > 3:
			words[i] = string(r[:2]) + strings.Repeat("*", len(r)-3) + string(r[len(r)-1:])
		case len(r) > 1:
			words[i] = string(r[:1]) + strings.Repeat("*", len(r)-1)
		default:
			words[i] = "*"
		}
	}
	return strings.Join(words, " ")
}

// content keeps the text with and without markup, because the marks can push it over the limit.
type content struct {
	formatted string
	plain     string
}

func (c *content) add(formatted, plain string) {
	if plain == "" {
		return
	}
	c.formatted = strings.TrimPrefix(c.formatted+"\n"+formatted, "\n")
	c.plain = strings.TrimPrefix(c.plain+"\n"+plain, "\n")
}

func fileNote(name string, err error) string {
	reason := "Telegram does not give bots files this large."
	if invalid, ok := errors.AsType[board.Invalid](err); ok {
		reason = invalid.Error()
	}
	return fmt.Sprintf("[File %s stayed in the chat. %s]", name, reason)
}

// fit returns a body within the board limits. Extra lines are joined and only then the end is cut.
func (c *content) fit(prefix string) string {
	body := board.NormalizeBody(prefix + c.formatted)
	if board.CheckText(false, "", body, 1) == nil {
		return body
	}
	return board.FitBody(prefix+c.plain, nil)
}

// content collects the text, files and known pack sticker of a message or an album.
func (b *Bot) content(ctx context.Context, messages []*message, allowed store.BridgeMedia) (content, []posting.Upload, string, error) {
	var text content
	var uploads []posting.Upload
	var stickerID string
	for _, m := range messages {
		text.add(toMarkup(m.Text, m.Entities), m.Text)
		text.add(toMarkup(m.Caption, m.CaptionEntities), m.Caption)
		if m.Poll != nil {
			line := "Poll: " + m.Poll.Question
			for _, o := range m.Poll.Options {
				line += "\n• " + o.Text
			}
			text.add(line, line)
		}
		if m.Dice != nil {
			line := fmt.Sprintf("%s %d", m.Dice.Emoji, m.Dice.Value)
			text.add(line, line)
		}
		if st := m.Sticker; st != nil {
			switch {
			case st.Video:
				if !allowed.Skips(false) {
					uploads = append(uploads, posting.Upload{
						Name: "sticker.webm", Spoiler: m.Spoiler,
						Open: func() (io.ReadCloser, error) { return b.api.download(ctx, st.FileID) },
					})
					continue
				}
			case st.Animated:
				if !allowed.Skips(true) {
					if _, err := exec.LookPath(tgsConverter); err == nil {
						fileID := st.FileID
						uploads = append(uploads, posting.Upload{
							Name: "sticker.gif", Spoiler: m.Spoiler,
							Open: func() (io.ReadCloser, error) {
								rc, err := b.api.download(ctx, fileID)
								if err != nil {
									return nil, err
								}
								gif, err := convertTGS(ctx, rc)
								if err != nil && st.Thumbnail != nil {
									return b.api.download(ctx, st.Thumbnail.FileID)
								}
								return gif, err
							},
						})
						continue
					}
					if st.Thumbnail != nil {
						thumbID := st.Thumbnail.FileID
						uploads = append(uploads, posting.Upload{
							Name: "sticker.webp", Spoiler: m.Spoiler,
							Open: func() (io.ReadCloser, error) { return b.api.download(ctx, thumbID) },
						})
						continue
					}
				}
			case stickerID == "" && !allowed.Skips(true):
				_, err := b.Store.ActiveSticker(ctx, st.UniqueID)
				if err == nil {
					stickerID = st.UniqueID
					continue
				}
				if !errors.Is(err, board.ErrNotFound) {
					return text, nil, "", err
				}
			}
			fallback := cmp.Or(st.Emoji, "[Sticker]")
			text.add(fallback, fallback)
			continue
		}
		file, name := m.file()
		if file == nil {
			continue
		}
		if file.FileName != "" {
			name = file.FileName
		}
		if allowed.Skips(m.isImage()) {
			line := fileNote(name, errSkipped)
			text.add(line, line)
			continue
		}
		uploads = append(uploads, posting.Upload{
			Name: name, Spoiler: m.Spoiler,
			Open: func() (io.ReadCloser, error) { return b.api.download(ctx, file.FileID) },
		})
	}
	return text, uploads, stickerID, nil
}

func (b *Bot) receiveReactions(ctx context.Context, r *reactionUpdate, anonymous bool) error {
	counts := make(map[string]int)
	actor := []byte{}
	if anonymous {
		for _, c := range r.Counts {
			counts[c.Type.symbol()] += c.Total
		}
	} else {
		switch {
		case r.ActorChat != nil:
			actor = b.Hasher.Telegram(r.ActorChat.ID)
		case r.User != nil && !r.User.IsBot:
			actor = b.Hasher.Telegram(r.User.ID)
		default:
			return nil
		}
		for _, emoji := range r.New {
			counts[emoji.symbol()]++
		}
	}
	return b.Posting.ChatReactions(ctx, r.Chat.ID, r.MessageID, actor, counts)
}
