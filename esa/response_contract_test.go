package esa

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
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
				_, _ = io.WriteString(w, `{"number":42,"body_md":"","posts":[{"number":42,"body_md":""}],"total_count":1,"revision":{"number":1,"body_md":""}}`)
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
		_, _ = io.WriteString(w, `{"total_count":0,"posts":[],"revisions":[]}`)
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
		Transport: failingBodyTransport{base: localHTTPClient(srv).Transport},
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

// Clients can inspect decoding failures through errors.As. Keep the
// original field paths without exposing new internal type names.
func TestJSONTypeErrorContext(t *testing.T) {
	check := func(err error, field string) {
		t.Helper()
		var typeErr *json.UnmarshalTypeError
		if !errors.As(err, &typeErr) || typeErr.Struct != "" || typeErr.Field != field {
			t.Fatalf("want type error for %q on anonymous response, got %v", field, err)
		}
	}

	c := responseClient(t, `{"total_count":"bad","posts":[]}`)
	_, err := c.SearchByCategory(t.Context(), "test")
	check(err, "total_count")
	_, err = c.SearchPosts(t.Context(), SearchPostsInput{})
	check(err, "total_count")

	c = responseClient(t, `{"form":false}`)
	path := filepath.Join(t.TempDir(), "memo.txt")
	if err := os.WriteFile(path, []byte("memo"), 0600); err != nil {
		t.Fatal(err)
	}
	_, err = c.UploadFile(t.Context(), path)
	check(err, "form")
}
