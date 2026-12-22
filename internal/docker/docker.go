// Package docker talks to the Docker Engine API over the mounted unix socket. No docker CLI needed.
package docker

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// M is a JSON object for Docker.
type M = map[string]any

// Error is an answer Docker refused with, or Status 0 when it was not reached at all.
type Error struct {
	Status int
	Text   string
	cause  error
}

func (e *Error) Error() string { return e.Text }
func (e *Error) Unwrap() error { return e.cause }

type Client struct {
	http        *http.Client
	socket      string
	version     string
	pullTimeout time.Duration
}

// New returns a client. transport replaces the socket in tests and in the demo, normally nil.
func New(socket, version string, pullTimeout time.Duration, transport http.RoundTripper) *Client {
	if transport == nil {
		dialer := &net.Dialer{Timeout: 5 * time.Second}
		transport = &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return dialer.DialContext(ctx, "unix", socket)
			},
			IdleConnTimeout: time.Minute,
		}
	}
	return &Client{http: &http.Client{Transport: transport}, socket: socket, version: version, pullTimeout: pullTimeout}
}

// Container is what Core needs of "docker inspect".
type Container struct {
	ID           string `json:"Id"`
	Name         string
	Image        string // image id
	RestartCount int
	State        struct {
		Running, Restarting bool
		ExitCode            int
	}
	Config struct {
		Image  string // as it was named when the container was created
		Labels map[string]string
	}
	HostConfig struct {
		PortBindings map[string][]struct{ HostPort string } // "3002/tcp"
		Mounts       []struct{ Type, Source, Target string }
	}
	Mounts []struct{ Type, Source, Destination string }
}

// HasBind says whether a folder of the host lies in the container.
func (c *Container) HasBind(source, target string) bool {
	for _, m := range c.Mounts {
		if m.Type == "bind" && m.Source == source && m.Destination == target {
			return true
		}
	}
	for _, m := range c.HostConfig.Mounts {
		if m.Type == "bind" && m.Source == source && m.Target == target {
			return true
		}
	}
	return false
}

// Image is what Core needs of "docker image inspect".
type Image struct {
	ID          string `json:"Id"`
	RepoDigests []string
	Config      struct{ Labels map[string]string }
}

// HasDigest says whether the image came from the registry with this digest.
func (i *Image) HasDigest(digest string) bool {
	if i == nil {
		return false
	}
	for _, d := range i.RepoDigests {
		if d[strings.LastIndex(d, "@")+1:] == digest {
			return true
		}
	}
	return false
}

// Line is one line of a container's log.
type Line struct {
	Stream string // stdout or stderr
	Text   string
}

// Available says whether Docker answers.
func (c *Client) Available(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	res, err := c.do(ctx, http.MethodGet, "/_ping", nil, nil)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	return res.StatusCode/100 == 2
}

// Pull loads image:tag. Docker answers 200 even when the pull fails later on; the failure then
// stands in the stream of progress messages.
func (c *Client) Pull(ctx context.Context, image, tag string) error {
	ctx, cancel := context.WithTimeout(ctx, c.pullTimeout)
	defer cancel()
	res, err := c.open(ctx, http.MethodPost, "/images/create", url.Values{"fromImage": {image}, "tag": {tag}}, nil)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	dec := json.NewDecoder(bufio.NewReader(res.Body))
	for {
		var event struct {
			Error       string
			ErrorDetail struct{ Message string }
		}
		err := dec.Decode(&event)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return &Error{Text: fmt.Sprintf("Image %s:%s: %v", image, tag, err), cause: err}
		}
		if event.Error != "" {
			if event.ErrorDetail.Message != "" {
				event.Error = event.ErrorDetail.Message
			}
			return &Error{Text: fmt.Sprintf("Image %s:%s: %s", image, tag, event.Error)}
		}
	}
}

// InspectImage returns nil when the image is not there.
func (c *Client) InspectImage(ctx context.Context, ref string) (*Image, error) {
	return get[Image](ctx, c, "/images/"+url.PathEscape(ref)+"/json")
}

