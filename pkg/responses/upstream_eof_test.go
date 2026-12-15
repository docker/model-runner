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
	const done = "data: [DONE]\n\n"
	for _, tc := range []struct {
		name          string
		chunks        []string
		store, cancel bool
		want, code    string
	}{
		{"text", []string{text}, true, false, StatusFailed, "server_error"},
		{"tool", []string{tool}, true, false, StatusFailed, "server_error"},
		{"empty", nil, true, false, StatusFailed, "server_error"},
		{"no_store", []string{text}, false, false, StatusFailed, "server_error"},
		{"done", []string{text, done}, true, false, StatusCompleted, ""},
		{"malformed", []string{"data: {oops\n\n"}, true, false, StatusFailed, ""},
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
				case EventResponseCompleted, EventResponseIncomplete, EventResponseFailed:
					terminals++
					if event.Type != "response."+tc.want || event.Response == nil || event.Response.Status != tc.want {
						t.Fatalf("unexpected terminal event: %+v", event)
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
			}
		})
	}
}
