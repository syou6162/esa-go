package esa

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func responseClient(t *testing.T, body string) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return testClient(srv)
}

// A caller may create on ErrNotFound or overwrite on success. Neither is
// safe when a response is malformed, even if the server returned HTTP 200.
func checkInvalidResponse[T any](t *testing.T, result *T, err error) {
	t.Helper()
	if result != nil || err == nil || errors.Is(err, ErrNotFound) {
		t.Errorf("got %#v, %v, want nil and an error distinct from ErrNotFound", result, err)
	}
}

func TestIncompleteSearchDoesNotAuthorizeCreation(t *testing.T) {
	for _, body := range []string{
		`null`, `{}`, `{"posts":[]}`, `{"total_count":0}`,
		`{"posts":null,"total_count":0}`, `{"posts":[],"total_count":null}`,
		`{"posts":[],"total_count":-1}`, `{"posts":[],"total_count":1}`,
		`{"posts":[{"number":42,"body_md":""}],"total_count":0}`,
		`{"posts":[{"number":42,"body_md":""},{"number":43,"body_md":"x"}],"total_count":1}`,
		`{"posts":[],"total_count":0} {}`, `{"posts":[],"total_count":0} trailing`,
		`{"posts":[{"number":42,"body_md":""},null],"total_count":2}`,
	} {
		t.Run(body, func(t *testing.T) {
			c := responseClient(t, body)
			post, err := c.SearchByCategory(t.Context(), "test")
			checkInvalidResponse(t, post, err)
			result, err := c.SearchPosts(t.Context(), SearchPostsInput{})
			checkInvalidResponse(t, result, err)
		})
	}
}

func TestPostReadsRequireNumberAndBody(t *testing.T) {
	for _, raw := range []string{
		`null`, `{}`, `{"number":42}`, `{"number":42,"body_md":null}`,
		`{"number":42,"body_md":false}`, `{"body_md":"text"}`,
		`{"number":0,"body_md":"text"}`, `{"number":-1,"body_md":"text"}`,
	} {
		t.Run(raw, func(t *testing.T) {
			post, err := responseClient(t, raw).GetPost(t.Context(), 42)
			checkInvalidResponse(t, post, err)
			search := responseClient(t, `{"total_count":1,"posts":[`+raw+`]}`)
			post, err = search.SearchByCategory(t.Context(), "test")
			checkInvalidResponse(t, post, err)
			result, err := search.SearchPosts(t.Context(), SearchPostsInput{})
			checkInvalidResponse(t, result, err)
		})
	}
	other, err := responseClient(t, `{"number":43,"body_md":"other"}`).GetPost(t.Context(), 42)
	checkInvalidResponse(t, other, err)
}

func TestEmptyBodyAndEmptyPageAreValid(t *testing.T) {
	const raw = `{"number":42,"body_md":"","tags":["資料"],"future":true}`
	post, err := responseClient(t, raw+"\n ").GetPost(t.Context(), 42)
	if err != nil || post == nil || post.BodyMD != "" || post.Number != 42 {
		t.Fatalf("GetPost = %#v, %v", post, err)
	}
	search := responseClient(t, `{"total_count":2,"posts":[`+raw+`]}`)
	post, err = search.SearchByCategory(t.Context(), "test")
	if err != nil || post == nil || post.BodyMD != "" || post.Number != 42 || len(post.Tags) != 1 || post.Tags[0] != "資料" {
		t.Fatalf("SearchByCategory = %#v, %v", post, err)
	}
	for _, tc := range []struct{ page, total int }{{1, 0}, {2, 1}} {
		c := responseClient(t, fmt.Sprintf(`{"total_count":%d,"posts":[]}`, tc.total))
		res, err := c.SearchPosts(t.Context(), SearchPostsInput{Page: tc.page})
		if err != nil || res == nil || res.TotalCount != tc.total || res.Posts == nil || len(res.Posts) != 0 {
			t.Fatalf("SearchPosts page %d = %#v, %v", tc.page, res, err)
		}
	}
}

func TestInvalidRevisionResponses(t *testing.T) {
	for _, raw := range []string{
		`{`, `null`, `{}`, `{"revisions":null}`, `{"revisions":[null]}`,
		`{"revisions":[{"number":1,"body_md":""},{"number":0,"body_md":""}]}`,
		`{"revisions":[{"number":1}]}`, `{"revisions":[{"number":1,"body_md":null}]}`,
	} {
		list, err := responseClient(t, raw).ListRevisions(t.Context(), ListRevisionsInput{PostNumber: 42})
		checkInvalidResponse(t, list, err)
	}
	get := GetRevisionInput{PostNumber: 42, RevisionNumber: 2}
	for _, raw := range []string{
		`{`, `null`, `{}`, `{"revision":null}`, `{"revision":{"number":2}}`,
		`{"revision":{"number":2,"body_md":null}}`, `{"revision":{"number":3,"body_md":""}}`,
	} {
		rev, err := responseClient(t, raw).GetRevision(t.Context(), get)
		checkInvalidResponse(t, rev, err)
	}
	rev, err := responseClient(t, `{"revision":{"number":2,"body_md":""}}`).GetRevision(t.Context(), get)
	if err != nil || rev == nil || rev.BodyMD != "" {
		t.Fatalf("empty revision = %#v, %v", rev, err)
	}

	compare := CompareRevisionsInput{PostNumber: 42, FromRevisionNumber: 1, ToRevisionNumber: 2}
	for _, raw := range []string{
		`{`, `null`, `{}`, `{"diff":null}`, `{"diff":{}}`,
		`{"diff":{"from_revision_number":1,"to_revision_number":2,"diff_text":""}}`,
		`{"diff":{"from_revision_number":1,"to_revision_number":2,"diff_html":""}}`,
		`{"diff":{"from_revision_number":3,"to_revision_number":2,"diff_text":"","diff_html":""}}`,
		`{"diff":{"from_revision_number":1,"to_revision_number":3,"diff_text":"","diff_html":""}}`,
	} {
		diff, err := responseClient(t, raw).CompareRevisions(t.Context(), compare)
		checkInvalidResponse(t, diff, err)
	}
	const unchanged = `{"diff":{"from_revision_number":1,"to_revision_number":2,"diff_text":"","diff_html":""}}`
	diff, err := responseClient(t, unchanged).CompareRevisions(t.Context(), compare)
	if err != nil || diff == nil || diff.DiffText != "" || diff.DiffHTML != "" {
		t.Fatalf("empty diff = %#v, %v", diff, err)
	}
}

func TestRollbackRequiresRestoredPost(t *testing.T) {
	for _, raw := range []string{
		`{`, `null`, `{}`, `{"number":42}`, `{"number":42,"revision_number":0}`,
		`{"number":43,"revision_number":6}`, `{"number":42,"revision_number":6}null`,
	} {
		post, err := responseClient(t, raw).RollbackRevision(t.Context(), RollbackRevisionInput{PostNumber: 42, RevisionNumber: 2})
		checkInvalidResponse(t, post, err)
	}
}

func TestWriteRequiresPostNumber(t *testing.T) {
	for _, raw := range []string{`null`, `{}`, `{"number":0}`, `{"number":-1}`} {
		c := responseClient(t, raw)
		post, err := c.CreatePost(t.Context(), CreatePostInput{Name: "memo"})
		checkInvalidResponse(t, post, err)
		post, err = c.UpdatePostBodyOnly(t.Context(), UpdatePostBodyOnlyInput{PostNumber: 42})
		checkInvalidResponse(t, post, err)
	}
}
