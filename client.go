// Package smry is the official Go SDK for the credential-free smry Public
// Reader API at https://r.smry.ai.
package smry

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const defaultBaseURL = "https://r.smry.ai"

// Client calls the smry Public Reader API.
type Client struct {
	BaseURL    string
	HTTPClient *http.Client
	UserAgent  string
}

// NewClient returns a client configured for the production Public Reader.
func NewClient() *Client {
	return &Client{
		BaseURL:    defaultBaseURL,
		HTTPClient: http.DefaultClient,
		UserAgent:  "smry-go/0.1",
	}
}

// Block is one stable, citable block in a reader document.
type Block struct {
	Anchor int    `json:"anchor"`
	Kind   string `json:"kind"`
	Tokens int    `json:"tokens"`
	Text   string `json:"text"`
}

// OutlineItem describes a heading in the source document.
type OutlineItem struct {
	Anchor int    `json:"anchor"`
	Level  int    `json:"level"`
	Text   string `json:"text"`
}

// Article is a structured Public Reader response.
type Article struct {
	SourceURL   string        `json:"source_url"`
	ReaderURL   string        `json:"reader_url"`
	Title       string        `json:"title"`
	Author      *string       `json:"author"`
	Publisher   *string       `json:"publisher"`
	PublishedAt *string       `json:"published_at"`
	Language    *string       `json:"language"`
	TotalBlocks int           `json:"total_blocks"`
	TotalTokens int           `json:"total_tokens"`
	HasMore     bool          `json:"has_more"`
	NextCursor  *string       `json:"next_cursor"`
	Outline     []OutlineItem `json:"outline"`
	Blocks      []Block       `json:"blocks"`
}

// ReadOptions selects a bounded subset of a public document.
type ReadOptions struct {
	Cursor   string
	Lines    string
	Passages int
	Query    string
}

// BatchRequest describes one operation in a batch of at most ten reads.
type BatchRequest struct {
	URL      string `json:"url"`
	Format   string `json:"format,omitempty"`
	Lines    string `json:"lines,omitempty"`
	Passages int    `json:"passages,omitempty"`
	Query    string `json:"query,omitempty"`
}

// BatchResult preserves each operation's status and typed JSON output.
type BatchResult struct {
	Index       int             `json:"index"`
	URL         string          `json:"url"`
	Status      int             `json:"status"`
	OK          bool            `json:"ok"`
	ContentType string          `json:"content_type"`
	Output      json.RawMessage `json:"output"`
}

// BatchResponse is returned by ReadBatch.
type BatchResponse struct {
	Count   int           `json:"count"`
	Results []BatchResult `json:"results"`
}

// Job is a durable asynchronous read operation.
type Job struct {
	ID             string  `json:"job_id"`
	State          string  `json:"state"`
	SourceURL      string  `json:"source_url"`
	CreatedAt      string  `json:"created_at"`
	CompletedAt    *string `json:"completed_at"`
	UpstreamStatus *int    `json:"upstream_status"`
	StatusURL      string  `json:"status_url"`
	ResultURL      string  `json:"result_url"`
}

// Terminal reports whether polling for the job can stop.
func (j Job) Terminal() bool { return j.State == "complete" || j.State == "failed" }

// Problem is the API's RFC 9457-compatible error body.
type Problem struct {
	Type       string `json:"type"`
	Title      string `json:"title"`
	Status     int    `json:"status"`
	Detail     string `json:"detail"`
	Code       string `json:"code"`
	Resolution string `json:"resolution"`
	Retryable  bool   `json:"retryable"`
}

// APIError combines the HTTP response status with a structured problem.
type APIError struct {
	StatusCode int
	Problem    Problem
}

func (e *APIError) Error() string {
	detail := e.Problem.Detail
	if detail == "" {
		detail = http.StatusText(e.StatusCode)
	}
	return fmt.Sprintf("smry API error %d: %s", e.StatusCode, detail)
}

