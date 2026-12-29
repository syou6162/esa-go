package esa

import (
	"context"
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
	"sync/atomic"
	"testing"
	"time"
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

func TestHTTPErrorDetailsAndRedaction(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"https://upload.example.invalid/file?signature=body-secret","auth":"Bearer body-secret"}`))
	}))
	defer srv.Close()

	_, err := testClient(srv).SearchPosts(context.Background(), SearchPostsInput{})
	if err == nil {
		t.Fatal("SearchPosts: want error")
	}
	message := err.Error()
	for _, want := range []string{"search posts", "status 400", "body"} {
		if !strings.Contains(message, want) {
			t.Errorf("error %q does not contain %q", message, want)
		}
	}
	for _, secret := range []string{"body-secret", "signature="} {
		if strings.Contains(message, secret) {
			t.Errorf("error %q contains secret %q", message, secret)
		}
	}
}

func TestTransportErrorRedactsPresignedURLAndPreservesCause(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/teams/example-team/attachments/policies" {
			_, _ = io.WriteString(w, `{"attachment":{"endpoint":"`+srv.URL+`/upload?signature=upload-secret","url":"https://cdn.example.invalid/image"},"form":{}}`)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	filePath := filepath.Join(t.TempDir(), "image.png")
	if err := os.WriteFile(filePath, []byte("image-data"), 0600); err != nil {
		t.Fatal(err)
	}
	client := NewClient("example-team", "dummy-token",
		WithBaseURL(srv.URL),
		WithHTTPClient(&http.Client{Transport: presignedErrorTransport{base: localHTTPClient(srv).Transport}}),
	)
	_, err := client.UploadFile(context.Background(), filePath)
	if err == nil {
		t.Fatal("UploadFile: want transport error")
	}
	if strings.Contains(err.Error(), "upload-secret") || strings.Contains(err.Error(), "signature=") {
		t.Fatalf("error leaked presigned URL: %v", err)
	}
	var urlErr *url.Error
	if !errors.As(err, &urlErr) {
		t.Fatalf("error = %T, want wrapped *url.Error", err)
	}
}

func TestRedactSecretsSchemeLessQuery(t *testing.T) {
	message := redactSecrets("request failed ?signature=fragment-secret")
	if strings.Contains(message, "fragment-secret") || !strings.Contains(message, "?signature=[REDACTED]") {
		t.Fatalf("redacted message = %q", message)
	}
}

func TestHTTPErrorBodyLimit(t *testing.T) {
	largeBody := strings.Repeat("x", 8192)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, largeBody)
	}))
	defer srv.Close()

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
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	client := NewClient("example-team", "dummy-token", WithBaseURL(srv.URL), WithHTTPClient(&http.Client{
		Transport: failingBodyTransport{base: localHTTPClient(srv).Transport},
	}))
	_, err := client.SearchPosts(context.Background(), SearchPostsInput{})
	if err == nil || !strings.Contains(err.Error(), "read failed") || !strings.Contains(err.Error(), "status 500") {
		t.Fatalf("err = %v", err)
	}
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

func TestDetectContentType(t *testing.T) {
	tests := map[string]string{
		"image.png": "image/png", "image.jpg": "image/jpeg", "image.jpeg": "image/jpeg",
		"image.gif": "image/gif", "image.webp": "image/webp", "image.bmp": "application/octet-stream",
		"video.mov": "video/quicktime", "video.mp4": "video/mp4", "video.m4v": "video/mp4",
		"video.webm": "video/webm", "video.ogv": "video/ogg", "video.avi": "application/octet-stream",
	}
	for path, want := range tests {
		if got := detectContentType(path); got != want {
			t.Errorf("detectContentType(%q) = %q, want %q", path, got, want)
		}
	}
}

func TestUploadFile(t *testing.T) {
	const content = "file\x00data"
	const attachmentURL = "https://cdn.example.invalid/attachment"
	for _, tt := range []struct {
		name                       string
		fileName, wantType         string
		policyStatus, uploadStatus int
		wantErrStatus              int
	}{
		{"image", "image.PNG", "image/png", 200, 201, 0},
		{"video", "video.MOV", "video/quicktime", 200, 200, 0},
		{"no content", "image.PNG", "image/png", 299, 204, 0},
		{"pending upload", "image.PNG", "image/png", 200, 202, 202},
		{"upload denied", "image.PNG", "image/png", 200, 403, 403},
		{"policy rejected", "image.PNG", "image/png", 300, 0, 300},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var uploads atomic.Int32
			storage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				uploads.Add(1)
				if tt.uploadStatus == 0 {
					t.Error("upload attempted after failed policy request")
					return
				}
				if r.Method != http.MethodPost || r.RequestURI != "/upload?signature=test" {
					t.Error("unexpected storage request")
				}
				if r.Header.Values("Authorization") != nil {
					t.Error("esa Authorization forwarded to storage")
				}
				if !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data; boundary=") {
					t.Error("missing multipart boundary")
				}
				file, header, err := r.FormFile("file")
				if err != nil {
					t.Error(err)
					return
				}
				defer file.Close()
				data, err := io.ReadAll(file)
				if err != nil || header.Filename != tt.fileName || string(data) != content || r.PostFormValue("policy") != "form-value" {
					t.Errorf("unexpected multipart upload for %q: %v", header.Filename, err)
				}
				w.WriteHeader(tt.uploadStatus)
			}))
			defer storage.Close()

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/teams/example-team/attachments/policies" ||
					r.Header.Get("Authorization") != "Bearer dummy-token" {
					t.Error("unexpected upload policy request")
				}
				var payload struct {
					Name, Type string
					Size       int
				}
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
					t.Error(err)
				}
				if payload.Name != tt.fileName || payload.Type != tt.wantType || payload.Size != len(content) {
					t.Errorf("unexpected policy payload: %+v", payload)
				}
				// Even a usable endpoint in a failed response must be ignored.
				w.WriteHeader(tt.policyStatus)
				fmt.Fprintf(w, `{"attachment":{"endpoint":"%s/upload?signature=test","url":"%s"},"form":{"policy":"form-value"}}`, storage.URL, attachmentURL)
			}))
			defer srv.Close()

			filePath := filepath.Join(t.TempDir(), tt.fileName)
			if err := os.WriteFile(filePath, []byte(content), 0600); err != nil {
				t.Fatal(err)
			}
			gotURL, err := testClient(srv).UploadFile(t.Context(), filePath)
			if tt.uploadStatus != 0 && uploads.Load() != 1 {
				t.Errorf("uploads = %d, want 1", uploads.Load())
			}
			if tt.wantErrStatus != 0 {
				if err == nil || gotURL != "" || !strings.Contains(err.Error(), fmt.Sprintf("status %d", tt.wantErrStatus)) {
					t.Fatalf("UploadFile = %q, %v, want empty URL and status %d", gotURL, err, tt.wantErrStatus)
				}
				if strings.Contains(err.Error(), "signature=test") {
					t.Error("error exposed upload signature")
				}
				return
			}
			if err != nil || gotURL != attachmentURL {
				t.Fatalf("UploadFile = %q, %v, want %q, nil", gotURL, err, attachmentURL)
			}
		})
	}
}

func TestUploadFileSizeLimit(t *testing.T) {
	const limit = 50 << 20
	filePath := filepath.Join(t.TempDir(), "huge.bin")
	if err := os.WriteFile(filePath, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(filePath, limit); err != nil {
		t.Fatal(err)
	}

	// Stop at the policy request to avoid buffering a 50 MiB upload.
	var policies atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		policies.Add(1)
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()
	client := testClient(srv)
	if _, err := client.UploadFile(t.Context(), filePath); err == nil || !strings.Contains(err.Error(), "status 403") {
		t.Fatalf("file at limit should reach policy request, got %v", err)
	}

	if err := os.Truncate(filePath, limit+1); err != nil {
		t.Fatal(err)
	}
	_, err := client.UploadFile(t.Context(), filePath)
	var fileErr *FileTooLargeError
	if !errors.As(err, &fileErr) {
		t.Fatalf("UploadFile error = %v, want *FileTooLargeError", err)
	}
	if fileErr.Path != filePath || fileErr.Size != limit+1 || fileErr.Max != limit {
		t.Fatalf("FileTooLargeError = %+v", fileErr)
	}
	if got := policies.Load(); got != 1 {
		t.Errorf("policy requests = %d, want 1 for the file at the limit only", got)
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
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotEscapedPath = r.URL.EscapedPath()
		_, _ = w.Write([]byte(`{"posts":[],"total_count":0}`))
	}))
	defer srv.Close()

	_, _ = NewClient("example/team", "dummy-token", WithBaseURL(srv.URL), WithHTTPClient(localHTTPClient(srv))).SearchPosts(context.Background(), SearchPostsInput{})
	if !strings.Contains(gotEscapedPath, "example%2Fteam") {
		t.Errorf("escaped path = %q", gotEscapedPath)
	}
}

func TestListRevisions(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		var gotMethod, gotPath, gotAuth string
		var gotQuery url.Values
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotMethod = r.Method
			gotPath = r.URL.Path
			gotAuth = r.Header.Get("Authorization")
			gotQuery = r.URL.Query()
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"revisions":[{"number":5,"name":"example title","full_name":"example/category/example title","category":"example/category","tags":["tag-a"],"body_md":"body","body_html":"<p>body</p>","diff":"<div class=\"diff\"></div>","message":"append entry","created_at":"2026-08-19T14:44:09+09:00","updated_at":"2026-08-19T14:44:09+09:00","wip":false,"created_by":{"name":"Example User","screen_name":"example","icon":"https://img.example.invalid/icon.png"},"url":"https://example.esa.io/posts/42/revisions/5"}],"prev_page":null,"next_page":2,"total_count":25,"page":1,"per_page":20,"max_per_page":100}`)
		}))
		defer srv.Close()

		result, err := testClient(srv).ListRevisions(context.Background(), ListRevisionsInput{PostNumber: 42, Page: 1, PerPage: 20})
		if err != nil {
			t.Fatalf("ListRevisions: %v", err)
		}
		if gotMethod != http.MethodGet || gotPath != "/teams/example-team/posts/42/revisions" {
			t.Errorf("request = %s %s", gotMethod, gotPath)
		}
		if gotAuth != "Bearer dummy-token" {
			t.Errorf("Authorization = %q", gotAuth)
		}
		if gotQuery.Get("page") != "1" || gotQuery.Get("per_page") != "20" {
			t.Errorf("query = %v", gotQuery)
		}
		if result.TotalCount != 25 || result.Page != 1 || result.PerPage != 20 || result.MaxPerPage != 100 {
			t.Errorf("pagination = %#v", result)
		}
		if result.PrevPage != nil {
			t.Errorf("PrevPage = %#v, want nil", result.PrevPage)
		}
		if result.NextPage == nil || *result.NextPage != 2 {
			t.Errorf("NextPage = %#v, want 2", result.NextPage)
		}
		if len(result.Revisions) != 1 {
			t.Fatalf("revisions = %#v", result.Revisions)
		}
		revision := result.Revisions[0]
		if revision.Number != 5 || revision.Name != "example title" || revision.FullName != "example/category/example title" ||
			revision.Category != "example/category" || revision.BodyMD != "body" || revision.BodyHTML != "<p>body</p>" ||
			revision.Diff != `<div class="diff"></div>` || revision.Message != "append entry" ||
			revision.CreatedAt != "2026-08-19T14:44:09+09:00" || revision.UpdatedAt != "2026-08-19T14:44:09+09:00" ||
			revision.WIP || revision.URL != "https://example.esa.io/posts/42/revisions/5" {
			t.Errorf("revision = %#v", revision)
		}
		if len(revision.Tags) != 1 || revision.Tags[0] != "tag-a" {
			t.Errorf("tags = %#v", revision.Tags)
		}
		if revision.CreatedBy.ScreenName != "example" || revision.CreatedBy.Name != "Example User" {
			t.Errorf("created_by = %#v", revision.CreatedBy)
		}
	})

	t.Run("omits pagination query when unset", func(t *testing.T) {
		var gotRawQuery string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotRawQuery = r.URL.RawQuery
			_, _ = io.WriteString(w, `{"revisions":[]}`)
		}))
		defer srv.Close()

		if _, err := testClient(srv).ListRevisions(context.Background(), ListRevisionsInput{PostNumber: 42}); err != nil {
			t.Fatalf("ListRevisions: %v", err)
		}
		if gotRawQuery != "" {
			t.Errorf("query = %q, want empty", gotRawQuery)
		}
	})

	t.Run("invalid input", func(t *testing.T) {
		client := noRequestClient(t)
		inputs := []ListRevisionsInput{
			{PostNumber: 0},
			{PostNumber: -1},
			{PostNumber: 42, Page: -1},
			{PostNumber: 42, PerPage: -1},
			{PostNumber: 42, PerPage: 101},
		}
		for _, input := range inputs {
			if _, err := client.ListRevisions(context.Background(), input); err == nil {
				t.Errorf("ListRevisions(%+v): want error", input)
			}
		}
	})

	t.Run("404 is not found", func(t *testing.T) {
		srv := httptest.NewServer(notFoundHandler())
		defer srv.Close()

		_, err := testClient(srv).ListRevisions(context.Background(), ListRevisionsInput{PostNumber: 42})
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("err = %v, want ErrNotFound", err)
		}
	})

	t.Run("decode error", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, "{")
		}))
		defer srv.Close()

		_, err := testClient(srv).ListRevisions(context.Background(), ListRevisionsInput{PostNumber: 42})
		if err == nil || !strings.Contains(err.Error(), "list revisions post 42") || !strings.Contains(err.Error(), "decode response") {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestGetRevision(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		var gotMethod, gotPath string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotMethod = r.Method
			gotPath = r.URL.Path
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"revision":{"number":3,"name":"example title","body_md":"body","message":"append entry","wip":true,"created_by":{"screen_name":"example"},"url":"https://example.esa.io/posts/42/revisions/3"}}`)
		}))
		defer srv.Close()

		revision, err := testClient(srv).GetRevision(context.Background(), GetRevisionInput{PostNumber: 42, RevisionNumber: 3})
		if err != nil {
			t.Fatalf("GetRevision: %v", err)
		}
		if gotMethod != http.MethodGet || gotPath != "/teams/example-team/posts/42/revisions/3" {
			t.Errorf("request = %s %s", gotMethod, gotPath)
		}
		if revision.Number != 3 || revision.BodyMD != "body" || revision.Message != "append entry" || !revision.WIP {
			t.Errorf("revision = %#v", revision)
		}
	})

	t.Run("invalid input", func(t *testing.T) {
		client := noRequestClient(t)
		inputs := []GetRevisionInput{
			{PostNumber: 0, RevisionNumber: 1},
			{PostNumber: 42, RevisionNumber: 0},
			{PostNumber: 42, RevisionNumber: -1},
		}
		for _, input := range inputs {
			if _, err := client.GetRevision(context.Background(), input); err == nil {
				t.Errorf("GetRevision(%+v): want error", input)
			}
		}
	})

	t.Run("404 is not found", func(t *testing.T) {
		srv := httptest.NewServer(notFoundHandler())
		defer srv.Close()

		_, err := testClient(srv).GetRevision(context.Background(), GetRevisionInput{PostNumber: 42, RevisionNumber: 999})
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("err = %v, want ErrNotFound", err)
		}
	})

	t.Run("non-404 non-2xx", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, `{"error":"internal"}`)
		}))
		defer srv.Close()

		_, err := testClient(srv).GetRevision(context.Background(), GetRevisionInput{PostNumber: 42, RevisionNumber: 3})
		if err == nil || !strings.Contains(err.Error(), "status 500") {
			t.Fatalf("err = %v, want status 500", err)
		}
		if errors.Is(err, ErrNotFound) {
			t.Fatalf("err = %v, want not ErrNotFound", err)
		}
	})
}

func TestCompareRevisions(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		var gotMethod, gotPath string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotMethod = r.Method
			gotPath = r.URL.Path
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"diff":{"from_revision_number":4,"to_revision_number":5,"diff_html":"<div class=\"diff\"></div>","diff_text":" body"}}`)
		}))
		defer srv.Close()

		diff, err := testClient(srv).CompareRevisions(context.Background(), CompareRevisionsInput{
			PostNumber: 42, FromRevisionNumber: 4, ToRevisionNumber: 5,
		})
		if err != nil {
			t.Fatalf("CompareRevisions: %v", err)
		}
		if gotMethod != http.MethodGet || gotPath != "/teams/example-team/posts/42/revisions/compare/4...5" {
			t.Errorf("request = %s %s", gotMethod, gotPath)
		}
		if diff.FromRevisionNumber != 4 || diff.ToRevisionNumber != 5 ||
			diff.DiffHTML != `<div class="diff"></div>` || diff.DiffText != " body" {
			t.Errorf("diff = %#v", diff)
		}
	})

	t.Run("invalid input", func(t *testing.T) {
		client := noRequestClient(t)
		inputs := []CompareRevisionsInput{
			{PostNumber: 0, FromRevisionNumber: 1, ToRevisionNumber: 2},
			{PostNumber: 42, FromRevisionNumber: 0, ToRevisionNumber: 2},
			{PostNumber: 42, FromRevisionNumber: 1, ToRevisionNumber: 0},
		}
		for _, input := range inputs {
			if _, err := client.CompareRevisions(context.Background(), input); err == nil {
				t.Errorf("CompareRevisions(%+v): want error", input)
			}
		}
	})

	t.Run("404 is not found", func(t *testing.T) {
		srv := httptest.NewServer(notFoundHandler())
		defer srv.Close()

		_, err := testClient(srv).CompareRevisions(context.Background(), CompareRevisionsInput{
			PostNumber: 42, FromRevisionNumber: 1, ToRevisionNumber: 999,
		})
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("err = %v, want ErrNotFound", err)
		}
	})
}

