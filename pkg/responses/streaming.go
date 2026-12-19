package responses

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// StreamingResponseWriter transforms chat completion SSE events to Responses API SSE events.
type StreamingResponseWriter struct {
	w               http.ResponseWriter
	flusher         http.Flusher
	response        *Response
	store           *Store
	sequenceNumber  int
	headersSent     bool
	buffer          strings.Builder
	terminalEmitted bool

	// State for building the response
	currentItemID      string
	currentContentIdx  int
	accumulatedContent strings.Builder
	toolCalls          []OutputItem
	// toolCallPos maps a streaming tool call index to its position in toolCalls.
	toolCallPos map[int]int

	// Output indices are assigned when an item is added, in arrival order, and
	// stay fixed for all of that item's events and its place in the output.
	nextOutputIndex       int
	messageOutputIndex    int
	toolCallOutputIndices []int
}

// NewStreamingResponseWriter creates a new streaming response writer.
func NewStreamingResponseWriter(w http.ResponseWriter, resp *Response, store *Store) *StreamingResponseWriter {
	flusher, _ := w.(http.Flusher)
	return &StreamingResponseWriter{
		w:        w,
		flusher:  flusher,
		response: resp,
		store:    store,
	}
}

// Header returns the header map.
func (s *StreamingResponseWriter) Header() http.Header {
	return s.w.Header()
}

// setSSEHeaders replaces any upstream headers with those needed for an SSE body.
func (s *StreamingResponseWriter) setSSEHeaders() {
	h := s.w.Header()
	h.Del("Content-Length")
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
}

// WriteHeader writes the HTTP status code.
func (s *StreamingResponseWriter) WriteHeader(statusCode int) {
	if s.headersSent {
		return
	}
	s.headersSent = true

	wireStatus := statusCode
	if (statusCode >= 100 && statusCode < 200) || statusCode == http.StatusNoContent || statusCode == http.StatusNotModified {
		wireStatus = http.StatusBadGateway
	}

	s.setSSEHeaders()
	s.w.WriteHeader(wireStatus)

	if statusCode != http.StatusOK {
		errDetail := &ErrorDetail{
			Code:    "upstream_error",
			Message: fmt.Sprintf("Upstream service returned status code: %d", statusCode),
		}
		s.response.Status = StatusFailed
		s.response.Error = errDetail
		s.sendEvent(EventError, &StreamEvent{
			Type:           EventError,
			SequenceNumber: s.nextSeq(),
			Error:          errDetail,
		})

		s.sendTerminal(EventResponseFailed)
		return
	}

	// Send response.created event
	s.sendEvent(EventResponseCreated, &StreamEvent{
		Type:           EventResponseCreated,
		SequenceNumber: s.nextSeq(),
		Response:       s.response,
	})

	// Send response.in_progress event
	s.response.Status = StatusInProgress
	s.sendEvent(EventResponseInProgress, &StreamEvent{
		Type:           EventResponseInProgress,
		SequenceNumber: s.nextSeq(),
		Response:       s.response,
	})
}

