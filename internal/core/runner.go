package core

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	copilot "github.com/github/copilot-sdk/go"

	"cauldocs/internal/core/config"
	"cauldocs/internal/core/docstructure"
	"cauldocs/internal/core/gitmanager"
	"cauldocs/internal/core/instructions"
)

// ErrNoGitRoot is returned when no git repository is found above the config directory.
var ErrNoGitRoot = errors.New("no git repository found")

// ErrPathTraversal is returned when a tool call attempts to access a path outside docs_path.
var ErrPathTraversal = errors.New("path traversal: path is outside docs_path")

// CoreHooks contains callbacks that adapt the core runner to a specific UI layer (TUI or web).
type CoreHooks struct {
	// OnUserInputRequest is invoked when the agent needs clarification from the user.
	// choices is nil or empty for free-form input.
	OnUserInputRequest func(question string, choices []string) (string, error)

	// OnChanges is invoked (before OnCommitConfirm) with the list of files that were
	// modified by the agent. Use it to display a summary of changes to the user.
	OnChanges func(changedFiles []string)

	// OnCommitConfirm is invoked after all document changes, providing the agent's proposed
	// commit message. Return the confirmed message to proceed, or a non-nil error to cancel
	// the commit (changes remain unstaged).
	OnCommitConfirm func(proposedMessage string) (confirmedMessage string, err error)

	// OnProgress receives streaming text chunks from the assistant (non-blocking).
	OnProgress func(message string)

	// OnLog receives diagnostic/debug messages when debug mode is active.
	// level is one of: "debug", "info", "warn", "error".
	// If nil, all diagnostic output is suppressed.
	OnLog func(level, msg string)
}

// Runner drives a single documentation update session.
type Runner interface {
	Run(ctx context.Context, prompt string, hooks CoreHooks) error
}

// copilotRunner implements Runner using the GitHub Copilot SDK.
type copilotRunner struct {
	cfg         *config.Config
	configPath  string // absolute path of the .cauldocs.yaml file
	docsPath    string // absolute path to the documentation directory
	repoRoot    string // absolute path of the git repository root
	instruction *instructions.InstructionSet
}

// NewRunner creates a Runner from a validated Config and an InstructionSet.
// configPath must be the absolute path of the .cauldocs.yaml file; it is used
// to resolve the relative DocsPath and to locate the git repository root.
// If no git repository is found above configPath, repoRoot is left empty and
// the commit step will be silently skipped at runtime.
func NewRunner(cfg *config.Config, set *instructions.InstructionSet, configPath string) (Runner, error) {
	configDir := filepath.Dir(configPath)

	// config.Load already resolves DocsPath to an absolute path.
	// filepath.Join(abs, abs) in Go does NOT work like Unix path resolution:
	//   filepath.Join("/a/b", "/c/d") == "/a/b/c/d"   (WRONG duplication)
	// So we must check IsAbs before joining.
	fromSlash := filepath.FromSlash(cfg.DocsPath)
	var docsPath string
	if filepath.IsAbs(fromSlash) {
		docsPath = filepath.Clean(fromSlash)
	} else {
		docsPath = filepath.Clean(filepath.Join(configDir, fromSlash))
	}

	// The project directory MUST itself be a git root — we do not walk up.
	// Being nested inside a parent git repo is not sufficient.
	var repoRoot string
	if IsGitRoot(configDir) {
		repoRoot = configDir
	}

	return &copilotRunner{
		cfg:         cfg,
		configPath:  configPath,
		docsPath:    docsPath,
		repoRoot:    repoRoot,
		instruction: set,
	}, nil
}

