package esa

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const defaultBaseURL = "https://api.esa.io/v1"

const (
	DefaultSearchPage    = 1
	DefaultSearchPerPage = 20
	DefaultSearchSort    = "updated"
	DefaultSearchOrder   = "desc"
	MaxSearchPerPage     = 100
	// MaxUploadFileSize is the absolute per-file upload size limit for esa.io.
	// esa.io's default limit is 10 MB, but teams using a custom S3 bucket or
	// restricting attachment access to logged-in members can raise it to 50 MB.
	// Since no plan supports files larger than 50 MB, the library uses 50 MB as
	// the hard upper bound. See:
	// - https://docs.esa.io/posts/106
	// - https://docs.esa.io/posts/197
	// Callers that need the stricter 10 MB default limit should check size before
	// calling UploadFile.
	MaxUploadFileSize = 50 * 1024 * 1024
)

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

// SearchPostsInput holds search and pagination parameters.
type SearchPostsInput struct {
	Query   string
	Page    int
	PerPage int
	Sort    string
	Order   string
}

// CreatePostInput holds parameters for creating a post.
type CreatePostInput struct {
	Name     string
	Category string
	BodyMD   string
	Message  string
	Tags     []string
	WIP      bool
}

// UpdatePostInput holds parameters for updating a post body and tags.
type UpdatePostInput struct {
	PostNumber int
	BodyMD     string
	Message    string
	Tags       []string
}

// UpdatePostBodyOnlyInput holds parameters for updating only a post body.
type UpdatePostBodyOnlyInput struct {
	PostNumber int
	BodyMD     string
	Message    string
}

// UpdatePostNameInput holds parameters for updating a post name.
type UpdatePostNameInput struct {
	PostNumber int
	Name       string
	Message    string
}

// UpdateTagsInput holds parameters for updating post tags.
type UpdateTagsInput struct {
	PostNumber int
	Tags       []string
	Message    string
}

// ListRevisionsInput holds parameters for listing post revisions.
// Page and PerPage are omitted from the request when zero, which lets esa.io
// apply its own defaults.
type ListRevisionsInput struct {
	PostNumber int
	Page       int
	PerPage    int
}

// GetRevisionInput holds parameters for retrieving a single revision.
type GetRevisionInput struct {
	PostNumber     int
	RevisionNumber int
}

// CompareRevisionsInput holds parameters for comparing two revisions.
type CompareRevisionsInput struct {
	PostNumber         int
	FromRevisionNumber int
	ToRevisionNumber   int
}

// RollbackRevisionInput holds parameters for rolling a post back to a revision.
// WIP and Message are optional: when nil they are omitted from the request body
// and esa.io applies its own behaviour (the target revision's WIP state and a
// generated change message).
type RollbackRevisionInput struct {
	PostNumber     int
	RevisionNumber int
	WIP            *bool
	Message        *string
}

// Option configures a Client.
type Option func(*Client)

// WithHTTPClient replaces the HTTP client used by Client.
func WithHTTPClient(httpClient *http.Client) Option {
	return func(c *Client) {
		if httpClient != nil {
			c.client = httpClient
		}
	}
}

// WithBaseURL replaces the API base URL used by Client.
func WithBaseURL(baseURL string) Option {
	return func(c *Client) {
		if baseURL != "" {
			c.baseURL = strings.TrimRight(baseURL, "/")
		}
	}
}

// PostReader groups read-only post operations.
type PostReader interface {
	GetPost(ctx context.Context, postNumber int) (*Post, error)
	SearchByCategory(ctx context.Context, category string) (*Post, error)
	SearchPosts(ctx context.Context, input SearchPostsInput) (*SearchResult, error)
}

// PostWriter groups post mutation operations.
type PostWriter interface {
	CreatePost(ctx context.Context, input CreatePostInput) (*Post, error)
	UpdatePost(ctx context.Context, input UpdatePostInput) (*Post, error)
	UpdatePostName(ctx context.Context, input UpdatePostNameInput) (*Post, error)
	UpdateTags(ctx context.Context, input UpdateTagsInput) (*Post, error)
}

// RevisionReader groups read-only revision operations.
//
// The Revision API is a beta feature; see the Revision type for primary sources.
type RevisionReader interface {
	ListRevisions(ctx context.Context, input ListRevisionsInput) (*RevisionList, error)
	GetRevision(ctx context.Context, input GetRevisionInput) (*Revision, error)
	CompareRevisions(ctx context.Context, input CompareRevisionsInput) (*RevisionDiff, error)
}

