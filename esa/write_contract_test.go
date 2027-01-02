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

func TestUpdatePostBodyOnlyOriginalRevision(t *testing.T) {
	for _, tc := range []struct {
		name, before, response string
		overlapped             bool
	}{
		{"merged", "  変更前\r\n", `{"number":42,"body_md":"保存結果","overlapped":false}`, false},
		{"conflict with empty original body", "", `{"number":42,"body_md":"保存結果","overlapped":true}`, true},
		{"omitted overlapped", "変更前", `{"number":42,"body_md":"保存結果"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var payload map[string]any
			srv := httptest.NewTestServer(t, jsonCaptureHandler(&payload, tc.response))

			post, err := testClient(srv).UpdatePostBodyOnly(t.Context(), UpdatePostBodyOnlyInput{
				PostNumber: 42, BodyMD: "変更後", Message: "修正",
				OriginalRevision: &OriginalRevision{BodyMD: tc.before, Number: 5, User: "editor"},
			})
			if err != nil {
				t.Fatal(err)
			}
			want := map[string]any{"post": map[string]any{
				"body_md": "変更後", "message": "修正",
				"original_revision": map[string]any{"body_md": tc.before, "number": float64(5), "user": "editor"},
			}}
			if !reflect.DeepEqual(payload, want) {
				t.Errorf("request body = %#v, want %#v", payload, want)
			}
			if post.Overlapped != tc.overlapped || post.BodyMD != "保存結果" {
				t.Errorf("post = %#v, want server body and overlapped=%t", post, tc.overlapped)
			}
		})
	}
}

func TestUpdatePostBodyOnlyRejectsIncompleteOriginalRevision(t *testing.T) {
	client := noRequestClient(t)
	for _, rev := range []OriginalRevision{
		{Number: 0, User: "editor"},
		{Number: -1, User: "editor"},
		{Number: 5},
		{Number: 5, User: "  "},
	} {
		_, err := client.UpdatePostBodyOnly(t.Context(), UpdatePostBodyOnlyInput{
			PostNumber: 42, BodyMD: "変更後", OriginalRevision: &rev,
		})
		if err == nil {
			t.Errorf("accepted incomplete original revision %+v", rev)
		}
	}
}
