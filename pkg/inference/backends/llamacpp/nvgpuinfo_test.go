package llamacpp

import (
	"errors"
	"io/fs"
	"os/exec"
	"strings"
	"testing"
)

func TestParseNVGPUInfo(t *testing.T) {
	exitErr := errors.New("exit status 0xffffffff")

	tests := []struct {
		name    string
		out     string
		runErr  error
		want    bool
		wantErr bool
	}{
		{
			name: "driver version 61060",
			out:  "driver version: 61060\nbuild branch string: r610_00\n",
			want: true,
		},
		{
			name: "full helper output",
			out: "driver version: 56094\nbuild branch string: r560_92\n" +
				"GPU[0]: full name: NVIDIA GeForce RTX 4090\n" +
				"GPU[0]: pci ids: device_id: 0x2684; subsystem_id: 0x0000; revision_id: 0x00; ext_device_id: 0x10de\n" +
				"GPU[0]: dedicated memory: 25757220864\n",
			want: true,
		},
		{name: "minimum supported version", out: "driver version: 45239\n", want: true},
		{name: "newer major", out: "driver version: 45300\n", want: true},
		{name: "just below minimum", out: "driver version: 45238\n", want: false},
		{name: "old driver", out: "driver version: 39000\n", want: false},
		{name: "surrounding whitespace", out: "driver version:  61060  \n", want: true},
		{name: "version too short", out: "driver version: 4523\n", wantErr: true},
		{name: "version too long", out: "driver version: 100000\n", wantErr: true},
		{name: "non-numeric major", out: "driver version: 4a239\n", wantErr: true},
		{name: "non-numeric minor", out: "driver version: 452x9\n", wantErr: true},
		{name: "no version line", out: "no version here\n", want: false},
		{
			name:   "NVAPI not initialised",
			out:    "Failed to initialise NVAPI: NVIDIA Device not found\n",
			runErr: exitErr,
			want:   false,
		},
		{
			name:    "other helper failure",
			out:     "Failed to retrieve driver info: Not supported\n",
			runErr:  exitErr,
			wantErr: true,
		},
		{name: "helper failure without output", runErr: exitErr, wantErr: true},
		{
			name:   "helper file not found",
			runErr: &fs.PathError{Op: "fork/exec", Path: "nv-gpu-info.exe", Err: fs.ErrNotExist},
			want:   false,
		},
		{
			name:   "helper not found in PATH",
			runErr: &exec.Error{Name: "nv-gpu-info.exe", Err: exec.ErrNotFound},
			want:   false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseNVGPUInfo(tt.out, tt.runErr)
			if (err != nil) != tt.wantErr {
				t.Fatalf("parseNVGPUInfo() error = %v, wantErr %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("parseNVGPUInfo() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestParseNVGPUInfoRunErrorKeepsOutput(t *testing.T) {
	runErr := errors.New("exit status 0xffffffff")
	_, err := parseNVGPUInfo("Failed to retrieve driver info: Not supported\n", runErr)
	if !errors.Is(err, runErr) {
		t.Errorf("error %v does not wrap the run error", err)
	}
	if want := "Failed to retrieve driver info: Not supported"; err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("error %v does not include helper output %q", err, want)
	}
}
