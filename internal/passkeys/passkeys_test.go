package passkeys

import (
	"net/url"
	"testing"
	"time"
)

func TestTheAddressIsTheOneTheBrowserReports(t *testing.T) {
	for address, want := range map[string][2]string{
		"https://Core.example.com/":          {"core.example.com", "https://core.example.com"},
		"https://core.example.com:443":       {"core.example.com", "https://core.example.com"},
		"https://core.example.com:8443/core": {"core.example.com", "https://core.example.com:8443"},
		"http://localhost:8080":              {"localhost", "http://localhost:8080"},
		"http://192.0.2.10:8080":             {"", "http://192.0.2.10:8080"}, // no passkeys there, but Core starts
		"http://[2001:db8::1]:8080":          {"", "http://[2001:db8::1]:8080"},
	} {
		u, err := url.Parse(address)
		if err != nil {
			t.Fatal(err)
		}
		s := New(nil, u, "", time.Now)
		if s.Origin != want[1] {
			t.Errorf("%s: %s", address, s.Origin)
		}
		if want[0] == "" {
			if _, err := s.SignIn(); err != ErrRefused {
				t.Errorf("%s: %v", address, err)
			}
		} else if s.web == nil || s.web.Config.RPID != want[0] {
			t.Errorf("%s: falsche Domain", address)
		}
	}
}
