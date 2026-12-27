package git

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Worktree describes what could be lost by removing a linked worktree. When its
// folder is already gone, only Locked can be set.
type Worktree struct {
	Created    time.Time
	Locked     bool
	Submodules bool     // has initialised submodules, which git refuses to remove
	Changed    []string // modified or untracked files
	Ignored    []string // ignored files, which git deletes without warning
	Hidden     []string // tracked files whose changes "git status" does not report
}

// InspectWorktree reads the state of the linked worktree at path.
func (c *Client) InspectWorktree(path string) (Worktree, error) {
	var wt Worktree
	list, err := c.Runner.Run("worktree", "list", "--porcelain")
	if err != nil {
		return wt, err
	}
	wt.Locked = isLocked(list, path)

	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return wt, nil
	} else if err != nil {
		return wt, err
	}

	out, err := c.Runner.Run("-C", path, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return wt, err
	}
	gitDir := strings.TrimSuffix(out, "\n")
	// Git does not record a creation date, but it writes this file once, when
	// it adds the worktree. The main worktree has none, so this also fails if
	// path is not a linked worktree.
	info, err := os.Stat(filepath.Join(gitDir, "commondir"))
	if err != nil {
		return wt, fmt.Errorf("finding the age of worktree %q: %w", path, err)
	}
	wt.Created = info.ModTime()
	if _, err := os.Stat(filepath.Join(gitDir, "modules")); err == nil {
		wt.Submodules = true
	}

	// Explicit options, so the user's status.* settings cannot hide files.
	status, err := c.Runner.Run("-C", path, "status", "--porcelain", "-z", "--no-renames",
		"--untracked-files=normal", "--ignored", "--ignore-submodules=none")
	if err != nil {
		return wt, err
	}
	for _, entry := range strings.Split(status, "\x00") {
		if len(entry) < 4 {
			continue
		}
		if file := entry[3:]; strings.HasPrefix(entry, "!!") {
			wt.Ignored = append(wt.Ignored, file)
		} else {
			wt.Changed = append(wt.Changed, file)
		}
	}

	files, err := c.Runner.Run("-C", path, "ls-files", "-v", "-z")
	if err != nil {
		return wt, err
	}
	for _, entry := range strings.Split(files, "\x00") {
		if len(entry) < 3 {
			continue
		}
		// Lowercase means assume-unchanged and S skip-worktree. A sparse
		// checkout also uses S, for files that are not on disk.
		tag, file := entry[0], entry[2:]
		if tag != 'S' && (tag < 'a' || tag > 'z') {
			continue
		}
		if _, err := os.Lstat(filepath.Join(path, file)); err == nil {
			wt.Hidden = append(wt.Hidden, file)
		}
	}
	return wt, nil
}

// isLocked reports whether the output of "git worktree list --porcelain" marks
// the worktree at path as locked.
func isLocked(list, path string) bool {
	for _, entry := range strings.Split(list, "\n\n") {
		lines := strings.Split(entry, "\n")
		if lines[0] != "worktree "+path {
			continue
		}
		for _, line := range lines[1:] {
			if line == "locked" || strings.HasPrefix(line, "locked ") {
				return true
			}
		}
	}
	return false
}

// RemoveWorktree removes a linked worktree. Without --force, git refuses if it
// is locked or holds modified or untracked files.
func (c *Client) RemoveWorktree(path string) error {
	_, err := c.Runner.Run("worktree", "remove", "--", path)
	return err
}
