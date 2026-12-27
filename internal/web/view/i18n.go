package view

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

type langKey struct{}

// WithLang attaches the visitor language ("ru" or "en") to ctx.
func WithLang(ctx context.Context, lang string) context.Context {
	if lang != "ru" {
		lang = "en"
	}
	return context.WithValue(ctx, langKey{}, lang)
}

// LangOf returns "ru" or "en" (default).
func LangOf(ctx context.Context) string {
	if lang, ok := ctx.Value(langKey{}).(string); ok && lang == "ru" {
		return "ru"
	}
	return "en"
}

func tr(ctx context.Context, en string) string {
	if LangOf(ctx) == "ru" {
		if ru, ok := ruStrings[en]; ok {
			return ru
		}
	}
	return en
}

func Format(lang, format string, args ...any) string {
	return fmt.Sprintf(Translate(lang, format), args...)
}

// Translate turns an English text made in Go code into Russian when lang is "ru".
func Translate(lang, msg string) string {
	if lang != "ru" {
		return msg
	}
	if ru, ok := ruStrings[msg]; ok {
		return ru
	}
	if until, reason, ok := strings.Cut(msg, " UTC. Reason: "); ok {
		return strings.Replace(until, "You are banned until ", "Вы забанены до ", 1) + " UTC. Причина: " + reason
	}
	return msg
}

func plural(ctx context.Context, n int, one string) string {
	forms := plurals[one]
	if LangOf(ctx) == "en" {
		if n == 1 {
			return "1 " + one
		}
		return strconv.Itoa(n) + " " + forms.many
	}
	form := forms.ru[2]
	switch {
	case n%100 >= 11 && n%100 <= 14:
	case n%10 == 1:
		form = forms.ru[0]
	case n%10 >= 2 && n%10 <= 4:
		form = forms.ru[1]
	}
	return strconv.Itoa(n) + " " + form
}

func fileSizeLang(ctx context.Context, n int64) string {
	if LangOf(ctx) == "en" {
		if n >= 1<<20 {
			return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
		}
		return fmt.Sprintf("%d KB", max(1, n>>10))
	}
	if n >= 1<<20 {
		return strings.Replace(fmt.Sprintf("%.1f МБ", float64(n)/(1<<20)), ".", ",", 1)
	}
	return fmt.Sprintf("%d КБ", max(1, n>>10))
}

var plurals = map[string]struct {
	many string
	ru   [3]string
}{
	"minute": {"minutes", [3]string{"минута", "минуты", "минут"}},
	"hour":   {"hours", [3]string{"час", "часа", "часов"}},
	"reply":  {"replies", [3]string{"ответ", "ответа", "ответов"}},
	"report": {"reports", [3]string{"жалоба", "жалобы", "жалоб"}},
	"vote":   {"votes", [3]string{"голос", "голоса", "голосов"}},
}