func TestRollbackRevision(t *testing.T) {
	t.Run("success with wip and message", func(t *testing.T) {
		var gotMethod, gotPath, gotContentType string
		var payload map[string]any
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotMethod = r.Method
			gotPath = r.URL.Path
			gotContentType = r.Header.Get("Content-Type")
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Error(err)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"number":42,"revision_number":6,"url":"https://example.esa.io/posts/42"}`)
		}))
		defer srv.Close()

		wip := true
		message := "revert oura summary"
		post, err := testClient(srv).RollbackRevision(context.Background(), RollbackRevisionInput{
			PostNumber: 42, RevisionNumber: 4, WIP: &wip, Message: &message,
		})
		if err != nil {
			t.Fatalf("RollbackRevision: %v", err)
		}
		if gotMethod != http.MethodPost || gotPath != "/teams/example-team/posts/42/revisions/4/rollback" {
			t.Errorf("request = %s %s", gotMethod, gotPath)
		}
		if gotContentType != "application/json" {
			t.Errorf("Content-Type = %q", gotContentType)
		}
		postPayload, ok := payload["post"].(map[string]any)
		if !ok {
			t.Fatalf("payload = %#v", payload)
		}
		if postPayload["wip"] != true || postPayload["message"] != "revert oura summary" {
			t.Errorf("post payload = %#v", postPayload)
		}
		if post.Number != 42 || post.RevisionNumber != 6 {
			t.Errorf("post = %#v", post)
		}
	})

	t.Run("omits wip and message when unset", func(t *testing.T) {
		var payload map[string]any
		srv := httptest.NewServer(jsonCaptureHandler(&payload, `{"number":42,"revision_number":6}`))
		defer srv.Close()

		if _, err := testClient(srv).RollbackRevision(context.Background(), RollbackRevisionInput{
			PostNumber: 42, RevisionNumber: 4,
		}); err != nil {
			t.Fatalf("RollbackRevision: %v", err)
		}
		postPayload, ok := payload["post"].(map[string]any)
		if !ok {
			t.Fatalf("payload = %#v", payload)
		}
		if len(postPayload) != 0 {
			t.Errorf("post payload = %#v, want no fields", postPayload)
		}
	})

	t.Run("invalid input", func(t *testing.T) {
		client := noRequestClient(t)
		inputs := []RollbackRevisionInput{
			{PostNumber: 0, RevisionNumber: 1},
			{PostNumber: 42, RevisionNumber: 0},
			{PostNumber: 42, RevisionNumber: -1},
		}
		for _, input := range inputs {
			if _, err := client.RollbackRevision(context.Background(), input); err == nil {
				t.Errorf("RollbackRevision(%+v): want error", input)
			}
		}
	})

	t.Run("non-2xx keeps status and body", func(t *testing.T) {
		tests := []struct {
			name   string
			status int
			body   string
		}{
			{name: "404", status: http.StatusNotFound, body: `{"error":"not_found"}`},
			{name: "400", status: http.StatusBadRequest, body: `{"error":"bad_request","message":"cannot rollback to the latest revision"}`},
			{name: "401", status: http.StatusUnauthorized, body: `{"error":"unauthorized"}`},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.WriteHeader(tt.status)
					_, _ = io.WriteString(w, tt.body)
				}))
				defer srv.Close()

				_, err := testClient(srv).RollbackRevision(context.Background(), RollbackRevisionInput{
					PostNumber: 42, RevisionNumber: 6,
				})
				if err == nil {
					t.Fatal("want error")
				}
				if !strings.Contains(err.Error(), fmt.Sprintf("status %d", tt.status)) || !strings.Contains(err.Error(), tt.body) {
					t.Fatalf("err = %v", err)
				}
				if !strings.Contains(err.Error(), "rollback post 42 to revision 6") {
					t.Fatalf("err = %v", err)
				}
			})
		}
	})
}

// A network error must not make a missing validation look like a pass.
func noRequestClient(t *testing.T) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("invalid input triggered %s %s", r.Method, r.URL.Path)
	}))
	t.Cleanup(srv.Close)
	return testClient(srv)
}

func testClient(srv *httptest.Server) *Client {
	return NewClient("example-team", "dummy-token", WithBaseURL(srv.URL), WithHTTPClient(localHTTPClient(srv)))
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

type presignedErrorTransport struct {
	base http.RoundTripper
}

func (t presignedErrorTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Path == "/upload" {
		return nil, &url.Error{
			Op:  req.Method,
			URL: req.URL.String(),
			Err: errors.New("connection refused"),
		}
	}
	return t.base.RoundTrip(req)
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
