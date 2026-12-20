package demo

import (
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The writes of the demo take values from request bodies the way the apps do: whatever comes, it is read as
// text, number or list, never rejected.

// adString is a value as text: numbers without a fraction have none, true is "1", false and null are empty.
func adString(v any) string {
	switch v := v.(type) {
	case nil:
		return ""
	case string:
		return v
	case bool:
		if v {
			return "1"
		}
		return ""
	case float64:
		return adFloat(v, 14, "E")
	}
	return "Array"
}

// adTruthy tells whether a value counts as set: not empty, not zero, not "0".
func adTruthy(v any) bool {
	switch v := v.(type) {
	case nil:
		return false
	case bool:
		return v
	case float64:
		return v != 0
	case string:
		return v != "" && v != "0"
	case []any:
		return len(v) > 0
	case M:
		return len(v) > 0
	}
	return true
}

var adNumber = regexp.MustCompile(`^\s*[+-]?(\d+(\.\d*)?|\.\d+)([eE][+-]?\d+)?`)

// adInt is a value as a whole number, cut towards zero.
func adInt(v any) int64 {
	switch v := v.(type) {
	case float64:
		return int64(v)
	case bool:
		if v {
			return 1
		}
	case string:
		f, _ := strconv.ParseFloat(strings.TrimSpace(adNumber.FindString(v)), 64)
		return int64(f)
	}
	return 0
}

// adList is the values of a list, of an object (by key), or the value itself.
func adList(v any) []any {
	switch v := v.(type) {
	case nil:
		return []any{}
	case []any:
		return v
	case M:
		out := []any{}
		for _, key := range slices.Sorted(maps.Keys(v)) {
			out = append(out, v[key])
		}
		return out
	}
	return []any{v}
}

// adArray is a value as a list or an object: nothing is an empty list, a single value a list of one.
func adArray(v any) any {
	if m, ok := v.(M); ok {
		if len(m) == 0 {
			return L{}
		}
		return m
	}
	return adList(v)
}

// adTrim removes the blanks around a text.
func adTrim(s string) string { return strings.Trim(s, " \t\n\r\x00\x0b") }

// adObject is a copy of a value as an object: a list or a single value gets its indexes as keys.
func adObject(v any) M {
	if m, ok := v.(M); ok {
		out := M{}
		for k, x := range m {
			out[k] = x
		}
		return out
	}
	out := M{}
	if v == nil {
		return out
	}
	for i, x := range adList(v) {
		out[strconv.Itoa(i)] = x
	}
	return out
}

// adMap applies f to every value of a list or object; an object keeps its keys.
func adMap(v any, f func(any) any) any {
	switch v := v.(type) {
	case M:
		if len(v) == 0 {
			return L{}
		}
		out := M{}
		for k, x := range v {
			out[k] = f(x)
		}
		return out
	}
	out := L{}
	for _, x := range adList(v) {
		out = append(out, f(x))
	}
	return out
}

// adJSON is a value as JSON in the form the request had: "/" and non-ASCII characters escaped, keys
// in order, an object with the keys 0, 1, … as a list and an empty object as an empty list.
func adJSON(v any) string {
	switch v := v.(type) {
	case nil:
		return "null"
	case bool:
		return strconv.FormatBool(v)
	case float64:
		return adFloat(v, 17, "e")
	case string:
		var b strings.Builder
		b.WriteByte('"')
		for _, r := range v {
			switch {
			case r == '"' || r == '\\' || r == '/':
				b.WriteByte('\\')
				b.WriteRune(r)
			case r == '\b':
				b.WriteString(`\b`)
			case r == '\f':
				b.WriteString(`\f`)
			case r == '\n':
				b.WriteString(`\n`)
			case r == '\r':
				b.WriteString(`\r`)
			case r == '\t':
				b.WriteString(`\t`)
			case r < 0x20 || r > 0x7e && r != 0x7f:
				if r > 0xffff {
					r -= 0x10000
					fmt.Fprintf(&b, `\u%04x\u%04x`, 0xd800+r>>10, 0xdc00+r&0x3ff)
				} else {
					fmt.Fprintf(&b, `\u%04x`, r)
				}
			default:
				b.WriteRune(r)
			}
		}
		b.WriteByte('"')
		return b.String()
	case []any:
		parts := make([]string, len(v))
		for i, x := range v {
			parts[i] = adJSON(x)
		}
		return "[" + strings.Join(parts, ",") + "]"
	case M:
		if len(v) == 0 {
			return "[]"
		}
		keys := slices.Sorted(maps.Keys(v))
		isList := true
		for i := range keys {
			_, ok := v[strconv.Itoa(i)]
			isList = isList && ok
		}
		if isList {
			list := make([]any, len(keys))
			for i := range list {
				list[i] = v[strconv.Itoa(i)]
			}
			return adJSON(list)
		}
		parts := make([]string, len(keys))
		for i, k := range keys {
			parts[i] = adJSON(k) + ":" + adJSON(v[k])
		}
		return "{" + strings.Join(parts, ",") + "}"
	}
	return "null"
}

// adFloat is a number as text: whole numbers as they are, others with the given number of significant
// digits (17 = as short as it can be written and still be read back) and in scientific notation, with the
// exponent letter given, from 10^precision and below 1e-4.
func adFloat(v float64, precision int, exp string) string {
	if v == 0 {
		return "0"
	}
	if v == math.Trunc(v) && math.Abs(v) < 1e17 {
		return strconv.FormatFloat(v, 'f', 0, 64)
	}
	digits := -1
	if precision < 17 {
		digits = precision - 1
	}
	mantissa, power, _ := strings.Cut(strconv.FormatFloat(math.Abs(v), 'e', digits, 64), "e")
	n, _ := strconv.Atoi(power)
	significant := strings.TrimRight(strings.Replace(mantissa, ".", "", 1), "0")
	if significant == "" {
		significant = "0"
	}
	sign := ""
	if v < 0 {
		sign = "-"
	}
	switch {
	case n >= precision || n <= -5:
		if len(significant) == 1 {
			significant += "0"
		}
		sign += significant[:1] + "." + significant[1:] + exp
		if n < 0 {
			return sign + "-" + strconv.Itoa(-n)
		}
		return sign + "+" + strconv.Itoa(n)
	case n < 0:
		return sign + "0." + strings.Repeat("0", -n-1) + significant
	case len(significant) <= n+1:
		return sign + significant + strings.Repeat("0", n+1-len(significant))
	}
	return sign + significant[:n+1] + "." + significant[n+1:]
}
