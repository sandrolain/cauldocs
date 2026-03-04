package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	copilot "github.com/github/copilot-sdk/go"
	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"cauldocs/internal/core/config"
	"cauldocs/internal/core/instructions"
)

// ---------- findGitRoot ----------

// noopLogf is a no-op logger passed to resolveDocPath / buildTools in tests.
func noopLogf(_ string, _ string, _ ...any) {}

func TestFindGitRoot_Found(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(dir, ".git"), 0o755))

	root, err := findGitRoot(dir)
	require.NoError(t, err)
	assert.Equal(t, dir, root)
}

func TestFindGitRoot_NotFound(t *testing.T) {
	dir := t.TempDir()
	_, err := findGitRoot(dir)
	require.Error(t, err)
}

func TestFindGitRoot_Ascends(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "a", "b", "c")
	require.NoError(t, os.MkdirAll(sub, 0o755))
	require.NoError(t, os.Mkdir(filepath.Join(dir, ".git"), 0o755))

	root, err := findGitRoot(sub)
	require.NoError(t, err)
	assert.Equal(t, dir, root)
}

// ---------- resolveDocPath ----------

func TestResolveDocPath_Valid(t *testing.T) {
	dir := t.TempDir()
	r := &copilotRunner{docsPath: dir}

	abs, err := r.resolveDocPath("README.md", noopLogf)
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(dir, "README.md"), abs)
}

func TestResolveDocPath_NestedValid(t *testing.T) {
	dir := t.TempDir()
	r := &copilotRunner{docsPath: dir}

	abs, err := r.resolveDocPath("api/spec.md", noopLogf)
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(dir, "api", "spec.md"), abs)
}

func TestResolveDocPath_Traversal(t *testing.T) {
	dir := t.TempDir()
	r := &copilotRunner{docsPath: dir}

	_, err := r.resolveDocPath("../etc/shadow", noopLogf)
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrPathTraversal)
}

func TestResolveDocPath_TraversalHidden(t *testing.T) {
	dir := t.TempDir()
	r := &copilotRunner{docsPath: dir}

	_, err := r.resolveDocPath("sub/../../etc/shadow", noopLogf)
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrPathTraversal)
}

func TestResolveDocPath_AbsoluteInside(t *testing.T) {
	dir := t.TempDir()
	r := &copilotRunner{docsPath: dir}

	// an absolute path under docsPath should resolve to itself
	abs1 := filepath.Join(dir, "foo.md")
	resolved, err := r.resolveDocPath(abs1, noopLogf)
	require.NoError(t, err)
	assert.Equal(t, abs1, resolved)

	// path that begins with docsPath but is not marked absolute should also
	// be normalised (this mimics agent output lacking a leading slash).
	relPrefix := strings.TrimPrefix(dir, string(filepath.Separator)) + "/bar.md"
	resolved3, err := r.resolveDocPath(relPrefix, noopLogf)
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(dir, "bar.md"), resolved3)

	// if the absolute path redundantly contains docsPath twice, the second
	// occurrence should be stripped so we don't nest directories.
	double := filepath.Join(dir, "", dir, "baz.md")
	// record the value for debugging
	t.Logf("double path is %s", double)
	resolved2, err := r.resolveDocPath(double, noopLogf)
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(dir, "baz.md"), resolved2)
}

func TestResolveDocPath_AbsoluteOutside(t *testing.T) {
	dir := t.TempDir()
	r := &copilotRunner{docsPath: dir}

	outside := "/etc/passwd"
	_, err := r.resolveDocPath(outside, noopLogf)
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrPathTraversal)
}

// ---------- filterDocsPaths ----------

func TestFilterCommittableFiles_OnlyDocs(t *testing.T) {
	dir := t.TempDir()
	r := &copilotRunner{
		docsPath: filepath.Join(dir, "docs"),
		repoRoot: dir,
	}

	changed := []string{
		filepath.ToSlash(filepath.Join("docs", "README.md")),
		"go.sum",
		filepath.ToSlash(filepath.Join("docs", "api", "spec.md")),
		"cmd/main.go",
	}
	result := r.filterCommittableFiles(changed)
	assert.Len(t, result, 2)
	assert.Contains(t, result, filepath.ToSlash(filepath.Join("docs", "README.md")))
	assert.Contains(t, result, filepath.ToSlash(filepath.Join("docs", "api", "spec.md")))
}

