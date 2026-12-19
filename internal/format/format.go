// Package format writes times and sizes the way the pages show them. Times are stored in UTC and
// only converted here, so summer and winter time never shift stored data.
package format

import (
	"fmt"
	"math"
	"strings"
	"time"
	_ "time/tzdata"
)

// Zone is the display timezone, set once at the start.
var Zone = func() *time.Location {
	z, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		panic(err)
	}
	return z
}()

// Parse reads a time as the apps and the registry send it; zero when it is none.
func Parse(v string) time.Time {
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02T15:04", "2006-01-02"} {
		if t, err := time.Parse(layout, v); err == nil {
			return t.In(Zone)
		}
	}
	return time.Time{}
}

func show(t time.Time, layout, none string) string {
	if t.IsZero() {
		return none
	}
	return t.In(Zone).Format(layout)
}

func Date(t time.Time) string        { return show(t, "02.01.2006", "—") }
func DateTime(t time.Time) string    { return show(t, "02.01.2006 15:04", "—") }
func DateSeconds(t time.Time) string { return show(t, "02.01.2006 15:04:05", "—") }
func Clock(t time.Time) string       { return show(t, "15:04:05", "") }

// Number writes 1234567.5 as "1.234.567,5".
func Number(v float64, decimals int) string {
	whole, fraction, _ := strings.Cut(fmt.Sprintf("%.*f", decimals, math.Abs(v)), ".")
	var b strings.Builder
	if v < 0 && strings.Trim(whole+fraction, "0") != "" {
		b.WriteByte('-')
	}
	for i, digit := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(digit)
	}
	if fraction != "" {
		b.WriteString("," + fraction)
	}
	return b.String()
}

// Bytes writes a size with whole kilobytes: "12 KB", "3,4 MB".
func Bytes(n float64) string { return size(n, 2) }

// Size writes a size with one decimal from kilobytes on: "2,0 KB".
func Size(n int64) string { return size(float64(n), 1) }

func size(n float64, whole int) string {
	units := []string{"B", "KB", "MB", "GB", "TB", "PB"}
	i := 0
	for n >= 1024 && i < len(units)-1 {
		n /= 1024
		i++
	}
	decimals := 1
	if i < whole {
		decimals = 0
	}
	return Number(n, decimals) + " " + units[i]
}

// Uptime writes seconds as "3 T 4 Std", "4 Std 5 Min" or "5 Min".
func Uptime(seconds int64) string {
	d, h, m := seconds/86400, seconds%86400/3600, seconds%3600/60
	switch {
	case d > 0:
		return fmt.Sprintf("%d T %d Std", d, h)
	case h > 0:
		return fmt.Sprintf("%d Std %d Min", h, m)
	}
	return fmt.Sprintf("%d Min", m)
}
