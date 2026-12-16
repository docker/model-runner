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
			v, err := strconv.ParseUint(version, 10, 32)
			if len(version) != 5 || err != nil {
				return false, fmt.Errorf("unexpected NVIDIA driver version format: %s", version)
			}
			return v >= 45239, nil
		}
	}
	return false, nil
}
