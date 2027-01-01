package esa

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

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
	fileErr, ok := errors.AsType[*FileTooLargeError](err)
	if !ok {
		t.Fatalf("UploadFile error = %v, want *FileTooLargeError", err)
	}
	if fileErr.Path != filePath || fileErr.Size != limit+1 || fileErr.Max != limit {
		t.Fatalf("FileTooLargeError = %+v", fileErr)
	}
	if got := policies.Load(); got != 1 {
		t.Errorf("policy requests = %d, want 1 for the file at the limit only", got)
	}
}