// RevisionRollbacker rolls a post back to one of its earlier revisions.
//
// The Revision API is a beta feature; see the Revision type for primary sources.
type RevisionRollbacker interface {
	RollbackRevision(ctx context.Context, input RollbackRevisionInput) (*Post, error)
}

// PostBodyUpdater updates a post body without changing its tags.
type PostBodyUpdater interface {
	UpdatePostBodyOnly(ctx context.Context, input UpdatePostBodyOnlyInput) (*Post, error)
}

// FileUploader uploads a local file through esa's upload-policy flow and returns the attachment URL.
type FileUploader interface {
	UploadFile(ctx context.Context, filePath string) (string, error)
}

// TeamNamer provides the configured team name.
type TeamNamer interface {
	TeamName() string
}

// Client is an esa.io REST API client.
type Client struct {
	teamName    string
	accessToken string
	baseURL     string
	client      *http.Client
}

// NewClient creates an esa.io API client.
func NewClient(teamName, accessToken string, opts ...Option) *Client {
	c := &Client{
		teamName:    teamName,
		accessToken: accessToken,
		baseURL:     defaultBaseURL,
		client:      &http.Client{Timeout: 60 * time.Second},
	}
	for _, opt := range opts {
		if opt != nil {
			opt(c)
		}
	}
	return c
}

var _ PostReader = (*Client)(nil)
var _ PostWriter = (*Client)(nil)
var _ PostBodyUpdater = (*Client)(nil)
var _ RevisionReader = (*Client)(nil)
var _ RevisionRollbacker = (*Client)(nil)
var _ FileUploader = (*Client)(nil)
var _ TeamNamer = (*Client)(nil)

// TeamName returns the configured team name.
func (c *Client) TeamName() string {
	return c.teamName
}

func (c *Client) authHeader() string {
	return "Bearer " + c.accessToken
}

func normalizeSearchPostsInput(in SearchPostsInput) (SearchPostsInput, error) {
	if in.Page < 0 {
		return SearchPostsInput{}, fmt.Errorf("page must not be negative")
	}
	if in.Page == 0 {
		in.Page = DefaultSearchPage
	}
	if in.PerPage < 0 {
		return SearchPostsInput{}, fmt.Errorf("per_page must not be negative")
	}
	if in.PerPage == 0 {
		in.PerPage = DefaultSearchPerPage
	}
	if in.PerPage > MaxSearchPerPage {
		return SearchPostsInput{}, fmt.Errorf("per_page must be at most %d", MaxSearchPerPage)
	}
	if in.Sort == "" {
		in.Sort = DefaultSearchSort
	}
	if in.Order == "" {
		in.Order = DefaultSearchOrder
	}
	return in, nil
}

func validateCreatePostInput(in CreatePostInput) error {
	if in.Name == "" {
		return fmt.Errorf("name is required")
	}
	return nil
}

func validatePostNumber(postNumber int) error {
	if postNumber <= 0 {
		return fmt.Errorf("post number must be positive")
	}
	return nil
}

func validateRevisionNumber(revisionNumber int) error {
	if revisionNumber <= 0 {
		return fmt.Errorf("revision number must be positive")
	}
	return nil
}

func validateListRevisionsInput(in ListRevisionsInput) error {
	if err := validatePostNumber(in.PostNumber); err != nil {
		return err
	}
	if in.Page < 0 {
		return fmt.Errorf("page must not be negative")
	}
	if in.PerPage < 0 {
		return fmt.Errorf("per_page must not be negative")
	}
	if in.PerPage > MaxSearchPerPage {
		return fmt.Errorf("per_page must be at most %d", MaxSearchPerPage)
	}
	return nil
}

func validateUpdatePostNameInput(in UpdatePostNameInput) error {
	if err := validatePostNumber(in.PostNumber); err != nil {
		return err
	}
	if in.Name == "" {
		return fmt.Errorf("name is required")
	}
	return nil
}

func teamPath(teamName string) string {
	return url.PathEscape(teamName)
}

func (c *Client) postsURL() string {
	return fmt.Sprintf("%s/teams/%s/posts", c.baseURL, teamPath(c.teamName))
}

func (c *Client) attachmentPoliciesURL() string {
	return fmt.Sprintf("%s/teams/%s/attachments/policies", c.baseURL, teamPath(c.teamName))
}

func (c *Client) postURL(postNumber int) string {
	return fmt.Sprintf("%s/%d", c.postsURL(), postNumber)
}

