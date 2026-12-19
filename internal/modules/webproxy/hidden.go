package webproxy

import (
	"context"
	"slices"
	"strings"

	"pk95core/internal/store"
)

// Clients hidden on Proxy → Zugriffe, as "Uptime-Monitor". The choice is remembered and counts for the page
// views, the dashboard and the figures of the hosts too. The panel leaves them out, never these pages:
// dropping loaded rows would break "Ältere laden".
const (
	hiddenKey = "proxy_log_hidden_clients"
	maxHidden = 20 // the panel takes 100
)

func hiddenClients(ctx context.Context, st *store.Store) ([]string, error) {
	var names []string
	_, err := st.State(ctx, hiddenKey, &names)
	return cleanClients(names), err
}

func hideClients(ctx context.Context, st *store.Store, names []string) error {
	return st.PutSetting(ctx, hiddenKey, cleanClients(names))
}

func clientName(name string) string { return cut(strings.TrimSpace(name), 200) }

func cut(text string, most int) string {
	if r := []rune(text); len(r) > most {
		return string(r[:most])
	}
	return text
}

func cleanClients(names []string) []string {
	out := []string{}
	for _, n := range names {
		if n = clientName(n); n != "" && !slices.Contains(out, n) && len(out) < maxHidden {
			out = append(out, n)
		}
	}
	return out
}

const tooManyHidden = "Höchstens 20 Clients lassen sich ausblenden."

// hasComma says why a name cannot be hidden: the panel splits the parameter at commas too, so it would
// never match.
func hasComma(name string) string {
	return "„" + name + "“ enthält ein Komma und lässt sich deshalb nicht ausblenden."
}

// hideOne adds a client to the hidden ones. It returns the new list, or why that is not possible.
func hideOne(hidden []string, name string) (list []string, refused string) {
	switch {
	case name == "" || slices.Contains(hidden, name):
		return hidden, ""
	case strings.Contains(name, ","):
		return hidden, hasComma(name)
	case len(hidden) >= maxHidden:
		return hidden, tooManyHidden
	}
	return append(slices.Clone(hidden), name), ""
}
