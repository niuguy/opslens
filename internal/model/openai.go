package model

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"go.opentelemetry.io/otel/attribute"
)

type OpenAI struct {
	baseURL        string
	apiKey         string
	embeddingModel string
	responseModel  string
	client         *http.Client
}

var (
	_ Embedder  = (*OpenAI)(nil)
	_ Generator = (*OpenAI)(nil)
	_ Catalog   = (*OpenAI)(nil)
)

func NewOpenAI(baseURL, apiKey, embeddingModel, responseModel string) *OpenAI {
	return &OpenAI{
		baseURL:        strings.TrimRight(baseURL, "/"),
		apiKey:         apiKey,
		embeddingModel: embeddingModel,
		responseModel:  responseModel,
		client:         &http.Client{Timeout: 2 * time.Minute},
	}
}

func (o *OpenAI) Models(ctx context.Context) (models []string, err error) {
	ctx, span := startModelSpan(
		ctx,
		"openai.models",
		attribute.String("llm.provider", "openai"),
	)
	defer func() { finishModelSpan(span, err) }()

	var result struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := o.do(ctx, http.MethodGet, "/models", nil, &result); err != nil {
		return nil, err
	}
	models = make([]string, 0, len(result.Data))
	for _, item := range result.Data {
		models = append(models, item.ID)
	}
	sort.Strings(models)
	return models, nil
}

func (o *OpenAI) Embed(ctx context.Context, texts []string) (vectors [][]float32, err error) {
	ctx, span := startModelSpan(
		ctx,
		"openai.embeddings",
		attribute.String("llm.provider", "openai"),
		attribute.String("llm.request.model", o.embeddingModel),
		attribute.Int("llm.request.input_count", len(texts)),
	)
	defer func() { finishModelSpan(span, err) }()

	if len(texts) == 0 {
		return nil, nil
	}
	body := struct {
		Model          string   `json:"model"`
		Input          []string `json:"input"`
		EncodingFormat string   `json:"encoding_format"`
	}{
		Model:          o.embeddingModel,
		Input:          texts,
		EncodingFormat: "float",
	}
	var result struct {
		Data []struct {
			Embedding []float32 `json:"embedding"`
			Index     int       `json:"index"`
		} `json:"data"`
	}
	if err := o.do(ctx, http.MethodPost, "/embeddings", body, &result); err != nil {
		return nil, fmt.Errorf("openai embed with %q: %w", o.embeddingModel, err)
	}
	if len(result.Data) != len(texts) {
		return nil, fmt.Errorf("openai returned %d embeddings for %d inputs", len(result.Data), len(texts))
	}
	vectors = make([][]float32, len(texts))
	for _, item := range result.Data {
		if item.Index < 0 || item.Index >= len(vectors) {
			return nil, fmt.Errorf("openai returned invalid embedding index %d", item.Index)
		}
		if len(item.Embedding) == 0 {
			return nil, fmt.Errorf("openai returned an empty embedding at index %d", item.Index)
		}
		if vectors[item.Index] != nil {
			return nil, fmt.Errorf("openai returned duplicate embedding index %d", item.Index)
		}
		vectors[item.Index] = item.Embedding
	}
	return vectors, nil
}

func (o *OpenAI) Generate(ctx context.Context, instructions, prompt string) (output string, err error) {
	ctx, span := startModelSpan(
		ctx,
		"openai.responses",
		attribute.String("llm.provider", "openai"),
		attribute.String("llm.request.model", o.responseModel),
	)
	defer func() { finishModelSpan(span, err) }()

	body := struct {
		Model        string `json:"model"`
		Instructions string `json:"instructions"`
		Input        string `json:"input"`
		Store        bool   `json:"store"`
	}{
		Model:        o.responseModel,
		Instructions: instructions,
		Input:        prompt,
		Store:        false,
	}
	var result struct {
		Status string `json:"status"`
		Output []struct {
			Type    string `json:"type"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"output"`
	}
	if err := o.do(ctx, http.MethodPost, "/responses", body, &result); err != nil {
		return "", fmt.Errorf("openai response with %q: %w", o.responseModel, err)
	}
	var parts []string
	for _, output := range result.Output {
		if output.Type != "message" {
			continue
		}
		for _, content := range output.Content {
			if content.Type == "output_text" && strings.TrimSpace(content.Text) != "" {
				parts = append(parts, strings.TrimSpace(content.Text))
			}
		}
	}
	if len(parts) == 0 {
		if result.Status != "" {
			return "", fmt.Errorf("openai response status %q contained no output text", result.Status)
		}
		return "", fmt.Errorf("openai response contained no output text")
	}
	return strings.Join(parts, "\n"), nil
}

func (o *OpenAI) do(ctx context.Context, method, path string, body, result any) error {
	if strings.TrimSpace(o.apiKey) == "" {
		return fmt.Errorf("OpenAI API key is not configured")
	}
	var requestBody io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return err
		}
		requestBody = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, o.baseURL+path, requestBody)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+o.apiKey)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := o.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return responseError(resp)
	}
	if err := json.NewDecoder(resp.Body).Decode(result); err != nil {
		return fmt.Errorf("decode OpenAI response: %w", err)
	}
	return nil
}

func responseError(resp *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<10))
	return fmt.Errorf("HTTP %s: %s", resp.Status, strings.TrimSpace(string(body)))
}
