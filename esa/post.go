package esa

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// Post represents an esa.io post.
type Post struct {
	Number          int      `json:"number"`
	Name            string   `json:"name"`
	FullName        string   `json:"full_name"`
	Category        string   `json:"category"`
	BodyMD          string   `json:"body_md"`
	BodyHTML        string   `json:"body_html"`
	Tags            []string `json:"tags"`
	WIP             bool     `json:"wip"`
	Message         string   `json:"message"`
	Kind            string   `json:"kind"`
	URL             string   `json:"url"`
	CreatedAt       string   `json:"created_at"`
	UpdatedAt       string   `json:"updated_at"`
	RevisionNumber  int      `json:"revision_number"`
	CreatedBy       User     `json:"created_by"`
	UpdatedBy       User     `json:"updated_by"`
	Star            bool     `json:"star"`
	Watch           bool     `json:"watch"`
	CommentsCount   int      `json:"comments_count"`
	TasksCount      int      `json:"tasks_count"`
	DoneTasksCount  int      `json:"done_tasks_count"`
	StargazersCount int      `json:"stargazers_count"`
	WatchersCount   int      `json:"watchers_count"`
	BacklinksCount  int      `json:"backlinks_count"`
	Overlapped      bool     `json:"overlapped,omitempty"`
}

