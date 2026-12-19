// Package version compares version numbers the way 1.x did (PHP's version_compare).
package version

import (
	"cmp"
	"regexp"
	"strconv"
	"strings"
)

var release = regexp.MustCompile(`^v?\d+\.\d+\.\d+$`)

// Is says whether v is a released version: 1.4.2 or v1.4.2, not "latest" or "main".
func Is(v string) bool { return release.MatchString(v) }

// Bare is the version without a leading v.
func Bare(v string) string { return strings.TrimLeft(v, "v") }

var (
	separators = regexp.MustCompile(`[-_+]`)
	borders    = regexp.MustCompile(`(\d)([^\d.])|([^\d.])(\d)`)
)

func parts(v string) []string {
	v = separators.ReplaceAllString(Bare(v), ".")
	for borders.MatchString(v) { // 1.0rc2 → 1.0.rc.2
		v = borders.ReplaceAllString(v, "$1$3.$2$4")
	}
	return strings.FieldsFunc(v, func(r rune) bool { return r == '.' })
}

// rank orders the words in versions; a number lies between "rc" and "pl".
func rank(part string) int {
	if _, err := strconv.Atoi(part); err == nil {
		return 4
	}
	for i, words := range [][]string{{"dev"}, {"alpha", "a"}, {"beta", "b"}, {"RC", "rc", "c"}, {}, {"pl", "p"}} {
		for _, w := range words {
			if strings.HasPrefix(part, w) {
				return i
			}
		}
	}
	return -1
}

func comparePart(a, b string) int {
	x, errA := strconv.Atoi(a)
	y, errB := strconv.Atoi(b)
	if errA == nil && errB == nil {
		return cmp.Compare(x, y)
	}
	return cmp.Compare(rank(a), rank(b))
}

// Compare returns -1, 0 or 1. Suffixes such as -rc1 come before the version itself.
func Compare(a, b string) int {
	x, y := parts(a), parts(b)
	for i := range min(len(x), len(y)) {
		if c := comparePart(x[i], y[i]); c != 0 {
			return c
		}
	}
	switch {
	case len(x) > len(y):
		return tail(x[len(y)])
	case len(x) < len(y):
		return -tail(y[len(x)])
	}
	return 0
}

// tail is what one more part makes of a version: 1.0.1 is above 1.0, 1.0-rc1 below.
func tail(part string) int {
	if rank(part) >= 4 {
		return 1
	}
	return -1
}

// Major is the first number.
func Major(v string) int { return number(v, 0) }

func number(v string, i int) int {
	p := parts(v)
	if i >= len(p) {
		return 0
	}
	n, _ := strconv.Atoi(p[i])
	return n
}

// Pick returns the highest tag above current that the update policy allows ("" = none). "notify"
// and "all" allow every version.
func Pick(tags []string, current, policy string) string {
	best := ""
	for _, tag := range tags {
		if !Is(tag) || Compare(tag, current) <= 0 {
			continue
		}
		sameMajor := Major(tag) == Major(current)
		if (policy == "minor" || policy == "patch") && !sameMajor || policy == "patch" && number(tag, 1) != number(current, 1) {
			continue
		}
		if best == "" || Compare(tag, best) > 0 {
			best = tag
		}
	}
	return best
}