// Write processes incoming chat completion SSE data.
func (s *StreamingResponseWriter) Write(data []byte) (int, error) {
	if !s.headersSent {
		s.WriteHeader(http.StatusOK)
	}

	// Buffer the data
	s.buffer.Write(data)

	// Process complete lines
	bufferStr := s.buffer.String()
	lines := strings.Split(bufferStr, "\n")

	// Keep incomplete line in buffer
	if !strings.HasSuffix(bufferStr, "\n") && len(lines) > 0 {
		s.buffer.Reset()
		s.buffer.WriteString(lines[len(lines)-1])
		lines = lines[:len(lines)-1]
	} else {
		s.buffer.Reset()
	}

	for _, line := range lines {
		if s.terminalEmitted {
			break
		}
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "data: ") {
			continue
		}

		dataStr := strings.TrimPrefix(line, "data: ")

		// Detect and propagate upstream metadata-only final chunks (e.g. usage, finish_reason)
		// before we consider the stream finalized. This ensures that Response.Usage and
		// Response.Status.FinishReason are preserved even when the final chunk has no text.
		if dataStr != "" && dataStr != "[DONE]" {
			var metaEnvelope struct {
				Usage *struct {
					PromptTokens            int                  `json:"prompt_tokens"`
					CompletionTokens        int                  `json:"completion_tokens"`
					InputTokens             int                  `json:"input_tokens"`
					OutputTokens            int                  `json:"output_tokens"`
					TotalTokens             int                  `json:"total_tokens"`
					OutputTokensDetails     *OutputTokensDetails `json:"output_tokens_details,omitempty"`
					CompletionTokensDetails *OutputTokensDetails `json:"completion_tokens_details,omitempty"`
				} `json:"usage,omitempty"`
				Choices []struct {
					FinishReason string          `json:"finish_reason,omitempty"`
					Delta        json.RawMessage `json:"delta,omitempty"`
				} `json:"choices,omitempty"`
			}

			if err := json.Unmarshal([]byte(dataStr), &metaEnvelope); err != nil {
				s.failParse(fmt.Sprintf("Failed to parse SSE metadata chunk: %v", err))
				return len(data), nil
			}

			// If upstream sent usage only in the final chunk, capture it once.
			if metaEnvelope.Usage != nil && s.response != nil && s.response.Usage == nil {
				inputTokens := metaEnvelope.Usage.PromptTokens
				if inputTokens == 0 {
					inputTokens = metaEnvelope.Usage.InputTokens
				}
				outputTokens := metaEnvelope.Usage.CompletionTokens
				if outputTokens == 0 {
					outputTokens = metaEnvelope.Usage.OutputTokens
				}
				totalTokens := metaEnvelope.Usage.TotalTokens
				if totalTokens == 0 && (inputTokens > 0 || outputTokens > 0) {
					totalTokens = inputTokens + outputTokens
				}
				outputDetails := metaEnvelope.Usage.OutputTokensDetails
				if outputDetails == nil {
					outputDetails = metaEnvelope.Usage.CompletionTokensDetails
				}
				s.response.Usage = &Usage{
					InputTokens:         inputTokens,
					OutputTokens:        outputTokens,
					TotalTokens:         totalTokens,
					OutputTokensDetails: outputDetails,
				}
			}

			// Match processChunk's choice and preserve an earlier failure.
			if s.response != nil && s.response.Status != StatusFailed && len(metaEnvelope.Choices) > 0 {
				reason := metaEnvelope.Choices[0].FinishReason
				if reason != "" {
					s.response.FinishReason = reason
					switch reason {
					case "stop", "tool_calls":
						s.response.Status = StatusCompleted
					case "length":
						s.response.markTruncated()
					case "content_filter":
						s.response.Status = StatusFailed
						if s.response.Error == nil {
							s.response.Error = &ErrorDetail{
								Code:    "content_filter",
								Message: "Content filtered",
							}
						}
					}
				}
			}
		}

		if dataStr == "[DONE]" {
			s.finalize()
			continue
		}

		s.processChunk(dataStr)
	}

	return len(data), nil
}

// A parse error ends the stream before [DONE] or EOF can collect prior deltas.
func (s *StreamingResponseWriter) failParse(message string) {
	s.appendOutput(StatusIncomplete)
	s.response.Status = StatusFailed
	s.sendEvent(EventError, &StreamEvent{
		Type:           EventError,
		SequenceNumber: s.nextSeq(),
		Error:          &ErrorDetail{Code: "parse_error", Message: message},
	})
	s.sendTerminal(EventResponseFailed)
}

// processChunk processes a single SSE chunk from chat completions.
func (s *StreamingResponseWriter) processChunk(dataStr string) {
	var chunk ChatStreamChunk
	if err := json.Unmarshal([]byte(dataStr), &chunk); err != nil {
		s.failParse(fmt.Sprintf("Failed to parse SSE chunk: %v", err))
		return
	}

	if len(chunk.Choices) == 0 {
		return
	}

	delta := chunk.Choices[0].Delta

	// Handle tool calls
	if len(delta.ToolCalls) > 0 {
		s.handleToolCallDelta(delta.ToolCalls)
		return
	}

	// Handle content delta
	if delta.Content != "" {
		s.handleContentDelta(delta.Content)
	}
}

// handleContentDelta handles a content delta from the chat completion stream.
func (s *StreamingResponseWriter) handleContentDelta(content string) {
	// Initialize message item if needed
	if s.currentItemID == "" {
		s.currentItemID = GenerateMessageID()
		s.currentContentIdx = 0
		s.messageOutputIndex = s.allocOutputIndex()

		// Send output_item.added
		item := &OutputItem{
			ID:   s.currentItemID,
			Type: ItemTypeMessage,
			Role: "assistant",
			Content: []ContentPart{{
				Type:        ContentTypeOutputText,
				Text:        "",
				Annotations: []Annotation{},
			}},
			Status: StatusInProgress,
		}
		s.sendEvent(EventOutputItemAdded, &StreamEvent{
			Type:           EventOutputItemAdded,
			SequenceNumber: s.nextSeq(),
			Item:           item,
			OutputIndex:    s.messageOutputIndex,
		})

		// Send content_part.added
		s.sendEvent(EventContentPartAdded, &StreamEvent{
			Type:           EventContentPartAdded,
			SequenceNumber: s.nextSeq(),
			ItemID:         s.currentItemID,
			OutputIndex:    s.messageOutputIndex,
			ContentIndex:   0,
			Part: &ContentPart{
				Type:        ContentTypeOutputText,
				Text:        "",
				Annotations: []Annotation{},
			},
		})
	}

	// Accumulate content
	s.accumulatedContent.WriteString(content)

	// Send output_text.delta
	s.sendEvent(EventOutputTextDelta, &StreamEvent{
		Type:           EventOutputTextDelta,
		SequenceNumber: s.nextSeq(),
		ItemID:         s.currentItemID,
		OutputIndex:    s.messageOutputIndex,
		ContentIndex:   0,
		Delta:          content,
	})
}

