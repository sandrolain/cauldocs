package gitmanager

import (
	"errors"
	"fmt"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// ErrNotGitRepo is returned when the directory is not a Git repository.
var ErrNotGitRepo = errors.New("directory is not a git repository")

// GitManager defines the Git operations needed by cauldocs.
type GitManager interface {
	// Add stages the specified files (paths relative to the repo root) to the index.
	Add(relativePaths []string) error
	// Commit creates a commit with the provided message.
	Commit(message string) error
	// Status returns the list of modified/added files relative to HEAD.
	Status() ([]string, error)
}

// goGitManager implements GitManager using go-git.
type goGitManager struct {
	repoPath string
	repo     *git.Repository
}

// New opens the Git repository at repoPath and returns a GitManager.
func New(repoPath string) (GitManager, error) {
	repo, err := git.PlainOpen(repoPath)
	if err != nil {
		if errors.Is(err, git.ErrRepositoryNotExists) {
			return nil, fmt.Errorf("%w: %s", ErrNotGitRepo, repoPath)
		}
		return nil, fmt.Errorf("opening git repo %s: %w", repoPath, err)
	}
	return &goGitManager{repoPath: repoPath, repo: repo}, nil
}

// Add stages files to the Git index.
// Paths must be relative to the repository root.
func (m *goGitManager) Add(relativePaths []string) error {
	wt, err := m.repo.Worktree()
	if err != nil {
		return fmt.Errorf("worktree: %w", err)
	}
	for _, p := range relativePaths {
		if _, err := wt.Add(p); err != nil {
			return fmt.Errorf("git add %s: %w", p, err)
		}
	}
	return nil
}

// Commit creates a commit with the given message, using "cauldocs" as the author.
func (m *goGitManager) Commit(message string) error {
	wt, err := m.repo.Worktree()
	if err != nil {
		return fmt.Errorf("worktree: %w", err)
	}
	opts := &git.CommitOptions{
		Author: &object.Signature{
			Name:  "cauldocs",
			Email: "cauldocs@noreply",
			When:  time.Now(),
		},
	}
	if _, err := wt.Commit(message, opts); err != nil {
		return fmt.Errorf("git commit: %w", err)
	}
	return nil
}

// Status returns the relative paths of files that are modified in the worktree.
func (m *goGitManager) Status() ([]string, error) {
	wt, err := m.repo.Worktree()
	if err != nil {
		return nil, fmt.Errorf("worktree: %w", err)
	}
	status, err := wt.Status()
	if err != nil {
		return nil, fmt.Errorf("git status: %w", err)
	}

	var changed []string
	for path, fileStatus := range status {
		if fileStatus.Worktree != git.Unmodified || fileStatus.Staging != git.Unmodified {
			changed = append(changed, path)
		}
	}
	return changed, nil
}
