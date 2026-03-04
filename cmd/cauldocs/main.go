package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	rootpkg "cauldocs"
	"cauldocs/internal/core"
	"cauldocs/internal/core/config"
	"cauldocs/internal/core/docstructure"
	"cauldocs/internal/core/instructions"
	"cauldocs/internal/tui"

	"github.com/charmbracelet/huh"
	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

var (
	flagConfig      string
	flagInteractive bool
	flagModel       string
	flagDebug       bool
	flagFile        string // path to file containing the prompt; "-" reads from stdin
)

func main() {
	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

var rootCmd = &cobra.Command{
	Use:   "cauldocs [prompt]",
	Short: "Agentic documentation manager powered by GitHub Copilot",
	Long: `cauldocs ("cauldron" + "docs") helps you maintain project documentation.

Throw in raw information and the agent figures out where it belongs, writes
it up in the right Markdown files, and commits the result.`,
	Args:         cobra.ArbitraryArgs,
	SilenceUsage: true,
	RunE:         runRoot,
}

func init() {
	rootCmd.PersistentFlags().StringVarP(&flagConfig, "config", "c", "", "path to .cauldocs.yaml (auto-detected by default)")
	rootCmd.PersistentFlags().BoolVarP(&flagInteractive, "interactive", "i", false, "start interactive (chat-loop) mode")
	rootCmd.PersistentFlags().StringVarP(&flagModel, "model", "m", "", "override model specified in config")
	rootCmd.PersistentFlags().BoolVarP(&flagDebug, "debug", "d", false, "enable verbose debug logging (overrides config debug field)")
	rootCmd.PersistentFlags().StringVarP(&flagFile, "file", "f", "", "read prompt from file (use - for stdin)")

	rootCmd.AddCommand(initCmd)
	rootCmd.AddCommand(statusCmd)
}

// runRoot handles:
//
//	cauldocs -i              → interactive loop
//	cauldocs "some prompt"   → single-shot with inline prompt
//	cauldocs                 → single-shot with huh prompt
func runRoot(cmd *cobra.Command, args []string) error {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	cfg, configPath, err := loadConfig()
	if err != nil {
		return err
	}
	if flagModel != "" {
		cfg.Model = flagModel
	}

	// debug is true if set in config OR via --debug flag.
	debug := cfg.Debug || flagDebug

	// Resolve log_file path relative to the config directory.
	var logFilePath string
	if cfg.LogFile != "" {
		if filepath.IsAbs(cfg.LogFile) {
			logFilePath = cfg.LogFile
		} else {
			logFilePath = filepath.Join(filepath.Dir(configPath), cfg.LogFile)
		}
	}

	// Open log file if configured (appends, creates if missing).
	var logFile *os.File
	if logFilePath != "" {
		var err error
		logFile, err = os.OpenFile(logFilePath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			return fmt.Errorf("opening log file %s: %w", logFilePath, err)
		}
		defer logFile.Close() //nolint:errcheck
	}

	projectDir := filepath.Dir(configPath)

	// Resolve model: verify config model is available, or let the user pick one.
	if err := resolveModel(ctx, cfg, configPath); err != nil {
		return err
	}

	// Ensure the working directory (where .cauldocs.yaml lives) is a git repository.
	// NOTE: ensureGitRepo is called AFTER resolveModel so model selection forms
	// are shown before possibly showing the git-init prompt.
	// If not, offer to initialise one. If the user declines, the agent still runs
	// but the commit step is silently skipped.
	if err := ensureGitRepo(ctx, projectDir); err != nil {
		return err
	}

	// Ensure .cauldocs is listed in .gitignore.
	if err := ensureGitIgnore(ctx, projectDir); err != nil {
		return err
	}

	loader := instructions.NewEmbeddedLoader(rootpkg.InstructionsFS, projectDir)
	set, err := loader.Load(cfg.Instructions)
	if err != nil {
		return fmt.Errorf("loading instructions: %w", err)
	}

	runner, err := core.NewRunner(cfg, set, configPath)
	if err != nil {
		return fmt.Errorf("creating runner: %w", err)
	}

	// Resolve docs_path to an absolute path for the TUI file tree.
	docsAbsPath := func() string {
		fromSlash := filepath.FromSlash(cfg.DocsPath)
		if filepath.IsAbs(fromSlash) {
			return filepath.Clean(fromSlash)
		}
		return filepath.Clean(filepath.Join(projectDir, fromSlash))
	}()

	if flagInteractive {
		return tui.RunInteractive(ctx, runner, cfg, docsAbsPath, debug, logFile)
	}

	var prompt string
	switch {
	case flagFile != "":
		// --file <path> or --file - : read prompt from file / stdin
		p, err := readPromptFile(flagFile)
		if err != nil {
			return err
		}
		prompt = p
	case len(args) > 0:
		// Inline prompt supplied as command-line arguments.
		prompt = strings.Join(args, " ")
	case isStdinPiped():
		// stdin is a pipe — read the prompt from it automatically.
		data, err := io.ReadAll(os.Stdin)
		if err != nil {
			return fmt.Errorf("reading stdin: %w", err)
		}
		prompt = strings.TrimSpace(string(data))
	default:
		// No prompt given: start the interactive TUI so the user can type.
		return tui.RunInteractive(ctx, runner, cfg, docsAbsPath, debug, logFile)
	}

	if prompt == "" {
		return nil
	}

	// Apply agent timeout: context.DeadlineExceeded from SendAndWait is wrapped
	// as a user-friendly error in runner.Run. Default: 300 s, configurable via agent_timeout.
	runCtx, runCancel := context.WithTimeout(ctx, time.Duration(cfg.AgentTimeout)*time.Second)
	defer runCancel()

	return tui.RunProgram(runCtx, runner, cfg, docsAbsPath, prompt, debug, logFile)
}

// loadConfig resolves and loads the .cauldocs.yaml configuration.
// If flagConfig is set, it searches from that directory (or the directory
// containing the given file path).
func loadConfig() (*config.Config, string, error) {
	startDir := ""
	if flagConfig != "" {
		// Accept either a directory or a direct file path.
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
// (i.e. dir/.git exists). Being nested inside a parent git repo is NOT
// sufficient — the project directory must be the exact repository root.
// If not, the user is prompted to initialise a new repository there.
func ensureGitRepo(ctx context.Context, dir string) error {
	if core.IsGitRoot(dir) {
		return nil // .git found directly in the project directory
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
	// Point HEAD to the chosen branch name.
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

	// Check whether the entry is already present.
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == entry {
			return nil // already covered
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

// ─── cauldocs init ────────────────────────────────────────────────────────────

var initCmd = &cobra.Command{
	Use:          "init",
	Short:        "Initialise cauldocs in the current directory",
	SilenceUsage: true,
	RunE:         runInit,
}

func runInit(_ *cobra.Command, _ []string) error {
	fmt.Println()
	fmt.Println("Initialising cauldocs…")
	fmt.Println()

	instrSet := "software-project"
	model := "gpt-4o"
	auth := "copilot"
	docsPath := "./docs"
	language := "en"

	err := huh.NewForm(
		huh.NewGroup(
			huh.NewSelect[string]().
				Title("Instruction set").
				Options(
					huh.NewOption("Software Project", "software-project"),
					huh.NewOption("API Documentation", "api-docs"),
					huh.NewOption("Wiki / Knowledge Base", "wiki"),
					huh.NewOption("Technical Specification", "technical-spec"),
				).
				Value(&instrSet),

			huh.NewSelect[string]().
				Title("Model").
				Options(
					huh.NewOption("GPT-4o (recommended)", "gpt-4o"),
					huh.NewOption("GPT-4o mini", "gpt-4o-mini"),
					huh.NewOption("Claude 3.5 Sonnet", "claude-3-5-sonnet-20241022"),
					huh.NewOption("Claude 3.7 Sonnet", "claude-3-7-sonnet-20250219"),
				).
				Value(&model),

			huh.NewSelect[string]().
				Title("Authentication").
				Options(
					huh.NewOption("GitHub Copilot", "copilot"),
					huh.NewOption("Bring Your Own Key (BYOK)", "byok"),
				).
				Value(&auth),
		),
		huh.NewGroup(
			huh.NewInput().
				Title("Documentation path (relative to project root)").
				Value(&docsPath),

			huh.NewInput().
				Title("Language (BCP-47 tag, e.g. en, it, fr)").
				Value(&language),
		),
	).Run()

	if err != nil {
		if errors.Is(err, huh.ErrUserAborted) {
			return nil
		}
		return fmt.Errorf("init wizard: %w", err)
	}

	cfg := config.Config{
		Instructions: instrSet,
		Model:        model,
		Auth:         auth,
		DocsPath:     docsPath,
		Language:     language,
	}

	data, err := yaml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("marshalling config: %w", err)
	}

	const destPath = ".cauldocs.yaml"
	if _, statErr := os.Stat(destPath); statErr == nil {
		var overwrite bool
		confirmErr := huh.NewForm(
			huh.NewGroup(
				huh.NewConfirm().
					Title(".cauldocs.yaml already exists. Overwrite?").
					Value(&overwrite),
			),
		).Run()
		if confirmErr != nil || !overwrite {
			fmt.Println("Aborted.")
			return nil
		}
	}

	if err := os.WriteFile(destPath, data, 0o644); err != nil {
		return fmt.Errorf("writing .cauldocs.yaml: %w", err)
	}

	fmt.Printf("\n.cauldocs.yaml created with instruction set '%s'.\n", instrSet)
	fmt.Println("Run 'cauldocs' to start documenting your project.")
	return nil
}

// ─── cauldocs status ──────────────────────────────────────────────────────────

var statusCmd = &cobra.Command{
	Use:          "status",
	Short:        "Show documentation status against expected structure",
	SilenceUsage: true,
	RunE:         runStatus,
}

func runStatus(_ *cobra.Command, _ []string) error {
	cfg, _, err := loadConfig()
	if err != nil {
		return err
	}

	structurePath := filepath.ToSlash(filepath.Join("instructions", cfg.Instructions, "structure.yaml"))
	sf, err := docstructure.ParseFromFS(rootpkg.InstructionsFS, structurePath)
	if err != nil {
		return fmt.Errorf("loading doc structure: %w", err)
	}

	missing, err := docstructure.MissingEntries(sf, cfg.DocsPath)
	if err != nil {
		return fmt.Errorf("checking doc structure: %w", err)
	}

	if len(missing) == 0 {
		fmt.Println("✓ All expected documentation files are present.")
		return nil
	}

	fmt.Printf("Missing documentation entries (%d):\n\n", len(missing))
	for _, entry := range missing {
		if strings.HasSuffix(entry.Path, "/") {
			fmt.Printf("  DIR  %s\n", entry.Path)
		} else {
			fmt.Printf("  FILE %s\n", entry.Path)
		}
	}
	return nil
}

// ─── helpers ──────────────────────────────────────────────────────────────────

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

// resolveModel ensures cfg.Model is set to a model that actually exists in the
// Copilot model catalogue. It uses a local cache (in .cauldocs/models-cache.json,
// TTL 24 h) to avoid hitting the network on every run. Strategy (in priority order):
//  1. If flagModel was passed on the CLI, use it unconditionally.
//  2. Try to load the in-catalogue models from the local cache.
//  3. If the cache is missing/expired, fetch live from the API and refresh the cache.
//  4. If cfg.Model is found in the (possibly cached) catalogue, use it.
//  5. Otherwise show an interactive huh.Select with model name + billing info.
func resolveModel(ctx context.Context, cfg *config.Config, configPath string) error {
	// Flag always wins — no catalogue lookup needed.
	if flagModel != "" {
		cfg.Model = flagModel
		return nil
	}

	// Ensure .cauldocs dir exists so we can read/write the cache.
	cauldocsDir, dirErr := config.EnsureCauldocsDir(configPath)

	// Attempt to load from cache.
	var entries []cachedModelEntry
	cacheHit := false
	if dirErr == nil {
		if cached, cacheErr := loadModelsCache(cauldocsDir); cacheErr == nil && cached != nil {
			entries = cached
			cacheHit = true
		}
	}

	// Cache miss: fetch live model list.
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
		// Persist cache (best-effort — failure is non-fatal).
		if dirErr == nil {
			_ = saveModelsCache(cauldocsDir, models)
		}
	}

	// If configured model is found in the catalogue, we are done.
	if cfg.Model != "" {
		for _, e := range entries {
			if e.ID == cfg.Model {
				return nil
			}
		}
		// Configured model not found — force interactive selection.
		if !cacheHit {
			fmt.Printf("⚠  Model %q is not in the available model list — please choose one.\n", cfg.Model)
		} else {
			fmt.Printf("\n⚠  Model %q is not in the available model list — please choose one.\n", cfg.Model)
		}
	}

	// Build huh select options: "Name  (×N.N)  [state]"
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

	// Offer to persist the selection so the user won't be asked again.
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
// All other fields are preserved; YAML comments are not (yaml.v3 doesn't retain them).
func updateConfigModel(configPath, modelID string) error {
	data, err := os.ReadFile(configPath)
	if err != nil {
		return fmt.Errorf("reading config: %w", err)
	}
	// Unmarshal as a generic ordered map to preserve all unknown fields.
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
