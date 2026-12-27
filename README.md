# cleanup-git-branch

A small, safe Go CLI for removing stale local Git branches. It defaults to a
dry run so you can preview what would be deleted before anything is actually
removed.

```text
$ cleanup-git-branch --yes
BRANCH          STATUS                 REASON
feature/login   deleted (was 81e724c)  last commit 2026-07-10, merged
feature/search  deleted (was f40433c)  last commit 2026-07-11, squash-merged
feature/wt      skipped                last commit 2026-07-12, merged; in use, run: git worktree remove "/path/to/wt"
```

## Features

- **Dry-run by default** — nothing is deleted without `--yes`.
- **Merged-only** — detects normal merges and squash merges into a base branch.
- **Age-based filtering** — only considers branches whose last commit is older
  than a configurable number of days.
- **Protected patterns** — `main`, `master`, `develop`, and `release/*` are
  always protected; add your own globs.
- **Worktree-aware** — keeps branches checked out in another worktree and tells
  you how to release them.
- **Restorable** — prints the commit id of each deleted branch.
- **Remote-tracking cleanup** — optionally prunes stale remote-tracking refs.

## Installation

With Go 1.26.1 or later:

```bash
go install github.com/bsene/cleanup-git-branch/v2/cmd/cleanup-git-branch@latest
```

The `/v2` is required: without it, Go keeps installing 1.2.0.

Or download a binary for Linux, macOS, or Windows from the
[latest release](https://github.com/bsene/cleanup-git-branch/releases/latest).
See [verifying a download](docs/usage.md#verify-a-downloaded-binary).

> **Upgrade to 1.2.0 or later.** 1.0.0 also selects unmerged branches unless you
> pass `--merged`; that flag no longer exists, because merged-only is now the
> default. Builds made from source between 1.0.0 and 1.2.0 could mistake an
> unmerged branch for a squash-merged one, and delete it with `--yes`.

## Usage

Run it from the branch you merge into, usually `main`: the base branch defaults
to the one currently checked out.

```bash
# Preview merged branches older than 30 days
cleanup-git-branch

# Delete them
cleanup-git-branch --yes

# Include more recent branches (3 days is the minimum)
cleanup-git-branch --age-days 3

# Check against another base branch
cleanup-git-branch --base origin/main

# Protect more branches, in addition to the defaults
cleanup-git-branch --exclude "hotfix/*,wip-*"

# Also remove the unused worktrees of merged branches
cleanup-git-branch --worktrees        # preview
cleanup-git-branch --worktrees --yes

# Also prune remote-tracking refs
cleanup-git-branch --yes --prune-remotes
```

## CLI flags

```
-y, --yes              Actually delete branches (default: dry-run)
-a, --age-days int     Minimum age in days for a branch to be considered stale, at least 3 (default 30)
-b, --base string      Base branch to check merge status against (default: current branch)
-e, --exclude strings  Glob patterns protecting branches from deletion
                       (default [main,master,develop,release/*])
-w, --worktrees        Also remove unused worktrees of the selected branches
-p, --prune-remotes    Prune remote-tracking refs after local cleanup
-v, --verbose          Show per-branch details
-h, --help             Help
```

## Safety notes

- Unmerged branches, the current branch, and the base branch are never deleted.
- "Merged" is checked against the base branch, not the upstream, so a branch
  merged locally is cleaned up even if you have not pushed it yet.
- Worktrees are only removed with `--worktrees`, and never when they are recent,
  locked, or hold modified, untracked or ignored files. The main worktree and
  the current one are always kept.
- Branches on the remote are never deleted. `--prune-remotes` only removes local
  refs to branches that no longer exist there.
- To undo a deletion: `git branch <name> <commit id>`.

## Documentation

The [usage guide](https://bsene.github.io/cleanup-git-branch/)
([source](docs/usage.md)) covers filtering rules, limits, and troubleshooting.
Changes are listed in the [changelog](CHANGELOG.md).

## License

MIT — see [LICENSE](LICENSE).
