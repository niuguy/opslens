package testutil

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
)

const (
	TestAPIKey              = "test-openai-key"
	TestEmbeddingModel      = "test-embedding-model"
	TestResponseModel       = "test-response-model"
	TestAnswer              = "Inspect payment-service reachability and PAYMENT_SERVICE_ADDR [1]."
	TestAgentAnswer         = "The runbook points to payment-service reachability and PAYMENT_SERVICE_ADDR [1]. Verify the configured address first, then decide whether to record an incident or remediation issue."
	TestFollowUpAnswer      = "DNS remains a hypothesis; the historical search adds no observed DNS failure. Verify name resolution and compare it with PAYMENT_SERVICE_ADDR before recording a cause."
	TestLiveTelemetryAnswer = "The bounded Loki window confirms repeated payment_connection_refused errors. Verify payment-service reachability and PAYMENT_SERVICE_ADDR; keep the live result in this investigation unless you explicitly promote it to durable incident evidence."
	TestLiveMetricsAnswer   = "The bounded Prometheus window confirms elevated payment_request_failures_total values. Correlate the metric window with payment-service reachability and logs before recording a cause."
	TestLiveTracesAnswer    = "The bounded Tempo window returns a failed POST /charge trace reference. Inspect that trace and correlate its timestamp with payment logs and metrics before recording a cause."
	TestLoopFinalAnswer     = "The available runbook evidence points to payment-service reachability. Repeated identical searches were stopped, and no stronger cause is proven."
	TestPluginAnswer        = "The external example plugin inspected checkout and returned bounded read-only evidence. The plugin result is observed evidence; no remediation was executed."
)

type OpenAIServer struct {
	server *httptest.Server

	mu                sync.Mutex
	modelRequests     int
	embeddingRequests int
	responseRequests  int
	lastResponseInput string
	lastInstructions  string
}

type OpenAIRequestCounts struct {
	Models     int
	Embeddings int
	Responses  int
}

func NewOpenAIServer() *OpenAIServer {
	fake := &OpenAIServer{}
	fake.server = httptest.NewServer(http.HandlerFunc(fake.serveHTTP))
	return fake
}

func (f *OpenAIServer) URL() string {
	return f.server.URL + "/v1"
}

func (f *OpenAIServer) Close() {
	f.server.Close()
}

func (f *OpenAIServer) Counts() OpenAIRequestCounts {
	f.mu.Lock()
	defer f.mu.Unlock()
	return OpenAIRequestCounts{
		Models:     f.modelRequests,
		Embeddings: f.embeddingRequests,
		Responses:  f.responseRequests,
	}
}

func (f *OpenAIServer) LastResponseInput() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lastResponseInput
}

func (f *OpenAIServer) LastResponseInstructions() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lastInstructions
}

func (f *OpenAIServer) serveHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer "+TestAPIKey {
		http.Error(w, "invalid authorization", http.StatusUnauthorized)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	switch r.URL.Path {
	case "/v1/models":
		f.serveModels(w, r)
	case "/v1/embeddings":
		f.serveEmbeddings(w, r)
	case "/v1/responses":
		f.serveResponse(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (f *OpenAIServer) serveModels(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "models requires GET", http.StatusMethodNotAllowed)
		return
	}
	f.mu.Lock()
	f.modelRequests++
	f.mu.Unlock()
	writeJSON(w, map[string]any{
		"object": "list",
		"data": []map[string]any{
			{"id": TestEmbeddingModel, "object": "model"},
			{"id": TestResponseModel, "object": "model"},
		},
	})
}

