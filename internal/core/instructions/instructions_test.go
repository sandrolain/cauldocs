package instructions

import (
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newTestFS creates a fstest.MapFS with the given instruction sets.
func newTestFS(sets map[string]string) fstest.MapFS {
	m := fstest.MapFS{}
	for id, content := range sets {
		key := "instructions/" + id + "/instructions.md"
		m[key] = &fstest.MapFile{Data: []byte(content)}
	}
	return m
}

// ---------- Test EmbeddedLoader.Load ----------

func TestLoad_KnownSet(t *testing.T) {
	fsys := newTestFS(map[string]string{
		"software-project": "# Software Project\nRules for the project.",
	})
	loader := NewEmbeddedLoader(fsys, "")

	set, err := loader.Load("software-project")
	require.NoError(t, err)
	assert.Contains(t, set.SystemMessage, "# Software Project")
}

func TestLoad_UnknownSet(t *testing.T) {
	fsys := newTestFS(map[string]string{})
	loader := NewEmbeddedLoader(fsys, "")

	_, err := loader.Load("not-existing")
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrInstructionSetNotFound)
}

func TestLoad_MultipleSets(t *testing.T) {
	fsys := newTestFS(map[string]string{
		"wiki":     "# Wiki\nWiki rules.",
		"api-docs": "# API Docs\nAPI rules.",
	})
	loader := NewEmbeddedLoader(fsys, "")

	wiki, err := loader.Load("wiki")
	require.NoError(t, err)
	assert.Contains(t, wiki.SystemMessage, "# Wiki")

	api, err := loader.Load("api-docs")
	require.NoError(t, err)
	assert.Contains(t, api.SystemMessage, "# API Docs")
}

// ---------- Test composizione istruzioni custom ----------

func TestLoad_WithCustomInstructions(t *testing.T) {
	fsys := newTestFS(map[string]string{
		"wiki": "# Wiki Base\n",
	})

	// Create a project directory with .cauldocs/instructions.md
	projectDir := t.TempDir()
	customDir := filepath.Join(projectDir, ".cauldocs")
	require.NoError(t, os.MkdirAll(customDir, 0o755))
	customPath := filepath.Join(customDir, "instructions.md")
	require.NoError(t, os.WriteFile(customPath, []byte("## Custom\nCustom rules."), 0o644))

	loader := NewEmbeddedLoader(fsys, projectDir)
	set, err := loader.Load("wiki")
	require.NoError(t, err)
	assert.Contains(t, set.SystemMessage, "# Wiki Base")
	assert.Contains(t, set.SystemMessage, "## Custom")
	assert.Contains(t, set.SystemMessage, "---")
}

func TestLoad_CustomInstructionsNotPresent(t *testing.T) {
	fsys := newTestFS(map[string]string{
		"wiki": "# Wiki Base\n",
	})
	// projectDir senza .cauldocs/
	projectDir := t.TempDir()
	loader := NewEmbeddedLoader(fsys, projectDir)

	set, err := loader.Load("wiki")
	require.NoError(t, err)
	assert.Equal(t, "# Wiki Base", set.SystemMessage)
}

func TestLoad_EmptyProjectDir(t *testing.T) {
	fsys := newTestFS(map[string]string{
		"wiki": "# Wiki\n",
	})
	loader := NewEmbeddedLoader(fsys, "")

	set, err := loader.Load("wiki")
	require.NoError(t, err)
	assert.Equal(t, "# Wiki", set.SystemMessage)
}

func TestLoad_CustomInstructionsReadError(t *testing.T) {
	fsys := newTestFS(map[string]string{
		"wiki": "# Wiki\n",
	})
	projectDir := t.TempDir()
	// Create .cauldocs/instructions.md as a directory to force a read error
	custom := filepath.Join(projectDir, ".cauldocs", "instructions.md")
	require.NoError(t, os.MkdirAll(custom, 0o755))

	loader := NewEmbeddedLoader(fsys, projectDir)
	// A custom instructions read error must not prevent loading the base set
	set, err := loader.Load("wiki")
	require.NoError(t, err)
	// Base content is returned without the custom section
	assert.Contains(t, set.SystemMessage, "# Wiki")
}

// ---------- Test loadCustom directly ----------

func TestLoadCustom_FileExists(t *testing.T) {
	fsys := newTestFS(map[string]string{})
	projectDir := t.TempDir()
	customDir := filepath.Join(projectDir, ".cauldocs")
	require.NoError(t, os.MkdirAll(customDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(customDir, "instructions.md"), []byte("custom"), 0o644))

	loader := &EmbeddedLoader{fsys: fsys, projectDir: projectDir}
	content, err := loader.loadCustom()
	require.NoError(t, err)
	assert.Equal(t, "custom", content)
}

func TestLoadCustom_FileNotExists(t *testing.T) {
	fsys := newTestFS(map[string]string{})
	loader := &EmbeddedLoader{fsys: fsys, projectDir: t.TempDir()}

	content, err := loader.loadCustom()
	require.NoError(t, err)
	assert.Empty(t, content)
}

func TestLoadCustom_EmptyProjectDir(t *testing.T) {
	fsys := newTestFS(map[string]string{})
	loader := &EmbeddedLoader{fsys: fsys, projectDir: ""}

	content, err := loader.loadCustom()
	require.NoError(t, err)
	assert.Empty(t, content)
}