// handleToolCallDelta handles tool call deltas from the chat completion stream.
func (s *StreamingResponseWriter) handleToolCallDelta(toolCalls []ChatToolCall) {
	for _, tc := range toolCalls {
		// Find or create the tool call item. Argument deltas after the first
		// one carry only the index (no ID), so match on the index first and
		// fall back to the ID.
		pos := -1
		if tc.Index != nil {
			if p, ok := s.toolCallPos[*tc.Index]; ok {
				pos = p
				// Some servers reuse one index for several calls and tell them
				// apart by ID, so an ID that differs starts a different call.
				if tc.ID != "" && s.toolCalls[p].CallID != tc.ID {
					pos = -1
				}
			}
		}
		if pos < 0 && tc.ID != "" {
			for i := range s.toolCalls {
				if s.toolCalls[i].CallID == tc.ID {
					pos = i
					break
				}
			}
		}

		var item *OutputItem
		if pos >= 0 {
			item = &s.toolCalls[pos]
			if item.Name == "" {
				item.Name = tc.Function.Name
			}
			s.rememberToolCallIndex(tc.Index, pos)
		} else {
			// New tool call
			callID := tc.ID
			if callID == "" {
				callID = GenerateCallID()
			}
			newItem := OutputItem{
				ID:        GenerateItemID(),
				Type:      ItemTypeFunctionCall,
				CallID:    callID,
				Name:      tc.Function.Name,
				Arguments: "",
				Status:    StatusInProgress,
			}
			s.toolCalls = append(s.toolCalls, newItem)
			s.toolCallOutputIndices = append(s.toolCallOutputIndices, s.allocOutputIndex())
			pos = len(s.toolCalls) - 1
			item = &s.toolCalls[pos]
			s.rememberToolCallIndex(tc.Index, pos)

			// Send output_item.added for function call
			s.sendEvent(EventOutputItemAdded, &StreamEvent{
				Type:           EventOutputItemAdded,
				SequenceNumber: s.nextSeq(),
				Item:           item,
				OutputIndex:    s.toolCallOutputIndex(pos),
			})
		}

		// Accumulate arguments
		if tc.Function.Arguments != "" {
			item.Arguments += tc.Function.Arguments

			// Send function_call_arguments.delta
			s.sendEvent(EventFunctionCallArgsDelta, &StreamEvent{
				Type:           EventFunctionCallArgsDelta,
				SequenceNumber: s.nextSeq(),
				ItemID:         item.ID,
				OutputIndex:    s.toolCallOutputIndex(pos),
				Delta:          tc.Function.Arguments,
			})
		}
	}
}

// allocOutputIndex returns the output index for a newly added item.
func (s *StreamingResponseWriter) allocOutputIndex() int {
	i := s.nextOutputIndex
	s.nextOutputIndex++
	return i
}

// toolCallOutputIndex returns the output index assigned to toolCalls[pos].
func (s *StreamingResponseWriter) toolCallOutputIndex(pos int) int {
	return s.toolCallOutputIndices[pos]
}

// rememberToolCallIndex records which item a streaming tool call index refers to.
func (s *StreamingResponseWriter) rememberToolCallIndex(index *int, pos int) {
	if index == nil {
		return
	}
	if s.toolCallPos == nil {
		s.toolCallPos = make(map[int]int)
	}
	s.toolCallPos[*index] = pos
}

// appendOutput snapshots the accumulated deltas in their original output order.
// Only normal finalization sends the per-item done events.
func (s *StreamingResponseWriter) appendOutput(status string) []OutputItem {
	output := make([]OutputItem, s.nextOutputIndex)
	if s.currentItemID != "" {
		s.response.OutputText = s.accumulatedContent.String()
		output[s.messageOutputIndex] = OutputItem{
			ID:   s.currentItemID,
			Type: ItemTypeMessage,
			Role: "assistant",
			Content: []ContentPart{{
				Type:        ContentTypeOutputText,
				Text:        s.response.OutputText,
				Annotations: []Annotation{},
			}},
			Status: status,
		}
	}
	for i, call := range s.toolCalls {
		call.Status = status
		output[s.toolCallOutputIndex(i)] = call
	}
	s.response.Output = append(s.response.Output, output...)
	return output
}

