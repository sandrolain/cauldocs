package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// ConfigFileName is the name of the configuration file searched up the directory tree.
const ConfigFileName = ".cauldocs.yaml"

// Sentinel errors exposed by the package.
var (
	ErrConfigNotFound      = errors.New(".cauldocs.yaml configuration file not found")
	ErrInvalidAuthType     = errors.New("invalid auth type: use 'copilot' or 'byok'")
	ErrMissingDocsPath     = errors.New("docs_path is required")
	ErrMissingModel        = errors.New("model is required")
	ErrMissingInstructions = errors.New("instructions is required")
	ErrByokMissingProvider = errors.New("provider is required when auth is 'byok'")
)

// ProviderConfig holds BYOK (Bring Your Own Key) provider settings.
type ProviderConfig struct {
	Type      string `yaml:"type"`
	BaseURL   string `yaml:"base_url"`
	APIKeyEnv string `yaml:"api_key_env"`
}

// ExtractorsConfig configures the external text-extraction tools (docling, pandoc).
type ExtractorsConfig struct {
	// Prefer is the name of the extractor to prefer when both support a format.
	// Allowed values: "docling", "pandoc", "auto" (default: "auto").
	Prefer string `yaml:"prefer,omitempty"`
	// DoclingPath is the path to the docling binary (default: "docling", searched in PATH).
	DoclingPath string `yaml:"docling_path,omitempty"`
	// PandocPath is the path to the pandoc binary (default: "pandoc", searched in PATH).
	PandocPath string `yaml:"pandoc_path,omitempty"`
	// Confirm controls whether the user is asked to confirm before extraction.
	// Defaults to true. Set to false for non-interactive pipelines.
	Confirm *bool `yaml:"confirm,omitempty"`
}

// ConfirmExtraction returns true if the user should be asked to confirm before extraction.
func (e *ExtractorsConfig) ConfirmExtraction() bool {
	if e == nil || e.Confirm == nil {
		return true
	}
	return *e.Confirm
}

// Config represents the project configuration loaded from .cauldocs.yaml.
type Config struct {
	Instructions string `yaml:"instructions"`
	Model        string `yaml:"model,omitempty"`
	Auth         string `yaml:"auth"`
	DocsPath     string `yaml:"docs_path"`
	// Language is the BCP-47 language tag used by the agent when creating documents.
	// Defaults to "en" if not specified.
	Language string `yaml:"language,omitempty"`
	// CommitLanguage is the BCP-47 language tag for git commit messages.
	// Defaults to "en" if not specified.
	CommitLanguage string          `yaml:"commit_language,omitempty"`
	Provider       *ProviderConfig `yaml:"provider,omitempty"`
	// ProjectDescription is an optional free-text description of the project injected
	// into the agent system message as a "## Project Context" section.
	// For longer descriptions, use the .cauldocs/project.md file instead.
	ProjectDescription string `yaml:"project_description,omitempty"`
	// Extractors configures the external text-extraction tools.
	Extractors *ExtractorsConfig `yaml:"extractors,omitempty"`
	// Debug enables verbose diagnostic logging (tool calls, permission requests, session events).
	// Can also be activated at runtime with the --debug CLI flag.
	Debug bool `yaml:"debug,omitempty"`
	// LogFile is an optional path where debug logs are written in addition to stderr.
	// Relative paths are resolved from the directory containing .cauldocs.yaml.
	LogFile string `yaml:"log_file,omitempty"`
	// AgentTimeout is the maximum seconds to wait for the agent to complete a task.
	// Defaults to 300 (5 minutes). Increase for complex prompts or slow networks.
	AgentTimeout int `yaml:"agent_timeout,omitempty"`
	// AuditMaxQuestions is the maximum number of questions the agent may propose
	// during an interactive audit session. Defaults to 10.
	AuditMaxQuestions int `yaml:"audit_max_questions,omitempty"`
}

// Load searches for .cauldocs.yaml starting from startDir and walking up parent
// directories until the filesystem root. Returns ErrConfigNotFound if no config is found.
// The second return value is the absolute path of the found file.
func Load(startDir string) (*Config, string, error) {
	dir, err := filepath.Abs(startDir)
	if err != nil {
		return nil, "", fmt.Errorf("resolving path: %w", err)
	}

	for {
		candidate := filepath.Join(dir, ConfigFileName)
		data, readErr := os.ReadFile(candidate)
		if readErr == nil {
			cfg, parseErr := parse(data)
			if parseErr != nil {
				return nil, "", fmt.Errorf("parsing %s: %w", candidate, parseErr)
			}
			// Resolve docs_path relative to the directory containing the config file.
			if !filepath.IsAbs(cfg.DocsPath) {
				cfg.DocsPath = filepath.Join(dir, cfg.DocsPath)
			}
			return cfg, candidate, nil
		}
		if !os.IsNotExist(readErr) {
			return nil, "", fmt.Errorf("reading %s: %w", candidate, readErr)
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			// Reached filesystem root.
			break
		}
		dir = parent
	}

	return nil, "", ErrConfigNotFound
}

// parse unmarshals YAML content into a Config and validates it.
// It also applies default values for optional fields.
func parse(data []byte) (*Config, error) {
	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("unmarshal yaml: %w", err)
	}
	cfg.applyDefaults()
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// applyDefaults fills optional fields with their default values.
func (c *Config) applyDefaults() {
	if c.Language == "" {
		c.Language = "en"
	}
	if c.CommitLanguage == "" {
		c.CommitLanguage = "en"
	}
	if c.AgentTimeout <= 0 {
		c.AgentTimeout = 300
	}
	if c.AuditMaxQuestions <= 0 {
		c.AuditMaxQuestions = 10
	}
}

// Validate checks that all required fields are present and have valid values.
func (c *Config) Validate() error {
	if c.Instructions == "" {
		return ErrMissingInstructions
	}
	// Model is optional here: it can be selected interactively at startup.
	if c.DocsPath == "" {
		return ErrMissingDocsPath
	}
	if c.Auth != "copilot" && c.Auth != "byok" {
		return ErrInvalidAuthType
	}
	if c.Auth == "byok" && c.Provider == nil {
		return ErrByokMissingProvider
	}
	return nil
}

// CauldocsDirName is the name of the tool working directory created alongside .cauldocs.yaml.
const CauldocsDirName = ".cauldocs"

// CauldocsDir returns the absolute path of the .cauldocs tool directory,
// which is always located next to the .cauldocs.yaml config file.
func CauldocsDir(configPath string) string {
	return filepath.Join(filepath.Dir(configPath), CauldocsDirName)
}

// EnsureCauldocsDir creates the .cauldocs directory (and any parents) if it
// does not already exist, then returns its absolute path.
func EnsureCauldocsDir(configPath string) (string, error) {
	dir := CauldocsDir(configPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("creating %s dir: %w", CauldocsDirName, err)
	}
	return dir, nil
}
