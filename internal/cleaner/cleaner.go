// Package cleaner implements the branch selection and deletion logic for
// cleanup-git-branch.
package cleaner

import (
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/bsene/cleanup-git-branch/v2/internal/config"
	"github.com/bsene/cleanup-git-branch/v2/internal/git"
)

// GitClient abstracts the git operations the cleaner needs.
type GitClient interface {
	IsGitRepo() bool
	CurrentBranch() (string, error)
	ListBranches(base string) ([]git.Branch, error)
	DeleteBranch(name string) error
	InspectWorktree(path string) (git.Worktree, error)
	RemoveWorktree(path string) error
	PruneRemotes() error
}

// Result describes the outcome for a single branch candidate.
type Result struct {
	Branch  git.Branch
	Reason  string
	Skipped bool // kept because a worktree that stays has it checked out
	Deleted bool
	Error   error
}

// Cleaner orchestrates branch scanning, filtering, and deletion.
type Cleaner struct {
	Client GitClient
	Now    time.Time
}

// NewCleaner returns a Cleaner using the supplied git client.
func NewCleaner(client GitClient) *Cleaner {
	return &Cleaner{Client: client, Now: time.Now()}
}

// Run scans local branches, filters stale ones, and either reports (dry-run)
// or deletes them. It returns per-branch results and a summary error if any.
func (c *Cleaner) Run(cfg *config.Config) ([]Result, error) {
	if !c.Client.IsGitRepo() {
		return nil, fmt.Errorf("not inside a git repository")
	}

	base := cfg.Base
	if base == "" {
		cur, err := c.Client.CurrentBranch()
		if err != nil {
			return nil, fmt.Errorf("unable to determine current branch: %w", err)
		}
		base = cur
	}

	branches, err := c.Client.ListBranches(base)
	if err != nil {
		return nil, fmt.Errorf("listing branches: %w", err)
	}

	cutoff := c.Now.Add(-time.Duration(cfg.AgeDays) * 24 * time.Hour)
	var results []Result
	var errs []string

	for _, b := range branches {
		if b.Current || b.Name == base {
			continue
		}
		protected, err := c.isProtected(b.Name, cfg.Exclude)
		if err != nil {
			return nil, err
		}
		if protected {
			continue
		}
		if b.LastCommit.After(cutoff) {
			continue
		}
		if !b.Merged {
			continue
		}

		how := "merged"
		if b.SquashMerged {
			how = "squash-merged"
		}
		res := Result{
			Branch: b,
			Reason: fmt.Sprintf("last commit %s, %s", b.LastCommit.Format("2006-01-02"), how),
		}
		if b.MainWorktree {
			res.Skipped = true
			res.Reason += fmt.Sprintf("; in use by the main worktree %q, switch it to another branch first", b.Worktree)
		} else if b.Worktree != "" && !cfg.Worktrees {
			res.Skipped = true
			// The worktree may hold uncommitted work. "git worktree remove"
			// refuses to run in that case, so it is safe to suggest.
			res.Reason += fmt.Sprintf("; in use, run: git worktree remove %q", b.Worktree)
		} else {
			c.clean(&res, cfg.Yes, cutoff)
			if res.Error != nil {
				errs = append(errs, fmt.Sprintf("%s: %v", b.Name, res.Error))
			}
		}
		results = append(results, res)
	}

	if cfg.Yes && cfg.PruneRemotes {
		if err := c.Client.PruneRemotes(); err != nil {
			errs = append(errs, err.Error())
		}
	}

	if len(errs) > 0 {
		return results, fmt.Errorf("cleanup completed with errors: %s", strings.Join(errs, "; "))
	}
	return results, nil
}

// clean deletes the branch of res, after removing the worktree that uses it, if
// any. Without yes it only records what would happen.
func (c *Cleaner) clean(res *Result, yes bool, cutoff time.Time) {
	b := res.Branch
	if b.Worktree != "" {
		wt, err := c.Client.InspectWorktree(b.Worktree)
		if err != nil {
			res.Error = err
			return
		}
		if why := keepReason(wt, cutoff); why != "" {
			res.Skipped = true
			res.Reason += fmt.Sprintf("; worktree %q %s", b.Worktree, why)
			return
		}
		res.Reason += fmt.Sprintf("; also removes worktree %q", b.Worktree)
	}
	if !yes {
		return
	}
	if b.Worktree != "" {
		if err := c.Client.RemoveWorktree(b.Worktree); err != nil {
			res.Error = err
			return
		}
	}
	if err := c.Client.DeleteBranch(b.Name); err != nil {
		if b.Worktree != "" {
			err = fmt.Errorf("worktree %q was removed, but not its branch: %w", b.Worktree, err)
		}
		res.Error = err
		return
	}
	res.Deleted = true
}

// keepReason says why a worktree must be kept, or returns "" if it is unused.
// Plain ifs, because mutation testing skips the conditions of a switch.
func keepReason(wt git.Worktree, cutoff time.Time) string {
	if wt.Locked {
		return "is locked"
	}
	if wt.Created.After(cutoff) {
		return "was created " + wt.Created.Format("2006-01-02")
	}
	if wt.Submodules {
		return "has submodules"
	}
	if len(wt.Changed) > 0 {
		return "has uncommitted files: " + firstNames(wt.Changed)
	}
	if len(wt.Hidden) > 0 {
		return "has files hidden from git status: " + firstNames(wt.Hidden)
	}
	if len(wt.Ignored) > 0 {
		return "has ignored files: " + firstNames(wt.Ignored)
	}
	return ""
}

// firstNames joins up to three names and counts the others.
func firstNames(names []string) string {
	const limit = 3
	if len(names) <= limit {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(names[:limit], ", "), len(names)-limit)
}

// isProtected reports whether a branch name matches any of the exclude glob
// patterns. An invalid pattern returns an error so misconfigurations are
// surfaced instead of silently ignored.
func (c *Cleaner) isProtected(name string, patterns []string) (bool, error) {
	for _, p := range patterns {
		matched, err := path.Match(p, name)
		if err != nil {
			return false, fmt.Errorf("invalid exclude pattern %q: %w", p, err)
		}
		if matched {
			return true, nil
		}
	}
	return false, nil
}
