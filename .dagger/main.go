// A Dagger module that runs the cleanup-git-branch CI checks in containers.
//
// Each function runs one check in a hermetic Go container with the module
// cache and build cache mounted, so repeated runs are fast and results are
// reproducible regardless of the host machine.
package main

import (
	"context"
	"fmt"
	"strings"

	"dagger/ci/internal/dagger"
)

type Ci struct {
	// Source is the repository source directory.
	Source *dagger.Directory
}

// base returns a Go container with the source mounted and the Go module and
// build caches attached so repeated runs reuse downloaded modules and
// compiled artifacts.
func (m *Ci) base() *dagger.Container {
	return dag.Container().
		From("golang:1.26.1").
		WithMountedDirectory("/src", m.Source).
		WithMountedCache("/go/pkg/mod", dag.CacheVolume("go-mod")).
		WithMountedCache("/root/.cache/go-build", dag.CacheVolume("go-build")).
		WithWorkdir("/src")
}

// Lint runs go vet over the whole module.
func (m *Ci) Lint(ctx context.Context) (string, error) {
	return m.base().WithExec([]string{"bash", "-c", "go vet ./..."}).Stdout(ctx)
}

// Test verifies the module and runs the full test suite with the race detector.
func (m *Ci) Test(ctx context.Context) (string, error) {
	return m.base().
		WithExec([]string{"bash", "-c", "go mod verify"}).
		WithExec([]string{"bash", "-c", "go test -race ./..."}).
		Stdout(ctx)
}

// Build verifies the entrypoint exists and compiles the CLI binary.
func (m *Ci) Build(ctx context.Context) (string, error) {
	return m.base().
		WithExec([]string{"bash", "-c", "test -f cmd/cleanup-git-branch/main.go"}).
		WithExec([]string{"bash", "-c", "go build -o /out/cleanup-git-branch ./cmd/cleanup-git-branch"}).
		Stdout(ctx)
}

// Smoke runs the end-to-end smoke tests under scripts/smoke.
func (m *Ci) Smoke(ctx context.Context) (string, error) {
	return m.base().
		WithExec([]string{"bash", "-c", "set -e; for script in scripts/smoke/*.sh; do echo \"Running $script...\"; bash \"$script\"; done"}).
		Stdout(ctx)
}

// Mutate runs gremlins mutation testing with a 100% kill threshold.
func (m *Ci) Mutate(ctx context.Context) (string, error) {
	return m.base().
		WithExec([]string{"bash", "-c", `set -e; for pkg in ./internal/config ./internal/cleaner; do go run github.com/go-gremlins/gremlins/cmd/gremlins@v0.6.0 unleash "$pkg" --timeout-coefficient 20 --workers 1 --test-cpu 1 --threshold-efficacy 100; done`}).
		Stdout(ctx)
}

// Vuln scans the module for known vulnerabilities.
func (m *Ci) Vuln(ctx context.Context) (string, error) {
	return m.base().
		WithExec([]string{"bash", "-c", "go run golang.org/x/vuln/cmd/govulncheck@latest ./..."}).
		Stdout(ctx)
}

// All runs every check in sequence and fails if any of them fails.
func (m *Ci) All(ctx context.Context) (string, error) {
	steps := []string{
		"go vet ./...",
		"go mod verify",
		"go test -race ./...",
		"test -f cmd/cleanup-git-branch/main.go",
		"go build -o /out/cleanup-git-branch ./cmd/cleanup-git-branch",
		"set -e; for script in scripts/smoke/*.sh; do echo \"Running $script...\"; bash \"$script\"; done",
		`set -e; for pkg in ./internal/config ./internal/cleaner; do go run github.com/go-gremlins/gremlins/cmd/gremlins@v0.6.0 unleash "$pkg" --timeout-coefficient 20 --workers 1 --test-cpu 1 --threshold-efficacy 100; done`,
		"go run golang.org/x/vuln/cmd/govulncheck@latest ./...",
	}
	c := m.base()
	for _, step := range steps {
		c = c.WithExec([]string{"bash", "-c", step})
	}
	return c.Stdout(ctx)
}

// Release cross-compiles the CLI for every release target and writes a
// checksums file, mirroring the build steps of the release workflow.
func (m *Ci) Release(ctx context.Context) (string, error) {
	targets := []string{
		"linux amd64",
		"linux arm64",
		"darwin amd64",
		"darwin arm64",
		"windows amd64",
	}
	var b strings.Builder
	b.WriteString("set -e; mkdir -p /out/dist; ")
	for _, t := range targets {
		parts := strings.Split(t, " ")
		os, arch := parts[0], parts[1]
		name := "cleanup-git-branch_" + os + "_" + arch
		if os == "windows" {
			name += ".exe"
		}
		b.WriteString(fmt.Sprintf("GOOS=%s GOARCH=%s go build -trimpath -ldflags \"-s -w\" -o /out/dist/%s ./cmd/cleanup-git-branch; ", os, arch, name))
	}
	b.WriteString("cd /out/dist && sha256sum * > checksums.txt && cat checksums.txt")
	return m.base().
		WithExec([]string{"bash", "-c", b.String()}).
		Stdout(ctx)
}
