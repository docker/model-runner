package responses

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// mockSchedulerHTTP is a mock scheduler that returns predefined responses.
type mockSchedulerHTTP struct {
	response     string
	statusCode   int
	streaming    bool
	streamChunks []string
	calls        int
	lastPath     string
	lastBody     []byte
}

func (m *mockSchedulerHTTP) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	m.calls++
	m.lastPath = r.URL.Path
	if r.Body != nil {
		m.lastBody, _ = io.ReadAll(r.Body)
	}

	if m.streaming {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		for _, chunk := range m.streamChunks {
			w.Write([]byte(chunk))
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
		}
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(m.statusCode)
	w.Write([]byte(m.response))
}

func newTestHandler(tb testing.TB, mock *mockSchedulerHTTP) *HTTPHandler {
	tb.Helper()
	log := slog.New(slog.DiscardHandler)
	h := NewHTTPHandler(log, mock, nil)
	tb.Cleanup(h.Close)
	return h
}

func TestHandler_CreateResponse_NonStreaming(t *testing.T) {
	mock := &mockSchedulerHTTP{
		statusCode: http.StatusOK,
		response: `{
			"id": "chatcmpl-123",
			"object": "chat.completion",
			"created": 1234567890,
			"model": "gpt-4",
			"choices": [
				{
					"index": 0,
					"message": {
						"role": "assistant",
						"content": "Hello! How can I help you?"
					},
					"finish_reason": "stop"
				}
			],
			"usage": {
				"prompt_tokens": 10,
				"completion_tokens": 7,
				"total_tokens": 17
			}
		}`,
	}

	handler := newTestHandler(t, mock)

	reqBody := `{
		"model": "gpt-4",
		"input": "Hello"
	}`

	req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	handler.handleCreate(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusOK)
	}

	var result Response
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	if result.Object != "response" {
		t.Errorf("object = %s, want response", result.Object)
	}
	if result.Model != "gpt-4" {
		t.Errorf("model = %s, want gpt-4", result.Model)
	}
	if result.Status != StatusCompleted {
		t.Errorf("status = %s, want %s", result.Status, StatusCompleted)
	}
	if result.OutputText != "Hello! How can I help you?" {
		t.Errorf("output_text = %s, want Hello! How can I help you?", result.OutputText)
	}
	if result.Store == nil || !*result.Store {
		t.Fatalf("store = %v, want true", result.Store)
	}
	if !strings.HasPrefix(result.ID, "resp_") {
		t.Errorf("id should start with resp_, got %s", result.ID)
	}
}

func TestHandler_CreateResponse_TextFormatJSONSchema(t *testing.T) {
	mock := &mockSchedulerHTTP{
		statusCode: http.StatusOK,
		response: `{
			"id": "chatcmpl-123",
			"object": "chat.completion",
			"created": 1234567890,
			"model": "gpt-4",
			"choices": [
				{
					"index": 0,
					"message": {
						"role": "assistant",
						"content": "{\"answer\":\"yes\"}"
					},
					"finish_reason": "stop"
				}
			]
		}`,
	}

	handler := newTestHandler(t, mock)

	reqBody := `{
		"model": "gpt-4",
		"input": "Answer yes as JSON",
		"text": {
			"format": {
				"type": "json_schema",
				"name": "answer_prompt",
				"description": "Answer payload",
				"strict": true,
				"schema": {
					"type": "object",
					"properties": {
						"answer": {"type": "string"}
					},
					"required": ["answer"],
					"additionalProperties": false
				}
			}
		}
	}`

	req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	handler.handleCreate(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d, want %d, body: %s", resp.StatusCode, http.StatusOK, body)
	}

	if mock.lastPath != "/engines/v1/chat/completions" {
		t.Fatalf("upstream path = %s, want /engines/v1/chat/completions", mock.lastPath)
	}

	var chatReq ChatCompletionRequest
	if err := json.Unmarshal(mock.lastBody, &chatReq); err != nil {
		t.Fatalf("failed to decode upstream request: %v", err)
	}
	if chatReq.ResponseFormat == nil {
		t.Fatal("upstream response_format is nil")
	}
	if chatReq.ResponseFormat.Type != "json_schema" {
		t.Errorf("upstream response_format.type = %s, want json_schema", chatReq.ResponseFormat.Type)
	}
	if chatReq.ResponseFormat.JSONSchema == nil {
		t.Fatal("upstream response_format.json_schema is nil")
	}
	if chatReq.ResponseFormat.JSONSchema.Name != "answer_prompt" {
		t.Errorf("json_schema.name = %s, want answer_prompt", chatReq.ResponseFormat.JSONSchema.Name)
	}
	if chatReq.ResponseFormat.JSONSchema.Strict == nil || !*chatReq.ResponseFormat.JSONSchema.Strict {
		t.Errorf("json_schema.strict = %v, want true", chatReq.ResponseFormat.JSONSchema.Strict)
	}
	if !strings.Contains(string(chatReq.ResponseFormat.JSONSchema.Schema), `"additionalProperties":false`) {
		t.Errorf("json_schema.schema = %s, want original schema", chatReq.ResponseFormat.JSONSchema.Schema)
	}

	var result Response
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if result.Text == nil || result.Text.Format == nil {
		t.Fatal("response text.format is nil")
	}
	if result.Text.Format.Type != "json_schema" {
		t.Errorf("response text.format.type = %s, want json_schema", result.Text.Format.Type)
	}
	if result.Text.Format.Name != "answer_prompt" {
		t.Errorf("response text.format.name = %s, want answer_prompt", result.Text.Format.Name)
	}
}

