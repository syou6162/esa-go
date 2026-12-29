package esa

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return fn(r)
}

func TestCreatePostInFlightCancellation(t *testing.T) {
	for _, cause := range []error{context.Canceled, context.DeadlineExceeded} {
		t.Run(cause.Error(), func(t *testing.T) {
			// Use virtual time and a blocked transport, with no real network or timer races.
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				var calls int
				transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
					defer r.Body.Close()
					calls++
					if cause == context.Canceled {
						cancel()
					}
					<-r.Context().Done()
					return nil, r.Context().Err()
				})
				c := NewClient("test", "", WithBaseURL("http://127.0.0.1:0"), WithHTTPClient(&http.Client{Timeout: time.Second, Transport: transport}))
				post, err := c.CreatePost(ctx, CreatePostInput{Name: "memo"})
				if post != nil || !errors.Is(err, cause) || calls != 1 {
					t.Fatalf("CreatePost = %#v, %v, calls = %d; want nil, %v and one call", post, err, calls, cause)
				}
			})
		})
	}
}

func TestCreatePostDoesNotReplayFailedWrite(t *testing.T) {
	for _, status := range []int{http.StatusTooManyRequests, http.StatusServiceUnavailable, http.StatusCreated} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			var writes atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				writes.Add(1)
				if status == http.StatusCreated {
					// A complete JSON object arrives, but the transfer ends early.
					w.Header().Set("Content-Length", "100")
				} else {
					w.Header().Set("Retry-After", "0")
				}
				w.WriteHeader(status)
				_, _ = io.WriteString(w, `{"number":42,"body_md":"memo"}`)
			}))
			defer srv.Close()
			post, err := testClient(srv).CreatePost(t.Context(), CreatePostInput{Name: "memo"})
			if post != nil || err == nil || writes.Load() != 1 {
				t.Fatalf("CreatePost = %#v, %v, writes = %d; want nil, error and one write", post, err, writes.Load())
			}
			if status == http.StatusCreated {
				if !errors.Is(err, io.ErrUnexpectedEOF) {
					t.Errorf("got %v, want interrupted response", err)
				}
			} else if !strings.Contains(err.Error(), fmt.Sprintf("status %d", status)) {
				t.Errorf("got %v, want status %d", err, status)
			}
		})
	}
}
