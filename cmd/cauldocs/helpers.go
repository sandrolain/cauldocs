package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"cauldocs/internal/core"
	"cauldocs/internal/core/config"
	"cauldocs/internal/core/extractor"
	"cauldocs/internal/tui"

	"github.com/charmbracelet/huh"
	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"gopkg.in/yaml.v3"
)

// wrapAsDocContent wraps raw user-supplied text in an explicit integration
// request so the agent always treats it as content to be incorporated into
// the project documentation — regardless of whether it arrived from stdin,
// a file, or a CLI prompt.
func wrapAsDocContent(raw string) string {
	return "Integrate the following information into the project documentation." +
		" Add it to existing files or create new ones as most appropriate, following" +
		" the structure and conventions already in use:\n\n" + raw
}

// loadConfig resolves and loads the .cauldocs.yaml configuration.
// If flagConfig is set, it searches from that directory (or the directory
// containing the given file path).
func loadConfig() (*config.Config, string, error) {
	startDir := ""
	if flagConfig != "" {
		fi, err := os.Stat(flagConfig)
		if err == nil && fi.IsDir() {
			startDir = flagConfig
		} else {
			startDir = filepath.Dir(flagConfig)
		}
	} else {
		cwd, err := os.Getwd()
		if err != nil {
			return nil, "", fmt.Errorf("getting working directory: %w", err)
		}
		startDir = cwd
	}

	cfg, configPath, err := config.Load(startDir)
	if err != nil {
		if errors.Is(err, config.ErrConfigNotFound) {
			return nil, "", fmt.Errorf("config not found (run 'cauldocs init' to create one): %w", err)
		}
		return nil, "", fmt.Errorf("loading config: %w", err)
	}
	return cfg, configPath, nil
}

// ensureGitRepo checks whether dir itself is the root of a git repository
// (i.e. dir/.git exists). If not, the user is prompted to initialise one.
func ensureGitRepo(ctx context.Context, dir string) error {
	if core.IsGitRoot(dir) {
		return nil
	}

	fmt.Println()
	fmt.Printf("⚠  No git repository found in %s\n", dir)
	fmt.Println()

	var doInit bool
	formErr := huh.NewForm(
		huh.NewGroup(
			huh.NewConfirm().
				Title("Initialise a new git repository in the working directory?").
				Value(&doInit),
		),
	).RunWithContext(ctx)
	if formErr != nil {
		if errors.Is(formErr, huh.ErrUserAborted) {
			return nil
		}
		return fmt.Errorf("git init prompt: %w", formErr)
	}

	if !doInit {
		fmt.Println("Skipping git init. Changes will NOT be committed automatically.")
		return nil
	}

	branchName := "main"
	branchErr := huh.NewForm(
		huh.NewGroup(
			huh.NewInput().
				Title("Default branch name").
				Value(&branchName),
		),
	).RunWithContext(ctx)
	if branchErr != nil {
		if errors.Is(branchErr, huh.ErrUserAborted) {
			return nil
		}
		return fmt.Errorf("branch name prompt: %w", branchErr)
	}
	if branchName == "" {
		branchName = "main"
	}

	repo, initErr := gogit.PlainInit(dir, false)
	if initErr != nil {
		return fmt.Errorf("git init: %w", initErr)
	}
	headRef := plumbing.NewSymbolicReference(
		plumbing.HEAD,
		plumbing.NewBranchReferenceName(branchName),
	)
	if refErr := repo.Storer.SetReference(headRef); refErr != nil {
		return fmt.Errorf("setting default branch %q: %w", branchName, refErr)
	}
	fmt.Printf("Initialised empty git repository in %s (branch: %s)\n", dir, branchName)
	return nil
}