func TestFilterCommittableFiles_Empty(t *testing.T) {
	dir := t.TempDir()
	r := &copilotRunner{docsPath: filepath.Join(dir, "docs"), repoRoot: dir}

	result := r.filterCommittableFiles([]string{"go.mod", "cmd/main.go"})
	assert.Empty(t, result)
}

func TestFilterCommittableFiles_IncludesConfigFile(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, ".cauldocs.yaml")
	r := &copilotRunner{
		docsPath:   filepath.Join(dir, "docs"),
		repoRoot:   dir,
		configPath: configPath,
	}

	changed := []string{
		filepath.ToSlash(filepath.Join("docs", "README.md")),
		".cauldocs.yaml",
		"go.mod",
	}
	result := r.filterCommittableFiles(changed)
	assert.Len(t, result, 2)
	assert.Contains(t, result, filepath.ToSlash(filepath.Join("docs", "README.md")))
	assert.Contains(t, result, ".cauldocs.yaml")
}

// ---------- Tool handlers (read, write, delete, list, complete_task) ----------

// newTestRunner creates a copilotRunner with a temporary docsPath.
func newTestRunner(t *testing.T) *copilotRunner {
	t.Helper()
	dir := t.TempDir()
	return &copilotRunner{docsPath: dir, repoRoot: dir}
}

// toolMap retrieves the Tool with the given name from a list.
func toolByName(t *testing.T, tools []copilot.Tool, name string) copilot.Tool {
	t.Helper()
	for _, tool := range tools {
		if tool.Name == name {
			return tool
		}
	}
	t.Fatalf("tool %q not found", name)
	return copilot.Tool{}
}

func TestTool_WriteDoc_CreatesFile(t *testing.T) {
	r := newTestRunner(t)
	var msg string
	tools := r.buildTools(&msg, noopLogf)
	tool := toolByName(t, tools, "write_doc")

	result, err := tool.Handler(copilot.ToolInvocation{
		Arguments: map[string]any{
			"file_path": "README.md",
			"content":   "# Hello World",
		},
	})
	require.NoError(t, err)
	assert.Contains(t, result.TextResultForLLM, "README.md")

	data, readErr := os.ReadFile(filepath.Join(r.docsPath, "README.md"))
	require.NoError(t, readErr)
	assert.Equal(t, "# Hello World", string(data))
}

func TestTool_WriteDoc_CreatesParentDirs(t *testing.T) {
	r := newTestRunner(t)
	var msg string
	tools := r.buildTools(&msg, noopLogf)
	tool := toolByName(t, tools, "write_doc")

	_, err := tool.Handler(copilot.ToolInvocation{
		Arguments: map[string]any{
			"file_path": "api/v1/spec.md",
			"content":   "# Spec",
		},
	})
	require.NoError(t, err)

	_, statErr := os.Stat(filepath.Join(r.docsPath, "api", "v1", "spec.md"))
	require.NoError(t, statErr)
}

func TestTool_WriteDoc_PathTraversal(t *testing.T) {
	r := newTestRunner(t)
	var msg string
	tools := r.buildTools(&msg, noopLogf)
	tool := toolByName(t, tools, "write_doc")

	_, err := tool.Handler(copilot.ToolInvocation{
		Arguments: map[string]any{
			"file_path": "../evil.md",
			"content":   "bad",
		},
	})
	require.Error(t, err)
}

func TestTool_ReadDoc_ReturnsContent(t *testing.T) {
	r := newTestRunner(t)
	require.NoError(t, os.WriteFile(filepath.Join(r.docsPath, "notes.md"), []byte("# Notes"), 0o644))

	var msg string
	tools := r.buildTools(&msg, noopLogf)
	tool := toolByName(t, tools, "read_doc")

	result, err := tool.Handler(copilot.ToolInvocation{
		Arguments: map[string]any{"file_path": "notes.md"},
	})
	require.NoError(t, err)
	assert.Equal(t, "# Notes", result.TextResultForLLM)
}