// LabelSource is the label with the address of the source code.
const LabelSource = "org.opencontainers.image.source"

// Stored is an image as the list of all images shows it.
type Stored struct {
	ID          string `json:"Id"`
	Created     int64  // when it was built
	RepoTags    []string
	RepoDigests []string
	Labels      map[string]string
}

// Of returns what to remove so that a repository no longer has the image: its tags there, without any its
// digests. An image whose tag has moved on may have lost all names, then only its source tells where it is from.
func (i *Stored) Of(repository, source string) []string {
	repository = strings.TrimPrefix(repository, "docker.io/")
	var tags, digests []string
	for _, ref := range i.RepoTags {
		if name, _ := SplitRef(ref); name == repository {
			tags = append(tags, ref)
		}
	}
	for _, ref := range i.RepoDigests {
		if name, _, _ := strings.Cut(ref, "@"); name == repository {
			digests = append(digests, ref)
		}
	}
	if len(tags) > 0 {
		return tags // Docker drops the digests with the last tag
	}
	if len(i.RepoTags)+len(i.RepoDigests) == 0 && source != "" && i.Labels[LabelSource] == source {
		return []string{i.ID}
	}
	return digests
}

// Images returns all images there are.
func (c *Client) Images(ctx context.Context) ([]Stored, error) {
	list, err := get[[]Stored](ctx, c, "/images/json")
	if err != nil || list == nil {
		return nil, err
	}
	return *list, nil
}

// ImagesInUse returns the ids of the images any container was made from, also a stopped one.
func (c *Client) ImagesInUse(ctx context.Context) (map[string]bool, error) {
	list, err := get[[]struct{ ImageID string }](ctx, c, "/containers/json?all=true")
	if err != nil || list == nil {
		return nil, err
	}
	used := map[string]bool{}
	for _, c := range *list {
		used[c.ImageID] = true
	}
	return used, nil
}

// RemoveImage takes a name from an image and deletes the image with its last one. Docker refuses that
// for an image in use.
func (c *Client) RemoveImage(ctx context.Context, ref string) error {
	return gone(c.send(ctx, http.MethodDelete, "/images/"+url.PathEscape(ref), nil, nil, nil))
}

// InspectContainer returns nil when there is no such container.
func (c *Client) InspectContainer(ctx context.Context, ref string) (*Container, error) {
	return get[Container](ctx, c, "/containers/"+url.PathEscape(ref)+"/json")
}

func (c *Client) EnsureNetwork(ctx context.Context, name string) error {
	if found, err := get[struct{}](ctx, c, "/networks/"+url.PathEscape(name)); err != nil || found != nil {
		return err
	}
	return c.send(ctx, http.MethodPost, "/networks/create", nil, M{"Name": name, "Driver": "bridge", "Labels": M{"pk95.managed": "1"}}, nil)
}

func (c *Client) EnsureVolume(ctx context.Context, name, app string) error {
	if found, err := get[struct{}](ctx, c, "/volumes/"+url.PathEscape(name)); err != nil || found != nil {
		return err
	}
	return c.send(ctx, http.MethodPost, "/volumes/create", nil, M{"Name": name, "Labels": M{"pk95.app": app, "pk95.managed": "1"}}, nil)
}

func (c *Client) RemoveVolume(ctx context.Context, name string) error {
	return gone(c.send(ctx, http.MethodDelete, "/volumes/"+url.PathEscape(name), nil, nil, nil))
}

// CreateContainer returns the id of the new container; without a name Docker gives it one.
func (c *Client) CreateContainer(ctx context.Context, name string, spec M) (string, error) {
	q := url.Values{}
	if name != "" {
		q.Set("name", name)
	}
	var created struct {
		ID string `json:"Id"`
	}
	err := c.send(ctx, http.MethodPost, "/containers/create", q, spec, &created)
	return created.ID, err
}

func (c *Client) StartContainer(ctx context.Context, ref string) error {
	return c.send(ctx, http.MethodPost, "/containers/"+url.PathEscape(ref)+"/start", nil, nil, nil)
}

const stopSeconds = 20

