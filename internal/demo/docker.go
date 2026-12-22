package demo

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"net/http"
	"regexp"
	"strings"
	"time"
)

const registryPath = "ghcr.io/philippkuhlmann/"

var apiVersion = regexp.MustCompile(`^/v[\d.]+`)

// docker is the Docker Engine of the demo: every container exists and runs, images are there, helpers end
// well. Nothing is kept, the demo always shows the same running installation.
func (b *Backend) docker(r *http.Request) *http.Response {
	at := apiVersion.ReplaceAllString(r.URL.Path, "")
	kind, rest, _ := strings.Cut(strings.Trim(at, "/"), "/")
	now := b.Now().UTC()
	switch {
	case at == "/_ping":
		return response(r, 200, "OK")
	case at == "/version":
		return response(r, 200, M{"Version": "28.1.1", "ApiVersion": "1.49", "Os": "linux", "Arch": "amd64"})
	case at == "/images/create":
		return response(r, 200, `{"status":"Pulling"}`+"\n"+`{"status":"Image is up to date"}`)
	case at == "/images/json":
		return response(r, 200, L{})
	case kind == "images":
		ref := strings.TrimSuffix(rest, "/json")
		repository, _, _ := strings.Cut(ref, ":")
		return response(r, 200, M{
			"Id": "sha256:" + hash(ref), "RepoDigests": L{repository + "@sha256:" + hash("digest "+ref)},
			"Created": now.AddDate(0, 0, -9).Format(time.RFC3339),
			"Config":  M{"Labels": M{"org.opencontainers.image.version": "1.0.0"}},
		})
	case kind == "networks" || kind == "volumes":
		switch r.Method {
		case http.MethodDelete:
			return response(r, 204, nil)
		case http.MethodPost:
			return response(r, 201, M{"Name": "pk95"})
		}
		return response(r, 200, M{"Name": rest})
	case kind == "containers":
		return b.container(r, rest, now)
	}
	return response(r, 200, M{"message": "ok"})
}

func (b *Backend) container(r *http.Request, at string, now time.Time) *http.Response {
	name, action, _ := strings.Cut(at, "/")
	switch {
	case at == "json":
		return response(r, 200, L{})
	case name == "create" && r.Method == http.MethodPost:
		id := make([]byte, 6)
		rand.Read(id)
		return response(r, 201, M{"Id": "demo-" + hex.EncodeToString(id)})
	case r.Method == http.MethodDelete:
		return response(r, 204, nil)
	case action == "wait":
		return response(r, 200, M{"StatusCode": 0})
	case action == "logs":
		return response(r, 200, containerLog(name, now))
	case action != "json":
		return response(r, 204, nil)
	}
	if strings.HasPrefix(name, "demo-") {
		name = "pk95-helper"
	}
	image := registryPath + name + ":latest"
	return response(r, 200, M{
		"Id": hash(name), "Name": "/" + name, "Image": "sha256:" + hash(image), "RestartCount": 0,
		"Created": now.AddDate(0, 0, -12).Format(time.RFC3339),
		"State": M{"Status": "running", "Running": true, "Restarting": false, "ExitCode": 0,
			"StartedAt": now.AddDate(0, 0, -3).Add(-4 * time.Hour).Format(time.RFC3339)},
		"Config":     M{"Image": image, "Labels": M{"pk95.managed": "1", "com.docker.compose.project": "pk95"}},
		"HostConfig": M{"NetworkMode": "pk95", "PortBindings": M{}, "Mounts": L{}},
		"Mounts":     L{},
	})
}

// containerLog is the output of a container in Docker's frames: stream, length, text.
func containerLog(name string, now time.Time) string {
	var out strings.Builder
	for i, line := range []struct {
		stream byte
		text   string
	}{
		{1, "starting " + name + " (demo)"}, {1, "core mode: token accepted, manifest served"}, {1, "listening on :8080"},
		{1, "GET /core/health 200 0.4ms"}, {2, "warn: running in demo mode, no real backend"}, {1, "GET /core/manifest 200 1.1ms"},
	} {
		text := now.Add(time.Duration(i*5-30)*time.Minute).Format("2006-01-02T15:04:05.000000Z") + " " + line.text + "\n"
		out.Write(binary.BigEndian.AppendUint32([]byte{line.stream, 0, 0, 0}, uint32(len(text))))
		out.WriteString(text)
	}
	return out.String()
}

func hash(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}
