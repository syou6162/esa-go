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
)

func TestGetPost(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		var gotAuth, gotMethod, gotPath string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotAuth = r.Header.Get("Authorization")
			gotMethod = r.Method
			gotPath = r.URL.Path
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"number":99,"name":"example title","body_md":""}`))
		}))
		defer srv.Close()

		post, err := testClient(srv).GetPost(context.Background(), 99)
		if err != nil {
			t.Fatalf("GetPost: %v", err)
		}
		if gotMethod != http.MethodGet || gotPath != "/teams/example-team/posts/99" {
			t.Errorf("request = %s %s", gotMethod, gotPath)
		}
		if gotAuth != "Bearer dummy-token" {
			t.Errorf("Authorization = %q", gotAuth)
		}
		if post.Number != 99 || post.Name != "example title" {
			t.Fatalf("post = %#v", post)
		}
	})

	t.Run("invalid number", func(t *testing.T) {
		client := noRequestClient(t)
		for _, number := range []int{0, -1} {
			if _, err := client.GetPost(context.Background(), number); err == nil {
				t.Errorf("GetPost(%d): want error", number)
			}
		}
	})

	t.Run("404 is not found", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"not found"}`))
		}))
		defer srv.Close()

		_, err := testClient(srv).GetPost(context.Background(), 404)
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("err = %v, want ErrNotFound", err)
		}
	})

	t.Run("decode error includes operation", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, "{")
		}))
		defer srv.Close()

		_, err := testClient(srv).GetPost(context.Background(), 7)
		if err == nil || !strings.Contains(err.Error(), "get post 7") || !strings.Contains(err.Error(), "decode response") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("non-404 non-2xx", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, `{"error":"internal"}`)
		}))
		defer srv.Close()

		_, err := testClient(srv).GetPost(context.Background(), 500)
		if err == nil || !strings.Contains(err.Error(), "status 500") {
			t.Fatalf("err = %v, want status 500", err)
		}
		if errors.Is(err, ErrNotFound) {
			t.Fatalf("err = %v, want not ErrNotFound", err)
		}
	})
}

func TestWritePayloads(t *testing.T) {
	t.Run("create normalizes nil tags", func(t *testing.T) {
		var payload map[string]any
		srv := httptest.NewServer(jsonCaptureHandler(&payload, `{"number":1}`))
		defer srv.Close()

		_, err := testClient(srv).CreatePost(context.Background(), CreatePostInput{
			Name: "example title", Category: "example/category", BodyMD: "body", Message: "create",
		})
		if err != nil {
			t.Fatalf("CreatePost: %v", err)
		}
		postPayload := payload["post"].(map[string]any)
		tags, ok := postPayload["tags"].([]any)
		if !ok || len(tags) != 0 {
			t.Fatalf("tags = %#v, want empty array", postPayload["tags"])
		}
	})

	t.Run("create includes expected fields only", func(t *testing.T) {
		var payload map[string]any
		srv := httptest.NewServer(jsonCaptureHandler(&payload, `{"number":1}`))
		defer srv.Close()

		_, err := testClient(srv).CreatePost(context.Background(), CreatePostInput{
			Name: "example title", Category: "example/category", BodyMD: "body",
			Message: "create", Tags: []string{"tag-a"}, WIP: true,
		})
		if err != nil {
			t.Fatalf("CreatePost: %v", err)
		}
		postPayload := payload["post"].(map[string]any)
		for key, want := range map[string]any{
			"name": "example title", "category": "example/category",
			"body_md": "body", "message": "create", "wip": true,
		} {
			if postPayload[key] != want {
				t.Errorf("%s = %#v, want %#v", key, postPayload[key], want)
			}
		}
		tags, ok := postPayload["tags"].([]any)
		if !ok || len(tags) != 1 || tags[0] != "tag-a" {
			t.Errorf("tags = %#v, want [tag-a]", postPayload["tags"])
		}
		for _, forbidden := range []string{"number", "url", "body_md_extra"} {
			if _, ok := postPayload[forbidden]; ok {
				t.Errorf("payload = %#v, want no %s", postPayload, forbidden)
			}
		}
	})

	t.Run("update and body only", func(t *testing.T) {
		var payloads []map[string]any
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var payload map[string]any
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Error(err)
			}
			payloads = append(payloads, payload)
			_, _ = w.Write([]byte(`{"number":2}`))
		}))
		defer srv.Close()

		client := testClient(srv)
		if _, err := client.UpdatePost(context.Background(), UpdatePostInput{
			PostNumber: 2, BodyMD: "body", Message: "update", Tags: nil,
		}); err != nil {
			t.Fatalf("UpdatePost: %v", err)
		}
		if _, err := client.UpdatePostBodyOnly(context.Background(), UpdatePostBodyOnlyInput{
			PostNumber: 2, BodyMD: "new body", Message: "body only",
		}); err != nil {
			t.Fatalf("UpdatePostBodyOnly: %v", err)
		}
		full := payloads[0]["post"].(map[string]any)
		if _, ok := full["tags"].([]any); !ok {
			t.Fatalf("tags = %#v, want array", full["tags"])
		}
		if full["body_md"] != "body" || full["message"] != "update" {
			t.Fatalf("payload = %#v, want body and message", full)
		}
		for _, forbidden := range []string{"name", "category", "wip"} {
			if _, ok := full[forbidden]; ok {
				t.Fatalf("payload = %#v, want no %s", full, forbidden)
			}
		}
		bodyOnly := payloads[1]["post"].(map[string]any)
		if _, ok := bodyOnly["tags"]; ok {
			t.Fatalf("body-only payload = %#v, want no tags", bodyOnly)
		}
		if bodyOnly["body_md"] != "new body" || bodyOnly["message"] != "body only" {
			t.Fatalf("payload = %#v, want body and message", bodyOnly)
		}
		for _, forbidden := range []string{"name", "category", "wip"} {
			if _, ok := bodyOnly[forbidden]; ok {
				t.Fatalf("payload = %#v, want no %s", bodyOnly, forbidden)
			}
		}
	})

	t.Run("title update omits body and tags", func(t *testing.T) {
		var payload map[string]any
		srv := httptest.NewServer(jsonCaptureHandler(&payload, `{"number":3}`))
		defer srv.Close()

		_, err := testClient(srv).UpdatePostName(context.Background(), UpdatePostNameInput{
			PostNumber: 3, Name: "new title", Message: "rename",
		})
		if err != nil {
			t.Fatalf("UpdatePostName: %v", err)
		}
		postPayload := payload["post"].(map[string]any)
		if _, ok := postPayload["body_md"]; ok {
			t.Fatalf("payload = %#v, want no body_md", postPayload)
		}
		if _, ok := postPayload["tags"]; ok {
			t.Fatalf("payload = %#v, want no tags", postPayload)
		}
		if postPayload["name"] != "new title" || postPayload["message"] != "rename" {
			t.Fatalf("payload = %#v, want name and message", postPayload)
		}
		if postPayload["wip"] != false {
			t.Fatalf("payload = %#v, want wip=false", postPayload)
		}
		if _, ok := postPayload["category"]; ok {
			t.Fatalf("payload = %#v, want no category", postPayload)
		}
	})
}

