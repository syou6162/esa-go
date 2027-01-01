package esa

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSafeURLPreservesInput(t *testing.T) {
	const raw = "https://user:pass@example.invalid/path?key=value#section"
	endpoint, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if safeURL(endpoint) != "https://example.invalid/path" {
		t.Fatal("safeURL must remove user info, query and fragment")
	}
	if endpoint.String() != raw {
		t.Fatal("safeURL modified the input URL")
	}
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
	if _, ok := errors.AsType[*url.Error](err); !ok {
		t.Fatalf("error = %T, want wrapped *url.Error", err)
	}
}

func TestRedactSecretsSchemeLessQuery(t *testing.T) {
	message := redactSecrets("request failed ?signature=fragment-secret")
	if strings.Contains(message, "fragment-secret") || !strings.Contains(message, "?signature=[REDACTED]") {
		t.Fatalf("redacted message = %q", message)
	}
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
