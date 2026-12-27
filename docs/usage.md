---
title: Usage guide
permalink: /
---

# cleanup-git-branch usage guide

Source: [github.com/bsene/cleanup-git-branch](https://github.com/bsene/cleanup-git-branch)

## Table of contents

1. [Quick start](#quick-start)
2. [Examples](#examples)
3. [How filtering works](#how-filtering-works)
4. [Reading the output](#reading-the-output)
5. [Limits](#limits)
6. [Troubleshooting](#troubleshooting)
7. [Exit codes](#exit-codes)
8. [Verify a downloaded binary](#verify-a-downloaded-binary)
9. [Development](#development)

## Quick start

Switch to the branch you merge into, then run the tool. Without `--yes` it only
prints what it would delete:

```bash
cd my-repository
git switch main
cleanup-git-branch
```

Output:

```text
BRANCH         STATUS        REASON
feature/login  would delete  last commit 2026-07-10, merged

This was a dry run. Pass --yes to delete the 1 branch(es) marked "would delete".
```

## Examples

### Preview recent branches too

```bash
cleanup-git-branch --age-days 3 --verbose
```

3 is the lowest value accepted, so branches with newer commits are always kept.

`--verbose` appends the short commit id of each candidate.

### Clean up after a local merge

```bash
git switch main
git merge --no-ff feature/login
# once the last commit on feature/login is at least 3 days old:
cleanup-git-branch --age-days 3        # preview
cleanup-git-branch --age-days 3 --yes
```

To delete the branch sooner, use `git branch -d feature/login`.

You do not need to push first: merge status is checked against the base branch,
not against the branch's upstream.

### Use another base branch

```bash
git fetch
cleanup-git-branch --base origin/main
```

The base branch does not need to be checked out.

### Remove unused worktrees

```bash
cleanup-git-branch --worktrees         # preview
cleanup-git-branch --worktrees --yes
```

This removes the worktree of each selected branch, then the branch. A worktree
is kept, with its branch, when it:

- was created less than `--age-days` days ago;
- is locked, or has initialised submodules;
- holds modified, untracked or ignored files (`.env`, `node_modules`, ...);
- holds files hidden from `git status` by `--skip-worktree` or
  `--assume-unchanged`;
- is the main worktree, or the one you are in.

If its folder was already deleted by hand, only Git's record of it is removed,
unless it is locked. Worktrees with a detached HEAD have no branch and are never
selected.

### Prune remote-tracking refs

```bash
cleanup-git-branch --yes --prune-remotes
```

After local cleanup, this runs `git remote prune <remote>` for every configured
remote. It has no effect in a dry run. It never deletes a branch on the remote;
to do that, run `git push origin --delete <name>` yourself.

### Protect more branches

```bash
cleanup-git-branch --exclude "hotfix/*,wip-*"
```

Your patterns are added to the defaults (`main`, `master`, `develop`,
`release/*`), which always stay protected.

Patterns follow Go's [`path.Match`](https://pkg.go.dev/path#Match): `*` does not
match `/`. So `hotfix/*` protects `hotfix/login` but not `hotfix/team/login`;
add `hotfix/*/*` for that. The same applies to the default `release/*`.

## How filtering works

A branch is selected only when all of the following are true:

1. It is **not** the currently checked-out branch, nor the base branch.
2. Its name does **not** match any protected pattern.
3. Its last commit is at least `--age-days` days old.
4. It has been merged into the base branch, in one of these ways:
   - **merged**: all its commits are in the base branch;
   - **squash-merged**: every file it changed has the same content in the base
     branch.

## Reading the output

| Status                  | Meaning                                                  |
|-------------------------|----------------------------------------------------------|
| `would delete`          | Dry run: `--yes` would delete this branch                |
| `deleted (was 81e724c)` | Deleted; the commit id lets you restore it               |
| `skipped`               | Merged, but kept because a worktree is using it          |
| `failed`                | Git refused the deletion; the error is on the same line  |

### Skipped branches

Git cannot delete a branch that a worktree is using. Pass `--worktrees` to remove
unused worktrees too, or release one yourself. The branch's commits are merged,
but the worktree may still hold uncommitted files, so check it first:

```bash
git -C /path/to/wt status
git worktree remove /path/to/wt
cleanup-git-branch --yes
```

`git worktree remove` refuses to run if modified or untracked files remain.
Ignored files are deleted with the worktree.

The main worktree cannot be removed. If it is the one using the branch, switch
it to another branch instead.

### Restore a deleted branch

```bash
git branch feature/login 81e724c
```

Do this soon: Git eventually removes commits that no branch or tag can reach.
That mostly concerns squash-merged branches, whose original commits are not in
the base branch.

## Limits

- A squash-merged branch is kept if the base branch later changed one of the
  same files. The tool can no longer prove that the work was merged, so it does
  not guess. Delete it with `git branch -D <name>` after checking.
- A new branch without its own commits counts as merged. The default 30-day age
  protects it while its starting commit is recent; be careful with
  lower `--age-days` values.

## Troubleshooting

| Symptom                                  | Cause and fix                                                              |
|------------------------------------------|----------------------------------------------------------------------------|
| `No stale branches found.`               | Branches may be too recent: try `--age-days 3`, the minimum. Check that you are on the branch you merge into, or pass `--base` |
| `age-days must be >= 3`                  | Values below 3 are rejected: use `git branch -d <name>` for newer branches |
| `invalid base branch "HEAD"`             | HEAD is detached, so there is no current branch: pass `--base main`        |
| `malformed object name`                  | The `--base` branch does not exist locally: check its name or run `git fetch` |
| `invalid exclude pattern`                | A glob is malformed, for example an unclosed `[`                           |

## Exit codes

| Code | Meaning |
|------|---------|
| 0    | Success, including when branches are skipped or none are found |
| 1    | Error (invalid flags, not a git repo, or deletion failures) |

## Verify a downloaded binary

Release binaries come with checksums and a signed build attestation. For example
on an Apple silicon Mac, with the [GitHub CLI](https://cli.github.com/):

```bash
gh release download -R bsene/cleanup-git-branch -p '*darwin_arm64' -p checksums.txt
shasum -a 256 --ignore-missing -c checksums.txt
gh attestation verify cleanup-git-branch_darwin_arm64 -R bsene/cleanup-git-branch
chmod +x cleanup-git-branch_darwin_arm64
```

## Development

The full check needs [Task](https://taskfile.dev/). It runs vet, tests with the
race detector, mutation testing, the smoke tests, and the Dagger drift check:

```bash
task verify
```

For a quick loop with Make only:

```bash
make test
make vet
make build
```

CI checks are defined in `.github/workflows/ci.yml`.
