#!/usr/bin/env bash
# Smoke test part 3: with --worktrees, an unused worktree is removed with its
# branch, while one holding an ignored file is kept. Uses its own repository and
# the binary built by part 1.

set -euo pipefail

project_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
binary="${project_root}/cleanup-git-branch"
tmp="$(mktemp -d "${TMPDIR:-/tmp}/cleanup-git-branch-smoke-wt.XXXXXX")"
trap 'cd / && rm -rf "$tmp"' EXIT

export GIT_AUTHOR_DATE="2020-01-01T00:00:00Z" GIT_COMMITTER_DATE="2020-01-01T00:00:00Z"
git init -q -b main "$tmp/repo"
cd "$tmp/repo"
git config user.email "smoke@example.com"
git config user.name "Smoke Test"
git config commit.gpgSign false
echo ".env" > .gitignore
git add .gitignore
git commit -q -m "initial commit"

for b in unused secret; do
  git worktree add -q -b "$b" "$tmp/$b"
  # Git writes this file when it adds the worktree; the tool reads its age.
  touch -t 202001010000 ".git/worktrees/$b/commondir"
done
echo "TOKEN=x" > "$tmp/secret/.env"

fail() { echo "FAIL: $1"; exit 1; }

"$binary" --yes
[[ -d "$tmp/unused" ]] || fail "--yes alone removed a worktree"

"$binary" --worktrees
[[ -d "$tmp/unused" ]] || fail "the dry run removed a worktree"

"$binary" --worktrees --yes
[[ ! -e "$tmp/unused" ]] || fail "the unused worktree should have been removed"
! git rev-parse --verify -q unused >/dev/null || fail "branch unused should have been deleted"
[[ -f "$tmp/secret/.env" ]] || fail "the ignored file should have been kept"
git rev-parse --verify -q secret >/dev/null || fail "branch secret should have been kept"

echo "PASS: unused worktree removed, worktree with an ignored file kept."