func TestCreatePostWIPPropagation(t *testing.T) {
	var payload map[string]any
	srv := httptest.NewServer(jsonCaptureHandler(&payload, `{"number":1}`))
	defer srv.Close()

	client := testClient(srv)
	for _, want := range []bool{true, false} {
		_, err := client.CreatePost(context.Background(), CreatePostInput{Name: "title", WIP: want})
		if err != nil {
			t.Fatalf("CreatePost(WIP=%t): %v", want, err)
		}
		postPayload := payload["post"].(map[string]any)
		if got := postPayload["wip"]; got != want {
			t.Errorf("wip = %v, want %t", got, want)
		}
	}
}

func TestWriteRequestMetadata(t *testing.T) {
	var gotMethod, gotPath, gotContentType string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotContentType = r.Header.Get("Content-Type")
		_, _ = io.WriteString(w, `{"number":1}`)
	}))
	defer srv.Close()

	_, err := testClient(srv).CreatePost(context.Background(), CreatePostInput{Name: "title"})
	if err != nil {
		t.Fatalf("CreatePost: %v", err)
	}
	if gotMethod != http.MethodPost || gotPath != "/teams/example-team/posts" {
		t.Errorf("request = %s %s", gotMethod, gotPath)
	}
	if gotContentType != "application/json" {
		t.Errorf("Content-Type = %q", gotContentType)
	}
}

func TestCreatePostRequiresName(t *testing.T) {
	if _, err := noRequestClient(t).CreatePost(t.Context(), CreatePostInput{BodyMD: "body"}); err == nil {
		t.Error("CreatePost accepted an empty name")
	}
}

func TestUpdatePostNameValidation(t *testing.T) {
	client := noRequestClient(t)
	for _, input := range []UpdatePostNameInput{{PostNumber: 1}, {Name: "title"}} {
		if _, err := client.UpdatePostName(context.Background(), input); err == nil {
			t.Errorf("UpdatePostName(%+v): want error", input)
		}
	}
}