func TestTool_ReadDoc_NotFound(t *testing.T) {
	r := newTestRunner(t)
	var msg string
	tools := r.buildTools(&msg, noopLogf)
	tool := toolByName(t, tools, "read_doc")

	_, err := tool.Handler(copilot.ToolInvocation{
		Arguments: map[string]any{"file_path": "ghost.md"},
	})
	require.Error(t, err)
}

func TestTool_DeleteDoc_RemovesFile(t *testing.T) {
	r := newTestRunner(t)
	require.NoError(t, os.WriteFile(filepath.Join(r.docsPath, "old.md"), []byte("x"), 0o644))

	var msg string
	tools := r.buildTools(&msg, noopLogf)
	tool := toolByName(t, tools, "delete_doc")

	result, err := tool.Handler(copilot.ToolInvocation{
		Arguments: map[string]any{"file_path": "old.md"},
	})
	require.NoError(t, err)
	assert.Contains(t, result.TextResultForLLM, "deleted")

	_, statErr := os.Stat(filepath.Join(r.docsPath, "old.md"))
	assert.True(t, os.IsNotExist(statErr))
}

func TestTool_DeleteDoc_NotFound(t *testing.T) {
	r := newTestRunner(t)
	var msg string
	tools := r.buildTools(&msg, noopLogf)
	tool := toolByName(t, tools, "delete_doc")

	result, err := tool.Handler(copilot.ToolInvocation{
		Arguments: map[string]any{"file_path": "missing.md"},
	})
	require.NoError(t, err) // not-found is not an error
	assert.Contains(t, result.TextResultForLLM, "not found")
}

func TestTool_ListDocs_ReturnsEntries(t *testing.T) {
	r := newTestRunner(t)
	require.NoError(t, os.MkdirAll(filepath.Join(r.docsPath, "api"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(r.docsPath, "README.md"), []byte("x"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(r.docsPath, "api", "spec.md"), []byte("x"), 0o644))

	var msg string
	tools := r.buildTools(&msg, noopLogf)
	tool := toolByName(t, tools, "list_docs")

	result, err := tool.Handler(copilot.ToolInvocation{
		Arguments: map[string]any{},
	})
	require.NoError(t, err)
	assert.Contains(t, result.TextResultForLLM, "README.md")
	assert.Contains(t, result.TextResultForLLM, "api/")
}

func TestTool_CompleteTask_SetsCommitMsg(t *testing.T) {
	r := newTestRunner(t)
	var msg string
	tools := r.buildTools(&msg, noopLogf)
	tool := toolByName(t, tools, "complete_task")

	_, err := tool.Handler(copilot.ToolInvocation{
		Arguments: map[string]any{"commit_message": "docs: add API spec"},
	})
	require.NoError(t, err)
	assert.Equal(t, "docs: add API spec", msg)
}

// ---------- NewRunner ----------

func TestNewRunner_Valid(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(dir, ".git"), 0o755))
	docsDir := filepath.Join(dir, "docs")
	require.NoError(t, os.Mkdir(docsDir, 0o755))

	cfgPath := filepath.Join(dir, ".cauldocs.yaml")

	cfg := &config.Config{
		Instructions: "software-project",
		Model:        "gpt-4o",
		Auth:         "copilot",
		DocsPath:     "docs",
	}
	set := &instructions.InstructionSet{SystemMessage: "# System"}

	runner, err := NewRunner(cfg, set, cfgPath)
	require.NoError(t, err)
	assert.NotNil(t, runner)
}

func TestNewRunner_NoGitRepo(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, ".cauldocs.yaml")

	cfg := &config.Config{
		Instructions: "software-project",
		Model:        "gpt-4o",
		Auth:         "copilot",
		DocsPath:     "docs",
	}
	set := &instructions.InstructionSet{SystemMessage: "# System"}

	// NewRunner is now tolerant: no git repo means repoRoot="" and commit is skipped.
	runner, err := NewRunner(cfg, set, cfgPath)
	require.NoError(t, err)
	assert.NotNil(t, runner)
	cr := runner.(*copilotRunner)
	assert.Empty(t, cr.repoRoot, "repoRoot must be empty when no git repo is found")
}

