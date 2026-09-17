# Dantotsu Analysis — Dagger CI module drifted from GitHub workflows

## Problem Statement

The Dagger module (`.dagger/main.go`) was meant to run the same CI checks as the GitHub workflows, but it silently drifted: `Test` skipped `go mod verify`, `Build` skipped the entrypoint existence check, and there was no `Release` function mirroring `release.yml`. A developer running `dagger call all` locally got a weaker guarantee than CI.

---

## Metadata

| Field                   | Value                          |
| ----------------------- | ------------------------------ |
| 🟢 **ID**               | `DANTOTSU-2026-09-10`          |
| 🟢 **Analysis Date**    | `2026/09/10`                   |
| 🟢 **Project**          | `cleanup-git-branch`           |
| 🟢 **Detection Stage**  | `B - Code review / audit`      |
| 🟢 **Startup**          | `bsene`                        |
| 🟢 **Status**           | `To Challenge`                 |
| 🔵 **Weak point**       | `CI definition (workflows + Dagger)` |
| 🟢 **Owner**            | `birrame.sene`                 |
| 🟢 **napta_project_id** | `—`                            |
| **Standard**            | 🎓 Dantotsu                    |

---

## User Impact

A developer who trusted `dagger call all` (or the individual `Test`/`Build` functions) as a local proxy for CI received a weaker guarantee than the real pipeline:

- `go mod verify` (module integrity) never ran locally.
- The `cmd/cleanup-git-branch/main.go` entrypoint existence check never ran locally.
- Release cross-compilation could not be exercised through Dagger at all.

None of these are user-facing crashes, but they are silent gaps: nothing failed, so nothing signaled that the local check was incomplete. The risk is a module-integrity or entrypoint regression passing locally and only failing in CI.

---

## Causal Chain

1. The GitHub workflows (`ci.yml`, `release.yml`) were written first and are the authoritative CI definition.
2. The Dagger module was added later as a convenience for hermetic local runs.
3. The Dagger functions were written once, by hand, mirroring the workflows as they existed at that moment.
4. The workflows later gained steps (`go mod verify`, the entrypoint check) and the release job grew, but the Dagger module was not updated in lockstep.
5. Because the Dagger module is a separate file with no reference to the workflows, the drift was invisible — nothing compared the two.

---

## Root Cause of Occurrence

### The Misconception

The Dagger module was treated as a self-contained tool: "write the checks once, they stay correct." There was no assumption that it must be kept in lockstep with the workflow files, and no mechanism to detect when it wasn't.

### What Actually Happened

1. `ci.yml` `test` job runs `go mod verify` **and** `go test -race ./...`; Dagger `Test` ran only `go test -race ./...`.
2. `ci.yml` `build` job runs `test -f cmd/cleanup-git-branch/main.go` **and** `go build`; Dagger `Build` ran only `go build`.
3. `release.yml` cross-compiles 5 targets, generates checksums, SBOM, and attestations; Dagger had no `Release` function.
4. `All` (the aggregate) carried the same two omissions.

### Contributing Factor

The Dagger module and the workflows are **two parallel sources of truth** for the same CI steps, with no reconciliation step and no documented contract that they must match. Drift between parallel definitions is the natural failure mode.

---

## Detection Failure Causes

### 1. Code Complexity (Local Validation Failure)

The omission is silent — a missing `WithExec` step produces no error, so running the Dagger functions locally gives no signal that a step is absent. There is nothing in the module that asserts "these steps equal the workflow steps."

### 2. Process Gap

No step in the workflow (or AGENTS.md) requires the Dagger module to mirror the GitHub workflows, and no check compares them. The module was added as a convenience without a defined contract.

### 3. Missing Tests

No test or script asserts that the Dagger module's commands match the commands in `ci.yml`/`release.yml`. A drift test (grep the workflow files for the canonical commands and assert the Dagger module contains them) would have caught all three gaps.

### 4. Code Review

The Dagger module and the workflows are reviewed as separate concerns; nothing in the review checklist asks "does Dagger still mirror CI?" after a workflow change.

---

## Countermeasure

_How to fix the defect (this occurrence)._

### Changes Made

- `Test`: added `go mod verify` before `go test -race ./...`.
- `Build`: added the `test -f cmd/cleanup-git-branch/main.go` guard before `go build`.
- `All`: added both steps to the aggregate sequence.
- Added a new `Release` function that cross-compiles all 5 release targets with `-trimpath -ldflags "-s -w"` and writes `checksums.txt`, mirroring the build steps of `release.yml`.

### Result

`dagger call test`, `dagger call build`, and `dagger call all` now run the same checks as the CI jobs, and `dagger call release` exercises the release cross-compilation. The module compiles (`go build ./...` passes).

---

## Eradication

_How to prevent this class of defect from recurring._

### Similar Instances

- Any future change to `ci.yml` or `release.yml` (new job, new step, new flag) that is not mirrored in `.dagger/main.go`.
- The `Taskfile.yml` / `Makefile` targets are a third parallel definition of the same commands and can drift the same way.

### Prevention Strategy

Prefer the smallest automated guardrail over a big refactor:

1. **Drift test (micro-guardrail, recommended):** add a small script/test that greps `ci.yml` and `release.yml` for the canonical commands (`go mod verify`, `go test -race`, `go vet`, `test -f cmd/cleanup-git-branch/main.go`, the gremlins invocation, `govulncheck`, the release targets) and asserts each appears in `.dagger/main.go`. Wire it into `task verify` so it runs on every verification. This makes the next drift fail loudly instead of silently.
2. **Document the contract:** add a line to `AGENTS.md` under Boundaries: "The Dagger module must mirror the GitHub workflows; update `.dagger/main.go` whenever `ci.yml` or `release.yml` changes."
3. **Review checklist item:** when a workflow file changes, the review asks whether the Dagger module was updated in the same change.

### Weak Point History

First occurrence of Dagger/workflow drift in this repo. The parallel-definition pattern (workflows, Dagger, Taskfile, Makefile) is the recurring risk and is the target of the drift test.
