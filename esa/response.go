package esa

import (
	"encoding/json"
	"fmt"
	"io"
)

// A complete JSON value can precede a second document or a transfer error.
// Do not report success until the response has ended cleanly.
func decodeResponse(reader io.Reader, dst any) error {
	dec := json.NewDecoder(reader)
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		if err != nil {
			return fmt.Errorf("trailing data: %w", err)
		}
		return fmt.Errorf("multiple JSON values")
	}
	return nil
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

func decodeSearchResponse(reader io.Reader, firstPage bool) (*SearchResult, error) {
	var wire struct {
		Posts      []postResponse `json:"posts"`
		TotalCount *int           `json:"total_count"`
		Page       int            `json:"page"`
		PerPage    int            `json:"per_page"`
	}
	if err := decodeResponse(reader, &wire); err != nil {
		return nil, err
	}
	// An empty page after the first is possible even with a positive count.
	if wire.Posts == nil || wire.TotalCount == nil || *wire.TotalCount < len(wire.Posts) ||
		(firstPage && *wire.TotalCount > 0 && len(wire.Posts) == 0) {
		return nil, fmt.Errorf("missing or inconsistent posts and total_count")
	}
	result := &SearchResult{
		Posts: make([]Post, len(wire.Posts)), TotalCount: *wire.TotalCount,
		Page: wire.Page, PerPage: wire.PerPage,
	}
	for i, p := range wire.Posts {
		post, err := p.post()
		if err != nil {
			return nil, fmt.Errorf("posts[%d]: %w", i, err)
		}
		result.Posts[i] = post
	}
	return result, nil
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
