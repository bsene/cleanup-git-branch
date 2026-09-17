#!/usr/bin/env bash
# Drift check: assert the Dagger module mirrors the GitHub workflows.
#
# Greps ci.yml and release.yml for the canonical CI commands and asserts each
# appears in .dagger/main.go. Fails loudly if the Dagger module drifts from
# the workflows, so a workflow change without a Dagger update is caught.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
WORKFLOWS="$ROOT/.github/workflows"
DAGGER="$ROOT/.dagger/main.go"

# Canonical commands that must exist in BOTH the workflows and the Dagger module.
CANONICAL=(
  "go mod verify"
  "go test -race ./..."
  "go vet ./..."
  "test -f cmd/cleanup-git-branch/main.go"
  "--threshold-efficacy 100"
  "govulncheck"
  "linux amd64"
  "linux arm64"
  "darwin amd64"
  "darwin arm64"
  "windows amd64"
)

fail=0
for cmd in "${CANONICAL[@]}"; do
  # Must be present in at least one workflow file.
  if ! grep -rqF -- "$cmd" "$WORKFLOWS"; then
    echo "FAIL: '$cmd' not found in any workflow under $WORKFLOWS" >&2
    fail=1
    continue
  fi
  # Must be present in the Dagger module.
  if ! grep -qF -- "$cmd" "$DAGGER"; then
    echo "FAIL: '$cmd' is in the workflows but missing from $DAGGER" >&2
    fail=1
  fi
done

if [ "$fail" -ne 0 ]; then
  echo "Dagger module drifted from the GitHub workflows. Update .dagger/main.go." >&2
  exit 1
fi

echo "OK: Dagger module mirrors the GitHub workflows."