func (f *OpenAIServer) serveEmbeddings(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "embeddings requires POST", http.StatusMethodNotAllowed)
		return
	}
	var request struct {
		Model          string   `json:"model"`
		Input          []string `json:"input"`
		EncodingFormat string   `json:"encoding_format"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		http.Error(w, "invalid embeddings JSON", http.StatusBadRequest)
		return
	}
	if request.Model != TestEmbeddingModel || request.EncodingFormat != "float" || len(request.Input) == 0 {
		http.Error(w, "invalid embeddings request", http.StatusBadRequest)
		return
	}
	data := make([]map[string]any, len(request.Input))
	for i, text := range request.Input {
		data[i] = map[string]any{
			"object":    "embedding",
			"index":     i,
			"embedding": embeddingFor(text),
		}
	}
	f.mu.Lock()
	f.embeddingRequests++
	f.mu.Unlock()
	writeJSON(w, map[string]any{
		"object": "list",
		"model":  TestEmbeddingModel,
		"data":   data,
	})
}

func (f *OpenAIServer) serveResponse(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "responses requires POST", http.StatusMethodNotAllowed)
		return
	}
	var request struct {
		Model        string            `json:"model"`
		Instructions string            `json:"instructions"`
		Input        json.RawMessage   `json:"input"`
		Tools        []json.RawMessage `json:"tools"`
		ToolChoice   string            `json:"tool_choice"`
		Store        *bool             `json:"store"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		http.Error(w, "invalid response JSON", http.StatusBadRequest)
		return
	}
	if request.Model != TestResponseModel ||
		request.Instructions == "" ||
		len(request.Input) == 0 ||
		request.Store == nil ||
		*request.Store {
		http.Error(w, "invalid response request", http.StatusBadRequest)
		return
	}
	f.mu.Lock()
	f.responseRequests++
	f.lastResponseInput = string(request.Input)
	f.lastInstructions = request.Instructions
	f.mu.Unlock()
	if len(request.Tools) > 0 {
		f.serveAgentResponse(w, request.Input, request.ToolChoice)
		return
	}
	var input string
	if err := json.Unmarshal(request.Input, &input); err != nil || input == "" {
		http.Error(w, "invalid text response input", http.StatusBadRequest)
		return
	}
	writeJSON(w, map[string]any{
		"id":     "resp_test",
		"object": "response",
		"status": "completed",
		"output": []map[string]any{
			{
				"type": "message",
				"role": "assistant",
				"content": []map[string]any{
					{"type": "output_text", "text": TestAnswer},
				},
			},
		},
	})
}

func (f *OpenAIServer) serveAgentResponse(
	w http.ResponseWriter,
	input json.RawMessage,
	toolChoice string,
) {
	var items []struct {
		Type    string `json:"type"`
		CallID  string `json:"call_id"`
		Role    string `json:"role"`
		Content string `json:"content"`
		Output  string `json:"output"`
	}
	if err := json.Unmarshal(input, &items); err != nil || len(items) == 0 {
		http.Error(w, "invalid agent response input", http.StatusBadRequest)
		return
	}
	followUp := false
	liveLoki := false
	livePrometheus := false
	liveTempo := false
	hasInitialToolOutput := false
	hasFollowUpToolOutput := false
	hasLiveLokiOutput := false
	hasLivePrometheusOutput := false
	hasLiveTempoOutput := false
	loopHardening := false
	pluginInspection := false
	hasPluginOutput := false
	toolOutputs := 0
	for _, item := range items {
		if item.Role == "user" &&
			strings.Contains(strings.ToLower(item.Content), "exercise external plugin e2e") {
			pluginInspection = true
		}
		if item.Role == "user" &&
			strings.Contains(strings.ToLower(item.Content), "exercise loop hardening") {
			loopHardening = true
		}
		if item.Role == "user" && strings.Contains(strings.ToLower(item.Content), "could dns") {
			followUp = true
		}
		if item.Role == "user" &&
			strings.Contains(strings.ToLower(item.Content), "query live loki") {
			liveLoki = true
		}
		if item.Role == "user" &&
			strings.Contains(strings.ToLower(item.Content), "query live prometheus") {
			livePrometheus = true
		}
		if item.Role == "user" &&
			strings.Contains(strings.ToLower(item.Content), "query live tempo") {
			liveTempo = true
		}
		if item.Type == "function_call_output" {
			toolOutputs++
			switch item.CallID {
			case "call_plugin_inspect":
				hasPluginOutput = strings.Contains(
					item.Output,
					"Example plugin inspected checkout",
				)
			case "call_search_runbooks":
				hasInitialToolOutput = true
			case "call_search_history":
				hasFollowUpToolOutput = true
			case "call_query_loki":
				hasLiveLokiOutput = true
			case "call_query_prometheus":
				hasLivePrometheusOutput = true
			case "call_query_tempo":
				hasLiveTempoOutput = true
			}
		}
	}
	if hasPluginOutput {
		f.writeAgentText(w, "resp_agent_plugin_complete", TestPluginAnswer)
		return
	}
	if pluginInspection {
		f.writeAgentToolCall(
			w,
			"resp_agent_plugin_tool",
			"call_plugin_inspect",
			"example__inspect_example",
			`{"subject":"checkout"}`,
		)
		return
	}
	if loopHardening {
		if toolChoice == "none" {
			f.writeAgentText(w, "resp_agent_loop_complete", TestLoopFinalAnswer)
			return
		}
		f.writeAgentToolCall(
			w,
			fmt.Sprintf("resp_agent_loop_tool_%d", toolOutputs+1),
			fmt.Sprintf("call_loop_%d", toolOutputs+1),
			"search_runbooks",
			`{"query":"payment connection refused"}`,
		)
		return
	}
	if hasLiveTempoOutput {
		f.writeAgentText(
			w,
			"resp_agent_live_tempo_complete",
			TestLiveTracesAnswer,
		)
		return
	}
	if liveTempo {
		f.writeAgentToolCall(
			w,
			"resp_agent_live_tempo_tool",
			"call_query_tempo",
			"query_tempo",
			`{"service":"shop/payment","query":"failed payment traces","start":"2026-07-26T09:00:00Z","end":"2026-07-26T09:01:00Z"}`,
		)
		return
	}
	if hasLivePrometheusOutput {
		f.writeAgentText(
			w,
			"resp_agent_live_prometheus_complete",
			TestLiveMetricsAnswer,
		)
		return
	}
	if livePrometheus {
		f.writeAgentToolCall(
			w,
			"resp_agent_live_prometheus_tool",
			"call_query_prometheus",
			"query_prometheus",
			`{"service":"shop/payment","query":"payment failure rate","start":"2026-07-26T09:00:00Z","end":"2026-07-26T09:01:00Z"}`,
		)
		return
	}
	if hasLiveLokiOutput {
		f.writeAgentText(
			w,
			"resp_agent_live_telemetry_complete",
			TestLiveTelemetryAnswer,
		)
		return
	}
	if liveLoki {
		f.writeAgentToolCall(
			w,
			"resp_agent_live_telemetry_tool",
			"call_query_loki",
			"query_loki",
			`{"service":"shop/payment","query":"payment connection errors","start":"2026-07-26T09:00:00Z","end":"2026-07-26T09:01:00Z"}`,
		)
		return
	}
	if hasFollowUpToolOutput {
		f.writeAgentText(w, "resp_agent_follow_up_complete", TestFollowUpAnswer)
		return
	}
	if followUp {
		f.writeAgentToolCall(
			w,
			"resp_agent_follow_up_tool",
			"call_search_history",
			"search_history",
			`{"query":"payment connection refused DNS"}`,
		)
		return
	}
	if hasInitialToolOutput {
		f.writeAgentText(w, "resp_agent_complete", TestAgentAnswer)
		return
	}
	f.writeAgentToolCall(
		w,
		"resp_agent_tool",
		"call_search_runbooks",
		"search_runbooks",
		`{"query":"payment connection refused PAYMENT_SERVICE_ADDR"}`,
	)
}

