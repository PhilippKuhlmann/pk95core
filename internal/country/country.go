// Package country knows the German names and the flags of the countries, for PK95 Proxy and PK95 DNS.
package country

import "strings"

// Name is the German name. "" is unknown, LAN the local network, an unknown code stays the code.
func Name(code string) string {
	switch code {
	case "":
		return "Unbekannt"
	case "LAN":
		return "Lokales Netz"
	}
	if n, ok := Names[strings.ToUpper(code)]; ok {
		return n
	}
	return code
}

// Label is flag and name: "🇩🇪 Deutschland".
func Label(code string) string { return strings.TrimSpace(Flag(code) + " " + Name(code)) }

// Flag is the flag as emoji. It only decorates: the name always stands next to it.
func Flag(code string) string {
	code = strings.ToUpper(code)
	if len(code) != 2 || code[0] < 'A' || code[0] > 'Z' || code[1] < 'A' || code[1] > 'Z' {
		return ""
	}
	const first = 0x1F1E6 // regional indicator A
	return string([]rune{first + rune(code[0]-'A'), first + rune(code[1]-'A')})
}