// finalize completes the streaming response.
func (s *StreamingResponseWriter) finalize() {
	itemStatus, terminalEvent := StatusCompleted, EventResponseCompleted
	if s.response.Status == StatusIncomplete {
		itemStatus, terminalEvent = StatusIncomplete, EventResponseIncomplete
	}

	output := s.appendOutput(itemStatus)
	if s.currentItemID != "" {
		message := &output[s.messageOutputIndex]
		s.sendEvent(EventOutputTextDone, &StreamEvent{
			Type:           EventOutputTextDone,
			SequenceNumber: s.nextSeq(),
			ItemID:         s.currentItemID,
			OutputIndex:    s.messageOutputIndex,
			ContentIndex:   0,
			Part:           &message.Content[0],
		})
		s.sendEvent(EventContentPartDone, &StreamEvent{
			Type:           EventContentPartDone,
			SequenceNumber: s.nextSeq(),
			ItemID:         s.currentItemID,
			OutputIndex:    s.messageOutputIndex,
			ContentIndex:   0,
			Part:           &message.Content[0],
		})
		s.sendEvent(EventOutputItemDone, &StreamEvent{
			Type:           EventOutputItemDone,
			SequenceNumber: s.nextSeq(),
			OutputIndex:    s.messageOutputIndex,
			Item:           message,
		})
	}
	for i := range s.toolCalls {
		idx := s.toolCallOutputIndex(i)
		call := &output[idx]
		s.sendEvent(EventFunctionCallArgsDone, &StreamEvent{
			Type:           EventFunctionCallArgsDone,
			SequenceNumber: s.nextSeq(),
			ItemID:         call.ID,
			OutputIndex:    idx,
			Delta:          call.Arguments,
		})
		s.sendEvent(EventOutputItemDone, &StreamEvent{
			Type:           EventOutputItemDone,
			SequenceNumber: s.nextSeq(),
			OutputIndex:    idx,
			Item:           call,
		})
	}

	if s.response.Status == StatusFailed {
		terminalEvent = EventResponseFailed
	} else {
		s.response.Status = itemStatus
	}
	s.sendTerminal(terminalEvent)
}

// finishOnEOF runs after the upstream handler returns. A finish reason can
// precede a final usage chunk even when the stream has no [DONE] marker.
func (s *StreamingResponseWriter) finishOnEOF() {
	if s.terminalEmitted {
		return
	}
	if s.response.FinishReason != "" {
		s.finalize()
		return
	}
	if !s.headersSent {
		// The handler returned without writing any response at all.
		s.headersSent = true
		s.setSSEHeaders()
		s.w.WriteHeader(http.StatusBadGateway)
	}

	s.appendOutput(StatusIncomplete)
	s.response.Status = StatusFailed
	s.response.Error = &ErrorDetail{
		Code:    "server_error",
		Message: "Upstream stream ended without a finish reason or [DONE]",
	}
	s.sendTerminal(EventResponseFailed)
}

func (s *StreamingResponseWriter) sendTerminal(eventType string) {
	s.terminalEmitted = true
	// A client can fetch this response as soon as the terminal event is flushed.
	if s.store != nil {
		s.store.Save(s.response)
	}
	s.sendEvent(eventType, &StreamEvent{
		Type:           eventType,
		SequenceNumber: s.nextSeq(),
		Response:       s.response,
	})
}

// sendEvent sends an SSE event.
func (s *StreamingResponseWriter) sendEvent(eventType string, event *StreamEvent) {
	data, err := json.Marshal(event)
	if err != nil {
		return
	}

	fmt.Fprintf(s.w, "event: %s\n", eventType)
	fmt.Fprintf(s.w, "data: %s\n\n", data)

	if s.flusher != nil {
		s.flusher.Flush()
	}
}

// nextSeq returns the next sequence number.
func (s *StreamingResponseWriter) nextSeq() int {
	s.sequenceNumber++
	return s.sequenceNumber
}

// NonStreamingResponseCapture captures a non-streaming response.
type NonStreamingResponseCapture struct {
	StatusCode int
	Headers    http.Header
	Body       strings.Builder
}

// NewNonStreamingResponseCapture creates a new response capture.
func NewNonStreamingResponseCapture() *NonStreamingResponseCapture {
	return &NonStreamingResponseCapture{
		StatusCode: http.StatusOK,
		Headers:    make(http.Header),
	}
}

// Header returns the header map.
func (c *NonStreamingResponseCapture) Header() http.Header {
	return c.Headers
}

// Write writes data to the body.
func (c *NonStreamingResponseCapture) Write(data []byte) (int, error) {
	return c.Body.Write(data)
}

// WriteHeader sets the status code.
func (c *NonStreamingResponseCapture) WriteHeader(statusCode int) {
	c.StatusCode = statusCode
}