// Run starts a Copilot CLI session, applies documentation changes autonomously,
// and (if hooks.OnCommitConfirm is set) stages and commits the modified files.
func (r *copilotRunner) Run(ctx context.Context, prompt string, hooks CoreHooks) error {
	// logf emits a diagnostic message if hooks.OnLog is set.
	logf := func(level, format string, args ...any) {
		if hooks.OnLog != nil {
			hooks.OnLog(level, fmt.Sprintf(format, args...))
		}
	}

	client := copilot.NewClient(&copilot.ClientOptions{LogLevel: "error"})
	if err := client.Start(ctx); err != nil {
		return fmt.Errorf("starting copilot client: %w", err)
	}
	defer client.Stop() //nolint:errcheck

	// proposedCommitMsg is set by the complete_task tool handler.
	var proposedCommitMsg string
	tools := r.buildTools(&proposedCommitMsg, logf)

	// Log startup context — helps diagnose path resolution issues.
	cwd, _ := os.Getwd()
	logf("debug", "runner:start cwd=%q docsPath=%q repoRoot=%q", cwd, r.docsPath, r.repoRoot)

	// Collect only our custom tool names so the AvailableTools whitelist
	// can be built dynamically from the actual tool slice.
	toolNames := make([]string, len(tools))
	for i, t := range tools {
		toolNames[i] = t.Name
	}
	// ask_user is enabled automatically by OnUserInputRequest but must also
	// appear in the AvailableTools whitelist when one is set.
	if hooks.OnUserInputRequest != nil {
		toolNames = append(toolNames, "ask_user")
	}
	logf("debug", "runner:whitelist tools=%v", toolNames)

	sysMsg := copilot.SystemMessageConfig{
		Mode:    "replace",
		Content: r.buildSystemMessage(),
	}

	var provider *copilot.ProviderConfig
	if r.cfg.Auth == "byok" && r.cfg.Provider != nil {
		provider = &copilot.ProviderConfig{
			Type:    r.cfg.Provider.Type,
			BaseURL: r.cfg.Provider.BaseURL,
			APIKey:  os.Getenv(r.cfg.Provider.APIKeyEnv),
		}
	}

	sessionCfg := &copilot.SessionConfig{
		Model:         r.cfg.Model,
		SystemMessage: &sysMsg,
		Tools:         tools,
		// Whitelist: expose ONLY our custom tools. This prevents the SDK from
		// injecting built-in filesystem/shell tools (str_replace_editor, bash,
		// create_file, etc.) that bypass our sandbox and create spurious paths.
		AvailableTools: toolNames,
		// Streaming enables assistant.message_delta events for real-time output.
		Streaming: true,
		// WorkingDirectory is intentionally NOT set: setting it enables SDK built-in
		// filesystem tools that bypass our resolveDocPath sandbox.
		Provider: provider,
		// Disable InfiniteSessions: by default the SDK persists workspace state to
		// disk using the process CWD, which can create spurious directory trees.
		InfiniteSessions: &copilot.InfiniteSessionConfig{
			Enabled: copilot.Bool(false),
		},
		// OnPreToolUse is the last line of defence: deny any tool that is not in
		// our explicit whitelist, even if the model somehow discovers a built-in
		// tool name and requests it. This fires BEFORE the tool is executed.
		Hooks: &copilot.SessionHooks{
			OnPreToolUse: func(input copilot.PreToolUseHookInput, _ copilot.HookInvocation) (*copilot.PreToolUseHookOutput, error) {
				// Always log: cwd is what the SDK sees as root, args show the raw path the model sent.
				logf("debug", "hook:pre_tool_use tool=%s sdk_cwd=%q args=%#v",
					input.ToolName, input.Cwd, input.ToolArgs)
				for _, allowed := range toolNames {
					if input.ToolName == allowed {
						return &copilot.PreToolUseHookOutput{PermissionDecision: "allow"}, nil
					}
				}
				logf("warn", "hook:pre_tool_use DENIED tool=%s (not in whitelist)", input.ToolName)
				return &copilot.PreToolUseHookOutput{
					PermissionDecision:       "deny",
					PermissionDecisionReason: fmt.Sprintf("tool %q is not available; use only the provided documentation tools", input.ToolName),
				}, nil
			},
		},
		// Guard SDK-level permission requests: deny any that reference a path
		// outside docsPath. For non-file operations (network, etc.) we allow all.
		OnPermissionRequest: func(req copilot.PermissionRequest, _ copilot.PermissionInvocation) (copilot.PermissionRequestResult, error) {
			logf("debug", "permission:request kind=%s toolCallId=%s extra=%v", req.Kind, req.ToolCallID, req.Extra)
			// Inspect any "path" or "file_path" entry in Extra
			for _, key := range []string{"path", "file_path", "filepath"} {
				if raw, ok := req.Extra[key]; ok {
					if p, ok2 := raw.(string); ok2 && p != "" {
						abs := filepath.Clean(filepath.Join(r.docsPath, filepath.FromSlash(p)))
						if filepath.IsAbs(p) {
							abs = filepath.Clean(filepath.FromSlash(p))
						}
						if !docstructure.IsAllowedPath(r.docsPath, abs) {
							logf("warn", "permission:deny path=%s is outside docs_path", p)
							return copilot.PermissionRequestResult{Kind: "denied"}, nil
						}
					}
				}
			}
			logf("debug", "permission:approve kind=%s", req.Kind)
			return copilot.PermissionRequestResult{Kind: "approved"}, nil
		},
	}

	if hooks.OnUserInputRequest != nil {
		sessionCfg.OnUserInputRequest = func(req copilot.UserInputRequest, _ copilot.UserInputInvocation) (copilot.UserInputResponse, error) {
			answer, err := hooks.OnUserInputRequest(req.Question, req.Choices)
			if err != nil {
				return copilot.UserInputResponse{}, err
			}
			wasFreeform := len(req.Choices) == 0
			if req.AllowFreeform != nil && *req.AllowFreeform {
				wasFreeform = true
			}
			return copilot.UserInputResponse{Answer: answer, WasFreeform: wasFreeform}, nil
		}
	}

	session, err := client.CreateSession(ctx, sessionCfg)
	if err != nil {
		return fmt.Errorf("creating session: %w", err)
	}
	defer session.Destroy() //nolint:errcheck

	// Forward streaming assistant chunks and diagnostic events to the caller.
	session.On(func(event copilot.SessionEvent) {
		switch event.Type {
		case copilot.AssistantMessageDelta:
			if hooks.OnProgress != nil && event.Data.DeltaContent != nil {
				hooks.OnProgress(*event.Data.DeltaContent)
			}
		case copilot.ToolExecutionStart:
			if event.Data.ToolName != nil {
				logf("debug", "tool:start %s", *event.Data.ToolName)
			}
		case copilot.ToolExecutionComplete:
			if event.Data.ToolName != nil {
				logf("debug", "tool:complete %s", *event.Data.ToolName)
			}
		case copilot.SessionError:
			logf("error", "session:error event received")
		case copilot.SessionWarning:
			logf("warn", "session:warning event received")
		case copilot.AssistantTurnStart:
			logf("debug", "assistant:turn_start")
		case copilot.AssistantTurnEnd:
			logf("debug", "assistant:turn_end")
		}
	})

	if _, err := session.SendAndWait(ctx, copilot.MessageOptions{Prompt: prompt}); err != nil {
		if errors.Is(err, context.Canceled) {
			return nil // user interrupted — not an application error
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return fmt.Errorf("agent timed out; check your network connection or Copilot credentials: %w", err)
		}
		return fmt.Errorf("sending prompt: %w", err)
	}

	return r.handleCommit(proposedCommitMsg, hooks)
}

