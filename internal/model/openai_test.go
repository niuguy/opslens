package model

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"
)

func TestOpenAIClient(t *testing.T) {
	client := NewOpenAI("https://api.openai.test/v1", "test-key", "embed", "response")
	client.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if got := r.Header.Get("Authorization"); got != "Bearer test-key" {
			t.Fatalf("authorization header = %q", got)
		}
		var body string
		switch r.URL.Path {
		case "/v1/models":
			if r.Method != http.MethodGet {
				t.Fatalf("models method = %s", r.Method)
			}
			body = `{"data":[{"id":"response"},{"id":"embed"}]}`
		case "/v1/embeddings":
			if r.Method != http.MethodPost {
				t.Fatalf("embeddings method = %s", r.Method)
			}
			var request struct {
				Model          string   `json:"model"`
				Input          []string `json:"input"`
				EncodingFormat string   `json:"encoding_format"`
			}
			decodeRequest(t, r, &request)
			if request.Model != "embed" || request.EncodingFormat != "float" || len(request.Input) != 2 {
				t.Fatalf("unexpected embedding request: %+v", request)
			}
			body = `{"data":[{"index":1,"embedding":[0,1]},{"index":0,"embedding":[1,0]}]}`
		case "/v1/responses":
			if r.Method != http.MethodPost {
				t.Fatalf("responses method = %s", r.Method)
			}
			var request struct {
				Model        string `json:"model"`
				Instructions string `json:"instructions"`
				Input        string `json:"input"`
				Store        bool   `json:"store"`
			}
			decodeRequest(t, r, &request)
			if request.Model != "response" || request.Instructions != "system" || request.Input != "question" || request.Store {
				t.Fatalf("unexpected response request: %+v", request)
			}
			body = `{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"Grounded answer [1]"}]}]}`
		default:
			return httpResponse(http.StatusNotFound, "not found"), nil
		}
		return httpResponse(http.StatusOK, body), nil
	})}

	models, err := client.Models(context.Background())
	if err != nil || len(models) != 2 || models[0] != "embed" {
		t.Fatalf("models: %v, %v", models, err)
	}
	vectors, err := client.Embed(context.Background(), []string{"one", "two"})
	if err != nil || len(vectors) != 2 || vectors[0][0] != 1 || vectors[1][1] != 1 {
		t.Fatalf("embeddings: %v, %v", vectors, err)
	}
	answer, err := client.Generate(context.Background(), "system", "question")
	if err != nil || answer != "Grounded answer [1]" {
		t.Fatalf("answer: %q, %v", answer, err)
	}
}

func TestOpenAIClientRequiresAPIKey(t *testing.T) {
	client := NewOpenAI("https://api.openai.test/v1", "", "embed", "response")
	if _, err := client.Embed(context.Background(), []string{"one"}); err == nil {
		t.Fatal("expected missing API key error")
	}
}

func decodeRequest(t *testing.T, r *http.Request, target any) {
	t.Helper()
	if err := json.NewDecoder(r.Body).Decode(target); err != nil {
		t.Fatal(err)
	}
}

func httpResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Status:     http.StatusText(status),
		Body:       io.NopCloser(bytes.NewBufferString(body)),
		Header:     make(http.Header),
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
