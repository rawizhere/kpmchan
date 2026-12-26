package telegram

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"

	"github.com/rawizhere/kpmchan/internal/board"
	"github.com/rawizhere/kpmchan/internal/markup"
	"github.com/rawizhere/kpmchan/internal/store"
)

// Limits of the Bot API.
const (
	maxText      = 4096
	maxCaption   = 1024
	maxPhoto     = 10 << 20
	maxPhotoSide = 10000
	maxRatio     = 20
	maxUpload    = 49 << 20
	maxAlbum     = 10
)

var errUnlinked = errors.New("the board has no chat")

// maxQuotes caps how many replied-to posts are quoted in one message.
const maxQuotes = 5

func (b *Bot) sendDue(ctx context.Context, l *lanes) error {
	taken := l.taken()
	due, err := b.Store.DueDeliveries(ctx)
	for _, d := range due {
		if !taken[d.ChatID] {
			l.start(d.ChatID, func() { b.deliver(ctx, d) })
		}
	}
	return err
}

func (b *Bot) deliver(ctx context.Context, d store.Delivery) {
	err := b.send(ctx, d)
	if ctx.Err() != nil {
		return
	}
	if err == nil {
		err = b.Store.FinishDelivery(ctx, d.ID)
	} else {
		slog.WarnContext(ctx, "telegram: board post", "delivery", d.ID, "err", err)
		if api, ok := errors.AsType[*APIError](err); ok && api.Parameters.MigrateTo != 0 {
			if moveErr := b.Store.MoveChat(ctx, d.ChatID, api.Parameters.MigrateTo); moveErr != nil {
				slog.ErrorContext(ctx, "telegram: move a chat", "err", moveErr)
			}
		}
		err = b.Store.PostponeDelivery(ctx, d.ID, plan(err, d.Attempts))
	}
	if err != nil && ctx.Err() == nil {
		slog.ErrorContext(ctx, "telegram: update the outbox", "delivery", d.ID, "err", err)
		pause(ctx, retryDelay(err, 0))
	}
}

