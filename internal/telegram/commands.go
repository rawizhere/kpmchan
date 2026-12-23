package telegram

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/rawizhere/kpmchan/internal/board"
	"github.com/rawizhere/kpmchan/internal/store"
)

const (
	nickHelp = "Поставить ник: /nick Имя\nУбрать: /nick -\n" +
		"С трипкодом: /nick Имя#пароль, только в личке с ботом. Тот же пароль на сайте даст тот же трипкод."
	iconHelp = "Поставить иконку: /icon название (или эмодзи из пака)\nУбрать: /icon -"
)

// link connects the chat when one of its admins sends the code from the board settings.
func (b *Bot) link(ctx context.Context, chatID int64, m *message, code string) error {
	if m.Chat.Type == "private" {
		return b.say(ctx, chatID, m, "Отправьте эту команду в группу, которую хотите подключить.")
	}
	admin, err := b.isChatAdmin(ctx, chatID, m)
	if err != nil {
		return err
	}
	if !admin {
		return b.say(ctx, chatID, m, "Подключить чат может только его админ.")
	}
	linked, err := b.Store.LinkChat(ctx, code, chatID, m.topic(), m.Chat.Title)
	if errors.Is(err, board.ErrNotFound) {
		return b.say(ctx, chatID, m, "Код не подходит или устарел. Получите новый в настройках доски.")
	}
	if invalid, ok := errors.AsType[board.Invalid](err); ok {
		return b.say(ctx, chatID, m, invalid.Error())
	}
	if err != nil {
		return err
	}
	text := fmt.Sprintf("Чат подключён к доске /%s/: %s/%s/\n\nСообщения и файлы отсюда публикуются на открытой доске, "+
		"в закреплённом треде чата. Посты из него приходят сюда. "+
		"Другой тред создаёт команда /thread Тема, текст пишите с новой строки.", linked.Slug, b.SiteURL, linked.Slug)
	if !b.me.Load().ReadsGroup {
		text += "\n\nУ бота включён privacy mode. Выключите его у @BotFather или сделайте бота админом, иначе он не увидит сообщения."
	}
	return b.say(ctx, chatID, m, text)
}

// isChatAdmin trusts messages sent on behalf of the group, because only admins can send them.
func (b *Bot) isChatAdmin(ctx context.Context, chatID int64, m *message) (bool, error) {
	if m.SenderChat != nil {
		return m.SenderChat.ID == m.Chat.ID, nil
	}
	var member struct {
		Status string `json:"status"`
	}
	err := b.api.call(ctx, "getChatMember", map[string]any{"chat_id": chatID, "user_id": m.From.ID}, &member)
	return member.Status == "creator" || member.Status == "administrator", err
}

// say answers a command. A lost answer is not worth repeating the command.
func (b *Bot) say(ctx context.Context, chatID int64, m *message, text string) error {
	params := map[string]any{
		"chat_id": chatID, "text": text,
		"reply_parameters": map[string]any{"message_id": m.ID, "allow_sending_without_reply": true},
	}
	if topic := m.topic(); topic != 0 {
		params["message_thread_id"] = topic
	}
	if err := b.api.call(ctx, "sendMessage", params, nil); err != nil {
		slog.WarnContext(ctx, "telegram: answer a command", "err", err)
	}
	return nil
}

// nick answers the command that signs the later posts of a chat member.
func (b *Bot) nick(ctx context.Context, chatID int64, m *message, argument string) error {
	switch {
	case !b.Store.Settings().Names:
		return b.say(ctx, chatID, m, "Имена на доске выключены.")
	case m.SenderChat != nil:
		return b.say(ctx, chatID, m, "Ник можно поставить только себе, а не каналу или группе.")
	}
	actor := b.Hasher.Telegram(m.From.ID)
	if argument == "-" {
		if err := b.Store.DropNick(ctx, actor); err != nil {
			return err
		}
		return b.say(ctx, chatID, m, "Ник убран.")
	}
	name, password, err := board.SplitName(argument)
	if password != "" {
		// Even a refused command must not leave the password in the chat.
		hidden := b.hide(ctx, chatID, m)
		if m.Chat.Type != "private" {
			text := "Пароль увидел весь чат, поэтому ник не изменён. Возьмите другой пароль и отправьте команду мне в личку: @" + b.Name()
			if !hidden {
				text += "\nСообщение с паролем удалите сами, у меня нет таких прав."
			}
			return b.say(ctx, chatID, m, text)
		}
	}
	if invalid, ok := errors.AsType[board.Invalid](err); ok {
		return b.say(ctx, chatID, m, invalid.Error())
	}
	if name == "" && password == "" {
		return b.showNick(ctx, chatID, m, actor)
	}
	nick := store.Nick{Name: name, Tripcode: b.Hasher.Tripcode(password)}
	if err := b.Store.SetNick(ctx, actor, nick); err != nil {
		return err
	}
	return b.say(ctx, chatID, m, "Теперь ваши посты на доске подписаны так: "+signature(nick))
}

