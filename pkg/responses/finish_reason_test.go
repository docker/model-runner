package responses

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestResponseFinishReason(t *testing.T) {
	const text = `{"content":"hel"}`
	const tool = `{"tool_calls":[{"id":"call_1","type":"function","function":{"name":"lookup","arguments":"{\"q\":\"hel"}}]}`
	const validTool = `{"tool_calls":[{"id":"call_1","type":"function","function":{"name":"lookup","arguments":"{}"}}]}`
	for _, tc := range []struct {
		name, payload, reason, want string
	}{
		{"text_limit", text, "length", "incomplete"},
		{"tool_limit", tool, "length", "incomplete"},
		{"empty_limit", "{}", "length", "incomplete"},
		{"text_stop", text, "stop", "completed"},
		{"tool_stop", validTool, "tool_calls", "completed"},
	} {
		for _, stream := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/stream=%t", tc.name, stream), func(t *testing.T) {
				upstream := &mockSchedulerHTTP{
					statusCode: http.StatusOK,
					response:   fmt.Sprintf(`{"choices":[{"message":%s,"finish_reason":%q}]}`, tc.payload, tc.reason),
					streaming:  stream,
					streamChunks: []string{
						fmt.Sprintf("data: {\"choices\":[{\"delta\":%s}]}\n\n", tc.payload),
						fmt.Sprintf("data: {\"choices\":[{\"delta\":{},\"finish_reason\":%q}]}\n\n", tc.reason),
						"data: {\"choices\":[],\"usage\":{\"total_tokens\":7}}\n\n",
						"data: [DONE]\n\n",
					},
				}
				h := newTestHandler(t, upstream)
				body := fmt.Sprintf(`{"model":"test","input":"hi","stream":%t,"store":true}`, stream)
				w := httptest.NewRecorder()
				h.handleCreate(w, httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(body)))
				if w.Code != http.StatusOK {
					t.Fatalf("status %d: %s", w.Code, w.Body)
				}
				var got Response
				if !stream {
					if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
						t.Fatal(err)
					}
				} else {
					terminal, done := 0, 0
					for line := range strings.SplitSeq(w.Body.String(), "\n") {
						data, ok := strings.CutPrefix(line, "data: ")
						if !ok {
							continue
						}
						var event StreamEvent
						if err := json.Unmarshal([]byte(data), &event); err != nil {
							t.Fatal(err)
						}
						switch event.Type {
						case EventOutputItemDone:
							done++
							if event.Item == nil || event.Item.Status != tc.want {
								t.Errorf("output_item.done = %+v, want status %s", event.Item, tc.want)
							}
						case EventResponseCompleted, EventResponseIncomplete, EventResponseFailed:
							terminal++
							if event.Type != "response."+tc.want || event.Response == nil {
								t.Errorf("terminal event = %s, want response.%s", event.Type, tc.want)
							}
							if event.Response != nil {
								got = *event.Response
							}
						}
					}
					if terminal != 1 || done != len(got.Output) || got.Usage == nil || got.Usage.TotalTokens != 7 {
						t.Fatalf("terminal events = %d, done items = %d, usage = %+v", terminal, done, got.Usage)
					}
				}
				if got.Status != tc.want {
					t.Errorf("status = %s, want %s", got.Status, tc.want)
				}
				if tc.reason == "length" {
					if got.IncompleteDetails == nil || got.IncompleteDetails.Reason != "max_output_tokens" {
						t.Errorf("incomplete_details = %+v, want max_output_tokens", got.IncompleteDetails)
					}
				} else if got.IncompleteDetails != nil {
					t.Errorf("unexpected incomplete_details = %+v", got.IncompleteDetails)
				}
				if tc.payload != "{}" && (len(got.Output) != 1 || got.Output[0].Status != tc.want) {
					t.Fatalf("output = %+v, want one %s item", got.Output, tc.want)
				}
				if tc.payload == tool && got.Output[0].Arguments != `{"q":"hel` {
					t.Errorf("partial arguments changed: %q", got.Output[0].Arguments)
				}
				if tc.payload == text && got.OutputText != "hel" {
					t.Errorf("output_text = %q", got.OutputText)
				}
				if stored, ok := h.store.Get(got.ID); !ok || stored.Status != tc.want {
					t.Errorf("missing stored response with status %s", tc.want)
				}
			})
		}
	}
}

func TestStreamFinishPrecedence(t *testing.T) {
	const limited = "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"length\"}]}\n\n"
	const secondary = "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}},{\"delta\":{},\"finish_reason\":\"length\"}]}\n\n"
	const filtered = "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"content_filter\"}]}\n\n"
	const done = "data: [DONE]\n\n"
	for _, tc := range []struct {
		name   string
		chunks []string
		want   string
	}{
		{"parse error before limit", []string{"data: {bad\n\n", limited, done}, StatusFailed},
		{"filter before limit", []string{filtered, limited, done}, StatusFailed},
		{"secondary choice hits limit", []string{secondary, done}, StatusCompleted},
		{"primary choice hits limit", []string{secondary, limited, done}, StatusIncomplete},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			resp := NewResponse("resp_test", "test")
			s := NewStreamingResponseWriter(w, resp, nil)
			for _, chunk := range tc.chunks {
				if _, err := s.Write([]byte(chunk)); err != nil {
					t.Fatal(err)
				}
			}
			if resp.Status != tc.want || (resp.IncompleteDetails != nil) != (tc.want == StatusIncomplete) {
				t.Errorf("status = %s, details = %+v, want %s", resp.Status, resp.IncompleteDetails, tc.want)
			}
			var events []string
			for line := range strings.SplitSeq(w.Body.String(), "\n") {
				if name, ok := strings.CutPrefix(line, "event: "); ok {
					switch name {
					case EventResponseCompleted, EventResponseIncomplete, EventResponseFailed:
						events = append(events, name)
					}
				}
			}
			if len(events) != 1 || events[0] != "response."+tc.want {
				t.Errorf("terminal events = %v, want only response.%s", events, tc.want)
			}
		})
	}
}