// handleCommit stages docs files and invokes hooks.OnChanges then hooks.OnCommitConfirm.
func (r *copilotRunner) handleCommit(proposedMsg string, hooks CoreHooks) error {
	// Short-circuit: nothing to report or commit if both hooks are nil.
	if hooks.OnChanges == nil && hooks.OnCommitConfirm == nil {
		return nil
	}

	// No git repo configured (user skipped init): skip silently.
	if r.repoRoot == "" {
		return nil
	}

	gitMgr, err := gitmanager.New(r.repoRoot)
	if err != nil {
		return fmt.Errorf("opening git repository: %w", err)
	}

	changed, err := gitMgr.Status()
	if err != nil {
		return fmt.Errorf("git status: %w", err)
	}

	// Compute the set of files that will actually be committed:
	// docs files + .cauldocs.yaml if modified.
	committable := r.filterCommittableFiles(changed)

	// Report only the files that will be committed, not all changed files.
	if hooks.OnChanges != nil {
		hooks.OnChanges(committable)
	}

	if len(committable) == 0 || hooks.OnCommitConfirm == nil {
		return nil // nothing to commit, or commit step not wired
	}

	if proposedMsg == "" {
		proposedMsg = "docs: update documentation"
	}

	confirmedMsg, err := hooks.OnCommitConfirm(proposedMsg)
	if err != nil {
		// User cancelled — changes remain unstaged.
		return nil
	}

	if err := gitMgr.Add(committable); err != nil {
		return fmt.Errorf("staging files: %w", err)
	}
	if err := gitMgr.Commit(confirmedMsg); err != nil {
		return fmt.Errorf("committing changes: %w", err)
	}

	return nil
}

