## [2.0.0] - 2026-12-27
### Changed
- **breaking:** install with `go install github.com/bsene/cleanup-git-branch/v2/cmd/cleanup-git-branch@latest`; the path without `/v2` stays on 1.2.0
- **breaking:** reject `--age-days` values below 3; use `git branch -d` for newer branches
### Added
- `--worktrees` (`-w`) removes the unused worktrees of merged branches; worktrees that are recent, locked, or hold unsaved or ignored files are kept
### Fixed
- stop suggesting `git worktree remove` for a branch checked out in the main worktree, which Git cannot remove

## [1.2.0] - 2026-12-25
### Fixed
- never report unmerged branches as squash-merged; `--yes` could delete unmerged work when run from a subdirectory, or when the branch touched a non-ASCII file name or a renamed file
- delete branches merged into the base even if their upstream is behind or the base is not checked out
- never select the base branch for deletion
- keep branches with no history in common with the base
### Added
- report merged branches used by another worktree as skipped, with the command to release them
- show the commit id of each deleted branch so it can be restored

## [1.1.0] - 2026-09-09
### Miscellaneous
- fail fast on missing entrypoint and build before cross-compiling (by @bsene.pro@gmail.com)
### Fixed
- keep default protected branches when --exclude is passed (by @bsene.pro@gmail.com)
### Added
- make merged-only the default and drop the --merged flag (by @smoke@example.com)
- add smoke tests for squash-merge issue (by @bsene.pro@gmail.com)
### Documentation
- add GitHub repo link to usage guide (by @bsene.pro@gmail.com)
