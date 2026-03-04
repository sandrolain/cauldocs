package config

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// validYAML returns a valid YAML config for tests.
func validYAML() string {
	return `instructions: software-project
model: gpt-4o
auth: copilot
docs_path: ./docs
`
}

// writeConfig writes a .cauldocs.yaml file in dir with the given content.
func writeConfig(t *testing.T, dir, content string) {
	t.Helper()
	path := filepath.Join(dir, ConfigFileName)
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
}

// ---------- Test Validate ----------

func TestValidate_Valid(t *testing.T) {
	cfg := &Config{
		Instructions: "software-project",
		Model:        "gpt-4o",
		Auth:         "copilot",
		DocsPath:     "./docs",
	}
	assert.NoError(t, cfg.Validate())
}

func TestValidate_MissingInstructions(t *testing.T) {
	cfg := &Config{Model: "gpt-4o", Auth: "copilot", DocsPath: "./docs"}
	assert.ErrorIs(t, cfg.Validate(), ErrMissingInstructions)
}

func TestValidate_ModelOptional(t *testing.T) {
	// Model is optional: can be resolved interactively at runtime
	cfg := &Config{Instructions: "wiki", Auth: "copilot", DocsPath: "./docs"}
	assert.NoError(t, cfg.Validate())
}

func TestValidate_MissingDocsPath(t *testing.T) {
	cfg := &Config{Instructions: "wiki", Model: "gpt-4o", Auth: "copilot"}
	assert.ErrorIs(t, cfg.Validate(), ErrMissingDocsPath)
}

func TestValidate_InvalidAuth(t *testing.T) {
	cfg := &Config{Instructions: "wiki", Model: "gpt-4o", Auth: "oauth", DocsPath: "./docs"}
	assert.ErrorIs(t, cfg.Validate(), ErrInvalidAuthType)
}

func TestValidate_AuthEmpty(t *testing.T) {
	cfg := &Config{Instructions: "wiki", Model: "gpt-4o", Auth: "", DocsPath: "./docs"}
	assert.ErrorIs(t, cfg.Validate(), ErrInvalidAuthType)
}

func TestValidate_ByokMissingProvider(t *testing.T) {
	cfg := &Config{Instructions: "wiki", Model: "gpt-4o", Auth: "byok", DocsPath: "./docs"}
	assert.ErrorIs(t, cfg.Validate(), ErrByokMissingProvider)
}

func TestValidate_ByokWithProvider(t *testing.T) {
	cfg := &Config{
		Instructions: "wiki",
		Model:        "gpt-4o",
		Auth:         "byok",
		DocsPath:     "./docs",
		Provider: &ProviderConfig{
			Type:      "openai",
			BaseURL:   "https://api.openai.com/v1",
			APIKeyEnv: "OPENAI_API_KEY",
		},
	}
	assert.NoError(t, cfg.Validate())
}

// ---------- Test Load ----------

func TestLoad_FindsInCurrentDir(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, validYAML())

	cfg, foundPath, err := Load(dir)
	require.NoError(t, err)
	assert.Equal(t, "software-project", cfg.Instructions)
	assert.Equal(t, "gpt-4o", cfg.Model)
	assert.Equal(t, "copilot", cfg.Auth)
	assert.Equal(t, "en", cfg.Language, "default language should be 'en'")
	assert.Equal(t, filepath.Join(dir, "docs"), cfg.DocsPath)
	assert.Equal(t, filepath.Join(dir, ConfigFileName), foundPath)
}

func TestLoad_FindsInParentDir(t *testing.T) {
	parent := t.TempDir()
	child := filepath.Join(parent, "sub", "dir")
	require.NoError(t, os.MkdirAll(child, 0o755))
	writeConfig(t, parent, validYAML())

	cfg, foundPath, err := Load(child)
	require.NoError(t, err)
	assert.Equal(t, "software-project", cfg.Instructions)
	assert.Equal(t, filepath.Join(parent, ConfigFileName), foundPath)
}