func (b *Bot) showNick(ctx context.Context, chatID int64, m *message, actor []byte) error {
	nick, err := b.Store.Nick(ctx, actor)
	if errors.Is(err, board.ErrNotFound) || (err == nil && nick.Name == "" && nick.Tripcode == "") {
		return b.say(ctx, chatID, m, "Ника на доске у вас нет.\n\n"+nickHelp)
	}
	if err != nil {
		return err
	}
	return b.say(ctx, chatID, m, "Ваш ник на доске: "+signature(nick)+"\n\n"+nickHelp)
}

func iconList() string {
	names := make([]string, len(board.Icons))
	for i, ic := range board.Icons {
		names[i] = ic.Label
	}
	return strings.Join(names, ", ")
}

// icon answers the command that attaches a group icon to a member's later posts.
func (b *Bot) icon(ctx context.Context, chatID int64, m *message, argument string) error {
	switch {
	case !b.Store.Settings().Icons:
		return b.say(ctx, chatID, m, "Иконки на доске выключены.")
	case m.SenderChat != nil:
		return b.say(ctx, chatID, m, "Иконку можно поставить только себе, а не каналу или группе.")
	}
	actor := b.Hasher.Telegram(m.From.ID)
	if argument == "-" {
		if err := b.Store.SetIcon(ctx, actor, ""); err != nil {
			return err
		}
		return b.say(ctx, chatID, m, "Иконка убрана.")
	}
	if argument == "" {
		return b.showIcon(ctx, chatID, m, actor)
	}
	ic, ok := iconFromMessage(m, argument)
	if !ok {
		return b.say(ctx, chatID, m, "Такой иконки нет.\n\nДоступные: "+iconList())
	}
	if err := b.Store.SetIcon(ctx, actor, ic.Slug); err != nil {
		return err
	}
	return b.say(ctx, chatID, m, "Иконка на доске: "+ic.Label)
}

func (b *Bot) showIcon(ctx context.Context, chatID int64, m *message, actor []byte) error {
	nick, err := b.Store.Nick(ctx, actor)
	if err != nil && !errors.Is(err, board.ErrNotFound) {
		return err
	}
	if ic, ok := board.FindIcon(nick.Icon); ok {
		return b.say(ctx, chatID, m, "Ваша иконка на доске: "+ic.Label+"\n\n"+iconHelp+"\nДоступные: "+iconList())
	}
	return b.say(ctx, chatID, m, "Иконки на доске у вас нет.\n\n"+iconHelp+"\nДоступные: "+iconList())
}

func iconFromMessage(m *message, argument string) (board.Icon, bool) {
	for _, e := range m.Entities {
		if e.Type == "custom_emoji" {
			if ic, ok := board.FindIconByEmojiID(e.CustomEmojiID); ok {
				return ic, true
			}
		}
	}
	return board.MatchIcon(argument)
}

func signature(n store.Nick) string {
	if n.Name == "" {
		return "Аноним " + n.Tripcode
	}
	return strings.TrimSpace(n.Name + " " + n.Tripcode)
}

func (b *Bot) hide(ctx context.Context, chatID int64, m *message) bool {
	err := b.api.call(ctx, "deleteMessage", map[string]any{"chat_id": chatID, "message_id": m.ID}, nil)
	if err != nil {
		slog.WarnContext(ctx, "telegram: delete a message with a password", "err", err)
	}
	return err == nil
}
