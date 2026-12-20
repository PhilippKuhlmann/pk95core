package registry

import (
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"pk95core/internal/version"
)

type fake func(*http.Request) *http.Response

func (f fake) RoundTrip(r *http.Request) (*http.Response, error) { return f(r), nil }

func answer(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}
}

func TestParse(t *testing.T) {
	for image, want := range map[string][2]string{
		"ghcr.io/o/app":       {"ghcr.io", "o/app"},
		"nginx":               {"registry-1.docker.io", "library/nginx"},
		"louislam/uptime":     {"registry-1.docker.io", "louislam/uptime"},
		"docker.io/o/app":     {"registry-1.docker.io", "o/app"},
		"localhost:5000/tool": {"localhost:5000", "tool"},
	} {
		if host, repo := Parse(image); host != want[0] || repo != want[1] {
			t.Errorf("%s: %s %s", image, host, repo)
		}
	}
}

func TestAnonymousToken(t *testing.T) {
	c := New(fake(func(r *http.Request) *http.Response {
		if r.URL.Host == "auth.example" {
			if r.URL.RawQuery != "scope=repository%3Ao%2Fapp%3Apull&service=ghcr.io" {
				t.Error(r.URL)
			}
			return answer(200, `{"token":"anonym"}`)
		}
		if r.Header.Get("Authorization") != "Bearer anonym" {
			res := answer(401, "")
			res.Header.Set("WWW-Authenticate", `Bearer realm="https://auth.example/token",service="ghcr.io",scope="repository:o/app:pull"`)
			return res
		}
		return answer(200, `{"tags":["1.0.0"]}`)
	}))
	if tags, err := c.Tags(context.Background(), "ghcr.io/o/app"); err != nil || len(tags) != 1 {
		t.Fatal(tags, err)
	}
}

// A realm without TLS gets no request, and a refusal says what to do.
func TestRefusals(t *testing.T) {
	c := New(fake(func(r *http.Request) *http.Response {
		if r.URL.Host != "ghcr.io" {
			t.Error("gefragt:", r.URL)
		}
		res := answer(401, "")
		res.Header.Set("WWW-Authenticate", `Bearer realm="http://auth.example/token"`)
		return res
	}))
	if _, err := c.Digest(context.Background(), "ghcr.io/o/app", "latest"); err == nil || !strings.Contains(err.Error(), "nicht öffentlich") {
		t.Error(err)
	}
	if _, err := New(fake(func(*http.Request) *http.Response { return answer(502, "") })).Tags(context.Background(), "x"); err == nil || !strings.Contains(err.Error(), "HTTP 502") {
		t.Error(err)
	}
}

// Against the real registry, with public images only: PK95_LIVE=1 go test ./internal/registry
func TestLive(t *testing.T) {
	if os.Getenv("PK95_LIVE") == "" {
		t.Skip("nur mit PK95_LIVE=1")
	}
	c, ctx := New(nil), context.Background()
	for _, image := range []string{"ghcr.io/philippkuhlmann/pk95core", "ghcr.io/philippkuhlmann/pk95-uptime", "ghcr.io/philippkuhlmann/pk95-proxy"} {
		digest, err := c.Digest(ctx, image, "latest")
		if err != nil {
			t.Error(err)
			continue
		}
		release, err := c.Release(ctx, image, "latest")
		if err != nil || !version.Is(release) {
			t.Error(image, release, err)
		}
		t.Log(image, release, digest)
	}
}
