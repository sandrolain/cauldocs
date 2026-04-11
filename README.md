# cauldocs

**cauldocs** ("cauldron" + "docs") is an agentic documentation manager powered by GitHub Copilot.
Throw raw information into it — notes, changelogs, API descriptions, anything — and the agent decides where it belongs, writes it into the right Markdown files, and commits the result.

> **License:** [MIT Non-Commercial](LICENSE) — free to use for personal and open-source projects; commercial use is not permitted.

---

## How it works

1. You provide information (a prompt, piped text, or a file).
2. The agent analyses the content and decides which documentation files to create or update.
3. Changes are previewed in the TUI; you confirm the commit message before anything is written to Git.

---

## Features

- **Autonomous placement** — the agent chooses the right file and section; you don't have to think about structure.
- **Built-in instruction sets** — `software-project`, `api-docs`, `wiki`, `technical-spec` presets out of the box.
- **Custom instructions** — drop a `.cauldocs/instructions.md` in your project to extend or override the default behaviour.
- **Multiple TUIs** — `mix` runs headless with huh prompts; `view` opens a full Bubble Tea browser with file tree and Markdown preview.
- **Multiple input modes** — inline argument, `--file`, piped stdin, or fully interactive chat loop (`mix -i`).
- **Git-native** — staged changes and commit are handled by the tool; `git push` is always left to you.
- **BYOK support** — use your own OpenAI-compatible key instead of GitHub Copilot (`auth: byok`).
- **Language-aware** — set a BCP-47 language tag (`language: it`) and every document is written in that language.

---

## Requirements

