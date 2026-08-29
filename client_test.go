package smry

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func testClient(handler http.HandlerFunc) (*Client, *httptest.Server) {
	server := httptest.NewServer(handler)
	return &Client{BaseURL: server.URL, HTTPClient: server.Client(), UserAgent: "test"}, server
}

func TestRead(t *testing.T) {
	client, server := testClient(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/api/v1/read" || request.URL.Query().Get("url") != "https://example.com" {
			t.Fatalf("unexpected request: %s", request.URL.String())
		}
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"source_url":"https://example.com","title":"Example","blocks":[{"anchor":1,"kind":"paragraph","tokens":2,"text":"Hello world"}]}`))
	})
	defer server.Close()

	article, err := client.Read(context.Background(), "https://example.com", nil)
	if err != nil {
		t.Fatal(err)
	}
	if article.Title != "Example" || len(article.Blocks) != 1 || article.Blocks[0].Anchor != 1 {
		t.Fatalf("unexpected article: %#v", article)
	}
}

func TestReadBatch(t *testing.T) {
	client, server := testClient(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost || request.URL.Path != "/api/v1/read/batch" {
			t.Fatalf("unexpected request: %s %s", request.Method, request.URL.Path)
		}
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"count":1,"results":[{"index":0,"url":"https://example.com","status":200,"ok":true,"content_type":"application/json","output":{"title":"Example"}}]}`))
	})
	defer server.Close()

	batch, err := client.ReadBatch(context.Background(), []BatchRequest{{URL: "https://example.com"}})
	if err != nil {
		t.Fatal(err)
	}
	if batch.Count != 1 || !batch.Results[0].OK {
		t.Fatalf("unexpected batch: %#v", batch)
	}
}

func TestWaitReadJob(t *testing.T) {
	requests := 0
	client, server := testClient(func(writer http.ResponseWriter, request *http.Request) {
		requests++
		state := "pending"
		if requests > 1 {
			state = "complete"
		}
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"job_id":"job-1","state":"` + state + `","source_url":"https://example.com","created_at":"2026-08-29T00:00:00Z","completed_at":null,"upstream_status":null,"status_url":"/jobs/job-1","result_url":"/read"}`))
	})
	defer server.Close()

	job, err := client.WaitReadJob(context.Background(), "job-1", time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if job.State != "complete" || requests != 2 {
		t.Fatalf("unexpected job or request count: %#v, %d", job, requests)
	}
}

func TestAPIError(t *testing.T) {
	client, server := testClient(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "application/problem+json")
		writer.WriteHeader(http.StatusBadRequest)
		_, _ = writer.Write([]byte(`{"status":400,"detail":"invalid source URL","code":"INVALID_URL"}`))
	})
	defer server.Close()

	_, err := client.Read(context.Background(), "not-a-url", nil)
	if err == nil || !IsAPIError(err) {
		t.Fatalf("expected API error, got %v", err)
	}
	var apiError *APIError
	if !errors.As(err, &apiError) || apiError.Problem.Code != "INVALID_URL" {
		t.Fatalf("unexpected API error: %#v", err)
	}
}
