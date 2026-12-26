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
	if lang != "en" {
		lang = "ru"
	}
	return context.WithValue(ctx, langKey{}, lang)
}

// LangOf returns "en" or "ru" (default).
func LangOf(ctx context.Context) string {
	if lang, ok := ctx.Value(langKey{}).(string); ok && lang == "en" {
		return "en"
	}
	return "ru"
}

// tr returns the English translation when ctx language is "en", otherwise ru.
func tr(ctx context.Context, ru string) string {
	if LangOf(ctx) != "en" {
		return ru
	}
	if en, ok := enStrings[ru]; ok {
		return en
	}
	return ru
}

// TranslateError maps known Russian board.Invalid messages to English when lang is "en".
func TranslateError(lang, msg string) string {
	if lang != "en" {
		return msg
	}
	if en, ok := enStrings[msg]; ok {
		return en
	}
	return msg
}

func plural(ctx context.Context, n int, one, few, many string) string {
	if LangOf(ctx) == "en" {
		enOne, enMany := enPlurals[one][0], enPlurals[one][1]
		if n == 1 {
			return strconv.Itoa(n) + " " + enOne
		}
		return strconv.Itoa(n) + " " + enMany
	}
	form := many
	switch {
	case n%100 >= 11 && n%100 <= 14:
	case n%10 == 1:
		form = one
	case n%10 >= 2 && n%10 <= 4:
		form = few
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

var enPlurals = map[string][2]string{
	"ответ":  {"reply", "replies"},
	"жалоба": {"report", "reports"},
}

var enStrings = map[string]string{
	// Navigation & layout
	"К содержанию": "Skip to content",
	"Доски":        "Boards",
	"Все доски":    "All boards",
	"Поиск":        "Search",
	"Язык":         "Language",
	"Сменить тему": "Toggle theme",
	"Анонимная имиджборда про кейпоп и всё остальное": "Anonymous imageboard about K-pop and everything else",
	"Досок пока нет. Админ создаёт их в ":             "No boards yet. An admin creates them in the ",
	"панели":           "panel",
	"Сейчас пишут":     "Active threads",
	"Лента всех досок": "All boards feed",
	"Общий каталог":    "Global catalog",
	"На главную":       "Home",

	// Board & catalog
	"Создать тред":     "New thread",
	"Вид доски":        "Board view",
	"Каталог":          "Catalog",
	"Вниз":             "Bottom",
	"Вверх":            "Top",
	"Страницы":         "Pages",
	"Тредов пока нет.": "No threads yet.",
	"чат в Telegram":   "Telegram chat",
	"закреп":           "sticky",
	"архив":            "archived",
	"закрыт":           "locked",
	"Открыть тред":     "Open thread",
	"Пропущено":        "Omitted",
	"Назад к ленте":    "Back to board",
	"Фильтр тредов…":   "Filter threads…",
	"Фильтр тредов":    "Filter threads",
	"Ответов":          "Replies",
	"Файлов":           "Files",
	"О":                "R",
	"Ф":                "F",
	"Назад":            "Back",
	"Навигация":        "Navigation",
	"Страницы треда":   "Thread pages",
	"Последние":        "Latest",
	"По треду":         "Thread controls",
	"Ответить":         "Reply",
	"Тред в архиве. Он удалится через неделю после закрытия.": "Thread is archived and will be removed a week after closing.",
	"Ответить в этот тред нельзя.":                            "Replies are closed in this thread.",

	// Post & form
	"Аноним":          "Anonymous",
	"выпало":          "hit",
	"мимо":            "miss",
	"ОП":              "OP",
	"Сайт":            "Web",
	"Реакции":         "Reactions",
	"Выбрать реакцию": "Add reaction",
	"Повторный выбор снимает реакцию":     "Click again to remove",
	"Нажми ещё раз, чтобы снять реакцию.": "Click again to remove.",
	"Аудио":             "Audio",
	"Спойлер":           "Spoiler",
	"Видео":             "Video",
	"Открыть":           "Open",
	"Действия с постом": "Post actions",
	"Имя, с трипкодом: имя#пароль": "Name, with tripcode: name#password",
	"Иконка":                   "Icon",
	"Без иконки":               "No icon",
	"Тема":                     "Subject",
	"Текст":                    "Comment",
	"Разметка":                 "Markup",
	">цитата":                  ">quote",
	"**жирный**":               "**bold**",
	"*курсив*":                 "*italic*",
	"~~зачёркнутый~~":          "~~strike~~",
	"||спойлер||":              "||spoiler||",
	"`код`":                    "`code`",
	"Скрыть под спойлер":       "Hide under spoiler",
	"Не поднимать тред (sage)": "Don't bump thread (sage)",
	"Показать должность":       "Show capcode",
	"Капча":                    "Captcha",
	"Цифры с картинки":         "Digits from image",
	"Прослушать":               "Listen",
	"Цифры":                    "Digits",
	"Пост не отправлен":        "Post not sent",
	"Файлы нужно выбрать заново.": "Please choose your files again.",
	"Вернуться в тред":            "Back to thread",
	"Пожаловаться":                "Report",
	"Причина":                     "Reason",
	"Отправить жалобу":            "Send report",
	"Удалить свой пост":           "Delete own post",
	"Работает в течение часа, из того же браузера.": "Works for 1 hour from the same browser.",
	"Удалить": "Delete",

	// Search
	"Текст или тема":             "Text or subject",
	"Текст поста или тема треда": "Post text or thread subject",
	"Где искать":                 "Scope",
	"В этом треде":               "In this thread",
	"Все публичные доски":        "All public boards",
	"Найти":                      "Search",
	"Ничего не найдено.":         "Nothing found.",
	"Более ранние результаты ↓":  "Older results ↓",

	// Errors
	"Капча введена неверно.":                      "Incorrect captcha.",
	"Напишите тему треда.":                        "Please enter a subject.",
	"Тема длиннее 100 символов.":                  "Subject is longer than 100 characters.",
	"Напишите текст или приложите файл.":          "Write a comment or attach a file.",
	"Текст длиннее 5000 символов.":                "Comment is longer than 5000 characters.",
	"В тексте больше 300 строк.":                  "Comment has more than 300 lines.",
	"Нет такой иконки.":                           "Unknown icon.",
	"Постинг временно закрыт.":                    "Posting is temporarily closed.",
	"Загрузка файлов выключена.":                  "File uploads are disabled.",
	"Слишком много файлов.":                       "Too many files.",
	"Тред в архиве, ответить нельзя.":             "Thread is archived.",
	"Тред закрыт.":                                "Thread is locked.",
	"Слишком много запросов. Подождите минуту.":   "Too many requests. Please wait a minute.",
	"Форма не читается. Обновите страницу.":       "Could not read form. Reload the page.",
	"На этой доске пишут только модераторы.":      "Only moderators can post on this board.",
	"Сервер перегружен. Попробуйте через минуту.": "The server is busy. Try again in a minute.",
	"Обработка файлов занята. Попробуйте позже.":  "File processing is busy. Try again later.",
	"Жалоба отправлена":                           "Report sent",
	"Жалобы отклонены":                            "Reports dismissed",
	"Модераторы её посмотрят.":                    "Moderators will review it.",
}
