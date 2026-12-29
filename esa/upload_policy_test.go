package esa

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUploadFileRejectsInvalidPolicyBeforeUpload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "memo.txt")
	if err := os.WriteFile(path, []byte("memo"), 0600); err != nil {
		t.Fatal(err)
	}

	check := func(t *testing.T, policy map[string]any, field string) {
		t.Helper()
		body, err := json.Marshal(policy)
		if err != nil {
			t.Fatal(err)
		}
		// Observe even a malformed storage request without dialing its URL.
		var calls int
		transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
			defer r.Body.Close()
			calls++
			if calls != 1 || !strings.HasSuffix(r.URL.Path, "/attachments/policies") {
				return nil, errors.New("unexpected storage request")
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(body))}, nil
		})
		c := NewClient("test", "", WithBaseURL("http://127.0.0.1:0"), WithHTTPClient(&http.Client{Transport: transport}))
		got, err := c.UploadFile(t.Context(), path)
		if got != "" || err == nil || calls != 1 {
			t.Fatalf("expected a failed policy and no storage request, calls = %d", calls)
		}
		if !strings.Contains(err.Error(), field) || strings.Contains(err.Error(), "marker") ||
			strings.Contains(err.Error(), "storage.invalid") {
			t.Error("expected the invalid field name without policy values")
		}
	}

	attachment := map[string]any{
		"endpoint": "https://storage.invalid/?signature=marker",
		"url":      "https://cdn.invalid/a%20b",
	}
	t.Run("missing form", func(t *testing.T) {
		check(t, map[string]any{"attachment": attachment}, "form")
	})
	t.Run("null form", func(t *testing.T) {
		check(t, map[string]any{"attachment": attachment, "form": nil}, "form")
	})
	for _, field := range []string{"endpoint", "url"} {
		for _, tc := range []struct {
			name  string
			value any
		}{
			{"missing", nil}, {"null", nil}, {"empty", ""}, {"whitespace", " "},
			{"relative", "/file?signature=marker"}, {"hostless", "https:///file"},
			{"scheme", "file://example.invalid/file"}, {"credentials", "https://user:marker@storage.invalid/file"},
			{"path", "https://storage.invalid/%xx?signature=marker"}, {"query", "https://storage.invalid/?signature=marker%xx"},
			{"port", "https://storage.invalid:65536/file"}, {"zero port", "https://storage.invalid:0/file"},
			{"empty port", "https://storage.invalid:/file"}, {"raw space", "https://storage.invalid/a b"},
		} {
			t.Run(field+"/"+tc.name, func(t *testing.T) {
				bad := maps.Clone(attachment)
				if tc.name == "missing" {
					delete(bad, field)
				} else {
					bad[field] = tc.value
				}
				check(t, map[string]any{"attachment": bad, "form": map[string]string{}}, "attachment."+field)
			})
		}
	}
}
