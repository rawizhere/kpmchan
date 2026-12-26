package view

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"time"

	"github.com/a-h/templ"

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

func releasesPath(f board.ReleaseFilter) templ.SafeURL {
	q := url.Values{}
	if f.Year != 0 {
		q.Set("year", strconv.Itoa(f.Year))
	}
	if f.Month != 0 {
		q.Set("month", strconv.Itoa(int(f.Month)))
	}
	if f.ArtistID != 0 {
		q.Set("artist", num(f.ArtistID))
	}
	return templ.SafeURL("/releases/?" + q.Encode())
}

func shiftMonth(f board.ReleaseFilter, by int) board.ReleaseFilter {
	at := time.Date(f.Year, f.Month+time.Month(by), 1, 0, 0, 0, 0, time.UTC)
	f.Year, f.Month = at.Year(), at.Month()
	return f
}

func anyTime(f board.ReleaseFilter) board.ReleaseFilter {
	return board.ReleaseFilter{ArtistID: f.ArtistID}
}

func filterTitle(ctx context.Context, f board.ReleaseFilter) string {
	switch {
	case f.Month != 0 && f.Year != 0:
		return monthName(ctx, f.Month) + " " + strconv.Itoa(f.Year)
	case f.Month != 0:
		return monthName(ctx, f.Month)
	case f.Year != 0:
		return strconv.Itoa(f.Year)
	}
	return tr(ctx, "За всё время")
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
