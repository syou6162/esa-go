package esa

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
)

// Alias the anonymous wire shape to preserve json.UnmarshalTypeError.Struct.
type uploadPolicy = struct {
	Attachment struct {
		Endpoint string `json:"endpoint"`
		URL      string `json:"url"`
	} `json:"attachment"`
	Form map[string]string `json:"form"`
}

func (c *Client) getUploadPolicy(ctx context.Context, filePath string, size int64) (*uploadPolicy, error) {
	body, err := json.Marshal(struct {
		Name string `json:"name"`
		Size int64  `json:"size"`
		Type string `json:"type"`
	}{
		Name: filepath.Base(filePath), Size: size, Type: detectContentType(filePath),
	})
	if err != nil {
		return nil, fmt.Errorf("marshal policy request for file %q: %w", filePath, err)
	}
	op := fmt.Sprintf("esa.io get upload policy for file %q", filePath)
	var policy uploadPolicy
	if err := c.sendJSON(ctx, http.MethodPost, c.attachmentPoliciesURL(), op, body, &policy); err != nil {
		return nil, err
	}
	if !validAttachmentURL(policy.Attachment.Endpoint) {
		return nil, fmt.Errorf("%s: invalid attachment.endpoint", op)
	}
	if !validAttachmentURL(policy.Attachment.URL) {
		return nil, fmt.Errorf("%s: invalid attachment.url", op)
	}
	if policy.Form == nil {
		return nil, fmt.Errorf("%s: missing form", op)
	}
	return &policy, nil
}

// Validate both URLs before sending the file. Never include a signed URL or
// a parse error containing its raw value in diagnostics.
func validAttachmentURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") ||
		u.Hostname() == "" || u.User != nil || strings.ContainsAny(raw, " \t\r\n") || strings.HasSuffix(u.Host, ":") {
		return false
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return false
		}
	}
	// Parse leaves the query opaque. Check percent escapes without rewriting it.
	_, err = url.QueryUnescape(u.RawQuery)
	return err == nil
}
