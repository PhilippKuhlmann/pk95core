package demo

// Conversions for request bodies and query values: what a field holds is read as text, number or flag the
// way the apps read it, whatever JSON type it came in.

import (
	"math"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// param is a query value: nil when absent, the text when given once, a list when repeated.
func param(q url.Values, key string) any {
	values := slices.Concat(q[key], q[key+"[]"])
	switch len(values) {
	case 0:
		return nil
	case 1:
		return values[0]
	}
	list := make(L, len(values))
	for i, v := range values {
		list[i] = v
	}
	return list
}

// asText is v as text, def when it is missing.
func asText(v any, def string) string {
	switch v := v.(type) {
	case nil:
		return def
	case string:
		return v
	case int:
		return strconv.Itoa(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		if v {
			return "1"
		}
	case L, M:
		return "Array"
	}
	return ""
}

var leadingNumber = regexp.MustCompile(`^[ \t\n\r\v\f]*[+-]?(\d+(\.\d*)?|\.\d+)([eE][+-]?\d+)?`)

// asInt is v as a whole number: texts count by their leading number, anything else as truthy or not.
func asInt(v any, def int) int {
	switch v := v.(type) {
	case nil:
		return def
	case float64:
		return int(v)
	case string:
		n, _ := strconv.ParseFloat(strings.TrimLeft(leadingNumber.FindString(v), " \t\n\r\v\f"), 64)
		return int(n)
	}
	if asFlag(v, false) {
		return 1
	}
	return 0
}

// asFlag is v as a flag: empty, zero and "0" are false.
func asFlag(v any, def bool) bool {
	switch v := v.(type) {
	case nil:
		return def
	case bool:
		return v
	case float64:
		return v != 0
	case string:
		return v != "" && v != "0"
	case L:
		return len(v) > 0
	case M:
		return len(v) > 0
	}
	return false
}

// roundTo rounds half away from zero to that many decimals.
func roundTo(v float64, decimals int) float64 {
	f := math.Pow10(decimals)
	return math.Round(v*f) / f
}