func TestUpdateTagsRequestContract(t *testing.T) {
	var requests []struct {
		method string
		path   string
		auth   string
		body   map[string]any
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
			return
		}
		requests = append(requests, struct {
			method string
			path   string
			auth   string
			body   map[string]any
		}{r.Method, r.URL.Path, r.Header.Get("Authorization"), payload["post"].(map[string]any)})
		_ = json.NewEncoder(w).Encode(map[string]any{
			"number":          100,
			"revision_number": 7,
			"tags":            payload["post"].(map[string]any)["tags"],
		})
	}))
	defer srv.Close()

	client := testClient(srv)
	tests := []struct {
		name    string
		tags    []string
		message string
	}{
		{name: "message", tags: []string{"tag-a"}, message: "tag update"},
		{name: "empty message and nil tags", message: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			post, err := client.UpdateTags(context.Background(), UpdateTagsInput{
				PostNumber: 100,
				Tags:       tt.tags,
				Message:    tt.message,
			})
			if err != nil {
				t.Fatalf("UpdateTags(%+v): %v", tt, err)
			}
			if post == nil {
				t.Fatal("UpdateTags returned nil post")
			}
			if post.Number != 100 || post.RevisionNumber != 7 {
				t.Errorf("post = %+v, want number 100 and revision_number 7", post)
			}
			if len(post.Tags) != len(tt.tags) {
				t.Fatalf("post.Tags = %#v, want %#v", post.Tags, tt.tags)
			}
			for i := range tt.tags {
				if post.Tags[i] != tt.tags[i] {
					t.Errorf("post.Tags[%d] = %q, want %q", i, post.Tags[i], tt.tags[i])
				}
			}
		})
	}
	if len(requests) != len(tests) {
		t.Fatalf("request count = %d, want %d", len(requests), len(tests))
	}
	for i, request := range requests {
		if request.method != http.MethodPatch || request.path != "/teams/example-team/posts/100" {
			t.Errorf("request[%d] = %s %s", i, request.method, request.path)
		}
		if request.auth != "Bearer dummy-token" {
			t.Errorf("Authorization[%d] = %q", i, request.auth)
		}
		if len(request.body) != 2 {
			t.Errorf("payload[%d] = %#v, want only tags and message", i, request.body)
		}
		tags, ok := request.body["tags"].([]any)
		if !ok {
			t.Errorf("tags[%d] = %#v, want array", i, request.body["tags"])
		}
		if i == 0 && (len(tags) != 1 || tags[0] != "tag-a") {
			t.Errorf("tags[%d] = %#v, want [tag-a]", i, tags)
		}
		if i == 1 && len(tags) != 0 {
			t.Errorf("tags[%d] = %#v, want empty array", i, tags)
		}
		message, ok := request.body["message"]
		if !ok {
			t.Errorf("payload[%d] = %#v, want message key", i, request.body)
		} else if message != tests[i].message {
			t.Errorf("message[%d] = %#v, want %q", i, message, tests[i].message)
		}
		for _, forbidden := range []string{"name", "body_md", "category", "wip"} {
			if _, ok := request.body[forbidden]; ok {
				t.Errorf("payload[%d] = %#v, want no %s", i, request.body, forbidden)
			}
		}
	}
}

func TestUpdateTagsErrors(t *testing.T) {
	t.Run("non-2xx", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, `{"error":"forbidden"}`)
		}))
		defer srv.Close()

		post, err := testClient(srv).UpdateTags(context.Background(), UpdateTagsInput{PostNumber: 100, Tags: []string{"tag-a"}})
		if post != nil {
			t.Errorf("post = %+v, want nil", post)
		}
		if err == nil || !strings.Contains(err.Error(), "status 403") {
			t.Fatalf("err = %v, want status 403", err)
		}
	})

	t.Run("decode error", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, "{")
		}))
		defer srv.Close()

		post, err := testClient(srv).UpdateTags(context.Background(), UpdateTagsInput{PostNumber: 100, Tags: []string{"tag-a"}})
		if post != nil {
			t.Errorf("post = %+v, want nil", post)
		}
		if err == nil || !strings.Contains(err.Error(), "decode response") {
			t.Fatalf("err = %v, want decode response", err)
		}
	})
}

func TestWriteOperationsRejectInvalidPostNumbers(t *testing.T) {
	client := noRequestClient(t)
	for _, number := range []int{0, -1} {
		tests := []struct {
			name string
			call func() error
		}{
			{
				name: "UpdatePost",
				call: func() error {
					_, err := client.UpdatePost(context.Background(), UpdatePostInput{PostNumber: number, BodyMD: "body"})
					return err
				},
			},
			{
				name: "UpdatePostBodyOnly",
				call: func() error {
					_, err := client.UpdatePostBodyOnly(context.Background(), UpdatePostBodyOnlyInput{PostNumber: number, BodyMD: "body"})
					return err
				},
			},
			{
				name: "UpdatePostName",
				call: func() error {
					_, err := client.UpdatePostName(context.Background(), UpdatePostNameInput{PostNumber: number, Name: "title"})
					return err
				},
			},
			{
				name: "UpdateTags",
				call: func() error {
					_, err := client.UpdateTags(context.Background(), UpdateTagsInput{PostNumber: number, Tags: []string{"tag-a"}})
					return err
				},
			},
		}
		for _, tt := range tests {
			if err := tt.call(); err == nil {
				t.Errorf("%s(%d): want error", tt.name, number)
			}
		}
	}
}
