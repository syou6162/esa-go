package esa

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestHTTPErrorBodyLimit(t *testing.T) {
	largeBody := strings.Repeat("x", 8192)
	srv := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, largeBody)
	}))

	_, err := testClient(srv).SearchPosts(context.Background(), SearchPostsInput{})
	if err == nil {
		t.Fatal("SearchPosts: want error")
	}
	message := err.Error()
	index := strings.Index(message, "body: ")
	if index < 0 {
		t.Fatalf("error = %q, want body", message)
	}
	body, ok := strings.CutPrefix(message[index:], "body: ")
	if !ok || len(body) != 4096 {
		t.Fatalf("body length = %d, want 4096", len(body))
	}
}

func TestResponseBodyReadFailure(t *testing.T) {
	srv := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))

	client := NewClient("example-team", "dummy-token", WithBaseURL(localTestURL), WithHTTPClient(&http.Client{
		Transport: failingBodyTransport{base: localHTTPClient(srv).Transport},
	}))
	_, err := client.SearchPosts(context.Background(), SearchPostsInput{})
	if err == nil || !strings.Contains(err.Error(), "read failed") || !strings.Contains(err.Error(), "status 500") {
		t.Fatalf("err = %v", err)
	}
}

func TestTeamNameAndOptions(t *testing.T) {
	customClient := &http.Client{}
	client := NewClient("example-team", "dummy-token", WithBaseURL("https://example.invalid/v1/"), WithHTTPClient(customClient))
	if client.TeamName() != "example-team" {
		t.Errorf("TeamName() = %q", client.TeamName())
	}
	if client.baseURL != "https://example.invalid/v1" {
		t.Errorf("baseURL = %q", client.baseURL)
	}
	if client.client != customClient {
		t.Error("WithHTTPClient did not install client")
	}

	defaultBase := NewClient("example-team", "dummy-token", WithBaseURL(""))
	if defaultBase.client.Timeout != 60*time.Second {
		t.Errorf("default timeout = %v, want 60s", defaultBase.client.Timeout)
	}
	if defaultBase.baseURL != defaultBaseURL {
		t.Errorf("empty baseURL option changed base URL to %q", defaultBase.baseURL)
	}
}

func TestTeamNameIsEscapedInPath(t *testing.T) {
	var gotEscapedPath string
	srv := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotEscapedPath = r.URL.EscapedPath()
		_, _ = w.Write([]byte(`{"posts":[],"total_count":0}`))
	}))

	_, _ = NewClient("example/team", "dummy-token", WithBaseURL(localTestURL), WithHTTPClient(localHTTPClient(srv))).SearchPosts(context.Background(), SearchPostsInput{})
	if !strings.Contains(gotEscapedPath, "example%2Fteam") {
		t.Errorf("escaped path = %q", gotEscapedPath)
	}
}

// A network error must not make a missing validation look like a pass.
func noRequestClient(t *testing.T) *Client {
	t.Helper()
	srv := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("invalid input triggered %s %s", r.Method, r.URL.Path)
	}))
	return testClient(srv)
}

func testClient(srv *httptest.Server) *Client {
	baseURL := srv.URL
	if baseURL == "" {
		baseURL = localTestURL
	}
	return NewClient("example-team", "dummy-token", WithBaseURL(baseURL), WithHTTPClient(localHTTPClient(srv)))
}

func jsonCaptureHandler(target *map[string]any, response string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(target); err != nil {
			panic(err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, response)
	})
}

type failingBodyTransport struct {
	base http.RoundTripper
}

func (t failingBodyTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	_ = resp.Body.Close()
	resp.Body = io.NopCloser(failingReader{})
	return resp, nil
}

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) {
	return 0, errors.New("read failed")
}

func notFoundHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"error":"not_found"}`)
	})
}