// filterCommittableFiles returns the subset of changed files that should be
// included in the commit: all files inside docsPath, plus .cauldocs.yaml if
// it was modified (e.g. because the user saved a new model selection).
// Input paths are relative to r.repoRoot (as returned by gitmanager.Status).
func (r *copilotRunner) filterCommittableFiles(changed []string) []string {
	docsRel, err := filepath.Rel(r.repoRoot, r.docsPath)
	if err != nil {
		return changed
	}
	docsPrefix := filepath.ToSlash(docsRel)

	// Relative path of .cauldocs.yaml inside the repo (may be empty if configPath
	// is outside the repo, in which case we skip it).
	var configRel string
	if r.configPath != "" && r.repoRoot != "" {
		rel, relErr := filepath.Rel(r.repoRoot, r.configPath)
		if relErr == nil && !strings.HasPrefix(rel, "..") {
			configRel = filepath.ToSlash(rel)
		}
	}

	var out []string
	for _, p := range changed {
		n := filepath.ToSlash(p)
		switch {
		case n == docsPrefix || strings.HasPrefix(n, docsPrefix+"/"):
			out = append(out, p)
		case configRel != "" && n == configRel:
			out = append(out, p)
		}
	}
	return out
}

// buildSystemMessage combines the instruction set with language and tools guidance.
func (r *copilotRunner) buildSystemMessage() string {
	msg := r.instruction.SystemMessage

	if r.cfg.Language != "" {
		msg += fmt.Sprintf(
			"\n\n---\n\nWRITE ALL DOCUMENTS IN LANGUAGE: %s (BCP-47 tag). "+
				"All Markdown content you produce MUST be written in that language.",
			r.cfg.Language,
		)
	}

	commitLang := r.cfg.CommitLanguage
	if commitLang == "" {
		commitLang = "en"
	}

	today := time.Now().Format("2006-01-02")
	msg += fmt.Sprintf(
		"\n\n---\n\nYou have access to tools for reading, writing, listing, and deleting "+
			"Markdown files inside the documentation directory.\n"+
			"IMPORTANT PATH RULES:\n"+
			"- Always use SHORT RELATIVE paths (e.g. \"README.md\", \"api/spec.md\").\n"+
			"- NEVER use absolute paths or paths that start with a slash.\n"+
			"- NEVER include the docs directory name itself in the path.\n"+
			"- The ONLY tools available to you are the ones explicitly listed in this session.\n"+
			"- Do NOT attempt to use any filesystem, shell, or editor tools (e.g. bash, str_replace_editor, create_file).\n"+
			"CHANGELOG RULE: After completing ALL documentation changes, you MUST update "+
			"the file `changelog/%s.md` (today's date). "+
			"If the file does not exist, create it with the heading `# %s`. "+
			"Append a bullet-point list of all changes made in this session under `## Changes`. "+
			"Never modify entries from previous days.\n"+
			"COMMIT MESSAGE RULES (used for the `complete_task` tool):\n"+
			"- Follow Conventional Commits format: <type>(<optional-scope>): <description>\n"+
			"- Allowed types: feat, fix, docs, chore, refactor, style, test, perf, ci, build, revert\n"+
			"- The description must be in language: %s (BCP-47 tag).\n"+
			"- Max 72 characters total. NO body, NO footer, NO multi-line message.\n"+
			"- Example: docs(api): add endpoint reference for /v1/users\n"+
			"When you have finished ALL changes (including the changelog update), you MUST call "+
			"the `complete_task` tool with a commit message that follows the rules above.",
		today, today, commitLang,
	)

	return msg
}