// Read returns structured content for one public source URL.
func (c *Client) Read(ctx context.Context, sourceURL string, options *ReadOptions) (*Article, error) {
	query := url.Values{"url": {sourceURL}}
	if options != nil {
		if options.Cursor != "" {
			query.Set("cursor", options.Cursor)
		}
		if options.Lines != "" {
			query.Set("lines", options.Lines)
		}
		if options.Query != "" {
			query.Set("query", options.Query)
		}
		if options.Passages > 0 {
			query.Set("passages", strconv.Itoa(options.Passages))
		}
	}
	var article Article
	if err := c.do(ctx, http.MethodGet, "/api/v1/read?"+query.Encode(), nil, &article); err != nil {
		return nil, err
	}
	return &article, nil
}

// ReadBatch performs between one and ten independent public reads.
func (c *Client) ReadBatch(ctx context.Context, requests []BatchRequest) (*BatchResponse, error) {
	var response BatchResponse
	if err := c.do(ctx, http.MethodPost, "/api/v1/read/batch", struct {
		Requests []BatchRequest `json:"requests"`
	}{Requests: requests}, &response); err != nil {
		return nil, err
	}
	return &response, nil
}

// CreateReadJob accepts a durable asynchronous read and returns its polling URL.
func (c *Client) CreateReadJob(ctx context.Context, sourceURL string) (*Job, error) {
	var job Job
	if err := c.do(ctx, http.MethodPost, "/api/v1/read/jobs", map[string]string{
		"url": sourceURL,
	}, &job); err != nil {
		return nil, err
	}
	return &job, nil
}

// GetReadJob returns the latest state for a job identifier or status URL.
func (c *Client) GetReadJob(ctx context.Context, idOrStatusURL string) (*Job, error) {
	path := idOrStatusURL
	if !strings.HasPrefix(path, "http://") && !strings.HasPrefix(path, "https://") {
		path = "/api/v1/read/jobs/" + url.PathEscape(path)
	}
	var job Job
	if err := c.do(ctx, http.MethodGet, path, nil, &job); err != nil {
		return nil, err
	}
	return &job, nil
}

// WaitReadJob polls until the job is complete or failed, or the context ends.
func (c *Client) WaitReadJob(ctx context.Context, idOrStatusURL string, interval time.Duration) (*Job, error) {
	if interval <= 0 {
		interval = time.Second
	}
	for {
		job, err := c.GetReadJob(ctx, idOrStatusURL)
		if err != nil {
			return nil, err
		}
		if job.Terminal() {
			return job, nil
		}
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				<-timer.C
			}
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
}

func (c *Client) do(ctx context.Context, method, path string, body, output any) error {
	baseURL := strings.TrimRight(c.BaseURL, "/")
	if baseURL == "" {
		baseURL = defaultBaseURL
	}
	requestURL := path
	if !strings.HasPrefix(path, "http://") && !strings.HasPrefix(path, "https://") {
		requestURL = baseURL + "/" + strings.TrimLeft(path, "/")
	}

	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("encode request: %w", err)
		}
		reader = bytes.NewReader(encoded)
	}
	request, err := http.NewRequestWithContext(ctx, method, requestURL, reader)
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	request.Header.Set("Accept", "application/json")
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if c.UserAgent != "" {
		request.Header.Set("User-Agent", c.UserAgent)
		request.Header.Set("X-Smry-Agent", c.UserAgent)
	}

	httpClient := c.HTTPClient
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	response, err := httpClient.Do(request)
	if err != nil {
		return fmt.Errorf("send request: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		apiError := &APIError{StatusCode: response.StatusCode}
		_ = json.NewDecoder(response.Body).Decode(&apiError.Problem)
		return apiError
	}
	if output == nil {
		return nil
	}
	if err := json.NewDecoder(response.Body).Decode(output); err != nil {
		return fmt.Errorf("decode response: %w", err)
	}
	return nil
}

// IsAPIError reports whether err is a structured smry API response error.
func IsAPIError(err error) bool {
	var apiError *APIError
	return errors.As(err, &apiError)
}