func (c *Client) revisionsURL(postNumber int) string {
	return fmt.Sprintf("%s/revisions", c.postURL(postNumber))
}

func (c *Client) revisionURL(postNumber, revisionNumber int) string {
	return fmt.Sprintf("%s/%d", c.revisionsURL(postNumber), revisionNumber)
}

// SearchByCategory returns the first post returned by the category search.
// It wraps ErrNotFound only for an explicit zero count and empty posts array.
// An incomplete or contradictory response is not evidence that a post is absent.
func (c *Client) SearchByCategory(ctx context.Context, category string) (*Post, error) {
	op := fmt.Sprintf("esa.io search by category %q", category)
	endpoint := c.postsURL()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("%s: build request: %s", op, redactSecrets(err.Error()))
	}
	query := req.URL.Query()
	query.Set("q", fmt.Sprintf("category:\"%s\"", category))
	query.Set("per_page", "1")
	req.URL.RawQuery = query.Encode()
	req.Header.Set("Authorization", c.authHeader())

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, wrapTransportError(op, req.URL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, c.httpStatusError(op, req.URL, resp)
	}

	result, err := decodeSearchResponse(resp.Body, true)
	if err != nil {
		return nil, fmt.Errorf("%s via %s: decode response: %w", op, safeURL(req.URL), err)
	}
	if result.TotalCount == 0 {
		return nil, fmt.Errorf("%s: %w", op, ErrNotFound)
	}
	return &result.Posts[0], nil
}

// SearchPosts searches posts using the supplied query and pagination options.
func (c *Client) SearchPosts(ctx context.Context, input SearchPostsInput) (*SearchResult, error) {
	input, err := normalizeSearchPostsInput(input)
	if err != nil {
		return nil, fmt.Errorf("esa.io search posts: %w", err)
	}
	op := fmt.Sprintf("esa.io search posts q=%q", input.Query)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.postsURL(), nil)
	if err != nil {
		return nil, fmt.Errorf("%s: build request: %s", op, redactSecrets(err.Error()))
	}
	query := req.URL.Query()
	if input.Query != "" {
		query.Set("q", input.Query)
	}
	query.Set("page", fmt.Sprintf("%d", input.Page))
	query.Set("per_page", fmt.Sprintf("%d", input.PerPage))
	query.Set("sort", input.Sort)
	query.Set("order", input.Order)
	req.URL.RawQuery = query.Encode()
	req.Header.Set("Authorization", c.authHeader())

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, wrapTransportError(op, req.URL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, c.httpStatusError(op, req.URL, resp)
	}

	result, err := decodeSearchResponse(resp.Body, input.Page == 1)
	if err != nil {
		return nil, fmt.Errorf("%s via %s: decode response: %w", op, safeURL(req.URL), err)
	}
	return result, nil
}

// GetPost retrieves a post by number and wraps ErrNotFound for HTTP 404.
func (c *Client) GetPost(ctx context.Context, postNumber int) (*Post, error) {
	if err := validatePostNumber(postNumber); err != nil {
		return nil, fmt.Errorf("esa.io get post %d: invalid input: %w", postNumber, err)
	}
	op := fmt.Sprintf("esa.io get post %d", postNumber)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.postURL(postNumber), nil)
	if err != nil {
		return nil, fmt.Errorf("%s: build request: %s", op, redactSecrets(err.Error()))
	}
	req.Header.Set("Authorization", c.authHeader())

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, wrapTransportError(op, req.URL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if resp.StatusCode == http.StatusNotFound {
			return nil, c.notFoundStatusError(op, req.URL, resp)
		}
		return nil, c.httpStatusError(op, req.URL, resp)
	}

	var result postResponse
	if err := decodeResponse(resp.Body, &result); err != nil {
		return nil, fmt.Errorf("%s via %s: decode response: %w", op, safeURL(req.URL), err)
	}
	post, err := result.post()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	if post.Number != postNumber {
		return nil, fmt.Errorf("%s: unexpected post number", op)
	}
	return &post, nil
}

// CreatePost creates a post, including its body, tags, message, and WIP flag.
func (c *Client) CreatePost(ctx context.Context, in CreatePostInput) (*Post, error) {
	if err := validateCreatePostInput(in); err != nil {
		return nil, fmt.Errorf("esa.io create post: invalid input: %w", err)
	}
	payload := map[string]any{
		"post": map[string]any{
			"name":     in.Name,
			"category": in.Category,
			"body_md":  in.BodyMD,
			"wip":      in.WIP,
			"tags":     tagsOrEmpty(in.Tags),
			"message":  in.Message,
		},
	}
	op := fmt.Sprintf("esa.io create post name=%q category=%q", in.Name, in.Category)
	return c.postJSON(ctx, c.postsURL(), payload, op)
}

