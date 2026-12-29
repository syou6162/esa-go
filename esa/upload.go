package esa

import (
	"bytes"
	"context"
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

	policy, err := c.getUploadPolicy(ctx, filePath, stat.Size())
	if err != nil {
		return "", err
	}
	body, contentType, err := buildUploadBody(file, filePath, policy.Form)
	if err != nil {
		return "", err
	}
	if err := c.uploadToStorage(ctx, policy.Attachment.Endpoint, filePath, contentType, body); err != nil {
		return "", err
	}
	return policy.Attachment.URL, nil
}

func buildUploadBody(file io.Reader, filePath string, form map[string]string) (*bytes.Buffer, string, error) {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for key, value := range form {
		if err := writer.WriteField(key, value); err != nil {
			return nil, "", fmt.Errorf("write form field %s for file %q: %w", key, filePath, err)
		}
	}
	part, err := writer.CreateFormFile("file", filepath.Base(filePath))
	if err != nil {
		return nil, "", fmt.Errorf("create form file for file %q: %w", filePath, err)
	}
	if _, err := io.Copy(part, file); err != nil {
		return nil, "", fmt.Errorf("write file content for file %q: %w", filePath, err)
	}
	if err := writer.Close(); err != nil {
		return nil, "", fmt.Errorf("close multipart writer for file %q: %w", filePath, err)
	}
	return &body, writer.FormDataContentType(), nil
}

// Storage is a separate endpoint. Never forward the esa credentials.
func (c *Client) uploadToStorage(ctx context.Context, endpoint, filePath, contentType string, body *bytes.Buffer) error {
	uploadOp := fmt.Sprintf("esa.io upload file %q", filePath)
	uploadReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, body)
	if err != nil {
		return fmt.Errorf("%s: build request: %s", uploadOp, redactSecrets(err.Error()))
	}
	uploadReq.Header.Set("Content-Type", contentType)

	uploadResp, err := c.client.Do(uploadReq)
	if err != nil {
		return wrapTransportError(uploadOp, uploadReq.URL, err)
	}
	defer uploadResp.Body.Close()
	if uploadResp.StatusCode != http.StatusOK && uploadResp.StatusCode != http.StatusCreated && uploadResp.StatusCode != http.StatusNoContent {
		return c.httpStatusError(uploadOp, uploadReq.URL, uploadResp)
	}
	return nil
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