// ensureGitIgnore checks whether projectDir/.gitignore contains an entry for
// ".cauldocs". If the entry is missing (or the file does not exist), the user
// is prompted to create/update the file.
func ensureGitIgnore(ctx context.Context, dir string) error {
	const entry = ".cauldocs"
	gitignorePath := filepath.Join(dir, ".gitignore")

	data, readErr := os.ReadFile(gitignorePath)
	if readErr != nil && !os.IsNotExist(readErr) {
		return fmt.Errorf("reading .gitignore: %w", readErr)
	}

	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == entry {
			return nil
		}
	}

	fmt.Println()
	fileExists := readErr == nil
	title := "Add \".cauldocs\" to .gitignore?"
	if !fileExists {
		title = "Create .gitignore and add \".cauldocs\" entry?"
	}

	var doAdd bool
	formErr := huh.NewForm(
		huh.NewGroup(
			huh.NewConfirm().
				Title(title).
				Value(&doAdd),
		),
	).RunWithContext(ctx)
	if formErr != nil {
		if errors.Is(formErr, huh.ErrUserAborted) {
			return nil
		}
		return fmt.Errorf(".gitignore prompt: %w", formErr)
	}
	if !doAdd {
		return nil
	}

	var newContent string
	if fileExists {
		s := string(data)
		if len(s) > 0 && !strings.HasSuffix(s, "\n") {
			s += "\n"
		}
		newContent = s + entry + "\n"
	} else {
		newContent = entry + "\n"
	}

	if err := os.WriteFile(gitignorePath, []byte(newContent), 0o644); err != nil {
		return fmt.Errorf("writing .gitignore: %w", err)
	}
	fmt.Printf(".gitignore updated with %q entry.\n", entry)
	return nil
}

// isStdinPiped reports whether stdin is connected to a pipe or a file
// (i.e. not an interactive terminal).
func isStdinPiped() bool {
	fi, err := os.Stdin.Stat()
	if err != nil {
		return false
	}
	return (fi.Mode() & os.ModeCharDevice) == 0
}

// readPromptFile reads the prompt from path.
// Pass "-" to read from stdin instead of a file.
func readPromptFile(path string) (string, error) {
	var data []byte
	var err error
	if path == "-" {
		data, err = io.ReadAll(os.Stdin)
	} else {
		data, err = os.ReadFile(path)
	}
	if err != nil {
		return "", fmt.Errorf("reading prompt file: %w", err)
	}
	return strings.TrimSpace(string(data)), nil
}

// readOrExtractFile reads a file as plain text or, if the extension requires it,
// offers the user a choice of extractor and converts the content to Markdown.
// Stdin ("-") is always passed through as plain text.
func readOrExtractFile(ctx context.Context, path string, cfg *config.Config) (string, error) {
	// Stdin is always plain text.
	if path == "-" {
		return readPromptFile(path)
	}

	// Resolve absolute path for extractor invocations.
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("resolving file path: %w", err)
	}

	// Check whether extraction is needed for this file extension.
	if !extractor.NeedsExtraction(abs) {
		return readPromptFile(path)
	}

	// Retrieve extractor config (may be nil).
	var doclingPath, pandocPath string
	if cfg.Extractors != nil {
		doclingPath = cfg.Extractors.DoclingPath
		pandocPath = cfg.Extractors.PandocPath
	}

	// Build composite extractor and find candidates for the extension.
	comp := extractor.Detect(doclingPath, pandocPath)
	ext := extractor.ExtensionOf(abs)
	candidates := comp.CandidatesFor(ext)

	// Skip confirmation if config says so.
	skipConfirm := cfg.Extractors != nil && !cfg.Extractors.ConfirmExtraction()
	var chosen extractor.TextExtractor
	if skipConfirm {
		if len(candidates) == 0 {
			return "", fmt.Errorf("%w for file %q", extractor.ErrUnsupportedFormat, path)
		}
		chosen = candidates[0]
	} else {
		chosen, err = tui.SelectExtractor(ctx, filepath.Base(path), candidates)
		if err != nil {
			return "", err
		}
		if chosen == nil {
			// User cancelled — return empty string (mix will exit cleanly).
			return "", nil
		}
	}

	tui.ShowExtractionStart(chosen.Name(), filepath.Base(path))
	content, err := chosen.Extract(ctx, abs)
	if err != nil {
		return "", fmt.Errorf("extracting %q: %w", path, err)
	}
	tui.ShowExtractionDone(filepath.Base(path), len([]rune(content)))

	return content, nil
}