// UpdatePost updates a post body and tags together.
func (c *Client) UpdatePost(ctx context.Context, in UpdatePostInput) (*Post, error) {
	if err := validatePostNumber(in.PostNumber); err != nil {
		return nil, fmt.Errorf("esa.io update post %d: invalid input: %w", in.PostNumber, err)
	}
	payload := map[string]any{
		"post": map[string]any{
			"body_md": in.BodyMD,
			"tags":    tagsOrEmpty(in.Tags),
			"message": in.Message,
		},
	}
	op := fmt.Sprintf("esa.io update post %d", in.PostNumber)
	return c.patchJSON(ctx, c.postURL(in.PostNumber), payload, op)
}

// UpdatePostBodyOnly updates only the body and message; it does not send tags.
func (c *Client) UpdatePostBodyOnly(ctx context.Context, in UpdatePostBodyOnlyInput) (*Post, error) {
	if err := validatePostNumber(in.PostNumber); err != nil {
		return nil, fmt.Errorf("esa.io update post %d body only: invalid input: %w", in.PostNumber, err)
	}
	payload := map[string]any{
		"post": map[string]any{
			"body_md": in.BodyMD,
			"message": in.Message,
		},
	}
	op := fmt.Sprintf("esa.io update post %d body only", in.PostNumber)
	return c.patchJSON(ctx, c.postURL(in.PostNumber), payload, op)
}

// UpdatePostName updates a post name and sends wip=false without body or tags.
func (c *Client) UpdatePostName(ctx context.Context, in UpdatePostNameInput) (*Post, error) {
	if err := validateUpdatePostNameInput(in); err != nil {
		return nil, fmt.Errorf("esa.io update post %d name=%q: invalid input: %w", in.PostNumber, in.Name, err)
	}
	payload := map[string]any{
		"post": map[string]any{
			"name":    in.Name,
			"message": in.Message,
			"wip":     false,
		},
	}
	op := fmt.Sprintf("esa.io update post %d name=%q", in.PostNumber, in.Name)
	return c.patchJSON(ctx, c.postURL(in.PostNumber), payload, op)
}

// UpdateTags replaces the tags on an existing post and records the change message.
func (c *Client) UpdateTags(ctx context.Context, in UpdateTagsInput) (*Post, error) {
	if err := validatePostNumber(in.PostNumber); err != nil {
		return nil, fmt.Errorf("esa.io update tags post %d: invalid input: %w", in.PostNumber, err)
	}
	payload := map[string]any{
		"post": map[string]any{
			"tags":    tagsOrEmpty(in.Tags),
			"message": in.Message,
		},
	}
	op := fmt.Sprintf("esa.io update tags post %d", in.PostNumber)
	return c.patchJSON(ctx, c.postURL(in.PostNumber), payload, op)
}

// ListRevisions retrieves the revisions of a post, newest first, together with
// the pagination information returned by esa.io. It wraps ErrNotFound for HTTP
// 404.
//
// The Revision API is a beta feature; see the Revision type for primary sources.
func (c *Client) ListRevisions(ctx context.Context, in ListRevisionsInput) (*RevisionList, error) {
	if err := validateListRevisionsInput(in); err != nil {
		return nil, fmt.Errorf("esa.io list revisions post %d: invalid input: %w", in.PostNumber, err)
	}
	query := url.Values{}
	if in.Page > 0 {
		query.Set("page", fmt.Sprintf("%d", in.Page))
	}
	if in.PerPage > 0 {
		query.Set("per_page", fmt.Sprintf("%d", in.PerPage))
	}
	op := fmt.Sprintf("esa.io list revisions post %d", in.PostNumber)
	var result struct {
		RevisionList
		Items []revisionResponse `json:"revisions"`
	}
	if err := c.getJSON(ctx, c.revisionsURL(in.PostNumber), query, op, &result); err != nil {
		return nil, err
	}
	if result.Items == nil {
		return nil, fmt.Errorf("%s: missing revisions", op)
	}
	list := result.RevisionList
	list.Revisions = make([]Revision, len(result.Items))
	for i, item := range result.Items {
		rev, err := item.revision()
		if err != nil {
			return nil, fmt.Errorf("%s: revisions[%d]: %w", op, i, err)
		}
		list.Revisions[i] = rev
	}
	return &list, nil
}