var ruStrings = map[string]string{
	"Added %d of %d videos.": "Добавлено видео: %d из %d.",
	"Rotate":                 "Повернуть",
	"YouTube is not responding. Try again later.":                 "YouTube сейчас не отвечает. Попробуйте позже.",
	"The author does not allow this video on other sites.":        "Автор запретил показ этого видео на других сайтах.",
	"This video was not found or is private.":                     "Видео не найдено или закрыто автором.",
	"Age-restricted videos do not open in the player.":            "Видео с ограничением по возрасту не открывается в плеере.",
	"Live streams and premieres are not supported yet.":           "Прямые эфиры и премьеры пока не поддерживаются.",
	"This playlist was not found or is private.":                  "Плейлист не найден или закрыт автором.",
	"None of the videos in this playlist can play here.":          "В плейлисте нет видео, которые можно показать в плеере.",
	"Only the room host can load playlists.":                      "Загружать плейлисты может только ведущий комнаты.",
	"Playlist import is disabled.":                                "Загрузка плейлистов выключена.",
	"You already have the maximum number of videos in the queue.": "В очереди уже максимум ваших видео.",
	"No videos from the playlist could be added to the queue.":    "Ни одно видео из плейлиста не подошло для очереди.",
	"Paste a link to a YouTube playlist.":                         "Вставьте ссылку на плейлист YouTube.",
	"Load a whole YouTube playlist":                               "Загрузить весь плейлист YouTube",
	"Up next":                                                     "Дальше",
	"Clear mine":                                                  "Очистить мои",
	"Shuffle mine":                                                "Перемешать мои",
	"Shuffle my queued videos":                                    "Перемешать мои видео в очереди",
	"Viewers now":                                                 "Зрителей сейчас",
	"Clear my queued videos":                                      "Очистить мои видео из очереди",
	"Show more":                                                   "Показать ещё",
	"Load":                                                        "Загрузить",
	"Enter at least 2 characters to search.":                      "Введите хотя бы 2 символа для поиска.",
	"You have reached the queue limit. Wait until one of your videos starts.":                      "Достигнут лимит ваших видео в очереди. Подождите, пока одно из них начнётся.",
	"Only the host adds videos in this room.":                                                      "В этой комнате видео ставит только ведущий.",
	"This video is longer than the room allows.":                                                   "Видео длиннее, чем разрешено в этой комнате.",
	"Only people who have the room open can vote.":                                                 "Голосовать могут только те, у кого открыта комната.",
	"You cannot vote for your own video.":                                                          "За своё видео голосовать нельзя.",
	"This video is already in the queue or played recently. The host limits repeats in this room.": "Это видео уже в очереди или недавно играло. Ведущий комнаты ограничил повторы.",
	"This video is no longer playing.":                                                             "Это видео уже не играет.",
	"Could not send the post.":                                                                     "Не удалось отправить пост.",
	"Pick a video length from the list.":                                                           "Выберите длину видео из списка.",
	"Paste a link to a YouTube video.":                                                             "Вставьте ссылку на видео YouTube.",
	"Rooms need a YouTube Data API key. Set YOUTUBE_API_KEY and restart the site.":                 "Комнатам нужен ключ YouTube Data API. Укажите его в YOUTUBE_API_KEY и перезапустите сайт.",
	"Watch YouTube together and chat":                                                              "Общий просмотр YouTube с чатом",
	"In the shared room everyone takes turns adding videos, up to 15 minutes each.":                "Общая комната: видео добавляют все по очереди, каждое до 15 минут.",
	"All rooms":                       "Все комнаты",
	"No room is playing a video now.": "Сейчас ни в одной комнате не идёт видео.",
	"Shared room":                     "Общая",
	"Message":                         "Сообщение",
	"Name, formatting":                "Имя, оформление",
	"Rooms":                           "Комнаты",
	"Rooms, people are watching now":  "Комнаты, сейчас смотрят",
	"Watching now":                    "Сейчас смотрят",
	"Back to the room":                "Вернуться в комнату",
	"Only the host adds videos here.": "Видео здесь ставит только ведущий.",
	"Video not added":                 "Видео не добавлено",
	"Forward 15 seconds":              "Вперёд на 15 секунд",
	"Back 15 seconds":                 "Назад на 15 секунд",
	"Everyone takes turns":            "Все по очереди",
	"Close":                           "Закрыть",
	"Repeats":                         "Повтор видео",
	"Allowed":                         "Разрешён",
	"Only after":                      "Не раньше чем через",
	"Choose how often a video may repeat from the list.": "Выберите повтор видео из списка.",
	"Move to the top":    "Поставить первым",
	"Move to the bottom": "Поставить последним",
	"Move up":            "Переместить выше",
	"Move down":          "Переместить ниже",
	"The video cannot move in that direction.": "Видео нельзя переместить в эту сторону.",
	"All":                              "Вся",
	"Mine":                             "Моя",
	"You have no videos in the queue.": "В очереди нет ваших видео.",
	"Queue":                            "Очередь",
	"The queue is empty.":              "В очереди пока пусто.",
	"Longest video":                    "Длина видео, не больше",
	"For everyone":                     "Для всех",
	"Add":                              "Добавить",
	"You":                              "Вы",
	"Viewers":                          "Зрителей",
	"No rooms yet.":                    "Комнат пока нет.",
	"Room not created":                 "Комната не создана",
	"Who adds videos":                  "Кто ставит видео",
	"Room name":                        "Название",
	"Find a room":                      "Найти комнату",
	"Find a room…":                     "Найти комнату…",
	"Like":                             "Нравится",
	"Nothing is playing":               "Ничего не играет",
	"The queue is empty. Add a video and it starts right away.": "Очередь пуста. Добавьте видео, и оно сразу начнётся.",
	"Pause":                          "Пауза",
	"paused":                         "пауза",
	"First video":                    "Первое видео",
	"First video or playlist":        "Первое видео или плейлист",
	"You cannot write in this room.": "Писать в эту комнату нельзя.",
	"Player":                         "Плеер",
	"Add a name":                     "Указать имя",
	"added by":                       "поставил",
	"Resume":                         "Продолжить",
	"Skip":                           "Пропустить",
	"Watch together":                 "Смотреть вместе",
	"Create a room":                  "Создать комнату",
	"YouTube link":                   "Ссылка на YouTube",
	"Quiet rooms":                    "Тихие комнаты",
	"Only the host":                  "Только ведущий",
	"Remove from the queue":          "Убрать из очереди",
	"Chat width":                     "Ширина чата",
	"Drag to resize the chat. Double-click to reset.": "Потяните, чтобы изменить ширину чата. Двойной щелчок вернёт обычную.",
	"Room chat":       "Чат комнаты",
	"Skip to content": "К содержанию",
	"Boards":          "Доски",
	"All boards":      "Все доски",
	"Search":          "Поиск",
	"Language":        "Язык",
	"Work mode":       "Рабочий режим",
	"Gallery":         "Галерея",
	"Toggle theme":    "Сменить тему",
	"Anonymous imageboard about K-pop and everything else": "Анонимная имиджборда про кейпоп и всё остальное",
	"No boards yet. An admin creates them in the ":         "Досок пока нет. Админ создаёт их в ",
	"panel":           "панели",
	"Active threads":  "Сейчас пишут",
	"All boards feed": "Лента всех досок",
	"Global catalog":  "Общий каталог",
	"Home":            "На главную",
	"New thread":      "Создать тред",
	"Board view":      "Вид доски",
	"Catalog":         "Каталог",
	"Bottom":          "Вниз",
	"Top":             "Вверх",
	"Pages":           "Страницы",
	"No threads yet.": "Тредов пока нет.",
	"Telegram chat":   "чат в Telegram",
	"sticky":          "закреп",
	"archived":        "архив",
	"locked":          "закрыт",
	"Open thread":     "Открыть тред",
	"Omitted":         "Пропущено",
	"Back to board":   "Назад к ленте",
	"Filter threads…": "Фильтр тредов…",
	"Filter threads":  "Фильтр тредов",
	"Replies":         "Ответов",
	"Files":           "Файлов",
	"R":               "О",
	"F":               "Ф",
	"Back":            "Назад",
	"Navigation":      "Навигация",
	"Thread pages":    "Страницы треда",
	"Latest":          "Последние",
	"Thread controls": "По треду",
	"Reply":           "Ответить",
	"This thread is archived. It will be deleted a week after it was closed.": "Тред в архиве. Он удалится через неделю после закрытия.",
	"You cannot reply in this thread.":                                        "Ответить в этот тред нельзя.",
	"Anonymous":                                                               "Аноним",
	"hit":                                                                     "выпало",
	"miss":                                                                    "мимо",
	"OP":                                                                      "ОП",
	"Web":                                                                     "Сайт",
	"Reactions":                                                               "Реакции",
	"Add reaction":                                                            "Выбрать реакцию",
	"Click again to remove":                                                   "Повторный выбор снимает реакцию",
	"Click again to remove.":                                                  "Нажмите ещё раз, чтобы снять реакцию.",
	"Audio":                                                                   "Аудио",
	"Spoiler":                                                                 "Спойлер",
	"Archive":                                                                 "Архив",
	"Save":                                                                    "Сохранить",
	"Settings":                                                                "Настройки",
	"Rooms:":                                                                  "Комнат:",
	"Room settings":                                                           "Настройки комнаты",
	"Archive room":                                                            "Архивировать комнату",
	"Move to archive":                                                         "В архив",
	"The room stays in the list, and people can read it. Nobody can write or add videos. You cannot reopen it.": "Комната останется в списке, и её можно будет читать. Писать и добавлять видео будет нельзя. Вернуть комнату из архива нельзя.",
	"This room is archived. You can read it, but not write or add videos.":                                      "Комната в архиве. Её можно читать, но нельзя писать и добавлять видео.",
	"Room videos":        "Видео комнаты",
	"Enter a room name.": "Напишите название комнаты.",
	"The name is longer than 100 characters.": "Название длиннее 100 символов.",
	"Video":                              "Видео",
	"Has sound":                          "Есть звук",
	"Format":                             "Формат",
	"Open":                               "Открыть",
	"Post actions":                       "Действия с постом",
	"Name, with tripcode: name#password": "Имя, с трипкодом: имя#пароль",
	"Icon":                               "Иконка",
	"No icon":                            "Без иконки",
	"Subject":                            "Тема",
	"Comment":                            "Текст",
	"Markup":                             "Разметка",
	">quote":                             ">цитата",
	"**bold**":                           "**жирный**",
	"*italic*":                           "*курсив*",
	"~~strike~~":                         "~~зачёркнутый~~",
	"||spoiler||":                        "||спойлер||",
	"`code`":                             "`код`",
	"Hide under spoiler":                 "Скрыть под спойлер",
	"Don't bump the thread (sage)":       "Не поднимать тред (sage)",
	"Show capcode":                       "Показать должность",
	"Captcha":                            "Капча",
	"Digits from image":                  "Цифры с картинки",
	"Listen":                             "Прослушать",
	"New picture":                        "Другая картинка",
	"Digits":                             "Цифры",
	"Post not sent":                      "Пост не отправлен",
	"Choose your files again.":           "Файлы нужно выбрать заново.",
	"Back to thread":                     "Вернуться в тред",
	"Report":                             "Пожаловаться",
	"Reason":                             "Причина",
	"Send report":                        "Отправить жалобу",
	"Delete my post":                     "Удалить свой пост",
	"Works for 1 hour from the same browser.": "Можно в течение часа из того же браузера.",
	"Delete":                      "Удалить",
	"Text or subject":             "Текст или тема",
	"Post text or thread subject": "Текст поста или тема треда",
	"Scope":                       "Где искать",
	"In this thread":              "В этом треде",
	"All public boards":           "Все публичные доски",
	"Nothing found.":              "Ничего не найдено.",
	"Older results ↓":             "Более ранние результаты ↓",
	"Releases":                    "Релизы",
	"Upcoming releases":           "Ближайшие релизы",
	"All releases":                "Все релизы",
	"Artist":                      "Артист",
	"Artist, album or track":      "Артист, альбом или трек",
	"Month":                       "Месяц",
	"Year":                        "Год",
	"All artists":                 "Все артисты",
	"All months":                  "Все месяцы",
	"All years":                   "Все годы",
	"Show":                        "Показать",
	"Current month":               "Текущий месяц",
	"Filter":                      "Фильтр",
	"Earlier this month":          "Ранее в этом месяце",
	"KST":                         "по Корее",
	"today":                       "сегодня",
	"time not announced":          "время не объявлено",
	"Track:":                      "Трек:",
	"Source":                      "Источник",
	"No releases found.":          "Релизов не нашлось.",
	"Releases are still loading.": "Релизы ещё загружаются.",
	"All time":                    "За всё время",
	"Not all releases are shown. Narrow the filter.": "Показаны не все релизы. Уточните фильтр.",
	"Data and covers:": "Данные и обложки:",
	"updated":          "обновлено",
	"K-pop releases by date: albums, singles and pre-releases.": "Релизы k-pop по датам: альбомы, синглы и пре-релизы.",
	"Incorrect captcha.":                                          "Капча введена неверно.",
	"Enter a subject.":                                            "Напишите тему треда.",
	"Subject is longer than 100 characters.":                      "Тема длиннее 100 символов.",
	"Write a comment or attach a file.":                           "Напишите текст или приложите файл.",
	"Comment is longer than 5000 characters.":                     "Текст длиннее 5000 символов.",
	"Comment has more than 300 lines.":                            "В тексте больше 300 строк.",
	"Unknown icon.":                                               "Нет такой иконки.",
	"Posting is temporarily closed.":                              "Постинг временно закрыт.",
	"File uploads are disabled.":                                  "Загрузка файлов выключена.",
	"Too many files.":                                             "Слишком много файлов.",
	"This thread is archived. You cannot reply.":                  "Тред в архиве, ответить нельзя.",
	"This thread is locked.":                                      "Тред закрыт.",
	"Too many requests. Wait a minute.":                           "Слишком много запросов. Подождите минуту.",
	"Could not read the form. Reload the page.":                   "Форма не читается. Обновите страницу.",
	"Only moderators can post on this board.":                     "На этой доске пишут только модераторы.",
	"The server is busy. Try again in a minute.":                  "Сервер перегружен. Попробуйте через минуту.",
	"File processing is busy. Try again later.":                   "Обработка файлов занята. Попробуйте позже.",
	"Report sent":                                                 "Жалоба отправлена",
	"Reports dismissed":                                           "Жалобы отклонены",
	"Moderators will review it.":                                  "Модераторы её посмотрят.",
	"The name is longer than %d characters.":                      "Имя длиннее %d символов.",
	"The file is larger than %d MB.":                              "Файл больше %d МБ.",
	"The sticker is larger than 2 MB.":                            "Стикер больше 2 МБ.",
	"You can attach up to %d files per post.":                     "Файлов в посте может быть не больше %d.",
	"Too fast. Wait %d s.":                                        "Слишком часто. Подождите %d с.",
	"Animated WebP is not supported. Upload a GIF or WebM.":       "Анимированный WebP не поддерживается, загрузите GIF или WebM.",
	"The file is damaged or cannot be read.":                      "Файл повреждён или не читается.",
	"Video and audio are disabled. You can attach only pictures.": "Видео и аудио выключены, можно приложить только картинки.",
	"The resolution is too high.":                                 "Слишком большое разрешение.",
	"You can attach JPEG, PNG, GIF, WebP, MP4, WebM, MKV, AVI, WMV, FLV, MP3 and OGG.": "Можно приложить JPEG, PNG, GIF, WebP, MP4, WebM, MKV, AVI, WMV, FLV, MP3 и OGG.",
	"Stickers are disabled.":                                          "Стикеры выключены.",
	"This sticker does not exist.":                                    "Такого стикера нет.",
	"This file is banned.":                                            "Этот файл запрещён.",
	"You can delete your post only within an hour.":                   "Удалить свой пост можно в течение часа.",
	"This is not your post, or your cookie has changed.":              "Это не ваш пост или cookie уже другой.",
	"The thread already has replies. Only a moderator can delete it.": "В треде уже есть ответы, удалить его может только модератор.",
	"Too many reports. Try again in an hour.":                         "Слишком много жалоб. Попробуйте через час.",
	"The reason must have 1 to 200 characters.":                       "Причина: от 1 до 200 символов.",
	"This reaction does not exist.":                                   "Нет такой реакции.",
	"The search text is longer than 120 characters.":                  "Запрос длиннее 120 символов.",
	"The search took too long. Use a more specific text.":             "Поиск занял слишком много времени. Уточните запрос.",
	"The files are too large.":                                        "Файлы слишком большие.",
	"This page does not exist. The thread may have been deleted.":     "Такой страницы нет. Возможно, тред удалён.",
	"You do not have access.":                                         "Недостаточно прав.",
	"Solve the captcha.":                                              "Введите капчу.",
	"The request was cancelled.":                                      "Запрос прерван.",
	"Server error. Try again.":                                        "Ошибка сервера. Попробуйте ещё раз.",
	"Something went wrong":                                            "Не получилось",
	"Not found":                                                       "Не найдено",
	"Post #%d":                                                        "Пост №%d",
	"Poll":                                                            "Опрос",
	"#poll Question | Option 1 | Option 2":                            "#poll Вопрос | Вариант 1 | Вариант 2",
	"Video from a link (TikTok, Shorts, X)":                           "Видео по ссылке (TikTok, Shorts, X)",
	"Rotation":                                                        "Поворот",
	"A post can have only one poll.":                                  "В посте может быть только один опрос.",
	"Enter a poll question.":                                          "Укажите вопрос опроса.",
	"The poll question is longer than %d characters.":                 "Вопрос опроса длиннее %d символов.",
	"A poll must have between %d and %d options.":                     "В опросе должно быть от %d до %d вариантов.",
	"A poll option cannot be empty.":                                  "Вариант опроса не может быть пустым.",
	"A poll option is longer than %d characters.":                     "Вариант опроса длиннее %d символов.",
	"Choose a poll option.":                                           "Выберите вариант ответа.",
	"This poll option does not exist.":                                "Вариант опроса не найден.",
	"Video uploads by link are disabled.":                             "Загрузка видео по ссылке выключена.",
	"Only TikTok, YouTube Shorts and X links are supported.":          "Поддерживаются только ссылки на TikTok, YouTube Shorts и X.",
	"The server does not download files from this address.":           "Сервер не скачивает файлы с этого адреса.",
	"The server is not set up to download from links.":                "На сервере не настроено скачивание по ссылке.",
	"Could not download the video from the link.":                     "Не удалось скачать видео по ссылке.",
	"The video took too long to download.":                            "Видео по ссылке скачивалось слишком долго.",
	"Video rotation must be 0, 90, 180 or 270 degrees.":               "Поворот видео: 0, 90, 180 или 270 градусов.",
	"Janitor":     "Уборщик",
	"Moderator":   "Модератор",
	"Board owner": "Владелец доски",
	"Admin":       "Админ",
}
