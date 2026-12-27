package cleaner

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bsene/cleanup-git-branch/v2/internal/config"
	"github.com/bsene/cleanup-git-branch/v2/internal/git"
)

// runGit runs a git command in dir, failing the test on error.
func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func branchExists(t *testing.T, dir, name string) bool {
	t.Helper()
	cmd := exec.Command("git", "rev-parse", "--verify", name)
	cmd.Dir = dir
	return cmd.Run() == nil
}

// TestRun_Integration_UnmergedBranchKept verifies against a real git repo that
// only merged branches are deleted and unmerged work is never lost.
func TestRun_Integration_UnmergedBranchKept(t *testing.T) {
	dir := t.TempDir()
	runGit(t, dir, "init", "-q", "-b", "main")
	runGit(t, dir, "config", "user.email", "test@example.com")
	runGit(t, dir, "config", "user.name", "Test")
	runGit(t, dir, "config", "commit.gpgSign", "false")

	writeFile(t, dir, "file.txt", "initial")
	runGit(t, dir, "add", ".")
	runGit(t, dir, "commit", "-q", "-m", "initial")

	// merged branch: merged into main.
	runGit(t, dir, "checkout", "-q", "-b", "merged")
	writeFile(t, dir, "merged.txt", "merged work")
	runGit(t, dir, "add", ".")
	runGit(t, dir, "commit", "-q", "-m", "merged commit")
	runGit(t, dir, "checkout", "-q", "main")
	runGit(t, dir, "merge", "-q", "--no-ff", "merged", "-m", "merge merged")

	// unmerged branch: never merged.
	runGit(t, dir, "checkout", "-q", "-b", "unmerged")
	writeFile(t, dir, "unmerged.txt", "unmerged work")
	runGit(t, dir, "add", ".")
	runGit(t, dir, "commit", "-q", "-m", "unmerged commit")
	runGit(t, dir, "checkout", "-q", "main")

	// The real client runs git in the process cwd, so chdir into the repo.
	oldwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(oldwd)

	c := NewCleaner(git.NewClient())
	if _, err := c.Run(&config.Config{Yes: true, AgeDays: 0}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if branchExists(t, dir, "merged") {
		t.Error("merged branch should have been deleted")
	}
	if !branchExists(t, dir, "unmerged") {
		t.Error("unmerged branch should have been kept")
	}
}

// newRepo creates a repository on main with one commit and a subdirectory,
// isolated from the user's git configuration.
func newRepo(t *testing.T) string {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	dir := t.TempDir()
	runGit(t, dir, "init", "-q", "-b", "main")
	runGit(t, dir, "config", "user.email", "test@example.com")
	runGit(t, dir, "config", "user.name", "Test")
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	commitFile(t, dir, "sub/file.txt", "initial")
	return dir
}

func commitFile(t *testing.T, dir, name, content string) {
	t.Helper()
	writeFile(t, dir, name, content)
	runGit(t, dir, "add", ".")
	runGit(t, dir, "commit", "-q", "-m", "change "+name)
}

// branchWithFile commits one file on a new branch and returns to main.
func branchWithFile(t *testing.T, dir, branch, file string) {
	t.Helper()
	runGit(t, dir, "switch", "-q", "-c", branch)
	commitFile(t, dir, file, branch)
	runGit(t, dir, "switch", "-q", "main")
}

func TestRun_Integration_Selection(t *testing.T) {
	tests := []struct {
		name        string
		setup       func(t *testing.T, dir string)
		cwd         string
		base        string
		wantDeleted bool // whether "feature" is deleted
	}{
		{
			name: "unmerged kept when run from a subdirectory",
			setup: func(t *testing.T, dir string) {
				branchWithFile(t, dir, "feature", "new.txt")
			},
			cwd: "sub",
		},
		{
			name: "unmerged kept with a non-ASCII file name",
			setup: func(t *testing.T, dir string) {
				branchWithFile(t, dir, "feature", "été.txt")
			},
		},
		{
			name: "unmerged rename kept",
			setup: func(t *testing.T, dir string) {
				runGit(t, dir, "switch", "-q", "-c", "feature")
				runGit(t, dir, "mv", "sub/file.txt", "moved.txt")
				runGit(t, dir, "commit", "-q", "-m", "move")
				runGit(t, dir, "switch", "-q", "main")
				commitFile(t, dir, "moved.txt", "initial")
			},
		},
		{
			name: "squash-merged deleted from a subdirectory after main moved on",
			setup: func(t *testing.T, dir string) {
				branchWithFile(t, dir, "feature", "été.txt")
				runGit(t, dir, "merge", "-q", "--squash", "feature")
				runGit(t, dir, "commit", "-q", "-m", "squash")
				commitFile(t, dir, "later.txt", "later")
			},
			cwd:         "sub",
			wantDeleted: true,
		},
		{
			name: "merged locally while its upstream is behind",
			setup: func(t *testing.T, dir string) {
				remote := t.TempDir()
				runGit(t, remote, "init", "-q", "--bare")
				runGit(t, dir, "remote", "add", "origin", remote)
				branchWithFile(t, dir, "feature", "one.txt")
				runGit(t, dir, "push", "-q", "-u", "origin", "feature")
				runGit(t, dir, "switch", "-q", "feature")
				commitFile(t, dir, "two.txt", "two")
				runGit(t, dir, "switch", "-q", "main")
				runGit(t, dir, "merge", "-q", "--no-ff", "feature", "-m", "merge")
			},
			wantDeleted: true,
		},
		{
			name: "merged into an explicit base that is not HEAD",
			setup: func(t *testing.T, dir string) {
				branchWithFile(t, dir, "feature", "one.txt")
				runGit(t, dir, "switch", "-q", "-c", "integration")
				runGit(t, dir, "merge", "-q", "--no-ff", "feature", "-m", "merge")
				runGit(t, dir, "switch", "-q", "main")
			},
			base:        "integration",
			wantDeleted: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := newRepo(t)
			tt.setup(t, dir)
			t.Chdir(filepath.Join(dir, tt.cwd))

			cfg := &config.Config{Yes: true, Base: tt.base, Exclude: []string{"main"}}
			if _, err := NewCleaner(git.NewClient()).Run(cfg); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if deleted := !branchExists(t, dir, "feature"); deleted != tt.wantDeleted {
				t.Errorf("feature deleted = %v, want %v", deleted, tt.wantDeleted)
			}
			if tt.base != "" && !branchExists(t, dir, tt.base) {
				t.Errorf("base branch %s should have been kept", tt.base)
			}
		})
	}
}

