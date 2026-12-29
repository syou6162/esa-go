package esa

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// MaxUploadFileSize is the absolute per-file upload size limit for esa.io.
// esa.io's default limit is 10 MB, but teams using a custom S3 bucket or
// restricting attachment access to logged-in members can raise it to 50 MB.
// Since no plan supports files larger than 50 MB, the library uses 50 MB as
// the hard upper bound. See:
// - https://docs.esa.io/posts/106
// - https://docs.esa.io/posts/197
// Callers that need the stricter 10 MB default limit should check size before
// calling UploadFile.
const MaxUploadFileSize = 50 * 1024 * 1024

// FileTooLargeError reports that a file exceeded the upload size limit.
type FileTooLargeError struct {
	Path string
	Size int64
	Max  int64
}

// Error returns a message that includes the file path, its size, and the maximum allowed size.
func (e *FileTooLargeError) Error() string {
	return fmt.Sprintf("file %q size %d exceeds maximum upload size %d", e.Path, e.Size, e.Max)
}

// FileUploader uploads a local file through esa's upload-policy flow and returns the attachment URL.
type FileUploader interface {
	UploadFile(ctx context.Context, filePath string) (string, error)
}

var _ FileUploader = (*Client)(nil)

func (c *Client) attachmentPoliciesURL() string {
	return fmt.Sprintf("%s/teams/%s/attachments/policies", c.baseURL, teamPath(c.teamName))
}

// UploadFile uploads a local file through esa's upload-policy flow.
func (c *Client) UploadFile(ctx context.Context, filePath string) (string, error) {
	return c.uploadFile(ctx, filePath)
}

func (c *Client) uploadFile(ctx context.Context, filePath string) (string, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return "", fmt.Errorf("open file %q: %w", filePath, err)
	}
	defer file.Close()

	stat, err := file.Stat()
	if err != nil {
		return "", fmt.Errorf("stat file %q: %w", filePath, err)
	}
	if stat.Size() > MaxUploadFileSize {
		return "", &FileTooLargeError{Path: filePath, Size: stat.Size(), Max: MaxUploadFileSize}
	}

	fileName := filepath.Base(filePath)
	policyPayload := map[string]any{
		"type": detectContentType(filePath),
		"name": fileName,
		"size": stat.Size(),
	}
	policyBody, err := json.Marshal(policyPayload)
	if err != nil {
		return "", fmt.Errorf("marshal policy request for file %q: %w", filePath, err)
	}

	policyOp := fmt.Sprintf("esa.io get upload policy for file %q", filePath)
	policyReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.attachmentPoliciesURL(), bytes.NewReader(policyBody))
	if err != nil {
		return "", fmt.Errorf("%s: build request: %s", policyOp, redactSecrets(err.Error()))
	}
	policyReq.Header.Set("Authorization", c.authHeader())
	policyReq.Header.Set("Content-Type", "application/json")

	policyResp, err := c.client.Do(policyReq)
	if err != nil {
		return "", wrapTransportError(policyOp, policyReq.URL, err)
	}
	defer policyResp.Body.Close()
	if policyResp.StatusCode < 200 || policyResp.StatusCode >= 300 {
		return "", c.httpStatusError(policyOp, policyReq.URL, policyResp)
	}

	var policyResult struct {
		Attachment struct {
			Endpoint string `json:"endpoint"`
			URL      string `json:"url"`
		} `json:"attachment"`
		Form map[string]string `json:"form"`
	}
	if err := decodeResponse(policyResp.Body, &policyResult); err != nil {
		return "", fmt.Errorf("%s via %s: decode response: %w", policyOp, safeURL(policyReq.URL), err)
	}
	if !validAttachmentURL(policyResult.Attachment.Endpoint) {
		return "", fmt.Errorf("%s: invalid attachment.endpoint", policyOp)
	}
	if !validAttachmentURL(policyResult.Attachment.URL) {
		return "", fmt.Errorf("%s: invalid attachment.url", policyOp)
	}
	if policyResult.Form == nil {
		return "", fmt.Errorf("%s: missing form", policyOp)
	}

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for key, value := range policyResult.Form {
		if err := writer.WriteField(key, value); err != nil {
			return "", fmt.Errorf("write form field %s for file %q: %w", key, filePath, err)
		}
	}
	part, err := writer.CreateFormFile("file", fileName)
	if err != nil {
		return "", fmt.Errorf("create form file for file %q: %w", filePath, err)
	}
	if _, err := io.Copy(part, file); err != nil {
		return "", fmt.Errorf("write file content for file %q: %w", filePath, err)
	}
	if err := writer.Close(); err != nil {
		return "", fmt.Errorf("close multipart writer for file %q: %w", filePath, err)
	}

	uploadOp := fmt.Sprintf("esa.io upload file %q", filePath)
	uploadReq, err := http.NewRequestWithContext(ctx, http.MethodPost, policyResult.Attachment.Endpoint, &body)
	if err != nil {
		return "", fmt.Errorf("%s: build request: %s", uploadOp, redactSecrets(err.Error()))
	}
	uploadReq.Header.Set("Content-Type", writer.FormDataContentType())

	uploadResp, err := c.client.Do(uploadReq)
	if err != nil {
		return "", wrapTransportError(uploadOp, uploadReq.URL, err)
	}
	defer uploadResp.Body.Close()
	if uploadResp.StatusCode != http.StatusOK && uploadResp.StatusCode != http.StatusCreated && uploadResp.StatusCode != http.StatusNoContent {
		return "", c.httpStatusError(uploadOp, uploadReq.URL, uploadResp)
	}
	return policyResult.Attachment.URL, nil
}

func detectContentType(filePath string) string {
	switch strings.ToLower(filepath.Ext(filePath)) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".mov", ".qt":
		return "video/quicktime"
	case ".mp4", ".m4v":
		return "video/mp4"
	case ".mpeg", ".mpg":
		return "video/mpeg"
	case ".webm":
		return "video/webm"
	case ".ogv":
		return "video/ogg"
	default:
		return "application/octet-stream"
	}
}