func (c *Client) StopContainer(ctx context.Context, ref string) error {
	return c.slow(ctx, ref, "stop")
}

func (c *Client) RestartContainer(ctx context.Context, ref string) error {
	return c.slow(ctx, ref, "restart")
}

func (c *Client) slow(ctx context.Context, ref, action string) error {
	ctx, cancel := context.WithTimeout(ctx, (stopSeconds+15)*time.Second)
	defer cancel()
	return c.send(ctx, http.MethodPost, "/containers/"+url.PathEscape(ref)+"/"+action, url.Values{"t": {strconv.Itoa(stopSeconds)}}, nil, nil)
}

// RemoveContainer also removes a running container; a missing one is fine.
func (c *Client) RemoveContainer(ctx context.Context, ref string) error {
	return gone(c.send(ctx, http.MethodDelete, "/containers/"+url.PathEscape(ref), url.Values{"force": {"true"}}, nil, nil))
}

// runLabel marks the containers of Run; Core's update helper, which outlives Core, does not have it.
const runLabel = "pk95.run"

// removeHelper also removes the volumes Docker made for what the image declares as one.
func (c *Client) removeHelper(ctx context.Context, id string) error {
	return gone(c.send(ctx, http.MethodDelete, "/containers/"+url.PathEscape(id), url.Values{"force": {"true"}, "v": {"true"}}, nil, nil))
}

// RemoveRuns ends helper containers of Run that a stopped Core has left behind.
func (c *Client) RemoveRuns(ctx context.Context) error {
	list, err := get[[]struct{ Id string }](ctx, c, "/containers/json?all=true&filters="+url.QueryEscape(`{"label":["`+runLabel+`=1"]}`))
	if err != nil || list == nil {
		return err
	}
	var problems []error
	for _, h := range *list {
		problems = append(problems, c.removeHelper(ctx, h.Id))
	}
	return errors.Join(problems...)
}

// Run starts a short-lived helper container, waits for its end and removes it. network is "none",
// or "host" to look at the network of the Docker host.
func (c *Client) Run(ctx context.Context, image string, cmd []string, mounts []M, timeout time.Duration, network string) (exit int, output string, err error) {
	present, err := c.InspectImage(ctx, image)
	if err != nil {
		return -1, "", err
	}
	if present == nil {
		name, tag := SplitRef(image)
		if err := c.Pull(ctx, name, tag); err != nil {
			return -1, "", err
		}
	}
	id, err := c.CreateContainer(ctx, "", M{
		// the image may be Core's own: only the command counts
		"Image": image, "Entrypoint": []string{""}, "Cmd": cmd, "Healthcheck": M{"Test": []string{"NONE"}},
		"Labels":     M{"pk95.managed": "1", "pk95.helper": "1", runLabel: "1"},
		"HostConfig": M{"Mounts": mounts, "NetworkMode": network},
	})
	if err != nil {
		return -1, "", err
	}
	defer func() {
		// also after a timeout: nothing may stay behind
		clean, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
		defer cancel()
		if rerr := c.removeHelper(clean, id); err == nil {
			err = rerr
		}
	}()
	if err := c.StartContainer(ctx, id); err != nil {
		return -1, "", err
	}
	wait, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var ended struct{ StatusCode int }
	if err := c.send(wait, http.MethodPost, "/containers/"+url.PathEscape(id)+"/wait", nil, nil, &ended); err != nil {
		return -1, "", err
	}
	lines, err := c.logs(ctx, id, 50, false)
	if err != nil {
		return ended.StatusCode, "", err
	}
	text := make([]string, len(lines))
	for i, l := range lines {
		text[i] = l.Text
	}
	return ended.StatusCode, strings.Join(text, "\n"), nil
}

// Logs returns the last lines of a container, each with Docker's time in front.
func (c *Client) Logs(ctx context.Context, ref string, tail int) ([]Line, error) {
	return c.logs(ctx, ref, tail, true)
}