// ListAvailableModels starts a temporary Copilot client, fetches the list of
// available models (with billing info), and returns it. The client is stopped
// before the function returns.
func ListAvailableModels(ctx context.Context) ([]copilot.ModelInfo, error) {
	client := copilot.NewClient(&copilot.ClientOptions{LogLevel: "error"})
	if err := client.Start(ctx); err != nil {
		return nil, fmt.Errorf("starting copilot client: %w", err)
	}
	defer client.Stop() //nolint:errcheck
	return client.ListModels(ctx)
}

// ---------- Tool parameter structs ----------

type readDocParams struct {
	FilePath string `json:"file_path" jsonschema:"path of the document to read, relative to docs_path"`
}

type writeDocParams struct {
	FilePath string `json:"file_path" jsonschema:"path of the document to write or create, relative to docs_path"`
	Content  string `json:"content"   jsonschema:"full Markdown content to write into the file"`
}

type deleteDocParams struct {
	FilePath string `json:"file_path" jsonschema:"path of the document to delete, relative to docs_path"`
}

type listDocsParams struct {
	SubPath string `json:"sub_path,omitempty" jsonschema:"sub-directory to list relative to docs_path (empty = root)"`
}

type completeTaskParams struct {
	CommitMessage string `json:"commit_message" jsonschema:"descriptive git commit message summarising all changes made in this session"`
}

// ---------- Tool builder ----------

