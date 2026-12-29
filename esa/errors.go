package esa

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// ValidationError reports invalid esa input.
type ValidationError struct {
	Message string
	Issues  []string
}

// Error returns the validation failure message.
func (e *ValidationError) Error() string {
	return e.Message
}

// NewValidationError creates a typed validation error from issue messages.
func NewValidationError(issues []string) *ValidationError {
	copied := append([]string(nil), issues...)
	return &ValidationError{
		Message: "バリデーションエラー: " + strings.Join(copied, "; "),
		Issues:  copied,
	}
}

// ErrNotFound identifies an explicitly empty SearchByCategory result or
// HTTP 404 from GetPost, ListRevisions, GetRevision or CompareRevisions.
// HTTP 404 from a search or write does not wrap ErrNotFound.
var ErrNotFound = errors.New("esa: post or revision not found")

func (c *Client) httpStatusError(op string, endpoint *url.URL, resp *http.Response) error {
	body, readErr := readErrorBody(resp.Body)
	safeEndpoint := safeURL(endpoint)
	if readErr != nil {
		return fmt.Errorf("%s via %s: status %d: %w", op, safeEndpoint, resp.StatusCode, readErr)
	}
	return fmt.Errorf("%s via %s: status %d, body: %s", op, safeEndpoint, resp.StatusCode, redactSecrets(string(body)))
}

func (c *Client) notFoundStatusError(op string, endpoint *url.URL, resp *http.Response) error {
	body, readErr := readErrorBody(resp.Body)
	safeEndpoint := safeURL(endpoint)
	if readErr != nil {
		return fmt.Errorf("%s via %s: status %d: %w: %w", op, safeEndpoint, resp.StatusCode, ErrNotFound, readErr)
	}
	return fmt.Errorf("%s via %s: status %d, body: %s: %w", op, safeEndpoint, resp.StatusCode, redactSecrets(string(body)), ErrNotFound)
}

func readErrorBody(reader io.Reader) ([]byte, error) {
	return io.ReadAll(io.LimitReader(reader, 4096))
}

type transportError struct {
	message string
	cause   error
}

func (e *transportError) Error() string {
	return e.message
}

func (e *transportError) Unwrap() error {
	return e.cause
}

func wrapTransportError(op string, endpoint *url.URL, cause error) error {
	return &transportError{
		message: fmt.Sprintf("%s via %s: %s", op, safeURL(endpoint), redactSecrets(cause.Error())),
		cause:   cause,
	}
}