// GetRevision retrieves a single revision of a post. It wraps ErrNotFound for
// HTTP 404, which esa.io returns both for a missing post and a missing revision.
//
// The Revision API is a beta feature; see the Revision type for primary sources.
func (c *Client) GetRevision(ctx context.Context, in GetRevisionInput) (*Revision, error) {
	if err := validatePostNumber(in.PostNumber); err != nil {
		return nil, fmt.Errorf("esa.io get revision post %d revision %d: invalid input: %w", in.PostNumber, in.RevisionNumber, err)
	}
	if err := validateRevisionNumber(in.RevisionNumber); err != nil {
		return nil, fmt.Errorf("esa.io get revision post %d revision %d: invalid input: %w", in.PostNumber, in.RevisionNumber, err)
	}
	op := fmt.Sprintf("esa.io get revision post %d revision %d", in.PostNumber, in.RevisionNumber)
	var result struct {
		Revision revisionResponse `json:"revision"`
	}
	if err := c.getJSON(ctx, c.revisionURL(in.PostNumber, in.RevisionNumber), nil, op, &result); err != nil {
		return nil, err
	}
	rev, err := result.Revision.revision()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	if rev.Number != in.RevisionNumber {
		return nil, fmt.Errorf("%s: unexpected revision number", op)
	}
	return &rev, nil
}

// CompareRevisions retrieves the diff between two revisions of a post. It wraps
// ErrNotFound for HTTP 404.
//
// The Revision API is a beta feature; see the Revision type for primary sources.
func (c *Client) CompareRevisions(ctx context.Context, in CompareRevisionsInput) (*RevisionDiff, error) {
	if err := validatePostNumber(in.PostNumber); err != nil {
		return nil, fmt.Errorf("esa.io compare revisions post %d %d...%d: invalid input: %w", in.PostNumber, in.FromRevisionNumber, in.ToRevisionNumber, err)
	}
	for _, revisionNumber := range []int{in.FromRevisionNumber, in.ToRevisionNumber} {
		if err := validateRevisionNumber(revisionNumber); err != nil {
			return nil, fmt.Errorf("esa.io compare revisions post %d %d...%d: invalid input: %w", in.PostNumber, in.FromRevisionNumber, in.ToRevisionNumber, err)
		}
	}
	op := fmt.Sprintf("esa.io compare revisions post %d %d...%d", in.PostNumber, in.FromRevisionNumber, in.ToRevisionNumber)
	endpoint := fmt.Sprintf("%s/compare/%d...%d", c.revisionsURL(in.PostNumber), in.FromRevisionNumber, in.ToRevisionNumber)
	var result struct {
		Diff struct {
			From int     `json:"from_revision_number"`
			To   int     `json:"to_revision_number"`
			HTML *string `json:"diff_html"`
			Text *string `json:"diff_text"`
		} `json:"diff"`
	}
	if err := c.getJSON(ctx, endpoint, nil, op, &result); err != nil {
		return nil, err
	}
	diff := result.Diff
	if diff.From != in.FromRevisionNumber || diff.To != in.ToRevisionNumber || diff.HTML == nil || diff.Text == nil {
		return nil, fmt.Errorf("%s: unexpected revision numbers or missing diff", op)
	}
	return &RevisionDiff{
		FromRevisionNumber: diff.From, ToRevisionNumber: diff.To,
		DiffHTML: *diff.HTML, DiffText: *diff.Text,
	}, nil
}

