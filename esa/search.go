package esa

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
)

const (
	DefaultSearchPage    = 1
	DefaultSearchPerPage = 20
	DefaultSearchSort    = "updated"
	DefaultSearchOrder   = "desc"
	MaxSearchPerPage     = 100
)

// SearchPostsInput holds search and pagination parameters.
type SearchPostsInput struct {
	Query   string
	Page    int
	PerPage int
	Sort    string
	Order   string
}

// SearchResult is the response returned by the posts search endpoint.
type SearchResult struct {
	Posts      []Post `json:"posts"`
	TotalCount int    `json:"total_count"`
	Page       int    `json:"page"`
	PerPage    int    `json:"per_page"`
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

// SearchByCategory returns the first post returned by the category search.
// It wraps ErrNotFound only for an explicit zero count and empty posts array.
// An incomplete or contradictory response is not evidence that a post is absent.
func (c *Client) SearchByCategory(ctx context.Context, category string) (*Post, error) {
	op := fmt.Sprintf("esa.io search by category %q", category)
	query := url.Values{
		"q":        {fmt.Sprintf(`category:"%s"`, category)},
		"per_page": {"1"},
	}
	result, err := c.search(ctx, op, query, true)
	if err != nil {
		return nil, err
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
	query := url.Values{
		"page":     {strconv.Itoa(input.Page)},
		"per_page": {strconv.Itoa(input.PerPage)},
		"sort":     {input.Sort},
		"order":    {input.Order},
	}
	if input.Query != "" {
		query.Set("q", input.Query)
	}
	return c.search(ctx, op, query, input.Page == 1)
}

// Alias the anonymous wire shape to preserve json.UnmarshalTypeError.Struct.
type searchResponse = struct {
	Posts      []postResponse `json:"posts"`
	TotalCount *int           `json:"total_count"`
	Page       int            `json:"page"`
	PerPage    int            `json:"per_page"`
}

func (c *Client) search(ctx context.Context, op string, params url.Values, firstPage bool) (*SearchResult, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.postsURL(), nil)
	if err != nil {
		return nil, fmt.Errorf("%s: build request: %s", op, redactSecrets(err.Error()))
	}
	query := req.URL.Query()
	for key, values := range params {
		query[key] = values
	}
	req.URL.RawQuery = query.Encode()
	var wire searchResponse
	if err := c.doAPI(req, op, httpErrorOn404, &wire); err != nil {
		return nil, err
	}
	result, err := searchResult(wire, firstPage)
	if err != nil {
		return nil, fmt.Errorf("%s via %s: decode response: %w", op, safeURL(req.URL), err)
	}
	return result, nil
}

func searchResult(wire searchResponse, firstPage bool) (*SearchResult, error) {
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