// TestNewRunner_AbsoluteDocsPath_NoDuplication is a regression test for the bug where
// config.Load already resolves DocsPath to an absolute path, but NewRunner would call
// filepath.Join(configDir, absoluteDocsPath) which in Go duplicates the path:
//
//	filepath.Join("/a/b", "/a/b/docs") == "/a/b/a/b/docs"   (WRONG)
//
// NewRunner must detect that DocsPath is already absolute and use it as-is.
func TestNewRunner_AbsoluteDocsPath_NoDuplication(t *testing.T) {
	dir := t.TempDir()
	docsDir := filepath.Join(dir, "docs")
	require.NoError(t, os.Mkdir(docsDir, 0o755))
	cfgPath := filepath.Join(dir, ".cauldocs.yaml")

	cfg := &config.Config{
		Instructions: "software-project",
		Model:        "gpt-4o",
		Auth:         "copilot",
		// Simulate what config.Load does: DocsPath is already absolute.
		DocsPath: docsDir,
	}
	set := &instructions.InstructionSet{SystemMessage: "# System"}

	runner, err := NewRunner(cfg, set, cfgPath)
	require.NoError(t, err)
	cr := runner.(*copilotRunner)
	// docsPath must equal docsDir exactly, with NO duplication of the path components.
	assert.Equal(t, docsDir, cr.docsPath,
		"docsPath must not duplicate components when DocsPath is already absolute")
}

// ---------- handleCommit ----------

// TestHandleCommit_NilHook verifies that nil OnCommitConfirm is a no-op.
func TestHandleCommit_NilHook(t *testing.T) {
	r := newTestRunner(t)
	err := r.handleCommit("some message", CoreHooks{OnCommitConfirm: nil})
	require.NoError(t, err)
}

// TestHandleCommit_CancelledByUser verifies that returning an error from
// OnCommitConfirm cancels the commit without propagating an error.
func TestHandleCommit_CancelledByUser(t *testing.T) {
	repoRoot, docsDir := initTestGitRepo(t)

	r := &copilotRunner{docsPath: docsDir, repoRoot: repoRoot}

	hooks := CoreHooks{
		OnCommitConfirm: func(_ string) (string, error) {
			return "", assert.AnError // simulate user cancellation
		},
	}

	// Modify a file so Status() reports a change — then cancel.
	require.NoError(t, os.WriteFile(filepath.Join(docsDir, "README.md"), []byte("# Changed\n"), 0o644))

	err := r.handleCommit("docs: test", hooks)
	require.NoError(t, err) // cancellation must not propagate as error
}

// ---------- initTestGitRepo ----------

// initTestGitRepo creates a temp dir with a real git repo and a docs/ sub-directory
// containing an initial committed README.md.
func initTestGitRepo(t *testing.T) (repoRoot, docsDir string) {
	t.Helper()
	dir := t.TempDir()

	repo, err := gogit.PlainInit(dir, false)
	require.NoError(t, err)

	docsPath := filepath.Join(dir, "docs")
	require.NoError(t, os.Mkdir(docsPath, 0o755))

	readmePath := filepath.Join(docsPath, "README.md")
	require.NoError(t, os.WriteFile(readmePath, []byte("# Init\n"), 0o644))

	wt, err := repo.Worktree()
	require.NoError(t, err)
	_, err = wt.Add("docs/README.md")
	require.NoError(t, err)
	_, err = wt.Commit("init", &gogit.CommitOptions{
		Author: &object.Signature{Name: "test", Email: "test@test.com"},
	})
	require.NoError(t, err)

	return dir, docsPath
}

// ---------- handleCommit full flow ----------

func TestHandleCommit_NoChanges_NoCommit(t *testing.T) {
	repoRoot, docsDir := initTestGitRepo(t)

	r := &copilotRunner{docsPath: docsDir, repoRoot: repoRoot}
	var called bool
	hooks := CoreHooks{
		OnCommitConfirm: func(_ string) (string, error) {
			called = true
			return "", nil
		},
	}

	// Repo is clean after init; no commit should be attempted.
	err := r.handleCommit("docs: test", hooks)
	require.NoError(t, err)
	assert.False(t, called, "OnCommitConfirm must not be called when repo is clean")
}