// buildTools returns the Copilot Tool slice exposed to the agent.
// proposedCommitMsg is written by the complete_task tool handler.
// logf is the session-scoped diagnostic logger (same closure used in Run).
func (r *copilotRunner) buildTools(proposedCommitMsg *string, logf func(string, string, ...any)) []copilot.Tool {
	return []copilot.Tool{
		copilot.DefineTool("read_doc",
			"Read the full content of a Markdown document in the documentation directory.",
			func(p readDocParams, _ copilot.ToolInvocation) (string, error) {
				logf("debug", "tool:read_doc raw_path=%q", p.FilePath)
				abs, err := r.resolveDocPath(p.FilePath, logf)
				if err != nil {
					logf("warn", "tool:read_doc resolve_error=%v", err)
					return "", err
				}
				logf("debug", "tool:read_doc resolved=%q", abs)
				data, err := os.ReadFile(abs)
				if err != nil {
					logf("warn", "tool:read_doc read_error path=%q err=%v", abs, err)
					return "", fmt.Errorf("reading %s: %w", p.FilePath, err)
				}
				logf("debug", "tool:read_doc ok bytes=%d", len(data))
				return string(data), nil
			}),

		copilot.DefineTool("write_doc",
			"Write or overwrite a Markdown document in the documentation directory. "+
				"Creates parent directories as needed.",
			func(p writeDocParams, _ copilot.ToolInvocation) (string, error) {
				logf("debug", "tool:write_doc raw_path=%q content_bytes=%d", p.FilePath, len(p.Content))
				abs, err := r.resolveDocPath(p.FilePath, logf)
				if err != nil {
					logf("warn", "tool:write_doc resolve_error=%v", err)
					return "", err
				}
				logf("debug", "tool:write_doc resolved=%q", abs)
				parentDir := filepath.Dir(abs)
				logf("debug", "tool:write_doc mkdir_all=%q", parentDir)
				if err := os.MkdirAll(parentDir, 0o755); err != nil {
					logf("warn", "tool:write_doc mkdir_error path=%q err=%v", parentDir, err)
					return "", fmt.Errorf("creating parent directory for %s: %w", p.FilePath, err)
				}
				if err := os.WriteFile(abs, []byte(p.Content), 0o644); err != nil {
					logf("warn", "tool:write_doc write_error path=%q err=%v", abs, err)
					return "", fmt.Errorf("writing %s: %w", p.FilePath, err)
				}
				logf("debug", "tool:write_doc ok path=%q", abs)
				return fmt.Sprintf("written: %s", p.FilePath), nil
			}),

		copilot.DefineTool("delete_doc",
			"Delete a Markdown document from the documentation directory.",
			func(p deleteDocParams, _ copilot.ToolInvocation) (string, error) {
				logf("debug", "tool:delete_doc raw_path=%q", p.FilePath)
				abs, err := r.resolveDocPath(p.FilePath, logf)
				if err != nil {
					logf("warn", "tool:delete_doc resolve_error=%v", err)
					return "", err
				}
				logf("debug", "tool:delete_doc resolved=%q", abs)
				if err := os.Remove(abs); err != nil {
					if errors.Is(err, fs.ErrNotExist) {
						logf("debug", "tool:delete_doc not_found path=%q", abs)
						return fmt.Sprintf("not found: %s", p.FilePath), nil
					}
					logf("warn", "tool:delete_doc remove_error path=%q err=%v", abs, err)
					return "", fmt.Errorf("deleting %s: %w", p.FilePath, err)
				}
				logf("debug", "tool:delete_doc ok path=%q", abs)
				return fmt.Sprintf("deleted: %s", p.FilePath), nil
			}),

		copilot.DefineTool("list_docs",
			"List all Markdown documents and sub-directories in the documentation directory.",
			func(p listDocsParams, _ copilot.ToolInvocation) (string, error) {
				logf("debug", "tool:list_docs raw_sub_path=%q", p.SubPath)
				base := r.docsPath
				if p.SubPath != "" {
					sub, err := r.resolveDocPath(p.SubPath, logf)
					if err != nil {
						logf("warn", "tool:list_docs resolve_error=%v", err)
						return "", err
					}
					base = sub
				}
				logf("debug", "tool:list_docs walk_base=%q", base)
				var entries []string
				err := filepath.WalkDir(base, func(path string, d fs.DirEntry, werr error) error {
					if werr != nil {
						return werr
					}
					rel, _ := filepath.Rel(r.docsPath, path)
					rel = filepath.ToSlash(rel)
					if d.IsDir() {
						entries = append(entries, rel+"/")
					} else {
						entries = append(entries, rel)
					}
					return nil
				})
				if err != nil {
					return "", fmt.Errorf("listing docs: %w", err)
				}
				logf("debug", "tool:list_docs entries=%d", len(entries))
				return strings.Join(entries, "\n"), nil
			}),

		copilot.DefineTool("complete_task",
			"Call this tool exactly once when you have finished ALL documentation changes. "+
				"Provide a concise, descriptive git commit message.",
			func(p completeTaskParams, _ copilot.ToolInvocation) (string, error) {
				logf("debug", "tool:complete_task commit_message=%q", p.CommitMessage)
				*proposedCommitMsg = p.CommitMessage
				return "Task marked as complete. Awaiting commit confirmation.", nil
			}),
	}
}

// ---------- Helpers ----------