// User represents an esa.io user embedded in a post response.
type User struct {
	Name       string `json:"name"`
	ScreenName string `json:"screen_name"`
	Icon       string `json:"icon"`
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

// OriginalRevision is the common base for esa.io's three-way merge.
// Use values from the same post before editing it.
type OriginalRevision struct {
	BodyMD string `json:"body_md"` // Original Markdown, which may be empty.
	Number int    `json:"number"`  // Positive Post.RevisionNumber.
	User   string `json:"user"`    // Non-blank Post.UpdatedBy.ScreenName.
}

// UpdatePostBodyOnlyInput holds parameters for updating only a post body.
type UpdatePostBodyOnlyInput struct {
	PostNumber       int
	BodyMD           string
	Message          string
	OriginalRevision *OriginalRevision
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

// PostBodyUpdater updates a post body without changing its tags.
type PostBodyUpdater interface {
	UpdatePostBodyOnly(ctx context.Context, input UpdatePostBodyOnlyInput) (*Post, error)
}

var _ PostReader = (*Client)(nil)
var _ PostWriter = (*Client)(nil)
var _ PostBodyUpdater = (*Client)(nil)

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

func validateUpdatePostBodyOnlyInput(in UpdatePostBodyOnlyInput) error {
	if err := validatePostNumber(in.PostNumber); err != nil {
		return err
	}
	if rev := in.OriginalRevision; rev != nil {
		if err := validateRevisionNumber(rev.Number); err != nil {
			return fmt.Errorf("original_revision: %w", err)
		}
		if strings.TrimSpace(rev.User) == "" {
			return fmt.Errorf("original_revision.user is required")
		}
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

func (c *Client) postsURL() string {
	return fmt.Sprintf("%s/teams/%s/posts", c.baseURL, teamPath(c.teamName))
}

func (c *Client) postURL(postNumber int) string {
	return fmt.Sprintf("%s/%d", c.postsURL(), postNumber)
}

// GetPost retrieves a post by number and wraps ErrNotFound for HTTP 404.
func (c *Client) GetPost(ctx context.Context, postNumber int) (*Post, error) {
	if err := validatePostNumber(postNumber); err != nil {
		return nil, fmt.Errorf("esa.io get post %d: invalid input: %w", postNumber, err)
	}
	op := fmt.Sprintf("esa.io get post %d", postNumber)
	var result postResponse
	if err := c.getResource(ctx, c.postURL(postNumber), nil, op, &result); err != nil {
		return nil, err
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

// Nil omits a field. Pointers preserve explicit false, empty strings and
// empty arrays, which the API treats differently from omitted fields.
type postFields struct {
	BodyMD           *string           `json:"body_md,omitempty"`
	Category         *string           `json:"category,omitempty"`
	Message          *string           `json:"message,omitempty"`
	Name             *string           `json:"name,omitempty"`
	OriginalRevision *OriginalRevision `json:"original_revision,omitempty"`
	Tags             *[]string         `json:"tags,omitempty"`
	WIP              *bool             `json:"wip,omitempty"`
}

func (c *Client) writePost(ctx context.Context, method, endpoint, op string, fields postFields) (*Post, error) {
	body, err := json.Marshal(struct {
		Post postFields `json:"post"`
	}{Post: fields})
	if err != nil {
		return nil, fmt.Errorf("%s: marshal request: %w", op, err)
	}
	var post Post
	if err := c.sendJSON(ctx, method, endpoint, op, body, &post); err != nil {
		return nil, err
	}
	if post.Number <= 0 {
		return nil, fmt.Errorf("%s: invalid post number", op)
	}
	return &post, nil
}

// CreatePost creates a post, including its body, tags, message, and WIP flag.
func (c *Client) CreatePost(ctx context.Context, in CreatePostInput) (*Post, error) {
	if err := validateCreatePostInput(in); err != nil {
		return nil, fmt.Errorf("esa.io create post: invalid input: %w", err)
	}
	op := fmt.Sprintf("esa.io create post name=%q category=%q", in.Name, in.Category)
	return c.writePost(ctx, http.MethodPost, c.postsURL(), op, postFields{
		Name: &in.Name, Category: &in.Category, BodyMD: &in.BodyMD,
		WIP: &in.WIP, Tags: postTags(in.Tags), Message: &in.Message,
	})
}

// UpdatePost updates a post body and tags together.
func (c *Client) UpdatePost(ctx context.Context, in UpdatePostInput) (*Post, error) {
	if err := validatePostNumber(in.PostNumber); err != nil {
		return nil, fmt.Errorf("esa.io update post %d: invalid input: %w", in.PostNumber, err)
	}
	op := fmt.Sprintf("esa.io update post %d", in.PostNumber)
	return c.writePost(ctx, http.MethodPatch, c.postURL(in.PostNumber), op, postFields{
		BodyMD: &in.BodyMD, Tags: postTags(in.Tags), Message: &in.Message,
	})
}

// UpdatePostBodyOnly updates the body and message without sending tags.
// By default the last write wins. Setting OriginalRevision requests a three-way
// merge on esa.io. A revision mismatch does not prevent the write. Check
// Post.Overlapped for conflicts in the saved result.
func (c *Client) UpdatePostBodyOnly(ctx context.Context, in UpdatePostBodyOnlyInput) (*Post, error) {
	if err := validateUpdatePostBodyOnlyInput(in); err != nil {
		return nil, fmt.Errorf("esa.io update post %d body only: invalid input: %w", in.PostNumber, err)
	}
	op := fmt.Sprintf("esa.io update post %d body only", in.PostNumber)
	return c.writePost(ctx, http.MethodPatch, c.postURL(in.PostNumber), op, postFields{
		BodyMD: &in.BodyMD, Message: &in.Message, OriginalRevision: in.OriginalRevision,
	})
}

// UpdatePostName updates a post name and sends wip=false without body or tags.
func (c *Client) UpdatePostName(ctx context.Context, in UpdatePostNameInput) (*Post, error) {
	if err := validateUpdatePostNameInput(in); err != nil {
		return nil, fmt.Errorf("esa.io update post %d name=%q: invalid input: %w", in.PostNumber, in.Name, err)
	}
	op := fmt.Sprintf("esa.io update post %d name=%q", in.PostNumber, in.Name)
	return c.writePost(ctx, http.MethodPatch, c.postURL(in.PostNumber), op, postFields{
		Name: &in.Name, Message: &in.Message, WIP: new(false),
	})
}

// UpdateTags replaces the tags on an existing post and records the change message.
func (c *Client) UpdateTags(ctx context.Context, in UpdateTagsInput) (*Post, error) {
	if err := validatePostNumber(in.PostNumber); err != nil {
		return nil, fmt.Errorf("esa.io update tags post %d: invalid input: %w", in.PostNumber, err)
	}
	op := fmt.Sprintf("esa.io update tags post %d", in.PostNumber)
	return c.writePost(ctx, http.MethodPatch, c.postURL(in.PostNumber), op, postFields{
		Tags: postTags(in.Tags), Message: &in.Message,
	})
}

func postTags(tags []string) *[]string {
	if tags == nil {
		tags = []string{}
	}
	return &tags
}

// Keep presence checks local to API reads. An explicitly empty body is valid,
// but treating a missing body as empty could overwrite the caller's post.
type postResponse struct {
	Post
	Body *string `json:"body_md"`
}

func (p postResponse) post() (Post, error) {
	if p.Number <= 0 || p.Body == nil {
		return Post{}, fmt.Errorf("invalid post number or missing body_md")
	}
	p.Post.BodyMD = *p.Body
	return p.Post, nil
}
