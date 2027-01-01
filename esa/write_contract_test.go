package esa

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"
)

// Compare the whole JSON object. An unexpected key can change a field that
// the caller intended to leave untouched.
func checkWriteRequest(t *testing.T, method, path string, wantPost map[string]any, write func(*Client) (*Post, error)) {
	t.Helper()
	var writes atomic.Int32
	srv := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writes.Add(1)
		if r.Method != method || r.RequestURI != path {
			t.Errorf("request = %s %s, want %s %s", r.Method, r.RequestURI, method, path)
		}
		var got map[string]any
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Error(err)
		}
		if want := map[string]any{"post": wantPost}; !reflect.DeepEqual(got, want) {
			t.Errorf("request body = %#v, want %#v", got, want)
		}
		_, _ = io.WriteString(w, `{"number":42,"revision_number":6}`)
	}))
	_, err := write(testClient(srv))
	srv.Close()
	if err != nil {
		t.Fatal(err)
	}
	if n := writes.Load(); n != 1 {
		t.Errorf("write count = %d, want 1", n)
	}
}

func TestRollbackRevisionFieldPresence(t *testing.T) {
	const path = "/teams/example-team/posts/42/revisions/4/rollback"
	for _, tc := range []struct {
		wip     *bool
		message *string
		want    map[string]any
	}{
		{nil, nil, map[string]any{}},
		{nil, new(""), map[string]any{"message": ""}},
		{nil, new("復元"), map[string]any{"message": "復元"}},
		{new(false), nil, map[string]any{"wip": false}},
		{new(false), new(""), map[string]any{"wip": false, "message": ""}},
		{new(false), new("復元"), map[string]any{"wip": false, "message": "復元"}},
		{new(true), nil, map[string]any{"wip": true}},
		{new(true), new(""), map[string]any{"wip": true, "message": ""}},
		{new(true), new("復元"), map[string]any{"wip": true, "message": "復元"}},
	} {
		t.Run(fmt.Sprint(tc.want), func(t *testing.T) {
			checkWriteRequest(t, http.MethodPost, path, tc.want, func(c *Client) (*Post, error) {
				return c.RollbackRevision(t.Context(), RollbackRevisionInput{
					PostNumber: 42, RevisionNumber: 4, WIP: tc.wip, Message: tc.message,
				})
			})
		})
	}
}

func TestPostWriteFieldPresence(t *testing.T) {
	const posts = "/teams/example-team/posts"
	const path = posts + "/42"
	for _, tc := range []struct {
		name string
		tags []string
		want []any
	}{
		{"nil", nil, []any{}},
		{"empty", []string{}, []any{}},
		{"ordered", []string{"資料", "memo"}, []any{"資料", "memo"}},
	} {
		t.Run("create/"+tc.name, func(t *testing.T) {
			want := map[string]any{
				"name": "題", "category": "", "body_md": "", "message": "", "tags": tc.want, "wip": false,
			}
			checkWriteRequest(t, http.MethodPost, posts, want, func(c *Client) (*Post, error) {
				return c.CreatePost(t.Context(), CreatePostInput{Name: "題", Tags: tc.tags})
			})
		})
		t.Run("body and tags/"+tc.name, func(t *testing.T) {
			want := map[string]any{"body_md": "", "tags": tc.want, "message": ""}
			checkWriteRequest(t, http.MethodPatch, path, want, func(c *Client) (*Post, error) {
				return c.UpdatePost(t.Context(), UpdatePostInput{PostNumber: 42, Tags: tc.tags})
			})
		})
		t.Run("tags only/"+tc.name, func(t *testing.T) {
			want := map[string]any{"tags": tc.want, "message": ""}
			checkWriteRequest(t, http.MethodPatch, path, want, func(c *Client) (*Post, error) {
				return c.UpdateTags(t.Context(), UpdateTagsInput{PostNumber: 42, Tags: tc.tags})
			})
		})
	}
	t.Run("body only", func(t *testing.T) {
		want := map[string]any{"body_md": "", "message": ""}
		checkWriteRequest(t, http.MethodPatch, path, want, func(c *Client) (*Post, error) {
			return c.UpdatePostBodyOnly(t.Context(), UpdatePostBodyOnlyInput{PostNumber: 42})
		})
	})
	t.Run("rename", func(t *testing.T) {
		want := map[string]any{"name": "新題", "message": "", "wip": false}
		checkWriteRequest(t, http.MethodPatch, path, want, func(c *Client) (*Post, error) {
			return c.UpdatePostName(t.Context(), UpdatePostNameInput{PostNumber: 42, Name: "新題"})
		})
	})
}
