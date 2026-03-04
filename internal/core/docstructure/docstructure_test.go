package docstructure

import (
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---------- Test Parse ----------

func TestParse_ValidYAML(t *testing.T) {
	yaml := `
entries:
  - path: README.md
    template: "# Project\n"
  - path: docs/
  - path: docs/architecture.md
`
	sf, err := Parse([]byte(yaml))
	require.NoError(t, err)
	assert.Len(t, sf.Entries, 3)
	assert.Equal(t, "README.md", sf.Entries[0].Path)
	assert.Equal(t, "# Project\n", sf.Entries[0].Template)
	assert.Equal(t, "docs/", sf.Entries[1].Path)
}

func TestParse_InvalidYAML(t *testing.T) {
	// yaml.v3 returns an error on invalid mapping indentation (tab character).
	_, err := Parse([]byte("entries:\n\t- path: README.md"))
	require.Error(t, err)
}

func TestParse_EmptyEntries(t *testing.T) {
	sf, err := Parse([]byte("entries: []"))
	require.NoError(t, err)
	assert.Empty(t, sf.Entries)
}

// ---------- Test ParseFromFS ----------

func TestParseFromFS_Valid(t *testing.T) {
	fsys := fstest.MapFS{
		"structure.yaml": {Data: []byte("entries:\n  - path: README.md\n")},
	}
	sf, err := ParseFromFS(fsys, "structure.yaml")
	require.NoError(t, err)
	assert.Len(t, sf.Entries, 1)
}

func TestParseFromFS_FileNotFound(t *testing.T) {
	fsys := fstest.MapFS{}
	_, err := ParseFromFS(fsys, "missing.yaml")
	require.Error(t, err)
}

// ---------- Test MissingEntries ----------

func TestMissingEntries_AllMissing(t *testing.T) {
	dir := t.TempDir()
	sf := &StructureFile{
		Entries: []Entry{
			{Path: "README.md"},
			{Path: "docs/"},
		},
	}
	missing, err := MissingEntries(sf, dir)
	require.NoError(t, err)
	assert.Len(t, missing, 2)
}

func TestMissingEntries_SomePresent(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "README.md"), []byte("# Hi"), 0o644))
	sf := &StructureFile{
		Entries: []Entry{
			{Path: "README.md"},
			{Path: "CHANGELOG.md"},
		},
	}
	missing, err := MissingEntries(sf, dir)
	require.NoError(t, err)
	assert.Len(t, missing, 1)
	assert.Equal(t, "CHANGELOG.md", missing[0].Path)
}

func TestMissingEntries_AllPresent(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "README.md"), []byte("x"), 0o644))
	sf := &StructureFile{
		Entries: []Entry{{Path: "README.md"}},
	}
	missing, err := MissingEntries(sf, dir)
	require.NoError(t, err)
	assert.Empty(t, missing)
}

// ---------- Test Scaffold ----------

func TestScaffold_CreatesFiles(t *testing.T) {
	dir := t.TempDir()
	sf := &StructureFile{
		Entries: []Entry{
			{Path: "README.md", Template: "# Project\n"},
			{Path: "docs/"},
		},
	}
	count, err := Scaffold(sf, dir)
	require.NoError(t, err)
	assert.Equal(t, 1, count) // only README.md counts (directories do not)

	content, err := os.ReadFile(filepath.Join(dir, "README.md"))
	require.NoError(t, err)
	assert.Equal(t, "# Project\n", string(content))

	info, err := os.Stat(filepath.Join(dir, "docs"))
	require.NoError(t, err)
	assert.True(t, info.IsDir())
}

func TestScaffold_SkipsExistingFiles(t *testing.T) {
	dir := t.TempDir()
	existing := filepath.Join(dir, "README.md")
	require.NoError(t, os.WriteFile(existing, []byte("existing"), 0o644))

	sf := &StructureFile{
		Entries: []Entry{{Path: "README.md", Template: "# New\n"}},
	}
	count, err := Scaffold(sf, dir)
	require.NoError(t, err)
	assert.Equal(t, 0, count)

	content, err := os.ReadFile(existing)
	require.NoError(t, err)
	assert.Equal(t, "existing", string(content), "il file esistente non deve essere sovrascritto")
}

func TestScaffold_CreatesNestedDirs(t *testing.T) {
	dir := t.TempDir()
	sf := &StructureFile{
		Entries: []Entry{
			{Path: "a/b/c.md", Template: "# C"},
		},
	}
	_, err := Scaffold(sf, dir)
	require.NoError(t, err)
	_, err = os.Stat(filepath.Join(dir, "a", "b", "c.md"))
	require.NoError(t, err)
}

func TestScaffold_RejectsPathTraversal(t *testing.T) {
	dir := t.TempDir()
	sf := &StructureFile{
		Entries: []Entry{{Path: "../escape.md"}},
	}
	_, err := Scaffold(sf, dir)
	require.Error(t, err)
}

// ---------- Test IsAllowedPath ----------

func TestIsAllowedPath_Inside(t *testing.T) {
	base := "/docs"
	assert.True(t, IsAllowedPath(base, "/docs/readme.md"))
	assert.True(t, IsAllowedPath(base, "/docs/sub/file.md"))
	assert.True(t, IsAllowedPath(base, "/docs"))
}

func TestIsAllowedPath_Outside(t *testing.T) {
	base := "/docs"
	assert.False(t, IsAllowedPath(base, "/etc/passwd"))
	assert.False(t, IsAllowedPath(base, "/docs-extra/file.md"))
	assert.False(t, IsAllowedPath(base, "/"))
}

func TestIsAllowedPath_TraversalAttack(t *testing.T) {
	base := "/docs"
	assert.False(t, IsAllowedPath(base, "/docs/../etc/passwd"))
}

func TestIsAllowedPath_WithTrailingSeparator(t *testing.T) {
	base := "/docs/"
	assert.True(t, IsAllowedPath(base, "/docs/file.md"))
	assert.False(t, IsAllowedPath(base, "/etc/file.md"))
}