// resolveModel ensures cfg.Model is set to a model that actually exists in the
// Copilot model catalogue. It uses a local cache (in .cauldocs/models-cache.json,
// TTL 24 h) to avoid hitting the network on every run.
func resolveModel(ctx context.Context, cfg *config.Config, configPath string) error {
	if flagModel != "" {
		cfg.Model = flagModel
		return nil
	}

	cauldocsDir, dirErr := config.EnsureCauldocsDir(configPath)

	var entries []cachedModelEntry
	cacheHit := false
	if dirErr == nil {
		if cached, cacheErr := loadModelsCache(cauldocsDir); cacheErr == nil && cached != nil {
			entries = cached
			cacheHit = true
		}
	}

	if !cacheHit {
		fmt.Println()
		fmt.Print("Fetching available models… ")

		models, err := core.ListAvailableModels(ctx)
		if err != nil {
			fmt.Println("⚠ " + err.Error())
			if cfg.Model == "" {
				return fmt.Errorf("could not fetch model list and no model is set in config: %w", err)
			}
			return nil
		}
		fmt.Printf("found %d model(s).\n", len(models))

		for _, m := range models {
			entries = append(entries, toCachedEntry(m))
		}
		if dirErr == nil {
			_ = saveModelsCache(cauldocsDir, models)
		}
	}

	if cfg.Model != "" {
		for _, e := range entries {
			if e.ID == cfg.Model {
				return nil
			}
		}
		if !cacheHit {
			fmt.Printf("⚠  Model %q is not in the available model list — please choose one.\n", cfg.Model)
		} else {
			fmt.Printf("\n⚠  Model %q is not in the available model list — please choose one.\n", cfg.Model)
		}
	}

	opts := make([]huh.Option[string], 0, len(entries))
	for _, e := range entries {
		label := e.Name
		if e.HasBilling {
			label = fmt.Sprintf("%s  (×%.1f)", e.Name, e.BillingMultiplier)
		}
		if e.PolicyState != "" && e.PolicyState != "enabled" {
			label += "  [" + e.PolicyState + "]"
		}
		opts = append(opts, huh.NewOption(label, e.ID))
	}

	var chosen string
	formErr := huh.NewForm(
		huh.NewGroup(
			huh.NewSelect[string]().
				Title("Choose a model").
				Options(opts...).
				Value(&chosen),
		),
	).RunWithContext(ctx)
	if formErr != nil {
		if errors.Is(formErr, huh.ErrUserAborted) {
			return fmt.Errorf("model selection aborted")
		}
		return fmt.Errorf("model selection: %w", formErr)
	}
	cfg.Model = chosen

	var saveModel bool
	_ = huh.NewForm(
		huh.NewGroup(
			huh.NewConfirm().
				Title(fmt.Sprintf("Save model %q to .cauldocs.yaml?", chosen)).
				Value(&saveModel),
		),
	).RunWithContext(ctx)
	if saveModel {
		if err := updateConfigModel(configPath, chosen); err != nil {
			fmt.Printf("⚠  Could not save model to config: %v\n", err)
		} else {
			fmt.Printf("Model %q saved to .cauldocs.yaml\n", chosen)
		}
	}

	return nil
}

// updateConfigModel reads .cauldocs.yaml, updates the model field, and writes it back.
// All other fields are preserved.
func updateConfigModel(configPath, modelID string) error {
	data, err := os.ReadFile(configPath)
	if err != nil {
		return fmt.Errorf("reading config: %w", err)
	}
	var raw map[string]interface{}
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return fmt.Errorf("parsing config: %w", err)
	}
	raw["model"] = modelID
	updated, err := yaml.Marshal(raw)
	if err != nil {
		return fmt.Errorf("marshalling config: %w", err)
	}
	if err := os.WriteFile(configPath, updated, 0o644); err != nil {
		return fmt.Errorf("writing config: %w", err)
	}
	return nil
}