// RollbackRevision restores the name, category, tags, and body of the given
// revision and stores the result as the new latest revision; the history is
// kept. WIP and Message are sent only when set.
//
// Non-2xx responses are surfaced as errors carrying the status code and the
// response body: esa.io returns HTTP 400 when the target revision is already
// the latest one, but exposes no machine-readable reason, so interpreting the
// status is left to the caller.
//
// The Revision API is a beta feature; see the Revision type for primary sources.
func (c *Client) RollbackRevision(ctx context.Context, in RollbackRevisionInput) (*Post, error) {
	if err := validatePostNumber(in.PostNumber); err != nil {
		return nil, fmt.Errorf("esa.io rollback post %d to revision %d: invalid input: %w", in.PostNumber, in.RevisionNumber, err)
	}
	if err := validateRevisionNumber(in.RevisionNumber); err != nil {
		return nil, fmt.Errorf("esa.io rollback post %d to revision %d: invalid input: %w", in.PostNumber, in.RevisionNumber, err)
	}
	post := map[string]any{}
	if in.WIP != nil {
		post["wip"] = *in.WIP
	}
	if in.Message != nil {
		post["message"] = *in.Message
	}
	payload := map[string]any{"post": post}
	op := fmt.Sprintf("esa.io rollback post %d to revision %d", in.PostNumber, in.RevisionNumber)
	endpoint := fmt.Sprintf("%s/rollback", c.revisionURL(in.PostNumber, in.RevisionNumber))
	restored, err := c.postJSON(ctx, endpoint, payload, op)
	if err != nil {
		return nil, err
	}
	if restored.Number != in.PostNumber || restored.RevisionNumber <= 0 {
		return nil, fmt.Errorf("%s: unexpected post number or missing revision number", op)
	}
	return restored, nil
}

func tagsOrEmpty(tags []string) []string {
	if tags == nil {
		return []string{}
	}
	return tags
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

func (c *Client) postJSON(ctx context.Context, endpoint string, payload any, op string) (*Post, error) {
	return c.doJSON(ctx, http.MethodPost, endpoint, payload, op)
}

func (c *Client) patchJSON(ctx context.Context, endpoint string, payload any, op string) (*Post, error) {
	return c.doJSON(ctx, http.MethodPatch, endpoint, payload, op)
}

func (c *Client) getJSON(ctx context.Context, endpoint string, query url.Values, op string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return fmt.Errorf("%s: build request: %s", op, redactSecrets(err.Error()))
	}
	if len(query) > 0 {
		req.URL.RawQuery = query.Encode()
	}
	req.Header.Set("Authorization", c.authHeader())

	resp, err := c.client.Do(req)
	if err != nil {
		return wrapTransportError(op, req.URL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if resp.StatusCode == http.StatusNotFound {
			return c.notFoundStatusError(op, req.URL, resp)
		}
		return c.httpStatusError(op, req.URL, resp)
	}
	if err := decodeResponse(resp.Body, out); err != nil {
		return fmt.Errorf("%s via %s: decode response: %w", op, safeURL(req.URL), err)
	}
	return nil
}

func (c *Client) doJSON(ctx context.Context, method, endpoint string, payload any, op string) (*Post, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("%s: marshal request: %w", op, err)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("%s: build request: %s", op, redactSecrets(err.Error()))
	}
	req.Header.Set("Authorization", c.authHeader())
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, wrapTransportError(op, req.URL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, c.httpStatusError(op, req.URL, resp)
	}

	var post Post
	if err := decodeResponse(resp.Body, &post); err != nil {
		return nil, fmt.Errorf("%s via %s: decode response: %w", op, safeURL(req.URL), err)
	}
	if post.Number <= 0 {
		return nil, fmt.Errorf("%s: invalid post number", op)
	}
	return &post, nil
}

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

func safeURL(endpoint *url.URL) string {
	if endpoint == nil || endpoint.Scheme == "" || endpoint.Host == "" {
		return "<unparseable-url>"
	}
	copyURL := *endpoint
	copyURL.RawQuery = ""
	copyURL.Fragment = ""
	copyURL.User = nil
	return copyURL.String()
}

var (
	bearerTokenPattern = regexp.MustCompile(`(?i)Bearer\s+[^\s'"]+`)
	authHeaderPattern  = regexp.MustCompile(`(?i)Authorization:\s*[^\n]+`)
	secretQueryPattern = regexp.MustCompile(`(?i)([?&](?:token|api_key|apikey|access_token|refresh_token|client_secret|sig|signature|password|secret)=)[^&\s'"]+`)
	urlPattern         = regexp.MustCompile(`https?://[^\s"'()\[\]{},]+`)
)

// URL redaction removes complete query strings; the fragment pattern below
// also protects scheme-less query fragments that are not recognized as URLs.
func redactSecrets(message string) string {
	message = bearerTokenPattern.ReplaceAllString(message, "Bearer [REDACTED]")
	message = authHeaderPattern.ReplaceAllString(message, "Authorization: [REDACTED]")
	message = urlPattern.ReplaceAllStringFunc(message, func(raw string) string {
		parsed, err := url.Parse(raw)
		if err != nil {
			return "<unparseable-url>"
		}
		return safeURL(parsed)
	})
	return secretQueryPattern.ReplaceAllString(message, "${1}[REDACTED]")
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
