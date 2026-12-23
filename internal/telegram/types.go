package telegram

import "strings"

type user struct {
	ID         int64  `json:"id"`
	IsBot      bool   `json:"is_bot"`
	FirstName  string `json:"first_name"`
	LastName   string `json:"last_name"`
	Username   string `json:"username"`
	ReadsGroup bool   `json:"can_read_all_group_messages"`
}

type chat struct {
	ID    int64  `json:"id"`
	Type  string `json:"type"`
	Title string `json:"title"`
}

type entity struct {
	Type          string `json:"type"`
	Offset        int    `json:"offset"`
	Length        int    `json:"length"`
	URL           string `json:"url,omitempty"`
	CustomEmojiID string `json:"custom_emoji_id,omitempty"`
}

type attachment struct {
	FileID    string      `json:"file_id"`
	UniqueID  string      `json:"file_unique_id"`
	FileName  string      `json:"file_name"`
	MimeType  string      `json:"mime_type"`
	Emoji     string      `json:"emoji"`
	Width     int         `json:"width"`
	Height    int         `json:"height"`
	Animated  bool        `json:"is_animated"`
	Video     bool        `json:"is_video"`
	Thumbnail *attachment `json:"thumbnail"`
}

type message struct {
	ID              int64        `json:"message_id"`
	TopicID         int64        `json:"message_thread_id"`
	InTopic         bool         `json:"is_topic_message"`
	From            *user        `json:"from"`
	SenderChat      *chat        `json:"sender_chat"`
	Chat            chat         `json:"chat"`
	Text            string       `json:"text"`
	Entities        []entity     `json:"entities"`
	Caption         string       `json:"caption"`
	CaptionEntities []entity     `json:"caption_entities"`
	Album           string       `json:"media_group_id"`
	Spoiler         bool         `json:"has_media_spoiler"`
	Photo           []attachment `json:"photo"`
	Video           *attachment  `json:"video"`
	Animation       *attachment  `json:"animation"`
	VideoNote       *attachment  `json:"video_note"`
	Sticker         *attachment  `json:"sticker"`
	Voice           *attachment  `json:"voice"`
	Audio           *attachment  `json:"audio"`
	Document        *attachment  `json:"document"`
	ReplyTo         *struct {
		ID int64 `json:"message_id"`
	} `json:"reply_to_message"`
	Quote *struct {
		Text   string `json:"text"`
		Manual bool   `json:"is_manual"`
	} `json:"quote"`
	Poll *struct {
		Question string `json:"question"`
		Options  []struct {
			Text string `json:"text"`
		} `json:"options"`
	} `json:"poll"`
	Dice *struct {
		Emoji string `json:"emoji"`
		Value int    `json:"value"`
	} `json:"dice"`
	MigrateTo int64 `json:"migrate_to_chat_id"`
}

type update struct {
	Reaction *reactionUpdate `json:"message_reaction"`
	Counts   *reactionUpdate `json:"message_reaction_count"`
	ID       int64           `json:"update_id"`
	Message  *message        `json:"message"`
}

// topic is 0 outside forum topics. Reply chains in ordinary groups also carry a thread id.
func (m *message) topic() int64 {
	if m.InTopic {
		return m.TopicID
	}
	return 0
}

// sender returns the id behind a message: a person, a channel or the group itself for hidden admins.
func (m *message) sender() (id int64, name string) {
	if m.SenderChat != nil {
		return m.SenderChat.ID, m.SenderChat.Title
	}
	return m.From.ID, strings.TrimSpace(m.From.FirstName + " " + m.From.LastName)
}

func (m *message) fromPerson() bool {
	return m.SenderChat != nil || (m.From != nil && !m.From.IsBot)
}

// command splits "/link@bot code" in the first line of a text or a caption. Commands for other bots return "".
func (m *message) command(botName string) (name, argument string) {
	line, _, _ := strings.Cut(m.Text+m.Caption, "\n")
	head, argument, _ := strings.Cut(line, " ")
	name, target, _ := strings.Cut(head, "@")
	if !strings.HasPrefix(name, "/") || (target != "" && !strings.EqualFold(target, botName)) {
		return "", ""
	}
	return name, strings.TrimSpace(argument)
}

// withoutFirstLine returns a copy without the line that held a command.
func (m *message) withoutFirstLine() *message {
	out := *m
	out.Text, out.Entities = cutLine(m.Text, m.Entities)
	out.Caption, out.CaptionEntities = cutLine(m.Caption, m.CaptionEntities)
	return &out
}

func cutLine(text string, entities []entity) (string, []entity) {
	line, rest, _ := strings.Cut(text, "\n")
	shift := units(line) + 1
	var kept []entity
	for _, e := range entities {
		if end := e.Offset + e.Length - shift; end > 0 {
			e.Offset = max(0, e.Offset-shift)
			e.Length = end - e.Offset
			kept = append(kept, e)
		}
	}
	return rest, kept
}

// isImage is false for animations, because Telegram stores them as video.
func (m *message) isImage() bool {
	return len(m.Photo) > 0 ||
		(m.Animation == nil && m.Document != nil && strings.HasPrefix(m.Document.MimeType, "image/"))
}

// file picks the media of a message.
func (m *message) file() (a *attachment, name string) {
	switch {
	case len(m.Photo) > 0:
		return &m.Photo[len(m.Photo)-1], "photo.jpg"
	case m.Animation != nil:
		return m.Animation, "animation.mp4"
	case m.Video != nil:
		return m.Video, "video.mp4"
	case m.VideoNote != nil:
		return m.VideoNote, "video.mp4"
	case m.Voice != nil:
		return m.Voice, "voice.ogg"
	case m.Audio != nil:
		return m.Audio, "audio.mp3"
	case m.Document != nil:
		return m.Document, "file"
	}
	return nil, ""
}

type reactionType struct {
	Kind  string `json:"type"`
	Emoji string `json:"emoji"`
}

func (r reactionType) symbol() string {
	switch r.Kind {
	case "emoji":
		return r.Emoji
	case "paid":
		return "⭐"
	case "custom_emoji":
		return "Кастомные"
	}
	return ""
}

type reactionUpdate struct {
	Chat      chat           `json:"chat"`
	MessageID int64          `json:"message_id"`
	User      *user          `json:"user"`
	ActorChat *chat          `json:"actor_chat"`
	New       []reactionType `json:"new_reaction"`
	Counts    []struct {
		Type  reactionType `json:"type"`
		Total int          `json:"total_count"`
	} `json:"reactions"`
}