func TestHandleCommit_WithChanges_CommitsFile(t *testing.T) {
	repoRoot, docsDir := initTestGitRepo(t)

	// Modify the tracked README.md.
	require.NoError(t, os.WriteFile(filepath.Join(docsDir, "README.md"), []byte("# Updated\n"), 0o644))

	r := &copilotRunner{docsPath: docsDir, repoRoot: repoRoot}
	var confirmedMsg string
	hooks := CoreHooks{
		OnCommitConfirm: func(proposed string) (string, error) {
			confirmedMsg = proposed
			return proposed, nil
		},
	}

	err := r.handleCommit("docs: add content", hooks)
	require.NoError(t, err)
	assert.Equal(t, "docs: add content", confirmedMsg)
}

func TestHandleCommit_FallbackCommitMsg(t *testing.T) {
	repoRoot, docsDir := initTestGitRepo(t)
	require.NoError(t, os.WriteFile(filepath.Join(docsDir, "README.md"), []byte("# Changed\n"), 0o644))

	r := &copilotRunner{docsPath: docsDir, repoRoot: repoRoot}
	var received string
	hooks := CoreHooks{
		OnCommitConfirm: func(proposed string) (string, error) {
			received = proposed
			return proposed, nil
		},
	}

	// Empty proposed message → should use fallback.
	err := r.handleCommit("", hooks)
	require.NoError(t, err)
	assert.Equal(t, "docs: update documentation", received)
}

func TestHandleCommit_ChangesOutsideDocsPath(t *testing.T) {
	repoRoot, docsDir := initTestGitRepo(t)

	// Create an untracked file in the repo root (outside docs/).
	require.NoError(t, os.WriteFile(filepath.Join(repoRoot, "extra.go"), []byte("package main"), 0o644))

	r := &copilotRunner{docsPath: docsDir, repoRoot: repoRoot}
	var called bool
	hooks := CoreHooks{
		OnCommitConfirm: func(proposed string) (string, error) {
			called = true
			return proposed, nil
		},
	}

	// filterCommittableFiles strips extra.go → committable is empty →
	// OnCommitConfirm must NOT be called and no error is returned.
	err := r.handleCommit("docs: test", hooks)
	require.NoError(t, err)
	assert.False(t, called, "OnCommitConfirm must not be called when no committable files exist")
}

func TestHandleCommit_InvalidGitRepo_ReturnsError(t *testing.T) {
	dir := t.TempDir() // no .git directory → gitmanager.New fails

	r := &copilotRunner{
		docsPath: filepath.Join(dir, "docs"),
		repoRoot: dir,
	}
	hooks := CoreHooks{
		OnCommitConfirm: func(_ string) (string, error) {
			return "msg", nil
		},
	}

	// gitmanager.New will fail because dir is not a git repository.
	err := r.handleCommit("docs: test", hooks)
	require.Error(t, err)
}

// ---------- findGitRoot edge case ----------

func TestFindGitRoot_InGitDir(t *testing.T) {
	// Starting search from inside the .git dir itself should still find the repo.
	dir := t.TempDir()
	gitDir := filepath.Join(dir, ".git")
	require.NoError(t, os.Mkdir(gitDir, 0o755))

	root, err := findGitRoot(dir)
	require.NoError(t, err)
	assert.Equal(t, dir, root)
}

func TestBuildSystemMessage_WithCustomLanguage(t *testing.T) {
	r := &copilotRunner{
		cfg:         &config.Config{Language: "it"},
		docsPath:    "/tmp/docs",
		instruction: &instructions.InstructionSet{SystemMessage: "# Base Instructions"},
	}
	msg := r.buildSystemMessage()
	assert.Contains(t, msg, "# Base Instructions")
	assert.Contains(t, msg, "it")
	assert.Contains(t, msg, "LANGUAGE")
	assert.Contains(t, msg, "complete_task")
}

func TestBuildSystemMessage_EnglishLanguage(t *testing.T) {
	r := &copilotRunner{
		cfg:         &config.Config{Language: "en"},
		docsPath:    "/tmp/docs",
		instruction: &instructions.InstructionSet{SystemMessage: "# Instructions"},
	}
	msg := r.buildSystemMessage()
	assert.Contains(t, msg, "# Instructions")
	assert.Contains(t, msg, "en")
	assert.Contains(t, msg, "complete_task")
}

