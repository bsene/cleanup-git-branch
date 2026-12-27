package cleaner

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bsene/cleanup-git-branch/v2/internal/config"
	"github.com/bsene/cleanup-git-branch/v2/internal/git"
)

func TestKeepReason(t *testing.T) {
	cutoff := time.Date(2026, time.January, 15, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name string
		wt   git.Worktree
		want string
	}{
		{"unused", git.Worktree{Created: cutoff}, ""},
		{"folder gone", git.Worktree{}, ""},
		{"recent", git.Worktree{Created: cutoff.Add(time.Second)}, "was created 2026-01-15"},
		{"locked", git.Worktree{Locked: true}, "is locked"},
		{"submodules", git.Worktree{Submodules: true}, "has submodules"},
		{"changed", git.Worktree{Changed: []string{"a", "b", "c"}}, "has uncommitted files: a, b, c"},
		{"hidden", git.Worktree{Hidden: []string{"a"}}, "has files hidden from git status: a"},
		{"ignored", git.Worktree{Ignored: []string{"a", "b", "c", "d", "e"}}, "has ignored files: a, b, c and 2 more"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := keepReason(tt.wt, cutoff); got != tt.want {
				t.Errorf("keepReason = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestRun_WorktreeErrors checks that a failure is reported, and that the branch
// after it is still processed.
func TestRun_WorktreeErrors(t *testing.T) {
	boom := errors.New("boom")
	tests := []struct {
		name string
		stub stubClient
		want string
	}{
		{"inspect", stubClient{inspectErr: boom}, "boom"},
		{"remove", stubClient{removeErr: boom}, "boom"},
		{"delete branch", stubClient{deleteErr: map[string]error{"wt": boom}}, `worktree "/wt" was removed, but not its branch: boom`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stub := tt.stub
			stub.isRepo, stub.current = true, "main"
			used := branch("wt", 40, true)
			used.Worktree = "/wt"
			stub.branches = []git.Branch{used, branch("other", 40, true)}

			results, err := NewCleaner(&stub).Run(&config.Config{Yes: true, Worktrees: true, AgeDays: 30})
			if err == nil || !strings.Contains(err.Error(), "wt: "+tt.want) {
				t.Errorf("error = %v, want it to contain %q", err, tt.want)
			}
			if len(results) != 2 || results[0].Error == nil || results[0].Deleted || results[0].Skipped {
				t.Fatalf("expected a failed first result, got %+v", results)
			}
			if len(stub.deleted) != 1 || stub.deleted[0] != "other" {
				t.Errorf("deleted = %v, want [other]", stub.deleted)
			}
		})
	}
}

// TestRun_Integration_Worktrees checks against real repositories that the dry
// run predicts what --yes does, and that nothing unsaved is lost.
func TestRun_Integration_Worktrees(t *testing.T) {
	tests := []struct {
		name     string
		setup    func(t *testing.T, dir, wt string)
		recent   bool   // leave the worktree's creation date at now
		wantKept string // part of the reason; empty when the worktree is removed
	}{
		{name: "unused", setup: func(t *testing.T, dir, wt string) {}},
		{name: "recent", setup: func(t *testing.T, dir, wt string) {}, recent: true, wantKept: "was created"},
		{name: "folder gone", recent: true, setup: func(t *testing.T, dir, wt string) {
			if err := os.RemoveAll(wt); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "folder gone but locked", wantKept: "is locked", setup: func(t *testing.T, dir, wt string) {
			runGit(t, dir, "worktree", "lock", "--reason", "usb disk", wt)
			if err := os.RemoveAll(wt); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "locked", wantKept: "is locked", setup: func(t *testing.T, dir, wt string) {
			runGit(t, dir, "worktree", "lock", wt)
		}},
		{name: "modified", wantKept: "uncommitted files: one.txt", setup: func(t *testing.T, dir, wt string) {
			writeFile(t, wt, "one.txt", "edited")
		}},
		{name: "untracked despite the user's settings", wantKept: "uncommitted files: été.txt", setup: func(t *testing.T, dir, wt string) {
			runGit(t, dir, "config", "status.showUntrackedFiles", "no")
			writeFile(t, wt, "été.txt", "draft")
		}},
		{name: "ignored", wantKept: "ignored files: .env", setup: func(t *testing.T, dir, wt string) {
			writeFile(t, dir, ".git/info/exclude", ".env\n")
			writeFile(t, wt, ".env", "secret")
		}},
		{name: "skip-worktree", wantKept: "hidden from git status: one.txt", setup: func(t *testing.T, dir, wt string) {
			runGit(t, wt, "update-index", "--skip-worktree", "one.txt")
			writeFile(t, wt, "one.txt", "local")
		}},
		{name: "assume-unchanged", wantKept: "hidden from git status: one.txt", setup: func(t *testing.T, dir, wt string) {
			runGit(t, wt, "update-index", "--assume-unchanged", "one.txt")
			writeFile(t, wt, "one.txt", "local")
		}},
		{name: "sparse checkout", setup: func(t *testing.T, dir, wt string) {
			runGit(t, wt, "sparse-checkout", "set", "--no-cone", "/one.txt")
		}},
		{name: "initialised submodule", wantKept: "has submodules", setup: func(t *testing.T, dir, wt string) {
			lib := newRepo(t)
			runGit(t, wt, "-c", "protocol.file.allow=always", "submodule", "--quiet", "add", lib, "lib")
			runGit(t, wt, "commit", "-q", "-m", "add lib")
			runGit(t, dir, "merge", "-q", "feature")
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("GIT_AUTHOR_DATE", "2020-01-01T00:00:00Z")
			t.Setenv("GIT_COMMITTER_DATE", "2020-01-01T00:00:00Z")
			dir := newRepo(t)
			branchWithFile(t, dir, "feature", "one.txt")
			runGit(t, dir, "merge", "-q", "feature")
			wt := filepath.Join(t.TempDir(), "wt")
			runGit(t, dir, "worktree", "add", "-q", wt, "feature")
			if !tt.recent {
				old := time.Now().AddDate(0, 0, -10)
				if err := os.Chtimes(filepath.Join(dir, ".git/worktrees/wt/commondir"), old, old); err != nil {
					t.Fatal(err)
				}
			}
			tt.setup(t, dir, wt)
			t.Chdir(dir)

			for _, yes := range []bool{false, true} {
				cfg := &config.Config{Yes: yes, Worktrees: true, AgeDays: 3, Exclude: []string{"main"}}
				results, err := NewCleaner(git.NewClient()).Run(cfg)
				if err != nil {
					t.Fatalf("yes=%v: unexpected error: %v", yes, err)
				}
				wantReason := tt.wantKept
				if wantReason == "" {
					wantReason = "also removes worktree"
				}
				if len(results) != 1 || results[0].Skipped != (tt.wantKept != "") || !strings.Contains(results[0].Reason, wantReason) {
					t.Fatalf("yes=%v: want reason %q, got %+v", yes, wantReason, results)
				}
				wantGone := yes && tt.wantKept == ""
				if results[0].Deleted != wantGone || branchExists(t, dir, "feature") == wantGone {
					t.Errorf("yes=%v: feature gone, want %v", yes, wantGone)
				}
				if listed := worktreeListed(t, dir); listed == wantGone {
					t.Errorf("yes=%v: worktree listed = %v", yes, listed)
				}
			}
		})
	}
}

func worktreeListed(t *testing.T, dir string) bool {
	t.Helper()
	cmd := exec.Command("git", "worktree", "list", "--porcelain")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.Count(string(out), "worktree ") == 2
}

// TestRun_Integration_CurrentAndMainWorktreeKept runs with --worktrees from a
// linked worktree while the main one is on a merged branch.
func TestRun_Integration_CurrentAndMainWorktreeKept(t *testing.T) {
	dir := newRepo(t)
	runGit(t, dir, "branch", "current")
	runGit(t, dir, "switch", "-q", "-c", "feature")
	wt := filepath.Join(t.TempDir(), "wt")
	runGit(t, dir, "worktree", "add", "-q", wt, "current")
	t.Chdir(wt)

	cfg := &config.Config{Yes: true, Worktrees: true, Base: "main", Exclude: []string{"main"}}
	results, err := NewCleaner(git.NewClient()).Run(cfg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(results) != 1 || results[0].Branch.Name != "feature" || !results[0].Skipped {
		t.Fatalf("expected only feature, skipped, got %+v", results)
	}
	if !branchExists(t, dir, "current") || !branchExists(t, dir, "feature") || !worktreeListed(t, dir) {
		t.Error("both worktrees and their branches should have been kept")
	}
}