// resolveDocPath converts any path provided by the agent into a validated
// absolute path inside docsPath. It handles four categories:
//
//   - Absolute path inside docsPath:   /docspath/file.md
//   - Absolute-without-leading-slash:  docspath/file.md (agent strips leading /)
//   - Doubly-embedded path:            /docspath/docspath/file.md (agent bug)
//   - Plain relative path:             file.md  or  sub/file.md
//
// It iteratively strips any docsPath prefix until a clean relative component
// remains, then rejects anything that would escape the sandbox.
// logf is used to emit debug traces of each resolution step.
func (r *copilotRunner) resolveDocPath(relPath string, logf func(string, string, ...any)) (string, error) {
	original := relPath
	relPath = filepath.FromSlash(strings.TrimSpace(relPath))
	logf("debug", "resolve:start original=%q docsPath=%q", original, r.docsPath)

	// Iteratively resolve absolute-looking prefixes (with or without a leading
	// separator) until the path no longer begins with the docsPath tree.
	for i := 0; i < 10; i++ { // cap iterations to avoid infinite loops
		candidate := relPath
		if !filepath.IsAbs(candidate) {
			candidate = string(filepath.Separator) + candidate
		}
		candidate = filepath.Clean(candidate)
		logf("debug", "resolve:iter[%d] relPath=%q candidate=%q", i, relPath, candidate)

		if !docstructure.IsAllowedPath(r.docsPath, candidate) {
			logf("debug", "resolve:iter[%d] candidate outside docsPath — stop stripping", i)
			break // candidate is outside docsPath in this form — stop stripping
		}

		rp, err := filepath.Rel(r.docsPath, candidate)
		if err != nil {
			return "", fmt.Errorf("cannot make %q relative to docs_path: %w", relPath, err)
		}
		logf("debug", "resolve:iter[%d] rel=%q", i, rp)

		// "." means candidate == docsPath itself — not a valid file path.
		if rp == "." {
			return "", fmt.Errorf("%w: path resolves to the docs_path root", ErrPathTraversal)
		}

		if rp == relPath {
			relPath = rp
			logf("debug", "resolve: no progress — path already clean: %q", relPath)
			break // no progress — already a clean relative path
		}
		relPath = rp
	}

	relPath = filepath.Clean(relPath)

	// An absolute path that survived the loop was outside docsPath — reject it.
	if filepath.IsAbs(relPath) {
		return "", fmt.Errorf("%w: %s", ErrPathTraversal, relPath)
	}

	// Defensive: strip an accidental docs-directory-name prefix.
	// The agent may prepend the base name of docsPath to the relative path
	// (e.g. "docs/README.md" when docsPath is /workspace/docs). Strip it once.
	if docsBase := filepath.Base(r.docsPath); docsBase != "." && docsBase != string(filepath.Separator) {
		if after, found := strings.CutPrefix(relPath, docsBase+string(filepath.Separator)); found {
			logf("debug", "resolve: stripped docsBase prefix %q → %q", relPath, after)
			relPath = filepath.Clean(after)
		}
	}

	abs := filepath.Clean(filepath.Join(r.docsPath, relPath))
	logf("debug", "resolve:final relPath=%q abs=%q", relPath, abs)
	if !docstructure.IsAllowedPath(r.docsPath, abs) {
		logf("warn", "resolve:TRAVERSAL abs=%q is outside docsPath=%q", abs, r.docsPath)
		return "", fmt.Errorf("%w: %s", ErrPathTraversal, relPath)
	}
	return abs, nil
}

// IsGitRoot reports whether dir itself is the root of a git repository,
// i.e. a .git entry exists directly inside dir (does NOT walk up to parents).
func IsGitRoot(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, ".git"))
	return err == nil
}

// FindGitRoot walks up directories from start looking for a .git directory.
// Returns ErrNoGitRoot if no repository is found before the filesystem root.
func FindGitRoot(start string) (string, error) {
	return findGitRoot(start)
}

// findGitRoot is the internal (unexported) implementation.
func findGitRoot(start string) (string, error) {
	current, err := filepath.Abs(start)
	if err != nil {
		return "", err
	}
	for {
		if _, statErr := os.Stat(filepath.Join(current, ".git")); statErr == nil {
			return current, nil
		}
		parent := filepath.Dir(current)
		if parent == current {
			return "", errors.New("no .git directory found")
		}
		current = parent
	}
}