func TestHandler_CreateResponse_TextFormatJSONObject(t *testing.T) {
	mock := &mockSchedulerHTTP{
		statusCode: http.StatusOK,
		response: `{
			"id": "chatcmpl-123",
			"choices": [
				{
					"message": {
						"role": "assistant",
						"content": "{\"answer\":\"yes\"}"
					}
				}
			]
		}`,
	}

	handler := newTestHandler(t, mock)

	reqBody := `{
		"model": "gpt-4",
		"input": "Answer with JSON",
		"text": {
			"format": {
				"type": "json_object"
			}
		}
	}`

	req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	handler.handleCreate(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d, want %d, body: %s", resp.StatusCode, http.StatusOK, body)
	}

	var chatReq ChatCompletionRequest
	if err := json.Unmarshal(mock.lastBody, &chatReq); err != nil {
		t.Fatalf("failed to decode upstream request: %v", err)
	}
	if chatReq.ResponseFormat == nil {
		t.Fatal("upstream response_format is nil")
	}
	if chatReq.ResponseFormat.Type != "json_object" {
		t.Errorf("upstream response_format.type = %s, want json_object", chatReq.ResponseFormat.Type)
	}
	if chatReq.ResponseFormat.JSONSchema != nil {
		t.Errorf("upstream response_format.json_schema = %v, want nil", chatReq.ResponseFormat.JSONSchema)
	}
}

func TestHandler_CreateResponse_StoreFalseNotPersisted(t *testing.T) {
	mock := &mockSchedulerHTTP{
		statusCode: http.StatusOK,
		response: `{
			"id": "chatcmpl-123",
			"choices": [
				{
					"message": {
						"role": "assistant",
						"content": "Hello!"
					}
				}
			]
		}`,
	}

	handler := newTestHandler(t, mock)

	reqBody := `{
		"model": "gpt-4",
		"input": "Hi",
		"store": false
	}`

	req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	handler.handleCreate(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d, want %d, body: %s", resp.StatusCode, http.StatusOK, body)
	}

	var result Response
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if result.Store == nil || *result.Store {
		t.Fatalf("store = %v, want false", result.Store)
	}
	if handler.store.Count() != 0 {
		t.Fatalf("store count = %d, want 0", handler.store.Count())
	}

	getReq := httptest.NewRequest(http.MethodGet, "/v1/responses/"+result.ID, http.NoBody)
	getReq.SetPathValue("id", result.ID)
	getW := httptest.NewRecorder()
	handler.handleGet(getW, getReq)
	if getW.Result().StatusCode != http.StatusNotFound {
		t.Fatalf("GET status = %d, want %d", getW.Result().StatusCode, http.StatusNotFound)
	}
}

func TestHandler_CreateResponse_StreamingStoreFalseNotPersisted(t *testing.T) {
	mock := &mockSchedulerHTTP{
		streaming: true,
		streamChunks: []string{
			"data: {\"id\":\"chatcmpl-123\",\"object\":\"chat.completion.chunk\",\"created\":1234567890,\"model\":\"gpt-4\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\"},\"finish_reason\":null}]}\n\n",
			"data: {\"id\":\"chatcmpl-123\",\"object\":\"chat.completion.chunk\",\"created\":1234567890,\"model\":\"gpt-4\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"Hello\"},\"finish_reason\":null}]}\n\n",
			"data: {\"id\":\"chatcmpl-123\",\"object\":\"chat.completion.chunk\",\"created\":1234567890,\"model\":\"gpt-4\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n",
			"data: [DONE]\n\n",
		},
	}

	handler := newTestHandler(t, mock)

	reqBody := `{
		"model": "gpt-4",
		"input": "Hello",
		"stream": true,
		"store": false
	}`

	req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	handler.handleCreate(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d, want %d, body: %s", resp.StatusCode, http.StatusOK, body)
	}
	if handler.store.Count() != 0 {
		t.Fatalf("store count = %d, want 0", handler.store.Count())
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("failed to read body: %v", err)
	}
	if !strings.Contains(string(body), `"store":false`) {
		t.Fatalf("stream events did not preserve store=false: %s", body)
	}
}