func (c *Client) logs(ctx context.Context, ref string, tail int, timestamps bool) ([]Line, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	res, err := c.open(ctx, http.MethodGet, "/containers/"+url.PathEscape(ref)+"/logs", url.Values{
		"stdout": {"true"}, "stderr": {"true"}, "tail": {strconv.Itoa(tail)}, "timestamps": {strconv.FormatBool(timestamps)},
	}, nil)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 32<<20))
	if err != nil {
		return nil, &Error{Text: "Docker-Log nicht lesbar: " + err.Error(), cause: err}
	}
	return demux(raw), nil
}

// demux splits Docker's log format: frames of [stream: 1 byte][3 zero bytes][size: uint32 big
// endian][text]. A container with a terminal sends plain text instead.
func demux(raw []byte) []Line {
	var lines []Line
	add := func(stream string, text []byte) {
		for line := range strings.SplitSeq(string(text), "\n") {
			if line = strings.TrimRight(line, "\r"); line != "" {
				lines = append(lines, Line{stream, line})
			}
		}
	}
	if len(raw) < 8 || raw[0] > 2 || !bytes.Equal(raw[1:4], []byte{0, 0, 0}) {
		add("stdout", raw)
		return lines
	}
	for len(raw) >= 8 {
		size := min(int(binary.BigEndian.Uint32(raw[4:8])), len(raw)-8)
		stream := "stdout"
		if raw[0] == 2 {
			stream = "stderr"
		}
		add(stream, raw[8:8+size])
		raw = raw[8+size:]
	}
	return lines
}

// SplitRef splits "ghcr.io/o/app:1.2" into name and tag. A port in the registry's name is no tag; a
// reference by digest counts as latest.
func SplitRef(ref string) (name, tag string) {
	ref, _, _ = strings.Cut(ref, "@")
	if colon := strings.LastIndex(ref, ":"); colon > strings.LastIndex(ref, "/") && colon >= 0 {
		return ref[:colon], ref[colon+1:]
	}
	return ref, "latest"
}

// ---- requests ------------------------------------------------------------------------------------

func (c *Client) do(ctx context.Context, method, path string, query url.Values, body any) (*http.Response, error) {
	var payload io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		payload = bytes.NewReader(raw)
	}
	address := "http://docker/" + c.version + path
	if len(query) > 0 {
		address += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, address, payload)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		var wrapped *url.Error
		if errors.As(err, &wrapped) { // without the made-up address http://docker/…
			err = wrapped.Err
		}
		return nil, &Error{Text: fmt.Sprintf("Docker ist nicht erreichbar (%s): %v", c.socket, err), cause: err}
	}
	return res, nil
}

// open returns a successful answer whose body the caller reads and closes. 304 means "already so".
func (c *Client) open(ctx context.Context, method, path string, query url.Values, body any) (*http.Response, error) {
	res, err := c.do(ctx, method, path, query, body)
	if err != nil {
		return nil, err
	}
	if res.StatusCode/100 == 2 || res.StatusCode == http.StatusNotModified {
		return res, nil
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	var refused struct{ Message string }
	if json.Unmarshal(raw, &refused) != nil || refused.Message == "" {
		refused.Message = strings.TrimSpace(string(raw))
	}
	return nil, &Error{Status: res.StatusCode, Text: fmt.Sprintf("Docker %s %s: %s", method, path, refused.Message)}
}

func (c *Client) send(ctx context.Context, method, path string, query url.Values, body, out any) error {
	if _, limited := ctx.Deadline(); !limited {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
	}
	res, err := c.open(ctx, method, path, query, body)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if out == nil {
		_, err = io.Copy(io.Discard, res.Body)
	} else {
		err = json.NewDecoder(res.Body).Decode(out)
	}
	if err != nil {
		return &Error{Text: fmt.Sprintf("Docker %s %s: Antwort nicht lesbar: %v", method, path, err), cause: err}
	}
	return nil
}

func get[T any](ctx context.Context, c *Client, path string) (*T, error) {
	var out T
	err := c.send(ctx, http.MethodGet, path, nil, nil, &out)
	if missing(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func missing(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Status == http.StatusNotFound
}

func gone(err error) error {
	if missing(err) {
		return nil
	}
	return err
}
