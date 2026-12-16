package llamacpp

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os/exec"
	"strconv"
	"strings"
)

// parseNVGPUInfo interprets the output and run error of
// com.docker.nv-gpu-info.exe and reports whether the NVIDIA driver supports
// CUDA 11.
func parseNVGPUInfo(out string, runErr error) (bool, error) {
	// The helper exits with -1 when NVAPI can't be initialised, which happens
	// when there is no NVIDIA driver or GPU, so check the output first.
	if strings.Contains(out, "Failed to initialise NVAPI") {
		return false, nil
	}
	// The helper is missing on a fresh standalone install, where this check
	// runs before the llama.cpp bundle is downloaded.
	if errors.Is(runErr, exec.ErrNotFound) || errors.Is(runErr, fs.ErrNotExist) {
		return false, nil
	}
	if runErr != nil {
		return false, fmt.Errorf("nv-gpu-info failed: %w: %s", runErr, strings.TrimSpace(out))
	}
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		version, found := strings.CutPrefix(sc.Text(), "driver version:")
		if found {
			version = strings.TrimSpace(version)
			if len(version) != 5 {
				return false, fmt.Errorf("unexpected NVIDIA driver version format: %s", version)
			}
			major, err := strconv.Atoi(version[:3])
			if err != nil {
				return false, fmt.Errorf("unexpected NVIDIA driver version format: %s", version)
			}
			minor, err := strconv.Atoi(version[3:5])
			if err != nil {
				return false, fmt.Errorf("unexpected NVIDIA driver version format: %s", version)
			}
			return major > 452 || (major == 452 && minor >= 39), nil
		}
	}
	return false, nil
}
