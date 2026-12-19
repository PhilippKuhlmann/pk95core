package webproxy

import (
	"slices"
	"testing"
)

func TestVisitorHints(t *testing.T) {
	path := func(path string, status int) called { return called{Path: path, Status: status} }
	many, errors, scanner := "Viele Zugriffe, wenige Seiten", "Nur Fehlerstatus", "Typische Scanner-Pfade"
	for name, c := range map[string]struct {
		v    visitor
		want []string
	}{
		"liest viel":       {visitor{Pages: 12, Requests: 340, Paths: []called{path("/", 200)}}, nil},
		"kaum Seiten":      {visitor{Pages: 2, Requests: 60, Paths: []called{path("/", 200)}}, []string{many}},
		"sucht Lücken":     {visitor{Requests: 3, Paths: []called{path("/.env", 404), path("/wp-admin/setup.php", 403)}}, []string{errors, scanner}},
		"ähnlicher Name":   {visitor{Requests: 1, Paths: []called{path("/environment", 200), path("/shellfish", 200)}}, nil},
		"groß geschrieben": {visitor{Requests: 1, Paths: []called{path("/WP-Login.php?a=/b", 200)}}, []string{scanner}},
		"Bot ohne Pfade":   {visitor{Bot: true}, []string{"Als Bot erkannt"}},
	} {
		if got := c.v.hints(); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v statt %v", name, got, c.want)
		}
	}
}

func TestIsLAN(t *testing.T) {
	for ip, want := range map[string]bool{"10.0.0.134": true, "172.16.0.1": true, "127.0.0.1": true, "169.254.1.1": true, "fd00::1": true, "fe80::1": true, "::1": true, "::ffff:10.0.0.1": true, "0.0.0.0": true,
		"198.51.100.4": false, "172.32.0.1": false, "2001:4860::1": false, "": false, "app.example.de": false} {
		if isLAN(ip) != want {
			t.Errorf("%q: %v", ip, !want)
		}
	}
}

func TestByName(t *testing.T) {
	names := []string{"web10", "Web2", "web02a", "", "alt", "web"}
	slices.SortFunc(names, byName)
	if want := []string{"", "alt", "web", "Web2", "web02a", "web10"}; !slices.Equal(names, want) {
		t.Errorf("%q statt %q", names, want)
	}
}
