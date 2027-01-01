package esa

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Mutations can disable WithBaseURL or WithHTTPClient. Restrict the default
// transport and the independent transports returned by httptest.Server
// before any of them can resolve or dial an external host.
func TestMain(m *testing.M) {
	http.DefaultTransport = loopbackOnly(http.DefaultTransport)
	m.Run()
}

// The in-memory server accepts any host. Use a loopback address so the
// same network guard applies to both in-memory and TCP tests.
const localTestURL = "http://127.0.0.1"

func localHTTPClient(srv *httptest.Server) *http.Client {
	c := *srv.Client()
	c.Transport = loopbackOnly(c.Transport)
	return &c
}

func loopbackOnly(base http.RoundTripper) http.RoundTripper {
	return roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if !net.ParseIP(r.URL.Hostname()).IsLoopback() {
			if r.Body != nil {
				_ = r.Body.Close()
			}
			return nil, errors.New("test blocked a non-loopback request")
		}
		return base.RoundTrip(r)
	})
}

func TestLoopbackOnlyBlocksExternalRequests(t *testing.T) {
	guard := loopbackOnly(roundTripFunc(func(r *http.Request) (*http.Response, error) {
		t.Fatal("unexpected request passed to the transport")
		return nil, nil
	}))
	for _, raw := range []string{"https://test.invalid/", "https://192.0.2.1/", "https://[2001:db8::1]/"} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, raw, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := guard.RoundTrip(req); err == nil {
			t.Fatal("expected non-loopback request to be rejected")
		}
	}
}
