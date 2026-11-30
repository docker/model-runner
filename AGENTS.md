# Agents

## Before committing

Run all CI validations locally before committing changes:

```
make validate-all
```

This runs the same checks as CI:

1. **go mod tidy** — ensures `go.mod`/`go.sum` are clean
2. **Lint** — runs `golangci-lint` (see [`.golangci.yml`](./.golangci.yml) for configuration)
3. **Tests** — runs all unit tests with race detection (`go test -race ./...`)
4. **ShellCheck** — validates all shell scripts

If any step fails, fix the issue and re-run before committing.

### Prerequisites

- **Go 1.25.6+**
- **golangci-lint v2.7.2+** — [Install instructions](https://golangci-lint.run/welcome/install/)
- **ShellCheck** — `brew install shellcheck` (macOS) or `apt-get install shellcheck` (Linux)

## Testing

When adding a new Go package that contains tests, include a
`testmain_test.go` file in the package directory to enable automatic
goroutine leak detection via `go.uber.org/goleak`. Match the `package`
declaration to the existing test files in that directory (use the external
`package foo_test` form if that is what the other test files use).

```go
package <pkg> // or <pkg>_test — match the existing test files

import (
	"testing"

	"go.uber.org/goleak"
)

// TestMain runs goleak after the test suite to detect goroutine leaks.
func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}
```

If the package already has a `TestMain` that does non-trivial setup (e.g.
starting a server), integrate goleak manually using the
setup → `m.Run()` → teardown → `goleak.Find` → `os.Exit` pattern instead
of calling `goleak.VerifyTestMain`.

## Project documentation

- [README.md](./README.md) — llmman installation and usage, the engines it runs, and building this repository with the Makefile
- [METRICS.md](./METRICS.md) — Prometheus metrics endpoint documentation
- [CLI README](./cmd/cli/README.md) — llmman command line, and development notes for the Go CLI sources
- [Kubernetes guide](./charts/docker-model-runner/README.md) — llmman on Kubernetes (CSI driver, examples, Helm values)
- [llmman documentation](https://github.com/llmmanorg/llmman/tree/main/docs) — commands, API, backends, configuration, providers and Kubernetes reference
- [Model Specification](https://github.com/docker/model-spec/blob/main/spec.md) — model packaging specification
