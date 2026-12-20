package docker

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

type fake func(*http.Request) (int, string)

func (f fake) RoundTrip(r *http.Request) (*http.Response, error) {
	status, body := f(r)
	if status == 0 {
		return nil, errors.New("connection refused")
	}
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func client(f fake) *Client { return New("/var/run/docker.sock", "v1.44", time.Minute, f) }

func TestSpeaksOverTheSocket(t *testing.T) {
	dir, err := os.MkdirTemp("", "sock") // t.TempDir is too long for a socket
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	socket := filepath.Join(dir, "d.sock")
	l, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	asked := make(chan string, 1)
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { asked <- r.URL.Path })}
	go srv.Serve(l)
	defer srv.Close()
	c := New(socket, "v1.44", time.Minute, nil)
	if !c.Available(context.Background()) || <-asked != "/v1.44/_ping" {
		t.Fatal("Docker nicht erreicht")
	}
}

func TestPull(t *testing.T) {
	ctx := context.Background()
	err := client(func(*http.Request) (int, string) {
		return 200, `{"status":"Pulling"}` + "\n" + `{"errorDetail":{"message":"manifest unknown"},"error":"x"}` + "\n"
	}).Pull(ctx, "ghcr.io/x/y", "9.9")
	if err == nil || err.Error() != "Image ghcr.io/x/y:9.9: manifest unknown" {
		t.Fatal(err)
	}
	err = client(func(r *http.Request) (int, string) {
		if r.Method != "POST" || r.URL.RawQuery != "fromImage=ghcr.io%2Fx%2Fy&tag=1.0" {
			t.Errorf("%s %s", r.Method, r.URL)
		}
		return 200, `{"status":"Done"}`
	}).Pull(ctx, "ghcr.io/x/y", "1.0")
	if err != nil {
		t.Fatal(err)
	}
}

func TestMissingIsNoError(t *testing.T) {
	ctx := context.Background()
	gone := client(func(*http.Request) (int, string) { return 404, `{"message":"No such container"}` })
	if c, err := gone.InspectContainer(ctx, "x"); c != nil || err != nil {
		t.Fatal(c, err)
	}
	if err := gone.RemoveContainer(ctx, "x"); err != nil {
		t.Fatal(err)
	}
	if err := gone.StartContainer(ctx, "x"); err == nil {
		t.Fatal("ein fehlender Container lässt sich nicht starten")
	}
	_, err := client(func(*http.Request) (int, string) { return 500, `{"message":"boom"}` }).InspectContainer(ctx, "x")
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatal(err)
	}
	if err := client(func(*http.Request) (int, string) { return 304, "" }).StartContainer(ctx, "x"); err != nil {
		t.Fatal("läuft schon:", err)
	}
}

func TestUnreachable(t *testing.T) {
	c := client(func(*http.Request) (int, string) { return 0, "" })
	if c.Available(context.Background()) {
		t.Fatal("nicht erreichbar")
	}
	_, err := c.InspectContainer(context.Background(), "x")
	if err == nil || err.Error() != "Docker ist nicht erreichbar (/var/run/docker.sock): connection refused" {
		t.Fatal(err)
	}
}

// A helper container is removed whatever happens to it.
func TestRunCleansUp(t *testing.T) {
	var calls []string
	c := client(func(r *http.Request) (int, string) {
		calls = append(calls, r.Method+" "+strings.TrimPrefix(r.URL.Path, "/v1.44"))
		switch {
		case strings.HasSuffix(r.URL.Path, "/create"):
			return 201, `{"Id":"h1"}`
		case strings.HasSuffix(r.URL.Path, "/wait"):
			return 500, `{"message":"weg"}`
		}
		return 200, `{}`
	})
	if _, _, err := c.Run(context.Background(), "alpine:3.21", []string{"true"}, nil, time.Second, "none"); err == nil {
		t.Fatal("kein Fehler")
	}
	if calls[len(calls)-1] != "DELETE /containers/h1" {
		t.Fatal(calls)
	}
}

func TestDemux(t *testing.T) {
	raw := "\x01\x00\x00\x00\x00\x00\x00\x0cline one\nl2\n\x02\x00\x00\x00\x00\x00\x00\x06oops!\n"
	if got := demux([]byte(raw)); !slices.Equal(got, []Line{{"stdout", "line one"}, {"stdout", "l2"}, {"stderr", "oops!"}}) {
		t.Fatal(got)
	}
	if got := demux([]byte("plain\ntext\n")); !slices.Equal(got, []Line{{"stdout", "plain"}, {"stdout", "text"}}) {
		t.Fatal(got)
	}
	// cut off in the middle of a frame
	if got := demux([]byte(raw[:12])); !slices.Equal(got, []Line{{"stdout", "line"}}) {
		t.Fatal(got)
	}
}

func TestSplitRef(t *testing.T) {
	for ref, want := range map[string][2]string{
		"ghcr.io/o/pk95core:latest": {"ghcr.io/o/pk95core", "latest"},
		"localhost:5000/pk95core":   {"localhost:5000/pk95core", "latest"},
		"docker:28-cli":             {"docker", "28-cli"},
		"ghcr.io/o/x@sha256:abc":    {"ghcr.io/o/x", "latest"},
		"alpine":                    {"alpine", "latest"},
	} {
		if name, tag := SplitRef(ref); name != want[0] || tag != want[1] {
			t.Errorf("%s: %s %s", ref, name, tag)
		}
	}
}
