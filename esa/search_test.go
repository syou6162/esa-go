package esa

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestSearchByCategory(t *testing.T) {
	t.Run("found", func(t *testing.T) {
		var gotMethod, gotQuery, gotAuth, gotPath, gotPerPage string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotMethod = r.Method
			gotQuery = r.URL.Query().Get("q")
			gotPerPage = r.URL.Query().Get("per_page")
			gotAuth = r.Header.Get("Authorization")
			gotPath = r.URL.Path
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"total_count":1,"posts":[{"number":42,"body_md":"hello","tags":["tag-a"]}]}`))
		}))
		defer srv.Close()

		client := NewClient("example-team", "dummy-token", WithBaseURL(srv.URL+"/v1"), WithHTTPClient(localHTTPClient(srv)))
		post, err := client.SearchByCategory(context.Background(), "example/category/2025/05/03")
		if err != nil {
			t.Fatalf("SearchByCategory: %v", err)
		}
		if gotMethod != http.MethodGet {
			t.Errorf("method = %q, want GET", gotMethod)
		}
		if gotQuery != `category:"example/category/2025/05/03"` {
			t.Errorf("q = %q", gotQuery)
		}
		if gotPerPage != "1" {
			t.Errorf("per_page = %q, want 1", gotPerPage)
		}
		if gotAuth != "Bearer dummy-token" {
			t.Errorf("Authorization = %q", gotAuth)
		}
		if gotPath != "/v1/teams/example-team/posts" {
			t.Errorf("path = %q", gotPath)
		}
		if post == nil || post.Number != 42 {
			t.Fatalf("post = %#v", post)
		}
	})

	t.Run("empty result is not found", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"total_count":0,"posts":[]}`))
		}))
		defer srv.Close()

		client := testClient(srv)
		post, err := client.SearchByCategory(context.Background(), "example/category")
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("err = %v, want ErrNotFound", err)
		}
		if post != nil {
			t.Fatalf("post = %#v, want nil", post)
		}
	})

	t.Run("non-2xx", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error":"unauthorized"}`)
		}))
		defer srv.Close()

		_, err := testClient(srv).SearchByCategory(context.Background(), "example/category")
		if err == nil || !strings.Contains(err.Error(), "status 401") {
			t.Fatalf("err = %v, want status 401", err)
		}
	})

	t.Run("decode error", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, "{")
		}))
		defer srv.Close()

		_, err := testClient(srv).SearchByCategory(context.Background(), "example/category")
		if err == nil || !strings.Contains(err.Error(), "decode response") {
			t.Fatalf("err = %v, want decode response", err)
		}
	})
}

func TestSearchPosts(t *testing.T) {
	var gotQuery url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.Query()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"posts":[{"number":7,"body_md":"sample"}],"total_count":1,"page":1,"per_page":20}`))
	}))
	defer srv.Close()

	result, err := testClient(srv).SearchPosts(context.Background(), SearchPostsInput{Query: "user:example"})
	if err != nil {
		t.Fatalf("SearchPosts: %v", err)
	}
	if result.TotalCount != 1 || result.Posts[0].Number != 7 {
		t.Fatalf("result = %#v", result)
	}
	for key, want := range map[string]string{
		"q": "user:example", "page": "1", "per_page": "20", "sort": "updated", "order": "desc",
	} {
		if got := gotQuery.Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
}

func TestSearchPostsValidation(t *testing.T) {
	client := noRequestClient(t)
	tests := []SearchPostsInput{
		{Page: -1},
		{PerPage: -1},
		{PerPage: 101},
	}
	for _, input := range tests {
		if _, err := client.SearchPosts(context.Background(), input); err == nil {
			t.Errorf("SearchPosts(%+v): want error", input)
		}
	}
}
