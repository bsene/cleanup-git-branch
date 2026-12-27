// Package git wraps the Git CLI commands used by cleanup-git-branch.
package git

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// Branch holds metadata about a local Git branch.
type Branch struct {
	Name         string
	Ref          string
	LastCommit   time.Time
	Merged       bool
	Current      bool
	SquashMerged bool
	Worktree     string // path of the worktree that has the branch checked out, if any
	MainWorktree bool   // whether Worktree is the main worktree, which git cannot remove
}

// Runner abstracts running git commands so tests can stub it out.
type Runner interface {
	Run(args ...string) (string, error)
}

// ExecRunner runs real git commands in the current working directory.
type ExecRunner struct{}

func (r ExecRunner) Run(args ...string) (string, error) {
	// #nosec G204 - argv list, no shell interpreter; caller-side values are
	// validated (e.g. base branch via check-ref-format) before reaching git.
	cmd := exec.Command("git", args...)
	// Keep stderr out of the result: a warning must never be parsed as data.
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w\n%s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return string(out), nil
}

// Client provides high-level git operations.
type Client struct {
	Runner Runner
}

// NewClient creates a Client backed by real git commands.
func NewClient() *Client {
	return &Client{Runner: ExecRunner{}}
}

// CurrentBranch returns the name of the currently checked-out branch.
func (c *Client) CurrentBranch() (string, error) {
	out, err := c.Runner.Run("rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// ListBranches returns all local branches with their last commit time and
// merge status relative to the supplied base branch.
func (c *Client) ListBranches(base string) ([]Branch, error) {
	format := "%(refname:short)%00%(objectname:short)%00%(committerdate:iso8601)%00%(HEAD)%00%(worktreepath)%00"
	out, err := c.Runner.Run("for-each-ref", "--format="+format, "refs/heads/")
	if err != nil {
		return nil, err
	}

	mergedSet, err := c.mergedBranches(base)
	if err != nil {
		return nil, err
	}

	mainWorktree, err := c.mainWorktree()
	if err != nil {
		return nil, err
	}

	lines := strings.Split(strings.TrimSpace(out), "\n")
	branches := make([]Branch, 0, len(lines))
	for _, line := range lines {
		if line == "" {
			continue
		}
		parts := strings.Split(line, "\x00")
		if len(parts) < 5 {
			continue
		}
		name := parts[0]
		hash := parts[1]
		dateStr := parts[2]
		current := parts[3] == "*"

		t, err := time.Parse(time.RFC3339, dateStr)
		if err != nil {
			// git iso8601 may contain a space instead of 'T' in some locales.
			t, err = time.Parse("2006-01-02 15:04:05 -0700", dateStr)
			if err != nil {
				return nil, fmt.Errorf("parsing commit date for %s: %w", name, err)
			}
		}

		squashMerged := false
		if _, merged := mergedSet[name]; !merged && name != base {
			var err error
			squashMerged, err = c.isSquashMerged(base, name)
			if err != nil {
				return nil, err
			}
			if squashMerged {
				mergedSet[name] = struct{}{}
			}
		}

		_, merged := mergedSet[name]
		branches = append(branches, Branch{
			Name:         name,
			Ref:          hash,
			LastCommit:   t,
			Merged:       merged,
			Current:      current,
			SquashMerged: squashMerged,
			Worktree:     parts[4],
			MainWorktree: parts[4] == mainWorktree,
		})
	}

	return branches, nil
}

// mainWorktree returns the path of the main worktree, which git always lists
// first.
func (c *Client) mainWorktree() (string, error) {
	out, err := c.Runner.Run("worktree", "list", "--porcelain")
	if err != nil {
		return "", err
	}
	first, _, _ := strings.Cut(out, "\n")
	return strings.TrimPrefix(first, "worktree "), nil
}

// validateRefName checks that ref looks like a valid branch/ref name.
func (c *Client) validateRefName(ref string) error {
	_, err := c.Runner.Run("check-ref-format", "--branch", ref)
	return err
}

// mergedBranches returns the set of local branches already merged into base.
func (c *Client) mergedBranches(base string) (map[string]struct{}, error) {
	if err := c.validateRefName(base); err != nil {
		return nil, fmt.Errorf("invalid base branch %q: %w", base, err)
	}
	// for-each-ref prints bare names; "git branch" adds "* " and "+ " markers.
	out, err := c.Runner.Run("for-each-ref", "--merged="+base, "--format=%(refname:short)", "refs/heads/")
	if err != nil {
		return nil, err
	}
	merged := make(map[string]struct{})
	for _, name := range strings.Fields(out) {
		merged[name] = struct{}{}
	}
	return merged, nil
}

// isSquashMerged reports whether every change made on branch is already
// present in base, even though the branch's history is not part of base.
// The branch is squash-merged when none of the files it changed since the
// merge-base still differs between base and branch. This also holds after base
// has moved forward in other files.
func (c *Client) isSquashMerged(base, branch string) (bool, error) {
	mb, err := c.Runner.Run("merge-base", base, branch)
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
			return false, nil
		}
		return false, err
	}
	mb = strings.TrimSpace(mb)

	changed, err := c.changedFiles(mb, branch)
	if err != nil {
		return false, err
	}
	differing, err := c.changedFiles(base, branch)
	if err != nil {
		return false, err
	}
	for file := range changed {
		if _, ok := differing[file]; ok {
			return false, nil
		}
	}
	return true, nil
}

// changedFiles returns the paths that differ between two commits, relative to
// the repository root. Paths are compared as data and never passed back to git
// as pathspecs: those depend on the current directory, and one that matches
// nothing looks like "no difference". -z disables the quoting of non-ASCII
// names, and --no-renames reports both sides of a rename.
func (c *Client) changedFiles(from, to string) (map[string]struct{}, error) {
	out, err := c.Runner.Run("diff-tree", "-r", "-z", "--name-only", "--no-renames", from, to)
	if err != nil {
		return nil, err
	}
	files := make(map[string]struct{})
	for _, file := range strings.Split(out, "\x00") {
		if file != "" {
			files[file] = struct{}{}
		}
	}
	return files, nil
}

// DeleteBranch removes a local branch that the caller has verified as merged.
// It uses -D because -d checks against the upstream or HEAD, not against the
// chosen base, and so refuses branches that are merged locally but not pushed.
// Git still refuses to delete a branch checked out in any worktree.
func (c *Client) DeleteBranch(name string) error {
	_, err := c.Runner.Run("branch", "-D", "--", name)
	return err
}

// PruneRemotes runs "git remote prune" for every configured remote.
func (c *Client) PruneRemotes() error {
	out, err := c.Runner.Run("remote")
	if err != nil {
		return err
	}
	remotes := strings.Fields(out)
	for _, remote := range remotes {
		if _, err := c.Runner.Run("remote", "prune", remote); err != nil {
			return fmt.Errorf("pruning remote %s: %w", remote, err)
		}
	}
	return nil
}

// IsGitRepo returns true when the current directory is inside a git repository.
func (c *Client) IsGitRepo() bool {
	_, err := c.Runner.Run("rev-parse", "--git-dir")
	return err == nil
}
