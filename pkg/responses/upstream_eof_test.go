package responses

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestUpstreamStreamEnd(t *testing.T) {
	const text = "data: {\"choices\":[{\"delta\":{\"content\":\"hi\"}}]}\n\n"
	const tool = "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"id\":\"c1\",\"type\":\"function\",\"function\":{\"name\":\"lookup\",\"arguments\":\"{\"}}]}}]}\n\n"
	const stop = "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n"
	const usage = "data: {\"choices\":[],\"usage\":{\"total_tokens\":7}}\n\n"
	const limited = "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"length\"}]}\n\n"
	const filtered = "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"content_filter\"}]}\n\n"
	const done = "data: [DONE]\n\n"
	const badMetadata = "data: {oops\n\n"
	// Valid JSON passes the metadata decoder, but content must be a string.
	const badDelta = "data: {\"choices\":[{\"delta\":{\"content\":42}}]}\n\n"
	for _, tc := range []struct {
		name          string
		chunks        []string
		store, cancel bool
		want, code    string
	}{
		{"text", []string{text}, true, false, StatusFailed, "server_error"},
		{"tool", []string{tool}, true, false, StatusFailed, "server_error"},
		{"tool_then_text", []string{tool, text}, true, false, StatusFailed, "server_error"},
		{"tool_then_text_bad_metadata", []string{tool, text, badMetadata + done}, true, false, StatusFailed, ""},
		{"tool_then_text_bad_delta", []string{tool, text, badDelta, done}, true, false, StatusFailed, ""},
		{"limit_without_done", []string{text, limited, usage}, true, false, StatusIncomplete, ""},
		{"duplicate_done", []string{text, stop, usage, done + done, text}, true, false, StatusCompleted, ""},
		{"empty", nil, true, false, StatusFailed, "server_error"},
		{"no_store", []string{text}, false, false, StatusFailed, "server_error"},
		{"stop_without_done", []string{text, stop, usage}, true, false, StatusCompleted, ""},
		{"stop_with_done", []string{text, stop, usage, done}, true, false, StatusCompleted, ""},
		{"filter_without_done", []string{text, filtered}, true, false, StatusFailed, "content_filter"},
		{"done", []string{text, done}, true, false, StatusCompleted, ""},
		{"malformed", []string{badMetadata}, true, false, StatusFailed, ""},
		{"canceled", []string{text}, true, true, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newTestHandler(t, &mockSchedulerHTTP{statusCode: http.StatusOK, streaming: true, streamChunks: tc.chunks})
			w := httptest.NewRecorder()
			body := fmt.Sprintf(`{"model":"test","input":"hi","stream":true,"store":%t}`, tc.store)
			req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(body))
			if tc.cancel {
				ctx, cancel := context.WithCancel(req.Context())
				cancel()
				req = req.WithContext(ctx)
			}
			h.handleCreate(w, req)
			mixed := strings.HasPrefix(tc.name, "tool_then_text")
			var id string
			terminals := 0
			for line := range strings.SplitSeq(w.Body.String(), "\n") {
				data, ok := strings.CutPrefix(line, "data: ")
				if !ok {
					continue
				}
				var event StreamEvent
				if err := json.Unmarshal([]byte(data), &event); err != nil {
					t.Fatal(err)
				}
				if event.Response != nil {
					id = event.Response.ID
				}
				switch event.Type {
				case EventOutputItemDone, EventContentPartDone, EventOutputTextDone, EventFunctionCallArgsDone:
					if tc.code == "server_error" || mixed {
						t.Errorf("unexpected %s after partial output", event.Type)
					}
				case EventResponseCompleted, EventResponseIncomplete, EventResponseFailed:
					terminals++
					if event.Type != "response."+tc.want || event.Response == nil || event.Response.Status != tc.want {
						t.Fatalf("unexpected terminal event: %+v", event)
					}
					if (strings.HasPrefix(tc.name, "stop_") || tc.want == StatusIncomplete) && (event.Response.OutputText != "hi" || event.Response.Usage == nil || event.Response.Usage.TotalTokens != 7) {
						t.Error("final response lost text or late usage")
					}
					if tc.want == StatusIncomplete && (event.Response.IncompleteDetails == nil || event.Response.IncompleteDetails.Reason != "max_output_tokens") {
						t.Fatalf("incomplete details = %+v", event.Response.IncompleteDetails)
					}
					if mixed {
						checkPartialToolAndText(t, "event", event.Response)
					}
					if tc.name == "text" || tc.name == "tool" {
						if len(event.Response.Output) != 1 || event.Response.Output[0].Status != StatusIncomplete {
							t.Fatalf("partial output = %+v", event.Response.Output)
						}
						if tc.name == "text" && event.Response.OutputText != "hi" {
							t.Error("lost partial output text")
						}
						if tc.name == "tool" && event.Response.Output[0].Arguments != "{" {
							t.Error("lost partial function arguments")
						}
					}
					if tc.code != "" && (event.Response.Error == nil || event.Response.Error.Code != tc.code) {
						t.Fatalf("unexpected error: %+v", event.Response.Error)
					}
				}
			}
			if id == "" {
				t.Fatal("missing response ID")
			}
			if tc.cancel {
				if terminals != 0 {
					t.Error("unexpected terminal event for canceled request")
				}
				return
			}
			if terminals != 1 {
				t.Errorf("got %d terminal events, want 1", terminals)
			}
			if stored, ok := h.store.Get(id); ok != tc.store || (ok && stored.Status != tc.want) {
				t.Errorf("stored=%t, want stored=%t with status %s", ok, tc.store, tc.want)
			} else if ok && mixed {
				checkPartialToolAndText(t, "stored", stored)
			}
		})
	}
}

func checkPartialToolAndText(t *testing.T, source string, resp *Response) {
	t.Helper()
	items := resp.Output
	if len(items) != 2 || items[0].Type != ItemTypeFunctionCall || items[0].Arguments != "{" ||
		items[1].Type != ItemTypeMessage || len(items[1].Content) != 1 || items[1].Content[0].Text != "hi" ||
		items[0].Status != StatusIncomplete || items[1].Status != StatusIncomplete || resp.OutputText != "hi" {
		t.Errorf("%s lost or reordered partial output: %+v", source, items)
	}
}

type eofRecorder struct {
	*httptest.ResponseRecorder
	onFlush func()
}

func (w *eofRecorder) Flush() {
	w.ResponseRecorder.Flush()
	w.onFlush()
}

func TestUpstreamEOFStoreBeforeFlush(t *testing.T) {
	for _, writeHeader := range []bool{false, true} {
		t.Run(fmt.Sprintf("headers=%t", writeHeader), func(t *testing.T) {
			upstream := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if writeHeader {
					w.WriteHeader(http.StatusOK)
				}
			})
			h := NewHTTPHandler(nil, upstream, nil)
			t.Cleanup(h.Close)
			response := NewResponse("resp_eof", "test")
			w := &eofRecorder{ResponseRecorder: httptest.NewRecorder()}
			observed := false
			w.onFlush = func() {
				if strings.Contains(w.Body.String(), "event: response.failed") {
					observed = true
					if stored, ok := h.store.Get(response.ID); !ok || stored.Status != StatusFailed {
						t.Error("failed response not available when the terminal event was flushed")
					}
				}
			}
			h.handleStreaming(w, httptest.NewRequest(http.MethodPost, "/", http.NoBody), response, true)
			if !observed {
				t.Error("missing response.failed")
			}
			if !writeHeader && w.Code != http.StatusBadGateway {
				t.Errorf("empty upstream returned HTTP %d", w.Code)
			}
		})
	}
}
