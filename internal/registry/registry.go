// Package registry reads an image registry (GHCR, Docker Hub, …) with anonymous tokens: which tags
// there are, and which image a tag points to right now.
package registry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"pk95core/internal/version"
)

// Labels docker/metadata-action puts on the images.
const (
	LabelVersion  = "org.opencontainers.image.version"
	LabelRevision = "org.opencontainers.image.revision"
	LabelCreated  = "org.opencontainers.image.created"
)

const manifestTypes = "application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.list.v2+json, " +
	"application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.v2+json"

type Client struct{ http *http.Client }

// New returns a client. transport replaces the network in tests and in the demo, normally nil.
func New(transport http.RoundTripper) *Client {
	return &Client{http: &http.Client{Transport: transport, Timeout: 20 * time.Second}}
}

// Parse splits "ghcr.io/owner/app" into registry and repository; "nginx" lies on Docker Hub.
func Parse(image string) (host, repo string) {
	first, rest, found := strings.Cut(image, "/")
	switch {
	case !found:
		return "registry-1.docker.io", "library/" + image
	case first == "docker.io":
		return "registry-1.docker.io", rest
	case strings.ContainsAny(first, ".:") || first == "localhost":
		return first, rest
	}
	return "registry-1.docker.io", image
}

func (c *Client) Tags(ctx context.Context, image string) ([]string, error) {
	var list struct{ Tags []string }
	err := c.json(ctx, image, "tags/list?n=1000", &list)
	return list.Tags, err
}

// Digest is the sha256:… the tag points to.
func (c *Client) Digest(ctx context.Context, image, tag string) (string, error) {
	res, err := c.request(ctx, http.MethodHead, image, "manifests/"+url.PathEscape(tag))
	if err != nil {
		return "", err
	}
	res.Body.Close()
	digest := res.Header.Get("Docker-Content-Digest")
	if digest == "" {
		return "", fmt.Errorf("Die Registry nennt keinen Digest für %s:%s.", image, tag)
	}
	return digest, nil
}

// Labels of image:tag; for several platforms those of linux/amd64. Empty when the image has none.
func (c *Client) Labels(ctx context.Context, image, tag string) (map[string]string, error) {
	var manifest struct {
		Manifests []struct {
			Digest   string
			Platform struct{ OS, Architecture string }
		}
		Config struct{ Digest string }
	}
	if err := c.json(ctx, image, "manifests/"+url.PathEscape(tag), &manifest); err != nil {
		return nil, err
	}
	if len(manifest.Manifests) > 0 {
		digest := ""
		for _, m := range manifest.Manifests {
			if m.Platform.OS == "linux" && m.Platform.Architecture == "amd64" {
				digest = m.Digest
				break
			}
		}
		if digest == "" {
			return nil, nil
		}
		if err := c.json(ctx, image, "manifests/"+url.PathEscape(digest), &manifest); err != nil {
			return nil, err
		}
	}
	if manifest.Config.Digest == "" {
		return nil, nil
	}
	var config struct {
		Config struct{ Labels map[string]string }
	}
	err := c.json(ctx, image, "blobs/"+url.PathEscape(manifest.Config.Digest), &config)
	return config.Config.Labels, err
}

// Release is the released version a moving tag (latest) points to: its version label, but only when
// the registry also has that version as a tag. "" for builds of main, whose label is no version.
func (c *Client) Release(ctx context.Context, image, tag string) (string, error) {
	labels, err := c.Labels(ctx, image, tag)
	if err != nil {
		return "", err
	}
	return c.ReleaseOf(ctx, image, labels)
}

// ReleaseOf is Release with labels that are already known.
func (c *Client) ReleaseOf(ctx context.Context, image string, labels map[string]string) (string, error) {
	v := version.Bare(labels[LabelVersion])
	if !version.Is(v) {
		return "", nil
	}
	tags, err := c.Tags(ctx, image)
	if err != nil {
		return "", err
	}
	for _, candidate := range []string{v, "v" + v} {
		if slices.Contains(tags, candidate) {
			return candidate, nil
		}
	}
	return "", nil
}

// ---- requests ------------------------------------------------------------------------------------

func (c *Client) json(ctx context.Context, image, path string, out any) error {
	res, err := c.request(ctx, http.MethodGet, image, path)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if err := json.NewDecoder(io.LimitReader(res.Body, 16<<20)).Decode(out); err != nil {
		return fmt.Errorf("Antwort der Registry nicht lesbar: %w", err)
	}
	return nil
}

func (c *Client) request(ctx context.Context, method, image, path string) (*http.Response, error) {
	host, repo := Parse(image)
	send := func(token string) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, method, "https://"+host+"/v2/"+repo+"/"+path, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept", manifestTypes)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := c.http.Do(req)
		if err != nil {
			return nil, fmt.Errorf("Registry nicht erreichbar: %w", err)
		}
		return res, nil
	}
	res, err := send("")
	if err != nil {
		return nil, err
	}
	if res.StatusCode == http.StatusUnauthorized {
		if token := c.token(ctx, res.Header.Get("WWW-Authenticate")); token != "" {
			res.Body.Close()
			if res, err = send(token); err != nil {
				return nil, err
			}
		}
	}
	switch code := res.StatusCode; {
	case code/100 == 2:
		return res, nil
	case code == 401 || code == 403 || code == 404:
		res.Body.Close()
		return nil, fmt.Errorf("Kein Zugriff auf das Image %s (HTTP %d): Es ist nicht öffentlich oder existiert nicht. Bei GHCR das Paket auf „Public“ stellen.", repo, code)
	default:
		res.Body.Close()
		return nil, errors.New("Registry antwortet mit HTTP " + fmt.Sprint(code) + " für " + repo)
	}
}

var challengeField = regexp.MustCompile(`(\w+)="([^"]*)"`)

// token gets an anonymous token where the registry asks for one: Bearer realm="…",service="…",scope="…".
func (c *Client) token(ctx context.Context, challenge string) string {
	if !strings.HasPrefix(strings.ToLower(challenge), "bearer ") {
		return ""
	}
	fields := map[string]string{}
	for _, m := range challengeField.FindAllStringSubmatch(challenge, -1) {
		fields[m[1]] = m[2]
	}
	realm, err := url.Parse(fields["realm"])
	if err != nil || realm.Scheme != "https" {
		return ""
	}
	q := realm.Query()
	for _, key := range []string{"service", "scope"} {
		if fields[key] != "" {
			q.Set(key, fields[key])
		}
	}
	realm.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, realm.String(), nil)
	if err != nil {
		return ""
	}
	res, err := c.http.Do(req)
	if err != nil {
		return ""
	}
	defer res.Body.Close()
	var answer struct {
		Token       string
		AccessToken string `json:"access_token"`
	}
	if res.StatusCode/100 != 2 || json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&answer) != nil {
		return ""
	}
	if answer.Token != "" {
		return answer.Token
	}
	return answer.AccessToken
}
