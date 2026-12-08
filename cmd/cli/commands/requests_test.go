package commands

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/docker/model-runner/cmd/cli/desktop"
	mockdesktop "github.com/docker/model-runner/cmd/cli/mocks"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func TestRequestsFollow(t *testing.T) {
	// A recorded request and response is sent as a single data line, which
	// can be far larger than bufio.Scanner's 64 KiB token limit.
	large := `[{"model":"m","records":"` + strings.Repeat("a", 2*1024*1024) + `"}]`
	readErr := errors.New("connection reset")

	tests := []struct {
		name    string
		body    io.Reader
		want    string
		wantErr error
	}{
		{
			name: "large event",
			body: strings.NewReader("event: new_request\ndata: " + large + "\n\n"),
			want: large + "\nStream closed by server.\n",
		},
		{
			name: "read error",
			body: io.MultiReader(
				strings.NewReader("event: new_request\ndata: [1]\n\n"),
				iotest.ErrReader(readErr),
			),
			want:    "[1]\n",
			wantErr: readErr,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			client := mockdesktop.NewMockDockerHttpClient(ctrl)
			client.EXPECT().Do(gomock.Any()).Return(&http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(test.body),
			}, nil)

			originalClient := desktopClient
			desktopClient = desktop.New(desktop.NewContextForMock(client))
			defer func() { desktopClient = originalClient }()

			var out bytes.Buffer
			cmd := newRequestsCmd()
			cmd.SetOut(&out)
			cmd.SetErr(io.Discard)
			cmd.SetArgs([]string{"--follow"})

			err := cmd.Execute()
			require.ErrorIs(t, err, test.wantErr)
			require.Contains(t, out.String(), test.want)
		})
	}
}