func TestLoad_NotFound(t *testing.T) {
	dir := t.TempDir()

	_, _, err := Load(dir)
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrConfigNotFound)
}

func TestLoad_AbsoluteDocsPath(t *testing.T) {
	dir := t.TempDir()
	absDocs := filepath.Join(dir, "absolute-docs")
	content := "instructions: wiki\nmodel: gpt-4o\nauth: copilot\ndocs_path: " + absDocs + "\n"
	writeConfig(t, dir, content)

	cfg, _, err := Load(dir)
	require.NoError(t, err)
	assert.Equal(t, absDocs, cfg.DocsPath)
}

func TestLoad_InvalidYAML(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ConfigFileName)
	require.NoError(t, os.WriteFile(path, []byte(":::invalid yaml:::"), 0o644))

	_, _, err := Load(dir)
	require.Error(t, err)
	assert.NotErrorIs(t, err, ErrConfigNotFound)
}

func TestLoad_InvalidConfig(t *testing.T) {
	dir := t.TempDir()
	// Missing docs_path field (required)
	content := "instructions: wiki\nmodel: gpt-4o\nauth: copilot\n"
	writeConfig(t, dir, content)

	_, _, err := Load(dir)
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrMissingDocsPath)
}

func TestLoad_RelativeStartDir(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, validYAML())

	origDir, err := os.Getwd()
	require.NoError(t, err)
	defer func() { _ = os.Chdir(origDir) }()
	require.NoError(t, os.Chdir(dir))

	cfg, _, err := Load(".")
	require.NoError(t, err)
	assert.Equal(t, "software-project", cfg.Instructions)
}

func TestLoad_ErrorIsNotErrConfigNotFound_OnReadError(t *testing.T) {
	dir := t.TempDir()
	// Create .cauldocs.yaml as a directory to force a read error
	entry := filepath.Join(dir, ConfigFileName)
	require.NoError(t, os.Mkdir(entry, 0o755))

	_, _, err := Load(dir)
	require.Error(t, err)
	assert.False(t, errors.Is(err, ErrConfigNotFound))
}

// ---------- Test Language ----------

func TestLoad_DefaultLanguage(t *testing.T) {
	dir := t.TempDir()
	// Config without language field
	writeConfig(t, dir, validYAML())

	cfg, _, err := Load(dir)
	require.NoError(t, err)
	assert.Equal(t, "en", cfg.Language)
}

func TestLoad_CustomLanguage(t *testing.T) {
	dir := t.TempDir()
	content := validYAML() + "language: it\n"
	writeConfig(t, dir, content)

	cfg, _, err := Load(dir)
	require.NoError(t, err)
	assert.Equal(t, "it", cfg.Language)
}

// ---------- Test CauldocsDir / EnsureCauldocsDir ----------

func TestCauldocsDir_ReturnsCorrectPath(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, ConfigFileName)
	got := CauldocsDir(configPath)
	assert.Equal(t, filepath.Join(dir, CauldocsDirName), got)
}

func TestEnsureCauldocsDir_CreatesDirectory(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, ConfigFileName)

	got, err := EnsureCauldocsDir(configPath)
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(dir, CauldocsDirName), got)

	fi, statErr := os.Stat(got)
	require.NoError(t, statErr)
	assert.True(t, fi.IsDir())
}

func TestEnsureCauldocsDir_Idempotent(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, ConfigFileName)

	_, err := EnsureCauldocsDir(configPath)
	require.NoError(t, err)
	// Calling a second time must not return an error.
	_, err = EnsureCauldocsDir(configPath)
	require.NoError(t, err)
}

func TestValidate_LanguageNotRequired(t *testing.T) {
	// Language is optional; Validate() must not fail when it is empty
	cfg := &Config{
		Instructions: "wiki",
		Model:        "gpt-4o",
		Auth:         "copilot",
		DocsPath:     "./docs",
		// Language intentionally empty — applyDefaults sets it later
	}
	assert.NoError(t, cfg.Validate())
}
