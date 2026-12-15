package sepaxml

import "time"

const isoDateLayout = "2006-01-02"

// Date represents a calendar date without a time or timezone. Its zero value is unset.
type Date struct {
	year  int
	month time.Month
	day   int
}

// NewDate constructs an ISO calendar date, for example NewDate(2028, time.February, 29).
func NewDate(year int, month time.Month, day int) (Date, error) {
	if year < 1 || year > 9999 || month < time.January || month > time.December || day < 1 || day > 31 ||
		time.Date(year, month, day, 0, 0, 0, 0, time.UTC).Day() != day {
		return Date{}, problem(ErrInvalidArgument, "Date", "must be a valid ISO calendar date")
	}
	return Date{year, month, day}, nil
}

// ParseDate parses a strict YYYY-MM-DD date, for example "2026-06-15".
func ParseDate(s string) (Date, error) {
	if len(s) == 10 && s[4] == '-' && s[7] == '-' &&
		allBytes(s[:4], asciiDigit) && allBytes(s[5:7], asciiDigit) && allBytes(s[8:], asciiDigit) {
		return NewDate(number(s[:4]), time.Month(number(s[5:7])), number(s[8:]))
	}
	return Date{}, problem(ErrInvalidArgument, "Date", "must use YYYY-MM-DD")
}

// ParseFlexibleDate also accepts DD.MM.YYYY, for example "15.06.2026".
func ParseFlexibleDate(s string) (Date, error) {
	if len(s) == 10 && s[2] == '.' && s[5] == '.' {
		return ParseDate(s[6:] + "-" + s[3:5] + "-" + s[:2])
	}
	return ParseDate(s)
}

// DateFromTime uses the calendar date in t's location, or zero for a year outside 1–9999.
func DateFromTime(t time.Time) Date {
	year, month, day := t.Date()
	date, _ := NewDate(year, month, day)
	return date
}

func (d Date) time() time.Time { return time.Date(d.year, d.month, d.day, 0, 0, 0, 0, time.UTC) }

// IsZero reports whether the date is unset.
func (d Date) IsZero() bool { return d.year == 0 }

// AddDays shifts a date by calendar days. An unset or out-of-range result is zero.
func (d Date) AddDays(days int) Date {
	if d.IsZero() || days < -366*9999 || days > 366*9999 {
		return Date{}
	}
	return DateFromTime(d.time().AddDate(0, 0, days))
}

// Year returns the calendar year.
func (d Date) Year() int { return d.year }

// Month returns the calendar month.
func (d Date) Month() time.Month { return d.month }

// Day returns the day of the month.
func (d Date) Day() int { return d.day }

// String returns YYYY-MM-DD, or the empty string for an unset date.
func (d Date) String() string { return d.Format(isoDateLayout) }

// Format formats the date with a Go time layout, for example "02.01.2006".
func (d Date) Format(layout string) string {
	if d.IsZero() {
		return ""
	}
	return d.time().Format(layout)
}
