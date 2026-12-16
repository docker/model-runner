package llamacpp

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"syscall"

	"github.com/jaypipes/ghw"
)

func hasCUDA11CapableGPU(ctx context.Context, nvGPUInfoBin string) (bool, error) {
	out, err := exec.CommandContext(ctx, nvGPUInfoBin).CombinedOutput()
	return parseNVGPUInfo(string(out), err)
}

func hasSupportedAdrenoGPU() (bool, error) {
	gpus, err := ghw.GPU()
	if err != nil {
		return false, err
	}
	for _, gpu := range gpus.GraphicsCards {
		isAdrenoFamily := strings.Contains(gpu.DeviceInfo.Product.Name, "Adreno") ||
			strings.Contains(gpu.DeviceInfo.Product.Name, "Qualcomm")
		if isAdrenoFamily {
			// llama.cpp will detect / classify a limited set of Adreno GPU
			// versions, but it won't actually require a specific version, even
			// though some, e.g. the 6xx series, won't work. Since we'll have
			// the ability disable GPU support, we'll allow the model runner to
			// try optimistically.
			return true, nil
		}
	}
	return false, nil
}

func hasOpenCL() (bool, error) {
	// We compile our llama.cpp backend with Adreno-specific kernels, so for now
	// we don't support OpenCL on other GPUs.
	adrenoGPU, err := hasSupportedAdrenoGPU()
	if !adrenoGPU || err != nil {
		return false, err
	}

	// Check for an OpenCL implementation.
	opencl, err := syscall.LoadLibrary("OpenCL.dll")
	if err != nil {
		if errors.Is(err, syscall.ERROR_MOD_NOT_FOUND) {
			return false, nil
		}
		return false, fmt.Errorf("unable to load OpenCL DLL: %w", err)
	}
	syscall.FreeLibrary(opencl)
	return true, nil
}

func CanUseGPU(ctx context.Context, nvGPUInfoBin string) (bool, error) {
	switch runtime.GOARCH {
	case "amd64":
		return hasCUDA11CapableGPU(ctx, nvGPUInfoBin)
	case "arm64":
		return hasOpenCL()
	}
	return false, nil
}