// TestRun_Integration_WorktreeSkipped checks that a merged branch checked out
// in another worktree is reported and left alone, with its uncommitted files.
func TestRun_Integration_WorktreeSkipped(t *testing.T) {
	dir := newRepo(t)
	branchWithFile(t, dir, "feature", "one.txt")
	runGit(t, dir, "merge", "-q", "--no-ff", "feature", "-m", "merge")
	wt := filepath.Join(t.TempDir(), "wt")
	runGit(t, dir, "worktree", "add", "-q", wt, "feature")
	writeFile(t, wt, "draft.txt", "uncommitted")
	t.Chdir(dir)

	results, err := NewCleaner(git.NewClient()).Run(&config.Config{Yes: true, Exclude: []string{"main"}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(results) != 1 || !results[0].Skipped || results[0].Deleted {
		t.Fatalf("expected one skipped result, got %+v", results)
	}
	if !strings.Contains(results[0].Reason, "git worktree remove") {
		t.Errorf("reason should say how to release the branch, got %q", results[0].Reason)
	}
	if !branchExists(t, dir, "feature") {
		t.Error("feature should have been kept")
	}
	if _, err := os.Stat(filepath.Join(wt, "draft.txt")); err != nil {
		t.Errorf("uncommitted file should be untouched: %v", err)
	}
}

// TestRun_Integration_MainWorktreeSkipped runs from a linked worktree while the
// main one holds a merged branch. Git cannot remove the main worktree, so the
// reason must not suggest it.
func TestRun_Integration_MainWorktreeSkipped(t *testing.T) {
	dir := newRepo(t)
	branchWithFile(t, dir, "feature", "one.txt")
	runGit(t, dir, "merge", "-q", "--no-ff", "feature", "-m", "merge")
	runGit(t, dir, "switch", "-q", "feature")
	wt := filepath.Join(t.TempDir(), "wt")
	runGit(t, dir, "worktree", "add", "-q", wt, "main")
	t.Chdir(wt)

	results, err := NewCleaner(git.NewClient()).Run(&config.Config{Yes: true, Exclude: []string{"main"}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(results) != 1 || !results[0].Skipped {
		t.Fatalf("expected one skipped result, got %+v", results)
	}
	if reason := results[0].Reason; strings.Contains(reason, "git worktree remove") || !strings.Contains(reason, "main worktree") {
		t.Errorf("reason should name the main worktree without suggesting its removal, got %q", reason)
	}
}
