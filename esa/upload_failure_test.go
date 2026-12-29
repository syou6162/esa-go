package esa

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUploadFileFailureBoundaries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "memo.txt")
	if err := os.WriteFile(path, []byte("memo"), 0600); err != nil {
		t.Fatal(err)
	}
	const policy = `{"attachment":{"endpoint":"%s/upload","url":"%s/file"},"form":{}}`

	for _, fault := range []string{"truncated", "second JSON"} {
		t.Run(fault, func(t *testing.T) {
			storage := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				t.Error("invalid policy triggered a storage upload")
			}))
			defer storage.Close()
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if fault == "truncated" {
					w.Header().Set("Content-Length", "1024")
				}
				fmt.Fprintf(w, policy, storage.URL, storage.URL)
				if fault == "second JSON" {
					_, _ = io.WriteString(w, " {}")
				}
			}))
			defer api.Close()
			got, err := testClient(api).UploadFile(t.Context(), path)
			if got != "" || err == nil || (fault == "truncated" && !errors.Is(err, io.ErrUnexpectedEOF)) {
				t.Fatalf("UploadFile = %q, %v, want failed policy", got, err)
			}
		})
	}

	t.Run("cancellation during storage upload", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		const storage = "http://127.0.0.1:8080"
		calls := 0
		transport := loopbackOnly(roundTripFunc(func(r *http.Request) (*http.Response, error) {
			defer r.Body.Close()
			calls++
			if calls == 1 {
				body := strings.NewReader(fmt.Sprintf(policy, storage, storage))
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(body)}, nil
			}
			if r.URL.Path != "/upload" {
				t.Errorf("unexpected request to %s", r.URL.Path)
			}
			cancel()
			return nil, r.Context().Err()
		}))
		c := NewClient("test", "", WithBaseURL("http://127.0.0.1:0"), WithHTTPClient(&http.Client{Transport: transport}))
		got, err := c.UploadFile(ctx, path)
		if got != "" || !errors.Is(err, context.Canceled) || calls != 2 {
			t.Fatalf("UploadFile = %q, %v; requests = %d, want cancellation and no retry", got, err, calls)
		}
	})
}