func TestHandler_CreateResponse_BackendQualifiedRoute(t *testing.T) {
	mock := &mockSchedulerHTTP{
		statusCode: http.StatusOK,
		response: `{
			"id": "chatcmpl-123",
			"choices": [
				{
					"message": {
						"role": "assistant",
						"content": "Hello!"
					}
				}
			]
		}`,
	}

	handler := newTestHandler(t, mock)

	req := httptest.NewRequest(http.MethodPost, "/engines/llama.cpp/v1/responses", strings.NewReader(`{
		"model": "gpt-4",
		"input": "Hi"
	}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d, want %d, body: %s", resp.StatusCode, http.StatusOK, body)
	}
	if mock.lastPath != "/engines/llama.cpp/v1/chat/completions" {
		t.Fatalf("upstream path = %s, want /engines/llama.cpp/v1/chat/completions", mock.lastPath)
	}
}

func TestHandler_CreateResponse_PreviousResponseNotFound(t *testing.T) {
	mock := &mockSchedulerHTTP{}
	handler := newTestHandler(t, mock)

	req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{
		"model": "gpt-4",
		"input": "Hi",
		"previous_response_id": "resp_missing"
	}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	handler.handleCreate(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusBadRequest {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d, want %d, body: %s", resp.StatusCode, http.StatusBadRequest, body)
	}
	if mock.calls != 0 {
		t.Fatalf("scheduler calls = %d, want 0", mock.calls)
	}
}

func TestHandler_CreateResponse_UnsupportedResponseFields(t *testing.T) {
	tests := []struct {
		name    string
		field   string
		wantErr string
	}{
		{
			name:    "include",
			field:   `"include": ["file_search_call.results"],`,
			wantErr: "include is not supported",
		},
		{
			name:    "stream options",
			field:   `"stream_options": {"include_obfuscation": true},`,
			wantErr: "stream_options is not supported",
		},
		{
			name:    "top logprobs",
			field:   `"top_logprobs": 5,`,
			wantErr: "top_logprobs is not supported",
		},
		{
			name:    "truncation auto",
			field:   `"truncation": "auto",`,
			wantErr: "truncation value",
		},
		{
			name:    "background",
			field:   `"background": true,`,
			wantErr: "background responses are not supported",
		},
		{
			name:    "conversation",
			field:   `"conversation": {"id": "conv_123"},`,
			wantErr: "conversation is not supported",
		},
		{
			name:    "prompt",
			field:   `"prompt": {"id": "pmpt_123"},`,
			wantErr: "prompt is not supported",
		},
		{
			name:    "service tier",
			field:   `"service_tier": "flex",`,
			wantErr: "service_tier is not supported",
		},
		{
			name:    "safety identifier",
			field:   `"safety_identifier": "user-123",`,
			wantErr: "safety_identifier is not supported",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mock := &mockSchedulerHTTP{}
			handler := newTestHandler(t, mock)

			reqBody := `{
				"model": "gpt-4",
				` + tt.field + `
				"input": "Hello"
			}`
			req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(reqBody))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()

			handler.handleCreate(w, req)

			resp := w.Result()
			if resp.StatusCode != http.StatusBadRequest {
				body, _ := io.ReadAll(resp.Body)
				t.Fatalf("status = %d, want %d, body: %s", resp.StatusCode, http.StatusBadRequest, body)
			}
			if mock.calls != 0 {
				t.Fatalf("scheduler calls = %d, want 0", mock.calls)
			}
			body, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Fatalf("failed to read body: %v", err)
			}
			if !strings.Contains(string(body), tt.wantErr) {
				t.Fatalf("body = %s, want to contain %q", body, tt.wantErr)
			}
		})
	}
}

func TestHandler_CreateResponse_SupportedNoopResponseFields(t *testing.T) {
	mock := &mockSchedulerHTTP{
		statusCode: http.StatusOK,
		response: `{
			"id": "chatcmpl-123",
			"choices": [
				{
					"message": {
						"role": "assistant",
						"content": "Hello!"
					}
				}
			]
		}`,
	}

	handler := newTestHandler(t, mock)

	req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{
		"model": "gpt-4",
		"input": "Hi",
		"background": false,
		"truncation": "disabled",
		"stream_options": null,
		"conversation": null,
		"prompt": null
	}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	handler.handleCreate(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d, want %d, body: %s", resp.StatusCode, http.StatusOK, body)
	}
	if mock.calls != 1 {
		t.Fatalf("scheduler calls = %d, want 1", mock.calls)
	}
}

func TestHandler_CreateResponse_MissingModel(t *testing.T) {
	mock := &mockSchedulerHTTP{}
	handler := newTestHandler(t, mock)

	reqBody := `{"input": "Hello"}`

	req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	handler.handleCreate(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusBadRequest)
	}

	var errResp map[string]interface{}
	json.NewDecoder(resp.Body).Decode(&errResp)

	if errResp["error"] == nil {
		t.Error("expected error in response")
	}
}

func TestHandler_CreateResponse_InvalidJSON(t *testing.T) {
	mock := &mockSchedulerHTTP{}
	handler := newTestHandler(t, mock)

	req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{invalid`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	handler.handleCreate(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusBadRequest)
	}
}

func TestHandler_GetResponse(t *testing.T) {
	mock := &mockSchedulerHTTP{}
	handler := newTestHandler(t, mock)

	// First, store a response
	testResp := NewResponse("resp_test123", "gpt-4")
	testResp.Status = StatusCompleted
	testResp.OutputText = "Test output"
	handler.store.Save(testResp)

	// Now retrieve it
	req := httptest.NewRequest(http.MethodGet, "/v1/responses/resp_test123", http.NoBody)
	req.SetPathValue("id", "resp_test123")
	w := httptest.NewRecorder()

	handler.handleGet(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusOK)
	}

	var result Response
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	if result.ID != "resp_test123" {
		t.Errorf("id = %s, want resp_test123", result.ID)
	}
	if result.OutputText != "Test output" {
		t.Errorf("output_text = %s, want Test output", result.OutputText)
	}
}

func TestHandler_GetResponse_NotFound(t *testing.T) {
	mock := &mockSchedulerHTTP{}
	handler := newTestHandler(t, mock)

	req := httptest.NewRequest(http.MethodGet, "/v1/responses/nonexistent", http.NoBody)
	req.SetPathValue("id", "nonexistent")
	w := httptest.NewRecorder()

	handler.handleGet(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusNotFound)
	}
}

func TestHandler_DeleteResponse(t *testing.T) {
	mock := &mockSchedulerHTTP{}
	handler := newTestHandler(t, mock)

	// First, store a response
	testResp := NewResponse("resp_test123", "gpt-4")
	handler.store.Save(testResp)

	// Delete it
	req := httptest.NewRequest(http.MethodDelete, "/v1/responses/resp_test123", http.NoBody)
	req.SetPathValue("id", "resp_test123")
	w := httptest.NewRecorder()

	handler.handleDelete(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusOK)
	}

	// Verify it's deleted
	_, ok := handler.store.Get("resp_test123")
	if ok {
		t.Error("expected response to be deleted")
	}
}

func TestHandler_DeleteResponse_NotFound(t *testing.T) {
	mock := &mockSchedulerHTTP{}
	handler := newTestHandler(t, mock)

	req := httptest.NewRequest(http.MethodDelete, "/v1/responses/nonexistent", http.NoBody)
	req.SetPathValue("id", "nonexistent")
	w := httptest.NewRecorder()

	handler.handleDelete(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusNotFound)
	}
}

func TestHandler_CreateResponse_WithPreviousResponse(t *testing.T) {
	mock := &mockSchedulerHTTP{
		statusCode: http.StatusOK,
		response: `{
			"id": "chatcmpl-456",
			"object": "chat.completion",
			"created": 1234567891,
			"model": "gpt-4",
			"choices": [
				{
					"index": 0,
					"message": {
						"role": "assistant",
						"content": "I'm doing well, thanks!"
					},
					"finish_reason": "stop"
				}
			]
		}`,
	}

	handler := newTestHandler(t, mock)

	// Create a previous response
	prevResp := NewResponse("resp_prev123", "gpt-4")
	prevResp.Status = StatusCompleted
	prevResp.Output = []OutputItem{
		{
			ID:   "msg_1",
			Type: ItemTypeMessage,
			Role: "assistant",
			Content: []ContentPart{
				{Type: ContentTypeOutputText, Text: "Hello!"},
			},
		},
	}
	handler.store.Save(prevResp)

	// Create new request chained to previous
	reqBody := `{
		"model": "gpt-4",
		"input": "How are you?",
		"previous_response_id": "resp_prev123"
	}`

	req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	handler.handleCreate(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d, want %d, body: %s", resp.StatusCode, http.StatusOK, body)
	}

	var result Response
	json.NewDecoder(resp.Body).Decode(&result)

	if result.PreviousResponseID == nil || *result.PreviousResponseID != "resp_prev123" {
		t.Errorf("previous_response_id = %v, want resp_prev123", result.PreviousResponseID)
	}
}

