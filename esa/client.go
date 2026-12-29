package esa

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const defaultBaseURL = "https://api.esa.io/v1"

// Option configures a Client.
type Option func(*Client)

// WithHTTPClient replaces the HTTP client used by Client.
func WithHTTPClient(httpClient *http.Client) Option {
	return func(c *Client) {
		if httpClient != nil {
			c.client = httpClient
		}
	}
}

// WithBaseURL replaces the API base URL used by Client.
func WithBaseURL(baseURL string) Option {
	return func(c *Client) {
		if baseURL != "" {
			c.baseURL = strings.TrimRight(baseURL, "/")
		}
	}
}

// TeamNamer provides the configured team name.
type TeamNamer interface {
	TeamName() string
}

// Client is an esa.io REST API client.
type Client struct {
	teamName    string
	accessToken string
	baseURL     string
	client      *http.Client
}

// NewClient creates an esa.io API client.
func NewClient(teamName, accessToken string, opts ...Option) *Client {
	c := &Client{
		teamName:    teamName,
		accessToken: accessToken,
		baseURL:     defaultBaseURL,
		client:      &http.Client{Timeout: 60 * time.Second},
	}
	for _, opt := range opts {
		if opt != nil {
			opt(c)
		}
	}
	return c
}

var _ TeamNamer = (*Client)(nil)

// TeamName returns the configured team name.
func (c *Client) TeamName() string {
	return c.teamName
}

func (c *Client) authHeader() string {
	return "Bearer " + c.accessToken
}

func teamPath(teamName string) string {
	return url.PathEscape(teamName)
}

// A failed search must not be interpreted as an empty result. Only direct
// lookups of a post or revision translate HTTP 404 to ErrNotFound.
type notFoundPolicy int

const (
	httpErrorOn404 notFoundPolicy = iota
	notFoundOn404
)

// doAPI is only for esa endpoints. External attachment storage must not
// receive the esa Authorization header and has its own success statuses.
func (c *Client) doAPI(req *http.Request, op string, on404 notFoundPolicy, out any) error {
	req.Header.Set("Authorization", c.authHeader())
	resp, err := c.client.Do(req)
	if err != nil {
		return wrapTransportError(op, req.URL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound && on404 == notFoundOn404 {
		return c.notFoundStatusError(op, req.URL, resp)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return c.httpStatusError(op, req.URL, resp)
	}
	if err := decodeResponse(resp.Body, out); err != nil {
		return fmt.Errorf("%s via %s: decode response: %w", op, safeURL(req.URL), err)
	}
	return nil
}

func (c *Client) getResource(ctx context.Context, endpoint string, query url.Values, op string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return fmt.Errorf("%s: build request: %s", op, redactSecrets(err.Error()))
	}
	if len(query) > 0 {
		req.URL.RawQuery = query.Encode()
	}
	return c.doAPI(req, op, notFoundOn404, out)
}

func (c *Client) sendJSON(ctx context.Context, method, endpoint, op string, body []byte, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("%s: build request: %s", op, redactSecrets(err.Error()))
	}
	req.Header.Set("Content-Type", "application/json")
	return c.doAPI(req, op, httpErrorOn404, out)
}
