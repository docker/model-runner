package commands

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

type nimRoundTripFunc func(*http.Request) (*http.Response, error)

func (f nimRoundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestChatWithNIMDecodesStreamedContent(t *testing.T) {
	stream := `data: {"choices":[{"delta":{"role":"assistant"}}]}

data: {"choices":[{"delta":{"content":"say \"hi\""}}]}

data: {"choices":[{"delta":{"content":" if a \u003c b\n"}}]}

data: {"choices":[{"delta":{"content":"C:\\new"}}]}

data: [DONE]
`
	// chatWithNIM uses a fixed localhost port, so fake the transport instead.
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	http.DefaultTransport = nimRoundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(stream)),
		}, nil
	})

	var out bytes.Buffer
	cmd := &cobra.Command{}
	cmd.SetOut(&out)

	if err := chatWithNIM(cmd, "nvcr.io/nim/meta/llama:latest", "hello"); err != nil {
		t.Fatalf("chatWithNIM() error = %v", err)
	}

	want := "say \"hi\" if a < b\nC:\\new"
	if got := out.String(); got != want {
		t.Errorf("chatWithNIM() output = %q, want %q", got, want)
	}
}

func TestIsNIMImage(t *testing.T) {
	tests := []struct {
		name     string
		model    string
		expected bool
	}{
		{
			name:     "NIM image with full path",
			model:    "nvcr.io/nim/google/gemma-3-1b-it:latest",
			expected: true,
		},
		{
			name:     "NIM image without tag",
			model:    "nvcr.io/nim/meta/llama-3.1-8b-instruct",
			expected: true,
		},
		{
			name:     "Regular Docker Hub image",
			model:    "docker.io/library/ubuntu:latest",
			expected: false,
		},
		{
			name:     "Regular image without registry",
			model:    "ubuntu:latest",
			expected: false,
		},
		{
			name:     "HuggingFace model",
			model:    "hf.co/TheBloke/Llama-2-7B-Chat-GGUF",
			expected: false,
		},
		{
			name:     "Local model path",
			model:    "./models/llama-2-7b.gguf",
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := isNIMImage(tt.model)
			if result != tt.expected {
				t.Errorf("isNIMImage(%q) = %v, want %v", tt.model, result, tt.expected)
			}
		})
	}
}

func TestNIMContainerName(t *testing.T) {
	tests := []struct {
		name     string
		model    string
		expected string
	}{
		{
			name:     "NIM image with tag",
			model:    "nvcr.io/nim/google/gemma-3-1b-it:latest",
			expected: "docker-model-nim-google-gemma-3-1b-it",
		},
		{
			name:     "NIM image without tag",
			model:    "nvcr.io/nim/meta/llama-3.1-8b-instruct",
			expected: "docker-model-nim-meta-llama-3.1-8b-instruct",
		},
		{
			name:     "NIM image with version tag",
			model:    "nvcr.io/nim/nvidia/nemo:24.01",
			expected: "docker-model-nim-nvidia-nemo",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := nimContainerName(tt.model)
			if result != tt.expected {
				t.Errorf("nimContainerName(%q) = %q, want %q", tt.model, result, tt.expected)
			}
		})
	}
}