func TestHandler_CreateResponse_UpstreamError(t *testing.T) {
	mock := &mockSchedulerHTTP{
		statusCode: http.StatusInternalServerError,
		response: `{
			"error": {
				"message": "Model overloaded",
				"type": "server_error",
				"code": "model_overloaded"
			}
		}`,
	}

	handler := newTestHandler(t, mock)

	reqBody := `{
		"model": "gpt-4",
		"input": "Hello"
	}`

	req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	handler.handleCreate(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusInternalServerError)
	}

	var result Response
	json.NewDecoder(resp.Body).Decode(&result)

	if result.Status != StatusFailed {
		t.Errorf("status = %s, want %s", result.Status, StatusFailed)
	}
	if result.Error == nil {
		t.Error("expected error to be set")
	}
}

func TestHandler_CreateResponse_UpstreamError_NonJSONBody(t *testing.T) {
	mock := &mockSchedulerHTTP{
		statusCode: http.StatusInternalServerError,
		// non-JSON / malformed body to exercise the fallback branch in handleNonStreaming
		response: "upstream exploded in a non-json way",
	}

	handler := newTestHandler(t, mock)

	reqBody := `{
		"model": "gpt-4",
		"input": "Hello"
	}`

	req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	handler.handleCreate(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusInternalServerError)
	}

	var result Response
	json.NewDecoder(resp.Body).Decode(&result)

	// Assert: non-streaming error handling falls back correctly
	if result.Status != StatusFailed {
		t.Errorf("status = %s, want %s", result.Status, StatusFailed)
	}

	if result.Error == nil {
		t.Fatalf("expected error, got nil")
	}

	if result.Error.Code != "upstream_error" {
		t.Errorf("error.code = %v, want upstream_error", result.Error.Code)
	}

	if !strings.Contains(result.Error.Message, "upstream exploded in a non-json way") {
		t.Errorf("error.message = %q, want to contain raw upstream body", result.Error.Message)
	}
}

func TestHandler_CreateResponse_Streaming(t *testing.T) {
	// Mock streaming response
	mock := &mockSchedulerHTTP{
		streaming: true,
		streamChunks: []string{
			"data: {\"id\":\"chatcmpl-123\",\"object\":\"chat.completion.chunk\",\"created\":1234567890,\"model\":\"gpt-4\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\"},\"finish_reason\":null}]}\n\n",
			"data: {\"id\":\"chatcmpl-123\",\"object\":\"chat.completion.chunk\",\"created\":1234567890,\"model\":\"gpt-4\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"Hello\"},\"finish_reason\":null}]}\n\n",
			"data: {\"id\":\"chatcmpl-123\",\"object\":\"chat.completion.chunk\",\"created\":1234567890,\"model\":\"gpt-4\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"!\"},\"finish_reason\":null}]}\n\n",
			"data: {\"id\":\"chatcmpl-123\",\"object\":\"chat.completion.chunk\",\"created\":1234567890,\"model\":\"gpt-4\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n",
			"data: [DONE]\n\n",
		},
	}

	handler := newTestHandler(t, mock)

	reqBody := `{
		"model": "gpt-4",
		"input": "Hello",
		"stream": true
	}`

	req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	handler.handleCreate(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusOK)
	}

	// Check content type is SSE
	contentType := resp.Header.Get("Content-Type")
	if !strings.Contains(contentType, "text/event-stream") {
		t.Errorf("Content-Type = %s, want text/event-stream", contentType)
	}

	// Read all body
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("failed to read body: %v", err)
	}

	bodyStr := string(body)

	// Verify we got the expected events
	if !strings.Contains(bodyStr, "response.created") {
		t.Error("expected response.created event")
	}
	if !strings.Contains(bodyStr, "response.output_text.delta") {
		t.Error("expected response.output_text.delta event")
	}
	if !strings.Contains(bodyStr, "response.completed") {
		t.Error("expected response.completed event")
	}
}

