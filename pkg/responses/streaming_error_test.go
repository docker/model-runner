package responses

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStreamingUpstreamErrorStatusAndHeaders(t *testing.T) {
	tests := []struct {
		name           string
		upstreamStatus int
		wantWireStatus int
	}{
		{name: "bad_request", upstreamStatus: http.StatusBadRequest, wantWireStatus: http.StatusBadRequest},
		{name: "internal_server_error", upstreamStatus: http.StatusInternalServerError, wantWireStatus: http.StatusInternalServerError},
		{name: "bad_gateway", upstreamStatus: http.StatusBadGateway, wantWireStatus: http.StatusBadGateway},
		{name: "no_content", upstreamStatus: http.StatusNoContent, wantWireStatus: http.StatusBadGateway},
		{name: "not_modified", upstreamStatus: http.StatusNotModified, wantWireStatus: http.StatusBadGateway},
		{name: "informational_102", upstreamStatus: http.StatusProcessing, wantWireStatus: http.StatusBadGateway},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			upstream := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Content-Length", "27")
				w.WriteHeader(tc.upstreamStatus)
				_, _ = w.Write([]byte(`{"error":"upstream failed"}`))
			})

			h := NewHTTPHandler(nil, upstream, nil)
			t.Cleanup(h.Close)

			srv := httptest.NewServer(http.HandlerFunc(h.handleCreate))
			t.Cleanup(srv.Close)

			resp, err := http.Post(srv.URL+"/v1/responses", "application/json", strings.NewReader(`{"model":"test","input":"hi","stream":true}`))
			if err != nil {
				t.Fatalf("POST /v1/responses: %v", err)
			}
			defer resp.Body.Close()

			if resp.StatusCode != tc.wantWireStatus {
				t.Errorf("status = %d, want %d", resp.StatusCode, tc.wantWireStatus)
			}
			if got := resp.Header.Get("Content-Type"); got != "text/event-stream" {
				t.Errorf("Content-Type = %q, want %q", got, "text/event-stream")
			}
			if got := resp.Header.Get("Cache-Control"); got != "no-cache" {
				t.Errorf("Cache-Control = %q, want %q", got, "no-cache")
			}
			if got := resp.Header.Get("Content-Length"); got != "" {
				t.Errorf("Content-Length = %q, want empty", got)
			}

			rawBody, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Fatalf("read body: %v", err)
			}
			body := string(rawBody)
			wantMsg := fmt.Sprintf("Upstream service returned status code: %d", tc.upstreamStatus)

			if !strings.Contains(body, "event: error\n") {
				t.Errorf("body missing error event: %q", body)
			}
			if !strings.Contains(body, wantMsg) {
				t.Errorf("body missing upstream status message %q: %q", wantMsg, body)
			}
			if !strings.Contains(body, "event: response.failed\n") {
				t.Errorf("body missing response.failed event: %q", body)
			}

			// Verify response.failed carries response.error populated with the upstream error detail.
			var failedEvent *StreamEvent
			for _, block := range strings.Split(body, "\n\n") {
				if !strings.Contains(block, "event: response.failed\n") {
					continue
				}
				for _, line := range strings.Split(block, "\n") {
					if data, ok := strings.CutPrefix(line, "data: "); ok {
						var ev StreamEvent
						if err := json.Unmarshal([]byte(data), &ev); err != nil {
							t.Fatalf("unmarshal response.failed: %v", err)
						}
						failedEvent = &ev
					}
				}
			}
			if failedEvent == nil || failedEvent.Response == nil {
				t.Fatalf("missing response.failed payload in body: %q", body)
			}
			if failedEvent.Response.Error == nil {
				t.Fatalf("response.failed response.error is nil, want %q", wantMsg)
			}
			if failedEvent.Response.Error.Code != "upstream_error" || failedEvent.Response.Error.Message != wantMsg {
				t.Errorf("response.failed error = %+v, want code=upstream_error message=%q", failedEvent.Response.Error, wantMsg)
			}
		})
	}
}
