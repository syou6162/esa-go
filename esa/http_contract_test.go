package esa

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

// A failed search must never instruct a caller to create a missing post,
// even when the 404 body looks like a successful zero-result search.
func TestHTTP404ByOperation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"posts":[],"total_count":0}`)
	}))
	defer srv.Close()
	c, ctx := testClient(srv), t.Context()
	check := func(op string, err error, wantNotFound bool) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), "status 404") || errors.Is(err, ErrNotFound) != wantNotFound {
			t.Errorf("%s: got %v, want status 404 with ErrNotFound=%t", op, err, wantNotFound)
		}
	}
	_, err := c.SearchByCategory(ctx, "memo")
	check("SearchByCategory", err, false)
	_, err = c.SearchPosts(ctx, SearchPostsInput{})
	check("SearchPosts", err, false)
	_, err = c.GetPost(ctx, 42)
	check("GetPost", err, true)
	_, err = c.GetRevision(ctx, GetRevisionInput{PostNumber: 42, RevisionNumber: 1})
	check("GetRevision", err, true)
	_, err = c.CreatePost(ctx, CreatePostInput{Name: "memo"})
	check("CreatePost", err, false)
	_, err = c.UpdatePostBodyOnly(ctx, UpdatePostBodyOnlyInput{PostNumber: 42})
	check("UpdatePostBodyOnly", err, false)
	_, err = c.RollbackRevision(ctx, RollbackRevisionInput{PostNumber: 42, RevisionNumber: 1})
	check("RollbackRevision", err, false)
}

func TestQueryFieldsByOperation(t *testing.T) {
	client := func(want url.Values) *Client {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			got, err := url.ParseQuery(r.URL.RawQuery)
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Errorf("%s: query = %#v, %v, want %#v", r.URL.Path, got, err, want)
			}
			_, _ = io.WriteString(w, `{"posts":[{"number":42,"body_md":"memo"}],"total_count":1,"revisions":[]}`)
		}))
		t.Cleanup(srv.Close)
		return testClient(srv)
	}
	ctx := t.Context()
	category := client(url.Values{"q": {`category:"日記/A+B & C"`}, "per_page": {"1"}})
	if _, err := category.SearchByCategory(ctx, "日記/A+B & C"); err != nil {
		t.Fatal(err)
	}
	// An empty search omits q, but pagination defaults still apply.
	search := client(url.Values{"page": {"1"}, "per_page": {"20"}, "sort": {"created"}, "order": {"asc"}})
	if _, err := search.SearchPosts(ctx, SearchPostsInput{Sort: "created", Order: "asc"}); err != nil {
		t.Fatal(err)
	}
	for key, in := range map[string]ListRevisionsInput{
		"page": {PostNumber: 42, Page: 3}, "per_page": {PostNumber: 42, PerPage: 3},
	} {
		if _, err := client(url.Values{key: {"3"}}).ListRevisions(ctx, in); err != nil {
			t.Fatal(err)
		}
	}
}