- [GitHub Copilot CLI](https://githubnext.com/projects/copilot-cli) (or a BYOK OpenAI-compatible provider)
- Go 1.26+ (only if building from source)
- Git

---

## Installation

### Pre-built binary

Download the latest release for your platform from the [Releases](../../releases) page and place it on your `$PATH`.

### Build from source

```bash
git clone https://github.com/sandrolain/cauldocs
cd cauldocs
go build -o bin/cauldocs ./cmd/cauldocs
# optional: install system-wide
cp bin/cauldocs /usr/local/bin/cauldocs
```

---

## Quick start

### 1. Initialise a project

Inside a Git repository (or an empty directory), run:

```bash
cauldocs init
```

This creates a `.cauldocs.yaml` configuration file and the initial documentation structure.

### 2. Check the config

```yaml
# .cauldocs.yaml
instructions: software-project   # software-project | api-docs | wiki | technical-spec
model: gpt-4o
auth: copilot                     # copilot | byok
docs_path: ./docs
language: en                      # BCP-47 tag — en, it, fr, de, …
```

### 3. Add information

**Inline prompt:**

```bash
cauldocs mix "We added OAuth2 login via GitHub. Users can now sign in with their GitHub account from the settings page."
```

**From a file:**

```bash
cauldocs mix --file notes.txt
```

**From stdin:**

```bash
cat release-notes.md | cauldocs mix
```

**Interactive chat loop:**

```bash
cauldocs mix -i
```

The agent processes the input, updates the docs, and waits for your confirmation before committing.

### 4. Browse documentation

```bash
cauldocs view
```

Opens an interactive terminal viewer with a file tree on the left and a Markdown-rendered panel on the right.

---

## CLI reference

```
cauldocs [global-flags] <subcommand> [flags] [args]

Global flags:
  -m, --model string       Override the model specified in config
  -c, --config string      Path to .cauldocs.yaml (auto-detected by default)
  -d, --debug              Enable verbose debug logging
  -h, --help               Show help

Subcommands:
  mix      Ingest information into the documentation (main command)
  audit    Analyse documentation coverage and collect missing information
  view     Browse documentation in an interactive terminal viewer
  config   Show or edit the current .cauldocs.yaml configuration
  clean    Remove the .cauldocs cache directory
  init     Initialise .cauldocs.yaml and the documentation structure
  status   Show the state of the documentation against the expected structure
```

### mix

```
cauldocs mix [flags] [prompt]

Flags:
  -i, --interactive   Start in interactive (chat-loop) mode
  -f, --file string   Read prompt from a file
```

If no argument or flag is provided and stdin is a terminal, an interactive text editor opens.

### audit

```
cauldocs audit [flags]

Flags:
  -o, --output string    Output file path (file mode only)
      --max-questions    Maximum number of questions the agent may ask (default 10)
```

At startup you choose between two modes:

- **Interactive** — the agent reads the docs, proposes targeted questions in the terminal, and integrates your answers directly into the documentation files with a Git commit.
- **File** — the agent writes a Markdown report with all open questions to a file (default: `.cauldocs/audit-YYYYMMDD.md`). You can answer offline and feed the file back with `cauldocs mix -f <file>`.

---

## Configuration reference

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `instructions` | string | — | Instruction set to load (`software-project`, `api-docs`, `wiki`, `technical-spec`) |
| `model` | string | — | LLM model identifier (e.g. `gpt-4o`, `claude-3-5-sonnet`) |
| `auth` | string | `copilot` | Authentication mode: `copilot` or `byok` |
| `docs_path` | string | — | Path to the documentation directory (relative or absolute) |
| `language` | string | `en` | BCP-47 language tag for document content |
| `commit_language` | string | `en` | BCP-47 language tag for Git commit messages |
| `agent_timeout` | int | `300` | Max seconds to wait for a single agent phase to complete |
| `audit_max_questions` | int | `10` | Max number of questions the agent may propose in interactive audit mode |
| `debug` | bool | `false` | Enable verbose diagnostic output |
| `log_file` | string | — | Optional file path for debug logs |
| `provider` | object | — | BYOK provider config (required when `auth: byok`) |

### BYOK provider

```yaml
auth: byok
provider:
  type: openai
  base_url: https://api.openai.com/v1
  api_key_env: OPENAI_API_KEY   # name of the environment variable holding the key
```

---

## Custom instructions

Place a Markdown file at `.cauldocs/instructions.md` in your project root to extend the agent's behaviour. The content is appended to the selected instruction set at runtime.

```
your-project/
├── .cauldocs/
│   └── instructions.md   ← custom additions / overrides
├── .cauldocs.yaml
└── docs/
```

---

## TUI keyboard reference

> The `mix` command has no TUI — it uses interactive prompts (huh). The `view` command opens a full Bubble Tea TUI.

### `cauldocs view`

| Key | Action |
|-----|--------|
| `Tab` | Switch focus between file tree and content panel |
| `↑` / `k` | Move selection up |
| `↓` / `j` | Move selection down |
| `Enter` | Open selected file |
| `g` / `G` | Jump to top / bottom |
| `PgUp` / `PgDn` | Scroll content panel |
| `q` / `Ctrl+C` | Quit |

---

## Project structure

```
cauldocs/
├── cmd/cauldocs/          # CLI entry point (cobra)
├── cmd/cauldocs-web/      # Web entry point (future)
├── internal/
│   ├── core/              # UI-agnostic application logic
│   │   ├── runner.go      # Runner interface and orchestration
│   │   ├── config/        # .cauldocs.yaml loading and validation
│   │   ├── docstructure/  # Doc structure parsing and validation
│   │   ├── gitmanager/    # Git operations (go-git)
│   │   └── instructions/  # Instruction set loader
│   ├── tui/               # Bubble Tea v2 terminal UI
│   └── web/               # Web adapter (future)
├── instructions/          # Embedded instruction sets
│   ├── software-project/
│   ├── api-docs/
│   ├── wiki/
│   └── technical-spec/
└── Taskfile.yml
```

---

## Development

```bash
# run tests
task test

# lint
task lint

# build
task build

# full check (lint + test + security + licences)
task check
```

Requires [Task](https://taskfile.dev) (`go install github.com/go-task/task/v3/cmd/task@latest`).

---

## Contributing

Bug reports and non-commercial contributions are welcome. Please open an issue before submitting a pull request for large changes.

This project follows the conventions in the [copilot instructions](.github/copilot-instructions.md).
