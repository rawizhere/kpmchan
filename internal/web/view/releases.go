package view

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/rawizhere/kpmchan/internal/board"
)

var (
	monthsRU     = [...]string{"Январь", "Февраль", "Март", "Апрель", "Май", "Июнь", "Июль", "Август", "Сентябрь", "Октябрь", "Ноябрь", "Декабрь"}
	monthsOfRU   = [...]string{"января", "февраля", "марта", "апреля", "мая", "июня", "июля", "августа", "сентября", "октября", "ноября", "декабря"}
	longWeekdays = [...]string{"воскресенье", "понедельник", "вторник", "среда", "четверг", "пятница", "суббота"}
)

func monthName(ctx context.Context, m time.Month) string {
	if LangOf(ctx) == "en" {
		return m.String()
	}
	return monthsRU[m-1]
}

func dayName(ctx context.Context, day time.Time, year bool) string {
	if LangOf(ctx) == "en" {
		if year {
			return day.Format("January 2, 2006, Monday")
		}
		return day.Format("January 2, Monday")
	}
	text := fmt.Sprintf("%d %s", day.Day(), monthsOfRU[day.Month()-1])
	if year {
		text += " " + strconv.Itoa(day.Year())
	}
	return text + ", " + longWeekdays[day.Weekday()]
}

// pastReleases counts what already came out in the month that is still going on.
func pastReleases(found []board.Release, f board.ReleaseFilter, today time.Time) int {
	if f.Year != today.Year() || f.Month != today.Month() {
		return 0
	}
	next := slices.IndexFunc(found, func(r board.Release) bool { return !r.Day.Before(today) })
	if next < 0 {
		return len(found)
	}
	return next
}

func koreanHour(ctx context.Context, at time.Time) string {
	return at.In(board.Korea).Format("15:04") + " " + tr(ctx, "по Корее")
}

func filterTitle(ctx context.Context, f board.ReleaseFilter) string {
	var title string
	switch {
	case f.OneMonth():
		title = monthName(ctx, f.Month) + " " + strconv.Itoa(f.Year)
	case f.Month != 0:
		title = monthName(ctx, f.Month)
	case f.Year != 0:
		title = strconv.Itoa(f.Year)
	default:
		title = tr(ctx, "За всё время")
	}
	if f.Query != "" {
		return title + " · " + f.Query
	}
	return title
}

func choice(n int64) string {
	if n == 0 {
		return ""
	}
	return num(n)
}

func releaseYears(years []int, chosen int) []int {
	if chosen == 0 || slices.Contains(years, chosen) {
		return years
	}
	years = append(slices.Clone(years), chosen)
	slices.SortFunc(years, func(a, b int) int { return b - a })
	return years
}
