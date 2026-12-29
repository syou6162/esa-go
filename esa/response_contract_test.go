package esa

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestClientStatusBoundary(t *testing.T) {
	// Return decodable results even on failure. A decode error would hide a
	// client accidentally accepting a 300 as success.
	for _, status := range []int{299, 300} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(status)
				_, _ = io.WriteString(w, `{"number":42,"posts":[{"number":42}],"total_count":1,"revision":{"number":1}}`)
			}))
			defer srv.Close()
			c := testClient(srv)
			ctx := t.Context()
			check := func(op string, err error) {
				t.Helper()
				if status == 299 && err != nil {
					t.Errorf("%s: %v", op, err)
				}
				if status == 300 && (err == nil || !strings.Contains(err.Error(), "status 300")) {
					t.Errorf("%s: got %v, want status 300 error", op, err)
				}
			}
			_, err := c.SearchByCategory(ctx, "test")
			check("SearchByCategory", err)
			_, err = c.SearchPosts(ctx, SearchPostsInput{})
			check("SearchPosts", err)
			_, err = c.GetPost(ctx, 42)
			check("GetPost", err)
			_, err = c.GetRevision(ctx, GetRevisionInput{PostNumber: 42, RevisionNumber: 1})
			check("GetRevision", err)
			_, err = c.UpdatePostBodyOnly(ctx, UpdatePostBodyOnlyInput{PostNumber: 42})
			check("UpdatePostBodyOnly", err)
		})
	}
}

func TestSearchByCategoryNeedsBothCountAndPost(t *testing.T) {
	for _, response := range []string{`{"total_count":1,"posts":[]}`, `{"total_count":0,"posts":[{"number":42}]}`} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, response)
		}))
		post, err := testClient(srv).SearchByCategory(t.Context(), "test")
		srv.Close()
		if post != nil || !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: got %#v, %v, want nil, ErrNotFound", response, post, err)
		}
	}
}

func TestPageSizeUpperBound(t *testing.T) {
	const query = "日本語 + # ? & % ="
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("page") != "2" || q.Get("per_page") != "100" {
			t.Errorf("pagination = %v", q)
		}
		if strings.HasSuffix(r.URL.Path, "/posts") && q.Get("q") != query {
			t.Errorf("search query = %q, want %q", q.Get("q"), query)
		}
		_, _ = io.WriteString(w, `{"posts":[],"revisions":[]}`)
	}))
	defer srv.Close()
	c := testClient(srv)
	if _, err := c.SearchPosts(t.Context(), SearchPostsInput{Query: query, Page: 2, PerPage: 100}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ListRevisions(t.Context(), ListRevisionsInput{PostNumber: 42, Page: 2, PerPage: 100}); err != nil {
		t.Fatal(err)
	}
}

func TestNotFoundSurvivesBodyReadFailure(t *testing.T) {
	srv := httptest.NewServer(notFoundHandler())
	defer srv.Close()
	client := NewClient("example-team", "", WithBaseURL(srv.URL), WithHTTPClient(&http.Client{
		Transport: failingBodyTransport{base: srv.Client().Transport},
	}))
	_, err := client.GetPost(t.Context(), 42)
	if !errors.Is(err, ErrNotFound) || !strings.Contains(err.Error(), "read failed") {
		t.Fatalf("GetPost: got %v, want both ErrNotFound and read failure", err)
	}
}

func TestErrorURLRedaction(t *testing.T) {
	if got := redactSecrets("failed https://user:pass@example.invalid/file?param=private#part"); got != "failed https://example.invalid/file" {
		t.Error("expected just the endpoint in the error")
	}
	for _, u := range []*url.URL{nil, {Path: "/file"}, {Scheme: "https"}, {Host: "example.invalid"}} {
		if got := safeURL(u); got != "<unparseable-url>" {
			t.Errorf("incomplete URL produced %q", got)
		}
	}
	if got := redactSecrets("failed https://example.invalid/file%XX?param=private"); got != "failed <unparseable-url>" {
		t.Error("malformed URL was not redacted")
	}
}

func FuzzSafeURL(f *testing.F) {
	f.Add("a/b", "日本語 + %", "fragment")
	f.Add("", "", "")
	f.Fuzz(func(t *testing.T, user, param, fragment string) {
		u := &url.URL{
			Scheme: "https", Host: "example.invalid", Path: "/file",
			User:     url.UserPassword(user, param),
			RawQuery: url.Values{"data": {param}}.Encode(),
			Fragment: fragment,
		}
		before := u.String()
		if safeURL(u) != "https://example.invalid/file" || u.String() != before {
			t.Error("redaction must retain only the endpoint and leave the request untouched")
		}
	})
}
