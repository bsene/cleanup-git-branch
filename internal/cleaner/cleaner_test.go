package cleaner

import (
	"errors"
	"testing"
	"time"

	"github.com/bsene/cleanup-git-branch/v2/internal/config"
	"github.com/bsene/cleanup-git-branch/v2/internal/git"
)

type stubClient struct {
	isRepo        bool
	current       string
	currentErr    error
	currentCalled bool
	branches      []git.Branch
	listErr       error
	deleteErr     map[string]error
	deleted       []string
	pruned        bool
	pruneErr      error
	worktree      git.Worktree
	inspectErr    error
	removeErr     error
	removed       []string
}

func (s *stubClient) IsGitRepo() bool { return s.isRepo }
func (s *stubClient) CurrentBranch() (string, error) {
	s.currentCalled = true
	return s.current, s.currentErr
}
func (s *stubClient) ListBranches(base string) ([]git.Branch, error) {
	return s.branches, s.listErr
}
func (s *stubClient) DeleteBranch(name string) error {
	if err, ok := s.deleteErr[name]; ok {
		return err
	}
	s.deleted = append(s.deleted, name)
	return nil
}
func (s *stubClient) InspectWorktree(path string) (git.Worktree, error) {
	return s.worktree, s.inspectErr
}
func (s *stubClient) RemoveWorktree(path string) error {
	if s.removeErr != nil {
		return s.removeErr
	}
	s.removed = append(s.removed, path)
	return nil
}
func (s *stubClient) PruneRemotes() error {
	s.pruned = true
	return s.pruneErr
}

func branch(name string, daysAgo int, merged bool) git.Branch {
	return git.Branch{
		Name:       name,
		LastCommit: time.Now().Add(-time.Duration(daysAgo) * 24 * time.Hour),
		Merged:     merged,
	}
}

func TestRun_YesDeletesStaleBranches(t *testing.T) {
	stub := &stubClient{
		isRepo:  true,
		current: "main",
		branches: []git.Branch{
			{Name: "main", LastCommit: time.Now(), Current: true},
			branch("feature/old", 40, true),
			branch("feature/older", 50, false),
		},
	}
	c := NewCleaner(stub)

	cfg := &config.Config{Yes: true, AgeDays: 30, Exclude: []string{"main"}}
	results, err := c.Run(cfg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("expected 1 result, got %d", len(results))
	}
	if len(stub.deleted) != 1 || stub.deleted[0] != "feature/old" {
		t.Fatalf("expected only merged branch deleted, got %v", stub.deleted)
	}
}

