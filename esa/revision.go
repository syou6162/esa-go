package esa

import (
	"context"
	"fmt"
	"net/url"
)

// Revision represents a single revision of an esa.io post.
//
// The Revision API is a beta feature and is not documented in the official esa
// API reference (https://docs.esa.io/posts/102). The primary sources are the
// esa-ruby README (https://github.com/esaio/esa-ruby) and the API definition in
// https://github.com/esaio/esa-mcp-server/pull/338.
type Revision struct {
	Number    int      `json:"number"`
	Name      string   `json:"name"`
	FullName  string   `json:"full_name"`
	Category  string   `json:"category"`
	Tags      []string `json:"tags"`
	BodyMD    string   `json:"body_md"`
	BodyHTML  string   `json:"body_html"`
	Diff      string   `json:"diff"`
	Message   string   `json:"message"`
	CreatedAt string   `json:"created_at"`
	UpdatedAt string   `json:"updated_at"`
	WIP       bool     `json:"wip"`
	CreatedBy User     `json:"created_by"`
	URL       string   `json:"url"`
}

// RevisionList is the response returned by the revision list endpoint.
// Revisions are ordered by revision number descending (newest first).
type RevisionList struct {
	Revisions  []Revision `json:"revisions"`
	PrevPage   *int       `json:"prev_page"`
	NextPage   *int       `json:"next_page"`
	TotalCount int        `json:"total_count"`
	Page       int        `json:"page"`
	PerPage    int        `json:"per_page"`
	MaxPerPage int        `json:"max_per_page"`
}

// RevisionDiff is the response returned by the revision compare endpoint.
type RevisionDiff struct {
	FromRevisionNumber int    `json:"from_revision_number"`
	ToRevisionNumber   int    `json:"to_revision_number"`
	DiffHTML           string `json:"diff_html"`
	DiffText           string `json:"diff_text"`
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

var _ RevisionReader = (*Client)(nil)
var _ RevisionRollbacker = (*Client)(nil)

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

func (c *Client) revisionsURL(postNumber int) string {
	return fmt.Sprintf("%s/revisions", c.postURL(postNumber))
}

func (c *Client) revisionURL(postNumber, revisionNumber int) string {
	return fmt.Sprintf("%s/%d", c.revisionsURL(postNumber), revisionNumber)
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

type revisionResponse struct {
	Revision
	Body *string `json:"body_md"`
}

func (r revisionResponse) revision() (Revision, error) {
	if r.Number <= 0 || r.Body == nil {
		return Revision{}, fmt.Errorf("invalid revision number or missing body_md")
	}
	r.Revision.BodyMD = *r.Body
	return r.Revision, nil
}
