package apps

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// Client speaks with the API of one app, with the token Core gave its container.
type Client struct {
	base, token string
	timeout     time.Duration
	http        http.RoundTripper
}

// Response is an answer of an app, read completely.
type Response struct {
	Status int
	Header http.Header
	Body   []byte
}

func (r *Response) OK() bool { return r.Status/100 == 2 }

// JSON reads the answer into dst.
func (r *Response) JSON(dst any) error {
	if err := json.Unmarshal(r.Body, dst); err != nil {
		return fmt.Errorf("Antwort der App nicht lesbar: %w", err)
	}
	return nil
}

// Client returns the API of an app.
func (s *Service) Client(a *App) (*Client, error) {
	def := s.catalog.Find(a.AppID)
	if def == nil {
		return nil, fmt.Errorf("App %s ist nicht mehr im Katalog", a.AppID)
	}
	return &Client{base: def.BaseURL(), token: a.Token, timeout: s.cfg.AppTimeout, http: s.http}, nil
}

// Within returns the client with another time limit, for slow reports.
func (c *Client) Within(d time.Duration) *Client {
	slow := *c
	slow.timeout = d
	return &slow
}

func (c *Client) Get(ctx context.Context, path string, query url.Values) (*Response, error) {
	if len(query) > 0 {
		path += "?" + query.Encode()
	}
	return c.Do(ctx, http.MethodGet, path, nil)
}

func (c *Client) Post(ctx context.Context, path string, body any) (*Response, error) {
	return c.Do(ctx, http.MethodPost, path, body)
}

func (c *Client) Put(ctx context.Context, path string, body any) (*Response, error) {
	return c.Do(ctx, http.MethodPut, path, body)
}

func (c *Client) Delete(ctx context.Context, path string) (*Response, error) {
	return c.Do(ctx, http.MethodDelete, path, nil)
}

const maxAnswer = 64 << 20

// Do sends a request. An error means that the app was not reached; other answers are the caller's.
func (c *Client) Do(ctx context.Context, method, path string, body any) (*Response, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	var payload io.Reader
	if method == http.MethodPost && body == nil {
		body = struct{}{}
	}
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		payload = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, payload)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.token)
	if method != http.MethodGet {
		// also without a body: the apps refuse writing requests of any other type
		req.Header.Set("Content-Type", "application/json")
	}
	client := http.Client{Transport: c.http, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		var wrapped *url.Error
		if errors.As(err, &wrapped) {
			err = wrapped.Err
		}
		return nil, fmt.Errorf("App nicht erreichbar (%s): %w", c.base, err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxAnswer+1))
	if err != nil {
		return nil, fmt.Errorf("App nicht erreichbar (%s): %w", c.base, err)
	}
	if len(raw) > maxAnswer {
		return nil, errors.New("Die Antwort der App ist zu groß.")
	}
	return &Response{Status: res.StatusCode, Header: res.Header, Body: raw}, nil
}

func (c *Client) healthy(ctx context.Context, path string) bool {
	res, err := c.Within(5*time.Second).Get(ctx, path, nil)
	return err == nil && res.OK()
}

func (c *Client) manifest(ctx context.Context) (*Manifest, error) {
	res, err := c.Get(ctx, "/core/manifest", nil)
	if err != nil {
		return nil, err
	}
	if !res.OK() {
		return nil, fmt.Errorf("Manifest nicht abrufbar (HTTP %d)", res.Status)
	}
	return parseManifest(res.Body)
}
