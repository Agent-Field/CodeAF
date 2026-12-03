package topics

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

// When reads an absolute time out of a slot value, against ref (when the
// signal happened, in its zone): an RFC3339 time or date, or a day and month
// with an optional weekday, year and clock time ("Tue 1 Dec 11:59 PM ET",
// "30 Nov", "Dec 1, 2026 18:05"). A value without a year takes the year that
// puts it nearest to ref. A zone word is read as ref's zone. A date alone
// is the end of that day. ok is false when the value names no date.
func When(value string, ref time.Time) (time.Time, bool) {
	v := strings.TrimSpace(value)
	loc := ref.Location()
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04", "2006-01-02 15:04"} {
		if t, err := time.ParseInLocation(layout, v, loc); err == nil {
			return t, true
		}
	}
	if t, err := time.ParseInLocation("2006-01-02", firstWord(v), loc); err == nil {
		return endOfDay(t), true
	}
	day, month, year, ok := dayMonth(v)
	if !ok {
		return time.Time{}, false
	}
	if year == 0 {
		year = nearestYear(day, month, ref)
	}
	t := time.Date(year, month, day, 0, 0, 0, 0, loc)
	if t.Day() != day {
		return time.Time{}, false // no such day ("31 Feb")
	}
	if h, m, ok := clock(v); ok {
		return time.Date(year, month, day, h, m, 0, 0, loc), true
	}
	return endOfDay(t), true
}

func firstWord(s string) string {
	if f := strings.Fields(s); len(f) > 0 {
		return strings.TrimRight(f[0], ",.;")
	}
	return ""
}

func endOfDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 23, 59, 0, 0, t.Location())
}

var months = map[string]time.Month{"jan": 1, "feb": 2, "mar": 3, "apr": 4, "may": 5, "jun": 6, "jul": 7, "aug": 8, "sep": 9, "oct": 10, "nov": 11, "dec": 12}

var (
	dayThenMonth = regexp.MustCompile(`(?i)\b(\d{1,2})(?:st|nd|rd|th)?\s+(jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)[a-z]*\.?(?:,?\s+(\d{4}))?\b`)
	monthThenDay = regexp.MustCompile(`(?i)\b(jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)[a-z]*\.?\s+(\d{1,2})(?:st|nd|rd|th)?\b(?:,?\s+(\d{4}))?`)
	clockRe      = regexp.MustCompile(`(?i)\b(\d{1,2})(?::(\d{2}))?\s*(am|pm)\b|\b(\d{1,2}):(\d{2})\b`)
)

func dayMonth(v string) (int, time.Month, int, bool) {
	if m := dayThenMonth.FindStringSubmatch(v); m != nil {
		d, _ := strconv.Atoi(m[1])
		y, _ := strconv.Atoi(m[3])
		return d, months[strings.ToLower(m[2])], y, d >= 1 && d <= 31
	}
	if m := monthThenDay.FindStringSubmatch(v); m != nil {
		d, _ := strconv.Atoi(m[2])
		y, _ := strconv.Atoi(m[3])
		return d, months[strings.ToLower(m[1])], y, d >= 1 && d <= 31
	}
	return 0, 0, 0, false
}

func clock(v string) (int, int, bool) {
	m := clockRe.FindStringSubmatch(v)
	switch {
	case m == nil:
		return 0, 0, false
	case m[3] != "":
		h, _ := strconv.Atoi(m[1])
		mi, _ := strconv.Atoi(m[2])
		if h < 1 || h > 12 || mi > 59 {
			return 0, 0, false
		}
		h %= 12
		if strings.EqualFold(m[3], "pm") {
			h += 12
		}
		return h, mi, true
	default:
		h, _ := strconv.Atoi(m[4])
		mi, _ := strconv.Atoi(m[5])
		if h > 23 || mi > 59 {
			return 0, 0, false
		}
		return h, mi, true
	}
}

// nearestYear is the year that puts day/month nearest to ref.
func nearestYear(day int, month time.Month, ref time.Time) int {
	best, bestGap := ref.Year(), time.Duration(1<<62)
	for _, y := range []int{ref.Year() - 1, ref.Year(), ref.Year() + 1} {
		gap := time.Date(y, month, day, 12, 0, 0, 0, ref.Location()).Sub(ref)
		if gap < 0 {
			gap = -gap
		}
		if gap < bestGap {
			best, bestGap = y, gap
		}
	}
	return best
}

// relativeDay is a day word that means something else tomorrow.
var relativeDay = regexp.MustCompile(`(?i)\b(today|tonight|tomorrow|yesterday)\b`)

// Absolute rewrites the relative day words in a slot value as the day they
// meant at ref ("today 4:20 PM" → "Sun 29 Nov 4:20 PM"): a stored value
// stays true after the day it was written. Rendering it relative is the
// reader's job.
func Absolute(value string, ref time.Time) string {
	return relativeDay.ReplaceAllStringFunc(value, func(w string) string {
		day := ref
		switch strings.ToLower(w) {
		case "tomorrow":
			day = ref.AddDate(0, 0, 1)
		case "yesterday":
			day = ref.AddDate(0, 0, -1)
		}
		s := day.Format("Mon 2 Jan")
		if strings.EqualFold(w, "tonight") {
			s += " evening"
		}
		return s
	})
}