func TestHandler_CreateResponse_Streaming_TextFormatJSONSchema(t *testing.T) {
	mock := &mockSchedulerHTTP{
		streaming: true,
		streamChunks: []string{
			"data: {\"id\":\"chatcmpl-123\",\"object\":\"chat.completion.chunk\",\"created\":1234567890,\"model\":\"gpt-4\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\"},\"finish_reason\":null}]}\n\n",
			"data: {\"id\":\"chatcmpl-123\",\"object\":\"chat.completion.chunk\",\"created\":1234567890,\"model\":\"gpt-4\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"{\\\"answer\\\":\\\"yes\\\"}\"},\"finish_reason\":null}]}\n\n",
			"data: {\"id\":\"chatcmpl-123\",\"object\":\"chat.completion.chunk\",\"created\":1234567890,\"model\":\"gpt-4\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n",
			"data: [DONE]\n\n",
		},
	}

	handler := newTestHandler(t, mock)

	reqBody := `{
		"model": "gpt-4",
		"input": "Answer yes as JSON",
		"stream": true,
		"text": {
			"format": {
				"type": "json_schema",
				"name": "answer_prompt",
				"strict": true,
				"schema": {
					"type": "object",
					"properties": {
						"answer": {"type": "string"}
					},
					"required": ["answer"],
					"additionalProperties": false
				}
			}
		}
	}`

	req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	handler.handleCreate(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d, want %d, body: %s", resp.StatusCode, http.StatusOK, body)
	}

	var chatReq ChatCompletionRequest
	if err := json.Unmarshal(mock.lastBody, &chatReq); err != nil {
		t.Fatalf("failed to decode upstream request: %v", err)
	}
	if chatReq.ResponseFormat == nil || chatReq.ResponseFormat.JSONSchema == nil {
		t.Fatalf("upstream response_format = %#v, want json_schema", chatReq.ResponseFormat)
	}
	if chatReq.ResponseFormat.JSONSchema.Name != "answer_prompt" {
		t.Errorf("json_schema.name = %s, want answer_prompt", chatReq.ResponseFormat.JSONSchema.Name)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("failed to read body: %v", err)
	}
	bodyStr := string(body)
	if !strings.Contains(bodyStr, `"text":{"format":{"type":"json_schema"`) {
		t.Errorf("stream response events did not preserve text config: %s", bodyStr)
	}
}

func TestHandler_CreateResponse_InvalidTextFormat(t *testing.T) {
	mock := &mockSchedulerHTTP{}
	handler := newTestHandler(t, mock)

	reqBody := `{
		"model": "gpt-4",
		"input": "Hello",
		"text": {
			"format": {
				"type": "json_schema",
				"schema": {"type": "object"}
			}
		}
	}`

	req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	handler.handleCreate(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusBadRequest {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d, want %d, body: %s", resp.StatusCode, http.StatusBadRequest, body)
	}
	if mock.calls != 0 {
		t.Fatalf("scheduler calls = %d, want 0", mock.calls)
	}
}

func TestHandler_CreateResponse_UnsupportedHostedTool(t *testing.T) {
	mock := &mockSchedulerHTTP{}
	handler := newTestHandler(t, mock)

	reqBody := `{
		"model": "gpt-4",
		"input": "Search the web",
		"tools": [
			{"type": "web_search"}
		]
	}`

	req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	handler.handleCreate(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusBadRequest {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d, want %d, body: %s", resp.StatusCode, http.StatusBadRequest, body)
	}
	if mock.calls != 0 {
		t.Fatalf("scheduler calls = %d, want 0", mock.calls)
	}
}

func TestHandler_CreateResponse_WithTools(t *testing.T) {
	// Mock response with tool call
	mock := &mockSchedulerHTTP{
		statusCode: http.StatusOK,
		response: `{
			"id": "chatcmpl-123",
			"object": "chat.completion",
			"created": 1234567890,
			"model": "gpt-4",
			"choices": [
				{
					"index": 0,
					"message": {
						"role": "assistant",
						"tool_calls": [
							{
								"id": "call_abc123",
								"type": "function",
								"function": {
									"name": "get_weather",
									"arguments": "{\"location\": \"San Francisco\"}"
								}
							}
						]
					},
					"finish_reason": "tool_calls"
				}
			]
		}`,
	}

	handler := newTestHandler(t, mock)

	reqBody := `{
		"model": "gpt-4",
		"input": "What's the weather in San Francisco?",
		"tools": [
			{
				"type": "function",
				"function": {
					"name": "get_weather",
					"description": "Get weather information",
					"parameters": {
						"type": "object",
						"properties": {
							"location": {"type": "string"}
						}
					}
				}
			}
		]
	}`

	req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	handler.handleCreate(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d, want %d, body: %s", resp.StatusCode, http.StatusOK, body)
	}

	var result Response
	json.NewDecoder(resp.Body).Decode(&result)

	if len(result.Output) == 0 {
		t.Fatal("expected output items")
	}

	// Find the function call item
	var funcCall *OutputItem
	for i := range result.Output {
		if result.Output[i].Type == ItemTypeFunctionCall {
			funcCall = &result.Output[i]
			break
		}
	}

	if funcCall == nil {
		t.Fatal("expected function call in output")
	}

	if funcCall.Name != "get_weather" {
		t.Errorf("function name = %s, want get_weather", funcCall.Name)
	}
	if funcCall.CallID != "call_abc123" {
		t.Errorf("call_id = %s, want call_abc123", funcCall.CallID)
	}
}

// Test that stored responses persist across requests
func TestHandler_ResponsePersistence(t *testing.T) {
	mock := &mockSchedulerHTTP{
		statusCode: http.StatusOK,
		response: `{
			"id": "chatcmpl-123",
			"choices": [
				{
					"message": {
						"role": "assistant",
						"content": "Hello!"
					}
				}
			]
		}`,
	}

	handler := newTestHandler(t, mock)

	// Create a response
	reqBody := `{"model": "gpt-4", "input": "Hi"}`
	req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	handler.handleCreate(w, req)

	var createResult Response
	json.NewDecoder(w.Result().Body).Decode(&createResult)

	// Retrieve it
	req2 := httptest.NewRequest(http.MethodGet, "/v1/responses/"+createResult.ID, http.NoBody)
	req2.SetPathValue("id", createResult.ID)
	w2 := httptest.NewRecorder()

	handler.handleGet(w2, req2)

	var getResult Response
	json.NewDecoder(w2.Result().Body).Decode(&getResult)

	if getResult.ID != createResult.ID {
		t.Errorf("IDs don't match: %s vs %s", getResult.ID, createResult.ID)
	}
}

// Test that streaming responses are properly persisted in the store
func TestHandler_CreateResponse_Streaming_Persistence(t *testing.T) {
	// Mock streaming response
	mock := &mockSchedulerHTTP{
		streaming: true,
		streamChunks: []string{
			"data: {\"id\":\"chatcmpl-123\",\"object\":\"chat.completion.chunk\",\"created\":1234567890,\"model\":\"gpt-4\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\"},\"finish_reason\":null}]}\n\n",
			"data: {\"id\":\"chatcmpl-123\",\"object\":\"chat.completion.chunk\",\"created\":1234567890,\"model\":\"gpt-4\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"Hello\"},\"finish_reason\":null}]}\n\n",
			"data: {\"id\":\"chatcmpl-123\",\"object\":\"chat.completion.chunk\",\"created\":1234567890,\"model\":\"gpt-4\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"!\"},\"finish_reason\":null}]}\n\n",
			"data: {\"id\":\"chatcmpl-123\",\"object\":\"chat.completion.chunk\",\"created\":1234567890,\"model\":\"gpt-4\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n",
			"data: [DONE]\n\n",
		},
	}

	handler := newTestHandler(t, mock)

	reqBody := `{
		"model": "gpt-4",
		"input": "Hello",
		"stream": true
	}`

	req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	handler.handleCreate(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusOK)
	}

	// Verify that the StreamingResponseWriter persisted a coherent Response in the store
	memStore := handler.store

	if memStore.Count() != 1 {
		t.Fatalf("expected exactly one response in store, got %d", memStore.Count())
	}

	// Get the response ID from the store
	responseIDs := memStore.GetResponseIDs()
	if len(responseIDs) != 1 {
		t.Fatalf("expected exactly one response ID in store, got %d", len(responseIDs))
	}

	// Retrieve the response using the public API
	persistedResp, ok := memStore.Get(responseIDs[0])
	if !ok {
		t.Fatal("expected to retrieve persisted Response from store")
	}

	// Status should be completed after streaming finishes
	if persistedResp.Status != StatusCompleted {
		t.Errorf("persisted response status = %s, want %s", persistedResp.Status, StatusCompleted)
	}

	// OutputText should match concatenated streamed chunks: "Hello" + "!" => "Hello!"
	if persistedResp.OutputText != "Hello!" {
		t.Errorf("persisted response OutputText = %q, want %q", persistedResp.OutputText, "Hello!")
	}

	// There should be at least one OutputItem whose message content matches "Hello!"
	found := false
	for _, item := range persistedResp.Output {
		if item.Type != ItemTypeMessage {
			continue
		}
		// Check if the message contains the expected text
		for _, contentPart := range item.Content {
			if contentPart.Type == ContentTypeOutputText && contentPart.Text == "Hello!" {
				found = true
				break
			}
		}
		if found {
			break
		}
	}
	if !found {
		t.Errorf("expected an OutputItem message with text %q in persisted response", "Hello!")
	}
}

func TestHandler_CreateResponse_Streaming_ToolCallArgumentChunks(t *testing.T) {
	// Chat completion streams send the id and name only in the first chunk of
	// each tool call. The argument chunks that follow carry just the index
	// (this is what llama.cpp and OpenAI send).
	chunk := func(delta string) string {
		return "data: {\"id\":\"chatcmpl-1\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":" + delta + ",\"finish_reason\":null}]}\n\n"
	}
	mock := &mockSchedulerHTTP{
		streaming: true,
		streamChunks: []string{
			chunk(`{"role":"assistant","content":"Checking the weather."}`),
			chunk(`{"tool_calls":[{"index":0,"id":"call_a","type":"function","function":{"name":"get_weather"}}]}`),
			chunk(`{"tool_calls":[{"index":0,"function":{"arguments":"{\"city\":"}}]}`),
			chunk(`{"tool_calls":[{"index":0,"function":{"arguments":"\"Paris\"}"}}]}`),
			chunk(`{"tool_calls":[{"index":1,"id":"call_b","type":"function","function":{"name":"get_time"}}]}`),
			chunk(`{"tool_calls":[{"index":1,"function":{"arguments":"{\"tz\":\"CET\"}"}}]}`),
			"data: {\"id\":\"chatcmpl-1\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"tool_calls\"}]}\n\n",
			"data: [DONE]\n\n",
		},
	}

	handler := newTestHandler(t, mock)

	reqBody := `{"model": "gpt-4", "input": "Weather and time in Paris?", "stream": true}`
	req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	handler.handleCreate(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusOK)
	}

	ids := handler.store.GetResponseIDs()
	if len(ids) != 1 {
		t.Fatalf("expected one stored response, got %d", len(ids))
	}
	persisted, ok := handler.store.Get(ids[0])
	if !ok {
		t.Fatal("stored response not found")
	}

	type call struct{ callID, name, args string }
	var got []call
	for _, item := range persisted.Output {
		if item.Type == ItemTypeFunctionCall {
			got = append(got, call{item.CallID, item.Name, item.Arguments})
		}
	}
	want := []call{
		{"call_a", "get_weather", `{"city":"Paris"}`},
		{"call_b", "get_time", `{"tz":"CET"}`},
	}
	if len(got) != len(want) {
		t.Fatalf("function_call items = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("function_call[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}

	// Argument deltas must point at the output item they belong to.
	for _, line := range strings.Split(w.Body.String(), "\n") {
		data, found := strings.CutPrefix(line, "data: ")
		if !found {
			continue
		}
		if data == "[DONE]" {
			continue
		}
		var ev StreamEvent
		if err := json.Unmarshal([]byte(data), &ev); err != nil {
			t.Fatalf("bad event %q: %v", data, err)
		}
		if ev.Type != EventFunctionCallArgsDelta {
			continue
		}
		wantIndex := 1 // The assistant text item precedes the tool calls.
		if strings.Contains(ev.Delta, "tz") {
			wantIndex = 2
		}
		if ev.OutputIndex != wantIndex {
			t.Errorf("delta %q has output_index %d, want %d", ev.Delta, ev.OutputIndex, wantIndex)
		}
	}
}

func TestStreamingResponseWriter_ToolCallBeforeTextKeepsOutputIndex(t *testing.T) {
	// A tool call that starts before any assistant text must keep the
	// output_index it was added with, and the stored output must list the
	// items in that order.
	w := httptest.NewRecorder()
	resp := &Response{}
	s := NewStreamingResponseWriter(w, resp, nil)
	idx := 0
	s.handleToolCallDelta([]ChatToolCall{{Index: &idx, ID: "call_a", Function: ChatFunctionCall{Name: "get_weather"}}})
	s.handleToolCallDelta([]ChatToolCall{{Index: &idx, Function: ChatFunctionCall{Arguments: `{"city":`}}})
	s.handleContentDelta("Checking the weather.")
	s.handleToolCallDelta([]ChatToolCall{{Index: &idx, Function: ChatFunctionCall{Arguments: `"Paris"}`}}})
	s.finalize()

	indices := map[string]map[int]bool{}
	for _, line := range strings.Split(w.Body.String(), "\n") {
		data, found := strings.CutPrefix(line, "data: ")
		if !found {
			continue
		}
		var ev StreamEvent
		if err := json.Unmarshal([]byte(data), &ev); err != nil {
			t.Fatalf("bad event %q: %v", data, err)
		}
		itemID := ev.ItemID
		if ev.Item != nil {
			itemID = ev.Item.ID
		}
		if itemID == "" {
			continue
		}
		if indices[itemID] == nil {
			indices[itemID] = map[int]bool{}
		}
		indices[itemID][ev.OutputIndex] = true
	}

	if len(resp.Output) != 2 {
		t.Fatalf("output = %+v, want a function call and a message", resp.Output)
	}
	if resp.Output[0].Type != ItemTypeFunctionCall || resp.Output[1].Type != ItemTypeMessage {
		t.Errorf("output types = [%s %s], want [%s %s]",
			resp.Output[0].Type, resp.Output[1].Type, ItemTypeFunctionCall, ItemTypeMessage)
	}
	for pos, item := range resp.Output {
		got := indices[item.ID]
		if len(got) != 1 || !got[pos] {
			t.Errorf("%s item %s used output_index %v, want only %d", item.Type, item.ID, got, pos)
		}
	}
}

func TestStreamingResponseWriter_ToolCallMatchedByIDThenIndex(t *testing.T) {
	// A delta that adds the index to a call first seen by ID must extend
	// that call, and later index-only deltas must go to the same call.
	w := httptest.NewRecorder()
	s := NewStreamingResponseWriter(w, &Response{}, nil)
	idx := 0
	s.handleToolCallDelta([]ChatToolCall{{ID: "call_a", Function: ChatFunctionCall{Name: "get_weather"}}})
	s.handleToolCallDelta([]ChatToolCall{{Index: &idx, ID: "call_a", Function: ChatFunctionCall{Arguments: `{"city":`}}})
	s.handleToolCallDelta([]ChatToolCall{{Index: &idx, Function: ChatFunctionCall{Arguments: `"Paris"}`}}})

	if len(s.toolCalls) != 1 {
		t.Fatalf("tool calls = %+v, want one", s.toolCalls)
	}
	if got := s.toolCalls[0]; got.CallID != "call_a" || got.Name != "get_weather" || got.Arguments != `{"city":"Paris"}` {
		t.Errorf("tool call = %+v", got)
	}
}

func TestStreamingResponseWriter_ToolCallsSharingIndexSplitByID(t *testing.T) {
	// Some servers send index 0 for every parallel call and tell them apart
	// by ID only. Those must stay separate calls.
	w := httptest.NewRecorder()
	s := NewStreamingResponseWriter(w, &Response{}, nil)
	idx := 0
	s.handleToolCallDelta([]ChatToolCall{{Index: &idx, ID: "call_a", Function: ChatFunctionCall{Name: "get_weather", Arguments: `{"city":"Paris"}`}}})
	s.handleToolCallDelta([]ChatToolCall{{Index: &idx, ID: "call_b", Function: ChatFunctionCall{Name: "get_time", Arguments: `{"tz":`}}})
	s.handleToolCallDelta([]ChatToolCall{{Index: &idx, Function: ChatFunctionCall{Arguments: `"CET"}`}}})

	if len(s.toolCalls) != 2 {
		t.Fatalf("tool calls = %+v, want two", s.toolCalls)
	}
	if got := s.toolCalls[0]; got.CallID != "call_a" || got.Arguments != `{"city":"Paris"}` {
		t.Errorf("tool call 0 = %+v", got)
	}
	if got := s.toolCalls[1]; got.CallID != "call_b" || got.Name != "get_time" || got.Arguments != `{"tz":"CET"}` {
		t.Errorf("tool call 1 = %+v", got)
	}
}

func TestHandler_CreateResponse_Streaming_Usage(t *testing.T) {
	mock := &mockSchedulerHTTP{
		streaming: true,
		streamChunks: []string{
			"data: {\"id\":\"chatcmpl-123\",\"object\":\"chat.completion.chunk\",\"created\":1234567890,\"model\":\"gpt-4\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\"},\"finish_reason\":null}]}\n\n",
			"data: {\"id\":\"chatcmpl-123\",\"object\":\"chat.completion.chunk\",\"created\":1234567890,\"model\":\"gpt-4\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"Hello\"},\"finish_reason\":null}]}\n\n",
			"data: {\"id\":\"chatcmpl-123\",\"object\":\"chat.completion.chunk\",\"created\":1234567890,\"model\":\"gpt-4\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n",
			"data: {\"id\":\"chatcmpl-123\",\"object\":\"chat.completion.chunk\",\"created\":1234567890,\"model\":\"gpt-4\",\"choices\":[],\"usage\":{\"prompt_tokens\":12,\"completion_tokens\":18,\"total_tokens\":30,\"completion_tokens_details\":{\"reasoning_tokens\":7}}}\n\n",
			"data: [DONE]\n\n",
		},
	}

	handler := newTestHandler(t, mock)

	reqBody := `{
		"model": "gpt-4",
		"input": "Hello",
		"stream": true,
		"store": true
	}`

	req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	handler.handleCreate(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusOK)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("failed to read body: %v", err)
	}
	bodyStr := string(body)

	// Find response.completed event
	var completedResp *Response
	for _, line := range strings.Split(bodyStr, "\n") {
		data, found := strings.CutPrefix(line, "data: ")
		if !found {
			continue
		}
		var ev StreamEvent
		if err := json.Unmarshal([]byte(data), &ev); err == nil && ev.Type == EventResponseCompleted {
			completedResp = ev.Response
			break
		}
	}

	if completedResp == nil {
		t.Fatal("expected response.completed event")
	}
	if completedResp.Usage == nil {
		t.Fatal("expected usage to be present in completed response")
	}
	if completedResp.Usage.InputTokens != 12 {
		t.Errorf("completedResp.Usage.InputTokens = %d, want 12", completedResp.Usage.InputTokens)
	}
	if completedResp.Usage.OutputTokens != 18 {
		t.Errorf("completedResp.Usage.OutputTokens = %d, want 18", completedResp.Usage.OutputTokens)
	}
	if completedResp.Usage.TotalTokens != 30 {
		t.Errorf("completedResp.Usage.TotalTokens = %d, want 30", completedResp.Usage.TotalTokens)
	}
	if completedResp.Usage.OutputTokensDetails == nil {
		t.Fatal("expected completedResp.Usage.OutputTokensDetails to be non-nil")
	}
	if completedResp.Usage.OutputTokensDetails.ReasoningTokens != 7 {
		t.Errorf("completedResp.Usage.OutputTokensDetails.ReasoningTokens = %d, want 7", completedResp.Usage.OutputTokensDetails.ReasoningTokens)
	}

	// Verify the response stored in handler.store also has proper usage
	stored, ok := handler.store.Get(completedResp.ID)
	if !ok {
		t.Fatalf("stored response %s not found", completedResp.ID)
	}
	if stored.Usage == nil {
		t.Fatal("expected stored response usage to be non-nil")
	}
	if stored.Usage.InputTokens != 12 {
		t.Errorf("stored.Usage.InputTokens = %d, want 12", stored.Usage.InputTokens)
	}
	if stored.Usage.OutputTokens != 18 {
		t.Errorf("stored.Usage.OutputTokens = %d, want 18", stored.Usage.OutputTokens)
	}
	if stored.Usage.TotalTokens != 30 {
		t.Errorf("stored.Usage.TotalTokens = %d, want 30", stored.Usage.TotalTokens)
	}
	if stored.Usage.OutputTokensDetails == nil {
		t.Fatal("expected stored.Usage.OutputTokensDetails to be non-nil")
	}
	if stored.Usage.OutputTokensDetails.ReasoningTokens != 7 {
		t.Errorf("stored.Usage.OutputTokensDetails.ReasoningTokens = %d, want 7", stored.Usage.OutputTokensDetails.ReasoningTokens)
	}
}

func TestStreamingResponseWriter_OutputTokensDetails(t *testing.T) {
	w := httptest.NewRecorder()
	resp := NewResponse("resp_test_output_tokens", "gpt-4")
	s := NewStreamingResponseWriter(w, resp, nil)

	usageChunk := `data: {"id":"chatcmpl-123","object":"chat.completion.chunk","choices":[],"usage":{"prompt_tokens":10,"completion_tokens":20,"total_tokens":30,"output_tokens_details":{"reasoning_tokens":5}}}`
	doneChunk := `data: [DONE]`

	_, _ = s.Write([]byte(usageChunk + "\n\n" + doneChunk + "\n\n"))

	if resp.Usage == nil {
		t.Fatal("expected resp.Usage to be non-nil")
	}
	if resp.Usage.OutputTokensDetails == nil {
		t.Fatal("expected resp.Usage.OutputTokensDetails to be non-nil")
	}
	if resp.Usage.OutputTokensDetails.ReasoningTokens != 5 {
		t.Errorf("resp.Usage.OutputTokensDetails.ReasoningTokens = %d, want 5", resp.Usage.OutputTokensDetails.ReasoningTokens)
	}
}

func TestStreamingResponseWriter_MalformedChunkThenDoneNoDuplicateFailed(t *testing.T) {
	w := httptest.NewRecorder()
	resp := NewResponse("resp_test_malformed", "gpt-4")
	s := NewStreamingResponseWriter(w, resp, nil)

	// Send a malformed JSON chunk followed by [DONE] in separate writes
	malformedChunk := `data: {"id": invalid json`
	doneChunk := `data: [DONE]`

	_, _ = s.Write([]byte(malformedChunk + "\n\n"))
	_, _ = s.Write([]byte(doneChunk + "\n\n"))

	var failedCount int
	var completedCount int
	for _, line := range strings.Split(w.Body.String(), "\n") {
		data, found := strings.CutPrefix(line, "data: ")
		if !found {
			continue
		}
		var ev StreamEvent
		if err := json.Unmarshal([]byte(data), &ev); err == nil {
			if ev.Type == EventResponseFailed {
				failedCount++
			}
			if ev.Type == EventResponseCompleted {
				completedCount++
			}
		}
	}

	if failedCount != 1 {
		t.Errorf("emitted %d response.failed events, want exactly 1", failedCount)
	}
	if completedCount != 0 {
		t.Errorf("emitted %d response.completed events, want 0", completedCount)
	}
	if resp.Status != StatusFailed {
		t.Errorf("resp.Status = %s, want %s", resp.Status, StatusFailed)
	}
}

func TestStreamingResponseWriter_ContentFilterPreservesStatusFailed(t *testing.T) {
	w := httptest.NewRecorder()
	resp := NewResponse("resp_test_cf", "gpt-4")
	s := NewStreamingResponseWriter(w, resp, nil)

	chunk1 := `data: {"id":"chatcmpl-123","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"content":"Blocked content"},"finish_reason":"content_filter"}]}`
	chunkDone := `data: [DONE]`

	_, _ = s.Write([]byte(chunk1 + "\n\n" + chunkDone + "\n\n"))

	if resp.Status != StatusFailed {
		t.Errorf("resp.Status = %s, want %s", resp.Status, StatusFailed)
	}

	var hasCompleted, hasFailed bool
	for _, line := range strings.Split(w.Body.String(), "\n") {
		data, found := strings.CutPrefix(line, "data: ")
		if !found {
			continue
		}
		var ev StreamEvent
		if err := json.Unmarshal([]byte(data), &ev); err == nil {
			if ev.Type == EventResponseCompleted {
				hasCompleted = true
			}
			if ev.Type == EventResponseFailed {
				hasFailed = true
			}
		}
	}

	if hasCompleted {
		t.Error("stream emitted response.completed for content_filter, expected response.failed")
	}
	if !hasFailed {
		t.Error("stream did not emit response.failed for content_filter")
	}
}

// Benchmark for response creation
func BenchmarkHandler_CreateResponse(b *testing.B) {
	mock := &mockSchedulerHTTP{
		statusCode: http.StatusOK,
		response: `{
			"id": "chatcmpl-123",
			"choices": [
				{
					"message": {
						"role": "assistant",
						"content": "Hello!"
					}
				}
			]
		}`,
	}

	handler := newTestHandler(b, mock)
	reqBody := []byte(`{"model": "gpt-4", "input": "Hello"}`)

	for b.Loop() {
		req := httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(reqBody))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		handler.handleCreate(w, req)
	}
}
