package physio

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Dates are calendar days held as "YYYY-MM-DD" strings. That form sorts
// correctly as text, which is all most comparisons here need, and it carries no
// clock or zone to put a visit on the wrong day.
const iso = "2006-01-02"

// ParseDate checks a YYYY-MM-DD day and refuses one that does not exist, so
// 2026-02-30 is an error rather than quietly becoming March.
func ParseDate(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	t, err := time.Parse(iso, raw)
	if err != nil || t.Format(iso) != raw {
		return "", fmt.Errorf("%q is not a real date in YYYY-MM-DD form", raw)
	}
	return raw, nil
}

// Today is the calendar day of now in now's own zone. The server passes the
// clock at the moment of the request, so a page left open overnight cannot
// record against yesterday's "today".
func Today(now time.Time) string { return now.Format(iso) }

func addDays(day string, n int) string {
	t, _ := time.Parse(iso, day)
	return t.AddDate(0, 0, n).Format(iso)
}

func daysBetween(from, to string) int {
	a, _ := time.Parse(iso, from)
	b, _ := time.Parse(iso, to)
	return int(b.Sub(a).Hours() / 24)
}

// Currencies the tool knows how to write. Both have 100 minor units.
var currencies = map[string]bool{"INR": true, "PHP": true}

// ParseMoney reads an amount typed as "12000", "12,000.5" or "12000.50" into
// integer minor units (paise or centavos). It refuses a negative amount and a
// third decimal place rather than rounding it away.
func ParseMoney(raw string) (int64, error) {
	s := strings.ReplaceAll(strings.TrimSpace(raw), ",", "")
	if s == "" {
		return 0, fmt.Errorf("an amount is needed")
	}
	whole, frac, hasFrac := strings.Cut(s, ".")
	if whole == "" {
		whole = "0"
	}
	if hasFrac && (len(frac) == 0 || len(frac) > 2) {
		return 0, fmt.Errorf("%q: write an amount with at most two decimal places", raw)
	}
	for len(frac) < 2 {
		frac += "0"
	}
	if strings.ContainsAny(whole, "+-") || strings.ContainsAny(frac, "+-") {
		return 0, fmt.Errorf("%q is not an amount this tool accepts (no signs)", raw)
	}
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil || w > 1e12 {
		return 0, fmt.Errorf("%q is not an amount", raw)
	}
	f, err := strconv.ParseInt(frac, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%q is not an amount", raw)
	}
	return w*100 + f, nil
}

// FormatMoney writes minor units back as "INR 12,000.50".
func FormatMoney(minor int64, currency string) string {
	sign := ""
	if minor < 0 {
		sign, minor = "-", -minor
	}
	whole := strconv.FormatInt(minor/100, 10)
	var b strings.Builder
	for i, c := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	return fmt.Sprintf("%s %s%s.%02d", currency, sign, b.String(), minor%100)
}

// ProRata is price × part ÷ whole in minor units, rounded half up to the
// nearest minor unit. It is how the unused value of a package is shown.
func ProRata(price int64, part, whole int) int64 {
	if whole <= 0 || part <= 0 {
		return 0
	}
	num := price * int64(part)
	return (2*num + int64(whole)) / (2 * int64(whole))
}

// tenths reads a number typed with at most one decimal place into an integer
// count of tenths: "37.5" is 375, "-5" is -50. Measurements are compared as
// exact integers, never as binary floats.
func tenths(raw string) (int64, error) {
	s := strings.TrimSpace(raw)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	whole, frac, hasFrac := strings.Cut(s, ".")
	if whole == "" || (hasFrac && len(frac) != 1) || strings.ContainsAny(s, "+-") {
		return 0, fmt.Errorf("%q: write a number with at most one decimal place", raw)
	}
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil || w > 1e9 {
		return 0, fmt.Errorf("%q is not a number", raw)
	}
	var f int64
	if hasFrac {
		f, err = strconv.ParseInt(frac, 10, 64)
		if err != nil {
			return 0, fmt.Errorf("%q is not a number", raw)
		}
	}
	v := w*10 + f
	if neg {
		v = -v
	}
	return v, nil
}

func formatTenths(v int64) string {
	sign := ""
	if v < 0 {
		sign, v = "-", -v
	}
	if v%10 == 0 {
		return fmt.Sprintf("%s%d", sign, v/10)
	}
	return fmt.Sprintf("%s%d.%d", sign, v/10, v%10)
}

// Fold is how two spellings of one thing are recognised as the same: case,
// spaces and punctuation removed. "Knee flexion", "knee-flexion" and
// "KNEE FLEXION" all fold to "kneeflexion".
func Fold(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r > 127 {
			b.WriteRune(r)
		}
	}
	return b.String()
}
