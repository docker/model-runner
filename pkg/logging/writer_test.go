package logging

import (
	"bytes"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestNewWriterLongLine(t *testing.T) {
	var out bytes.Buffer
	w := NewWriter(slog.New(slog.NewTextHandler(&out, nil)))

	medium := strings.Repeat("b", 10*1024)

	done := make(chan error, 1)
	go func() {
		_, err := io.WriteString(w, strings.Repeat("a", 70*1024)+"\n"+medium+"\nnext line\n")
		done <- err
	}()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Write: %v", err)
		}
	case <-time.After(5 * time.Second):
		// Closing unblocks the pending Write so the goroutines can exit.
		_ = w.Close()
		t.Fatal("Write blocked on a line longer than 64 KiB")
	}
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	logged := out.String()
	if got := strings.Count(logged, "a"); got < 70*1024 {
		t.Errorf("long line truncated: got %d of %d bytes", got, 70*1024)
	}
	if !strings.Contains(logged, "msg="+medium+"\n") {
		t.Error("line under 64 KiB was split into several records")
	}
	if !strings.Contains(logged, `msg="next line"`) {
		t.Error("line following the long one was not logged")
	}
}