// send skips the parts that the chat already has.
func (b *Bot) send(ctx context.Context, d store.Delivery) error {
	if d.Reaction != nil {
		return b.sendReaction(ctx, d)
	}
	if d.DeleteMessage != nil {
		err := b.api.call(ctx, "deleteMessage", map[string]any{"chat_id": d.ChatID, "message_id": *d.DeleteMessage}, nil)
		if refused(err) {
			slog.WarnContext(ctx, "telegram: delete a copy", "message", *d.DeleteMessage, "err", err)
			return nil
		}
		return err
	}
	post, err := b.Store.Post(ctx, *d.PostID)
	if errors.Is(err, board.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	parts, err := b.parts(ctx, d, post)
	// The board was unlinked after this delivery was read from the queue.
	if errors.Is(err, errUnlinked) {
		return nil
	}
	if err != nil {
		return err
	}
	pending := remaining(parts, &d)
	for len(pending) > 0 {
		p := pending[0]
		pending = pending[1:]
		sent, err := p.send(ctx, b)
		if refused(err) && len(p.files) > 0 && !p.document {
			pending = append(p.documents(), pending...)
			continue
		}
		if err != nil {
			return err
		}
		d.SentKeys = p.appendKeys(d.SentKeys)
		gone, err := b.Store.PartSent(ctx, d, sent)
		if err != nil || gone {
			return err
		}
	}
	return nil
}

// Match content across regrouped albums and repeated copies of the same file.
func remaining(parts []part, d *store.Delivery) []part {
	done := map[string]bool{}
	for _, key := range d.SentKeys {
		done[key] = true
	}
	legacy := len(d.SentKeys) == 0
	var pending []part
	for i, p := range parts {
		if done["text"] {
			p.text = nil
		}
		if done["sticker"] {
			p.sticker = ""
		}
		p.files = slices.DeleteFunc(p.files, func(f deliveryFile) bool { return done[f.key] })
		// Queues created before migration 11 only have a positional checkpoint.
		if legacy && i < d.PartsSent {
			d.SentKeys = p.appendKeys(d.SentKeys)
			continue
		}
		if p.text != nil || p.sticker != "" || len(p.files) > 0 {
			pending = append(pending, p)
		}
	}
	return pending
}

type deliveryFile struct {
	board.File
	key string
}

func (p part) appendKeys(keys []string) []string {
	if p.text != nil {
		keys = append(keys, "text")
	}
	if p.sticker != "" {
		keys = append(keys, "sticker")
	}
	for _, file := range p.files {
		keys = append(keys, file.key)
	}
	return keys
}

// A rejected album needs a separate acknowledgement for each fallback document.
func (p part) documents() []part {
	var out []part
	for i, f := range p.files {
		single := part{common: p.common, files: []deliveryFile{f}, url: p.url, document: true}
		if i == 0 && p.text != nil {
			single.text = p.text
		}
		out = append(out, single)
	}
	return out
}

// part is one request to Telegram.
type part struct {
	document bool
	common   map[string]any
	text     *rich
	files    []deliveryFile
	sticker  string
	url      string
	// originals keeps Telegram from compressing the pictures.
	originals bool
}

// nativeReply uses a Telegram reply only for a single opening reference; other answers become quotes.
func nativeReply(sections []section, inChat map[int64]int64) int64 {
	if len(sections) != 1 || len(sections[0].to) != 1 {
		return 0
	}
	id := sections[0].to[0]
	if inChat[id] == 0 {
		return 0
	}
	sections[0].to = nil
	return inChat[id]
}

func (b *Bot) parts(ctx context.Context, d store.Delivery, p board.Post) ([]part, error) {
	nodes := markup.Parse(p.Body)
	thread, err := b.Store.ThreadInfo(ctx, p.ThreadID)
	if err != nil {
		return nil, err
	}
	bridge, err := b.Store.Bridge(ctx, p.Board)
	if errors.Is(err, board.ErrNotFound) {
		return nil, errUnlinked
	}
	if err != nil {
		return nil, err
	}
	// The chat itself is the common thread, so plain posts there need neither a subject nor an answer to the first post.
	plain := !p.IsOP() && bridge.IsCommon(p.ThreadID)
	inChat, err := b.Store.ChatMessages(ctx, d.ChatID, append(markup.Refs(nodes), p.ThreadID))
	if err != nil {
		return nil, err
	}
	url := b.postURL(board.Link{PostID: p.ID, ThreadID: p.ThreadID, Board: p.Board})
	var files, skipped []board.File
	for _, f := range p.Files {
		if d.Media.Skips(f.Kind == board.KindImage) {
			skipped = append(skipped, f)
		} else {
			files = append(files, f)
		}
	}
	link := func(l board.Link) string {
		if url := messageURL(d.ChatID, inChat[l.PostID]); url != "" {
			return url
		}
		return b.postURL(l)
	}
	sections := split(nodes, p.Links)
	replyTo := nativeReply(sections, inChat)
	if replyTo == 0 && !p.IsOP() && !plain {
		replyTo = inChat[p.ThreadID]
	}
	subject := ""
	if replyTo == 0 && !plain {
		subject = thread.Subject
	}
	groups := group(files, d.Originals)
	common := address(d, replyTo)
	var stickerFileID string
	if p.StickerID != "" && !d.Media.Skips(true) {
		st, err := b.Store.Sticker(ctx, p.StickerID)
		if err != nil && !errors.Is(err, board.ErrNotFound) {
			return nil, err
		}
		stickerFileID = st.TelegramFileID
	}
	if stickerFileID != "" && p.Body == "" && len(files) == 0 && len(skipped) == 0 && subject == "" {
		return []part{{common: common, sticker: stickerFileID}}, nil
	}
	first := part{common: common, url: url, originals: d.Originals}
	first.text = b.header(p, url, subject, skipped)
	if p.StickerID != "" && d.Media.Skips(true) {
		first.text.write("\n")
		first.text.span("text_link", b.SiteURL+"/sticker/"+p.StickerID+".webp", "Стикер")
	}
	first.text.sections(p, sections, link)
	if len(groups) > 0 && first.text.size <= maxCaption && b.previewURL(first.text) == "" {
		first.files, groups = groups[0], groups[1:]
	} else {
		first.text.cut(maxText, url)
	}
	out := []part{first}
	for _, files := range groups {
		out = append(out, part{common: common, files: files, url: url, originals: d.Originals})
	}
	if stickerFileID != "" {
		out = append(out, part{common: common, sticker: stickerFileID})
	}
	return out, nil
}

// address says where a message goes and what it answers.
func address(d store.Delivery, replyTo int64) map[string]any {
	out := map[string]any{"chat_id": d.ChatID}
	if d.TopicID != 0 {
		out["message_thread_id"] = d.TopicID
	}
	if replyTo != 0 {
		out["reply_parameters"] = map[string]any{"message_id": replyTo, "allow_sending_without_reply": true}
	}
	return out
}

// header names the post and links to the skipped files. An empty subject is left out.
func (b *Bot) header(p board.Post, url, subject string, skipped []board.File) *rich {
	r := &rich{}
	if subject != "" {
		r.span("bold", "", subject)
		r.write("\n")
	}
	r.span("text_link", url, fmt.Sprintf("Пост №%d", p.ID))
	r.write(" · ")
	if icon, ok := board.FindIcon(p.Icon); ok && icon.EmojiID != "" {
		r.customEmoji(icon.EmojiID, board.IconFallback)
		r.write(" ")
	}
	if p.Author != "" {
		r.span("bold", "", p.Author)
	} else {
		r.write("Аноним")
	}
	if p.Tripcode != "" {
		r.write(" ")
		r.span("code", "", p.Tripcode)
	}
	if p.Capcode != "" {
		r.write(" · " + p.Capcode)
	}
	for _, f := range skipped {
		r.write("\n")
		b.fileLink(r, f)
	}
	return r
}

// messageURL works in supergroups only. Their ids start with -100, which the link leaves out.
func messageURL(chatID, messageID int64) string {
	const first = -1_000_000_000_000
	if chatID >= first || messageID == 0 {
		return ""
	}
	return fmt.Sprintf("https://t.me/c/%d/%d", first-chatID, messageID)
}

func isPhoto(f board.File) bool {
	long, short := max(f.Width, f.Height), min(f.Width, f.Height)
	return f.Kind == board.KindImage && f.Ext != "gif" && f.Size <= maxPhoto &&
		f.Width+f.Height <= maxPhotoSide && long <= short*maxRatio
}

// isOriginal picks pictures to send as documents. A document cannot hide its preview, so spoilers stay photos.
func isOriginal(f board.File) bool {
	return f.Kind == board.KindImage && f.Ext != "gif" && !f.Spoiler
}

// albumOf names the album a file can join. Telegram does not mix documents with photos and videos.
func albumOf(f board.File, originals bool) string {
	switch {
	case f.Size > maxUpload:
		return ""
	case originals && isOriginal(f):
		return "documents"
	case isPhoto(f), f.Ext == "mp4":
		return "visual"
	}
	return ""
}

// group puts neighbouring files into albums where Telegram allows it.
func group(files []board.File, originals bool) [][]deliveryFile {
	var out [][]deliveryFile
	occurrences := map[int64]int{}
	var size int64
	open := ""
	for _, f := range files {
		album := albumOf(f, originals)
		fits := album != "" && album == open && len(out[len(out)-1]) < maxAlbum && size+f.Size <= maxUpload
		if !fits {
			out = append(out, nil)
			size = 0
		}
		occurrences[f.ID]++
		key := fmt.Sprintf("file/%d/%d", f.ID, occurrences[f.ID])
		out[len(out)-1] = append(out[len(out)-1], deliveryFile{f, key})
		size += f.Size
		open = album
	}
	return out
}

type sentMessage struct {
	ID int64 `json:"message_id"`
}

func (p part) params(extra map[string]any) map[string]any {
	out := make(map[string]any, len(p.common)+len(extra)+2)
	for _, from := range []map[string]any{p.common, extra} {
		for k, v := range from {
			out[k] = v
		}
	}
	return out
}

// send falls back from an album or a photo to documents, and from a document to a link.
func (p part) send(ctx context.Context, b *Bot) ([]int64, error) {
	if p.sticker != "" {
		var m sentMessage
		err := b.api.call(ctx, "sendSticker", p.params(map[string]any{"sticker": p.sticker}), &m)
		return []int64{m.ID}, err
	}
	if len(p.files) == 0 {
		return p.sendText(ctx, b, p.text)
	}
	if !p.document {
		return p.sendFiles(ctx, b)
	}
	ids, err := p.sendDocument(ctx, b)
	if refused(err) {
		return p.sendLink(ctx, b)
	}
	return ids, err
}

func (b *Bot) previewURL(text *rich) string {
	if !b.Store.Settings().TelegramPreviews {
		return ""
	}
	return text.previewURL()
}

func (p part) sendText(ctx context.Context, b *Bot, text *rich) ([]int64, error) {
	var m sentMessage
	preview := map[string]any{"is_disabled": true}
	if target := b.previewURL(text); target != "" {
		preview = map[string]any{"url": target}
	}
	err := b.api.call(ctx, "sendMessage", p.params(map[string]any{
		"text": text.text.String(), "entities": text.trimmed(),
		"link_preview_options": preview,
	}), &m)
	return []int64{m.ID}, err
}

func (p part) caption(into map[string]any) {
	if p.text != nil {
		into["caption"], into["caption_entities"] = p.text.text.String(), p.text.trimmed()
	}
}

// describe returns the method and the media description of a file.
func describe(f board.File, originals bool) (method, kind string, params map[string]any) {
	params = map[string]any{}
	seconds := f.DurationMS / 1000
	switch {
	case originals && isOriginal(f):
		return "sendDocument", "document", params
	case isPhoto(f):
		method, kind = "sendPhoto", "photo"
	case f.Ext == "gif":
		return "sendAnimation", "animation", map[string]any{"has_spoiler": f.Spoiler}
	case f.Ext == "mp4":
		method, kind = "sendVideo", "video"
		params["width"], params["height"], params["duration"] = f.Width, f.Height, seconds
		params["supports_streaming"] = true
	case f.Ext == "mp3":
		return "sendAudio", "audio", map[string]any{"duration": seconds}
	case f.Ext == "ogg":
		return "sendVoice", "voice", map[string]any{"duration": seconds}
	default:
		return "sendDocument", "document", params
	}
	if f.Spoiler {
		params["has_spoiler"] = true
	}
	return method, kind, params
}

func (p part) sendFiles(ctx context.Context, b *Bot) ([]int64, error) {
	if len(p.files) == 1 {
		f := p.files[0]
		if f.Size > maxUpload {
			return p.sendLink(ctx, b)
		}
		method, kind, params := describe(f.File, p.originals)
		return p.sendOne(ctx, b, method, kind, params)
	}
	media := make([]map[string]any, len(p.files))
	inputs := make([]inputFile, len(p.files))
	for i, f := range p.files {
		_, kind, item := describe(f.File, p.originals)
		field := fmt.Sprintf("file%d", i)
		item["type"], item["media"] = kind, "attach://"+field
		if i == 0 {
			p.caption(item)
		}
		media[i] = item
		var err error
		if inputs[i], err = b.input(field, f.File); err != nil {
			return nil, err
		}
	}
	var sent []sentMessage
	if err := b.api.upload(ctx, "sendMediaGroup", p.params(map[string]any{"media": media}), inputs, &sent); err != nil {
		return nil, err
	}
	ids := make([]int64, len(sent))
	for i, m := range sent {
		ids[i] = m.ID
	}
	return ids, nil
}

func (p part) sendOne(ctx context.Context, b *Bot, method, field string, params map[string]any) ([]int64, error) {
	input, err := b.input(field, p.files[0].File)
	if err != nil {
		return nil, err
	}
	p.caption(params)
	var m sentMessage
	err = b.api.upload(ctx, method, p.params(params), []inputFile{input}, &m)
	return []int64{m.ID}, err
}

func (p part) sendDocument(ctx context.Context, b *Bot) ([]int64, error) {
	return p.sendOne(ctx, b, "sendDocument", "document", map[string]any{})
}

// sendLink is the last resort for a file that Telegram does not take.
func (p part) sendLink(ctx context.Context, b *Bot) ([]int64, error) {
	text := p.text
	if text == nil {
		text = &rich{}
	} else {
		text.write("\n")
	}
	b.fileLink(text, p.files[0].File)
	return p.sendText(ctx, b, text)
}

func (b *Bot) fileLink(to *rich, f board.File) {
	to.span("text_link", b.SiteURL+"/media/"+f.SourceName(), "Файл "+f.Name)
}

func (b *Bot) input(field string, f board.File) (inputFile, error) {
	path, err := b.Library.Source(f.SourceName())
	return inputFile{field: field, name: filepath.Base(f.Name), path: path}, err
}

func (b *Bot) sendReaction(ctx context.Context, d store.Delivery) error {
	id, err := b.Store.ReactionTarget(ctx, d)
	if err != nil || id == 0 {
		return err
	}
	reactions := []reactionType{}
	if *d.Reaction != "" {
		reactions = append(reactions, reactionType{Kind: "emoji", Emoji: *d.Reaction})
	}
	err = b.api.call(ctx, "setMessageReaction", map[string]any{
		"chat_id": d.ChatID, "message_id": id, "reaction": reactions,
	}, nil)
	if refused(err) {
		slog.WarnContext(ctx, "telegram: reaction refused", "message", id, "err", err)
		return nil
	}
	if err != nil {
		return err
	}
	return b.Store.RecordBotReaction(ctx, d.ChatID, id, *d.Reaction)
}
