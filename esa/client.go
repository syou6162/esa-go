package esa

import (
	"bytes"
	"context"
	"encoding/json"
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

func (c *Client) postJSON(ctx context.Context, endpoint string, payload any, op string) (*Post, error) {
	return c.doJSON(ctx, http.MethodPost, endpoint, payload, op)
}

func (c *Client) patchJSON(ctx context.Context, endpoint string, payload any, op string) (*Post, error) {
	return c.doJSON(ctx, http.MethodPatch, endpoint, payload, op)
}

func (c *Client) getJSON(ctx context.Context, endpoint string, query url.Values, op string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return fmt.Errorf("%s: build request: %s", op, redactSecrets(err.Error()))
	}
	if len(query) > 0 {
		req.URL.RawQuery = query.Encode()
	}
	req.Header.Set("Authorization", c.authHeader())

	resp, err := c.client.Do(req)
	if err != nil {
		return wrapTransportError(op, req.URL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if resp.StatusCode == http.StatusNotFound {
			return c.notFoundStatusError(op, req.URL, resp)
		}
		return c.httpStatusError(op, req.URL, resp)
	}
	if err := decodeResponse(resp.Body, out); err != nil {
		return fmt.Errorf("%s via %s: decode response: %w", op, safeURL(req.URL), err)
	}
	return nil
}

func (c *Client) doJSON(ctx context.Context, method, endpoint string, payload any, op string) (*Post, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("%s: marshal request: %w", op, err)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("%s: build request: %s", op, redactSecrets(err.Error()))
	}
	req.Header.Set("Authorization", c.authHeader())
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, wrapTransportError(op, req.URL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, c.httpStatusError(op, req.URL, resp)
	}

	var post Post
	if err := decodeResponse(resp.Body, &post); err != nil {
		return nil, fmt.Errorf("%s via %s: decode response: %w", op, safeURL(req.URL), err)
	}
	if post.Number <= 0 {
		return nil, fmt.Errorf("%s: invalid post number", op)
	}
	return &post, nil
}