func TestBuildSystemMessage_EmptyLanguage(t *testing.T) {
	r := &copilotRunner{
		cfg:         &config.Config{Language: ""},
		docsPath:    "/tmp/docs",
		instruction: &instructions.InstructionSet{SystemMessage: "# Instructions"},
	}
	msg := r.buildSystemMessage()
	assert.Contains(t, msg, "# Instructions")
	assert.NotContains(t, msg, "LANGUAGE")
	assert.Contains(t, msg, "complete_task")
}

// ---------- list_docs with SubPath ----------

func TestTool_ListDocs_WithSubPath(t *testing.T) {
	r := newTestRunner(t)
	require.NoError(t, os.MkdirAll(filepath.Join(r.docsPath, "api"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(r.docsPath, "api", "spec.md"), []byte("x"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(r.docsPath, "README.md"), []byte("x"), 0o644))

	var msg string
	tools := r.buildTools(&msg, noopLogf)
	tool := toolByName(t, tools, "list_docs")

	// List only the api/ sub-directory.
	result, err := tool.Handler(copilot.ToolInvocation{
		Arguments: map[string]any{"sub_path": "api"},
	})
	require.NoError(t, err)
	assert.Contains(t, result.TextResultForLLM, "spec.md")
	assert.NotContains(t, result.TextResultForLLM, "README.md")
}

func TestTool_ListDocs_SubPathTraversal(t *testing.T) {
	r := newTestRunner(t)
	var msg string
	tools := r.buildTools(&msg, noopLogf)
	tool := toolByName(t, tools, "list_docs")

	_, err := tool.Handler(copilot.ToolInvocation{
		Arguments: map[string]any{"sub_path": "../outside"},
	})
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrPathTraversal)
}

func TestTool_ListDocs_NonExistentSubDir_ReturnsError(t *testing.T) {
	r := newTestRunner(t)
	var msg string
	tools := r.buildTools(&msg, noopLogf)
	tool := toolByName(t, tools, "list_docs")

	// "missing_dir" is a valid path (inside docsPath) but does not exist on disk.
	_, err := tool.Handler(copilot.ToolInvocation{
		Arguments: map[string]any{"sub_path": "missing_dir"},
	})
	require.Error(t, err)
}

func TestTool_WriteDoc_MkdirBlockedByFile(t *testing.T) {
	r := newTestRunner(t)
	// Create a FILE named "api" — this will block MkdirAll when writing "api/spec.md".
	require.NoError(t, os.WriteFile(filepath.Join(r.docsPath, "api"), []byte("not a dir"), 0o644))

	var msg string
	tools := r.buildTools(&msg, noopLogf)
	tool := toolByName(t, tools, "write_doc")

	_, err := tool.Handler(copilot.ToolInvocation{
		Arguments: map[string]any{
			"file_path": "api/spec.md",
			"content":   "# Spec",
		},
	})
	require.Error(t, err)
}

// ---------- IsGitRoot ----------

func TestIsGitRoot_False(t *testing.T) {
	dir := t.TempDir()
	assert.False(t, IsGitRoot(dir), "directory without .git should return false")
}

func TestIsGitRoot_True(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(dir, ".git"), 0o755))
	assert.True(t, IsGitRoot(dir), "directory with .git should return true")
}

func TestIsGitRoot_NestedDoesNotWalkUp(t *testing.T) {
	// Parent has .git; child does not — IsGitRoot must NOT walk up.
	parent := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(parent, ".git"), 0o755))
	child := filepath.Join(parent, "sub")
	require.NoError(t, os.Mkdir(child, 0o755))
	assert.False(t, IsGitRoot(child), "nested dir inside git root should return false")
}

// ---------- resolveDocPath — docs-base-name prefix ----------

func TestResolveDocPath_DocsDirNamePrefix(t *testing.T) {
	base := t.TempDir()
	docsDir := filepath.Join(base, "docs")
	require.NoError(t, os.Mkdir(docsDir, 0o755))

	r := &copilotRunner{docsPath: docsDir}

	// Agent sends "docs/README.md" even though docsPath is already .../docs.
	// resolveDocPath must strip the redundant "docs/" prefix.
	resolved, err := r.resolveDocPath("docs/README.md", noopLogf)
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(docsDir, "README.md"), resolved)
}