func (f *OpenAIServer) writeAgentText(w http.ResponseWriter, id string, answer string) {
	writeJSON(w, map[string]any{
		"id":     id,
		"object": "response",
		"status": "completed",
		"output": []map[string]any{{
			"type": "message",
			"role": "assistant",
			"content": []map[string]any{{
				"type": "output_text",
				"text": answer,
			}},
		}},
		"usage": map[string]int{
			"input_tokens":  30,
			"output_tokens": 15,
		},
	})
}

func (f *OpenAIServer) writeAgentToolCall(
	w http.ResponseWriter,
	id string,
	callID string,
	name string,
	arguments string,
) {
	writeJSON(w, map[string]any{
		"id":     id,
		"object": "response",
		"status": "completed",
		"output": []map[string]any{{
			"type":      "function_call",
			"call_id":   callID,
			"name":      name,
			"arguments": arguments,
		}},
		"usage": map[string]int{
			"input_tokens":  20,
			"output_tokens": 5,
		},
	})
}

func embeddingFor(text string) []float32 {
	lower := strings.ToLower(text)
	switch {
	case strings.Contains(lower, "payment_service_addr"),
		strings.Contains(lower, "cannot reach"),
		strings.Contains(lower, "operator inspect"),
		strings.Contains(lower, "what should"):
		return []float32{1, 0, 0}
	case strings.Contains(lower, "payment"), strings.Contains(lower, "checkout"):
		return []float32{0.5, 0, 0.866}
	case strings.Contains(lower, "catalog"):
		return []float32{0, 1, 0}
	default:
		return []float32{0, 0, 1}
	}
}

func writeJSON(w http.ResponseWriter, value any) {
	_ = json.NewEncoder(w).Encode(value)
}