func TestRun_UnmergedSkipped(t *testing.T) {
	stub := &stubClient{
		isRepo:  true,
		current: "main",
		branches: []git.Branch{
			{Name: "main", LastCommit: time.Now(), Current: true},
			branch("feature/merged", 40, true),
			branch("feature/unmerged", 40, false),
		},
	}
	c := NewCleaner(stub)

	cfg := &config.Config{Yes: true, AgeDays: 30, Exclude: []string{"main"}}
	_, err := c.Run(cfg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(stub.deleted) != 1 || stub.deleted[0] != "feature/merged" {
		t.Fatalf("expected only merged branch deleted, got %v", stub.deleted)
	}
}

func TestRun_PruneRemotes(t *testing.T) {
	stub := &stubClient{
		isRepo:  true,
		current: "main",
		branches: []git.Branch{
			{Name: "main", LastCommit: time.Now(), Current: true},
			branch("feature/old", 40, true),
		},
	}
	c := NewCleaner(stub)

	cfg := &config.Config{Yes: true, AgeDays: 30, Exclude: []string{"main"}, PruneRemotes: true}
	_, err := c.Run(cfg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !stub.pruned {
		t.Fatal("expected remotes to be pruned")
	}
}

func TestRun_DeleteErrorCollected(t *testing.T) {
	stub := &stubClient{
		isRepo:    true,
		current:   "main",
		branches:  []git.Branch{branch("feature/broken", 40, true)},
		deleteErr: map[string]error{"feature/broken": errors.New("locked")},
	}
	c := NewCleaner(stub)

	cfg := &config.Config{Yes: true, AgeDays: 30}
	_, err := c.Run(cfg)
	if err == nil {
		t.Fatal("expected error reporting delete failure")
	}
}

func TestIsProtected(t *testing.T) {
	c := NewCleaner(nil)
	patterns := []string{"main", "master", "release/*"}
	for _, tc := range []struct {
		name    string
		want    bool
	}{
		{"main", true},
		{"master", true},
		{"release/1.0", true},
		{"feature/foo", false},
	} {
		got, err := c.isProtected(tc.name, patterns)
		if err != nil {
			t.Fatalf("isProtected(%q) unexpected error: %v", tc.name, err)
		}
		if got != tc.want {
			t.Errorf("isProtected(%q) = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestIsProtectedInvalidPattern(t *testing.T) {
	c := NewCleaner(nil)
	_, err := c.isProtected("main", []string{"[invalid"})
	if err == nil {
		t.Fatal("expected error for invalid glob pattern")
	}
}

func TestRun_NotGitRepo(t *testing.T) {
	c := NewCleaner(&stubClient{isRepo: false})
	_, err := c.Run(&config.Config{AgeDays: 30})
	if err == nil {
		t.Fatal("expected error when not inside a git repository")
	}
}

func TestRun_CurrentBranchError(t *testing.T) {
	c := NewCleaner(&stubClient{
		isRepo:     true,
		currentErr: errors.New("detached HEAD"),
	})
	_, err := c.Run(&config.Config{AgeDays: 30})
	if err == nil {
		t.Fatal("expected error when current branch cannot be determined")
	}
}

func TestRun_ListBranchesError(t *testing.T) {
	c := NewCleaner(&stubClient{
		isRepo:  true,
		current: "main",
		listErr: errors.New("git failed"),
	})
	_, err := c.Run(&config.Config{AgeDays: 30})
	if err == nil {
		t.Fatal("expected error listing branches")
	}
}

func TestRun_InvalidExcludePattern(t *testing.T) {
	stub := &stubClient{
		isRepo:  true,
		current: "main",
		branches: []git.Branch{
			branch("feature/old", 40, true),
		},
	}
	c := NewCleaner(stub)
	_, err := c.Run(&config.Config{AgeDays: 30, Exclude: []string{"[bad"}})
	if err == nil {
		t.Fatal("expected error for invalid exclude pattern")
	}
}

func TestRun_NoCandidates(t *testing.T) {
	stub := &stubClient{
		isRepo:  true,
		current: "main",
		branches: []git.Branch{
			{Name: "main", LastCommit: time.Now(), Current: true},
		},
	}
	c := NewCleaner(stub)
	results, err := c.Run(&config.Config{Yes: true, AgeDays: 30, Exclude: []string{"main"}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(results) != 0 {
		t.Fatalf("expected no results, got %v", results)
	}
	if len(stub.deleted) != 0 {
		t.Fatalf("expected no deletions, got %v", stub.deleted)
	}
}

func TestRun_CurrentBranchSkipped(t *testing.T) {
	now := time.Now()
	stub := &stubClient{
		isRepo:  true,
		current: "main",
		branches: []git.Branch{
			{Name: "main", LastCommit: now.Add(-40 * 24 * time.Hour), Current: true, Merged: false},
		},
	}
	c := NewCleaner(stub)
	c.Now = now
	results, err := c.Run(&config.Config{Yes: true, AgeDays: 30})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(results) != 0 || len(stub.deleted) != 0 {
		t.Fatal("expected current branch to be skipped")
	}
}

func TestRun_AgeCutoff(t *testing.T) {
	now := time.Date(2024, time.January, 15, 12, 0, 0, 0, time.UTC)
	cfg := &config.Config{Yes: true, AgeDays: 30, Exclude: []string{"main"}}

	for _, tc := range []struct {
		name     string
		daysAgo  int
		merged   bool
		wantDel  bool
	}{
		{"feature/exact", 30, true, true},
		{"feature/older", 31, true, true},
		{"feature/newer", 29, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stub := &stubClient{
				isRepo:  true,
				current: "main",
				branches: []git.Branch{
					{Name: tc.name, LastCommit: now.Add(-time.Duration(tc.daysAgo) * 24 * time.Hour), Merged: tc.merged},
				},
			}
			c := NewCleaner(stub)
			c.Now = now
			_, err := c.Run(cfg)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			got := len(stub.deleted) == 1 && stub.deleted[0] == tc.name
			if got != tc.wantDel {
				t.Fatalf("expected deletion=%v, deleted=%v", tc.wantDel, stub.deleted)
			}
		})
	}
}

func TestRun_Reason(t *testing.T) {
	old := time.Now().Add(-40 * 24 * time.Hour)
	tests := []struct {
		name        string
		branch      git.Branch
		wantReason  string
		wantDeleted bool
	}{
		{"merged", git.Branch{Merged: true}, ", merged", true},
		{"squash-merged", git.Branch{Merged: true, SquashMerged: true}, ", squash-merged", true},
		{"in a worktree", git.Branch{Merged: true, Worktree: "/tmp/a b"}, `, merged; in use, run: git worktree remove "/tmp/a b"`, false},
		{"in the main worktree", git.Branch{Merged: true, Worktree: "/tmp/a b", MainWorktree: true}, `, merged; in use by the main worktree "/tmp/a b", switch it to another branch first`, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.branch.Name = "feature"
			tt.branch.LastCommit = old
			stub := &stubClient{isRepo: true, current: "main", branches: []git.Branch{tt.branch}}
			results, err := NewCleaner(stub).Run(&config.Config{Yes: true, AgeDays: 30})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(results) != 1 {
				t.Fatalf("expected 1 result, got %+v", results)
			}
			if want := "last commit " + old.Format("2006-01-02") + tt.wantReason; results[0].Reason != want {
				t.Errorf("reason = %q, want %q", results[0].Reason, want)
			}
			if got := len(stub.deleted) == 1; got != tt.wantDeleted || results[0].Deleted != tt.wantDeleted {
				t.Errorf("deleted = %v, want %v", stub.deleted, tt.wantDeleted)
			}
		})
	}
}

func TestRun_PruneRemotesDryRun(t *testing.T) {
	stub := &stubClient{
		isRepo:  true,
		current: "main",
		branches: []git.Branch{
			branch("feature/old", 40, true),
		},
	}
	c := NewCleaner(stub)
	_, err := c.Run(&config.Config{AgeDays: 30, PruneRemotes: true})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if stub.pruned {
		t.Fatal("prune-remotes should not run during dry run")
	}
}

func TestRun_PruneRemotesError(t *testing.T) {
	stub := &stubClient{
		isRepo:   true,
		current:  "main",
		branches: []git.Branch{branch("feature/old", 40, true)},
		pruneErr: errors.New("prune failed"),
	}
	c := NewCleaner(stub)
	_, err := c.Run(&config.Config{Yes: true, AgeDays: 30, PruneRemotes: true})
	if err == nil {
		t.Fatal("expected error when prune-remotes fails")
	}
}

