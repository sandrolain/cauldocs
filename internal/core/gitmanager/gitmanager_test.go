package gitmanager

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// initRepo creates a temporary git repository with an initial commit.
func initRepo(t *testing.T) (string, *git.Repository) {
	t.Helper()
	dir := t.TempDir()

	repo, err := git.PlainInit(dir, false)
	require.NoError(t, err)

	// Create an initial file and make the first commit
	readmePath := filepath.Join(dir, "README.md")
	require.NoError(t, os.WriteFile(readmePath, []byte("# Init\n"), 0o644))

	wt, err := repo.Worktree()
	require.NoError(t, err)
	_, err = wt.Add("README.md")
	require.NoError(t, err)
	_, err = wt.Commit("init", &git.CommitOptions{
		Author: &object.Signature{Name: "test", Email: "test@test.com"},
	})
	require.NoError(t, err)

	return dir, repo
}

// ---------- Test New ----------

func TestNew_ValidRepo(t *testing.T) {
	dir, _ := initRepo(t)
	mgr, err := New(dir)
	require.NoError(t, err)
	assert.NotNil(t, mgr)
}

func TestNew_NotARepo(t *testing.T) {
	dir := t.TempDir()
	_, err := New(dir)
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrNotGitRepo)
}

// ---------- Test Add ----------

func TestAdd_ValidFile(t *testing.T) {
	dir, _ := initRepo(t)
	mgr, err := New(dir)
	require.NoError(t, err)

	newFile := filepath.Join(dir, "new.md")
	require.NoError(t, os.WriteFile(newFile, []byte("# New\n"), 0o644))

	err = mgr.Add([]string{"new.md"})
	require.NoError(t, err)
}

func TestAdd_MultipleFiles(t *testing.T) {
	dir, _ := initRepo(t)
	mgr, err := New(dir)
	require.NoError(t, err)

	for _, name := range []string{"a.md", "b.md"} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644))
	}
	err = mgr.Add([]string{"a.md", "b.md"})
	require.NoError(t, err)
}

// ---------- Test Status ----------

func TestStatus_CleanRepo(t *testing.T) {
	dir, _ := initRepo(t)
	mgr, err := New(dir)
	require.NoError(t, err)

	changed, err := mgr.Status()
	require.NoError(t, err)
	assert.Empty(t, changed)
}

func TestStatus_WithModifiedFile(t *testing.T) {
	dir, _ := initRepo(t)
	mgr, err := New(dir)
	require.NoError(t, err)

	// Modify README.md
	require.NoError(t, os.WriteFile(filepath.Join(dir, "README.md"), []byte("# Modified\n"), 0o644))

	changed, err := mgr.Status()
	require.NoError(t, err)
	assert.Contains(t, changed, "README.md")
}

func TestStatus_WithUntrackedFile(t *testing.T) {
	dir, _ := initRepo(t)
	mgr, err := New(dir)
	require.NoError(t, err)

	require.NoError(t, os.WriteFile(filepath.Join(dir, "untracked.md"), []byte("x"), 0o644))

	changed, err := mgr.Status()
	require.NoError(t, err)
	assert.Contains(t, changed, "untracked.md")
}

// ---------- Test Commit ----------

func TestCommit_AfterAdd(t *testing.T) {
	dir, _ := initRepo(t)
	mgr, err := New(dir)
	require.NoError(t, err)

	newFile := filepath.Join(dir, "doc.md")
	require.NoError(t, os.WriteFile(newFile, []byte("# Doc\n"), 0o644))
	require.NoError(t, mgr.Add([]string{"doc.md"}))

	err = mgr.Commit("add doc.md")
	require.NoError(t, err)

	// After the commit the file should not appear as changed.
	changed, err := mgr.Status()
	require.NoError(t, err)
	assert.NotContains(t, changed, "doc.md")
}

func TestAdd_NonExistentFile(t *testing.T) {
	dir, _ := initRepo(t)
	mgr, err := New(dir)
	require.NoError(t, err)

	// go-git returns an error when staging a file that does not exist.
	err = mgr.Add([]string{"ghost.md"})
	require.Error(t, err)
}

func TestCommit_NothingStaged(t *testing.T) {
	dir, _ := initRepo(t)
	mgr, err := New(dir)
	require.NoError(t, err)

	// Committing with nothing staged should return an error from go-git.
	err = mgr.Commit("empty commit")
	require.Error(t, err)
}
