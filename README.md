# Public Tech Knowledge Base

A lightweight Windows desktop tool and Markdown knowledge base for tracking public information in fast-moving technology areas:

- controlled fusion
- biomedicine
- artificial intelligence

The project focuses on public sources only. It can collect update candidates from configured web/RSS sources, generate detailed Markdown snapshots, and create bilingual Chinese-English translation files through configured AI providers.

## Features

- Win32 desktop UI written in Go.
- One-click knowledge base update from public sources.
- Detailed update candidate files with source URL, page title, page summary, visible headings, RSS item summaries, dates, and links.
- AI-assisted bilingual translation into new Markdown files.
- Multiple API keys per provider, one key per line.
- Automatic provider/key fallback when quota, rate limit, or balance errors are detected.
- Optional proxy configuration for network requests.
- Model refresh for supported AI providers where public model listing is available.

## Project Layout

```text
.
|-- cmd/kbwin/
|   |-- main.go          # Win32 UI and update/translation logic
|   |-- app.rc           # Windows resource definition
|   |-- app.manifest     # Common Controls v6 manifest
|   `-- app.syso         # Compiled Windows resources
|-- assets/
|   `-- app.ico          # Application icon
|-- knowledge_base/
|   |-- README.md
|   |-- sources.md
|   |-- tool_usage.md
|   |-- update_sources.json
|   `-- topics/
|       |-- controlled_fusion.md
|       |-- biomedicine.md
|       `-- artificial_intelligence.md
|-- go.mod
`-- README.md
```

Generated local files such as update candidates, translations, API key configuration, model cache, build outputs, and temporary caches are intentionally ignored by Git.

## Build

Requirements:

- Windows
- Go 1.22+ recommended
- `windres` only when rebuilding Windows resource files

Build the GUI executable:

```powershell
go build -ldflags="-H=windowsgui" -o kbwin.exe .\cmd\kbwin
```

Run checks:

```powershell
go test ./...
go vet ./...
```

If `app.rc` or icon resources are changed, rebuild the `.syso` resource first:

```powershell
windres -O coff -o .\cmd\kbwin\app.syso .\cmd\kbwin\app.rc
```

## Usage

Open `kbwin.exe`.

The UI contains four main actions:

- Save Config: saves provider API keys, selected models, and proxy URL.
- Refresh Models: fetches public model options where supported.
- Update Knowledge Base: reads `knowledge_base/update_sources.json` and creates a new detailed update candidate file under `knowledge_base/updates/`.
- Auto Translate: creates Chinese-English bilingual Markdown files under `knowledge_base/translations/`.

API keys are saved locally to:

```text
knowledge_base/ai_config.json
```

That file is ignored by Git.

## AI Providers

The current UI supports providers with free tiers or free quota paths, including:

- DashScope / Qwen
- Zhipu GLM
- OpenRouter
- Google Gemini

Translation routing is automatic by topic. For example, biomedical and long-form English technical content can prefer Gemini, while Chinese technical text can prefer Qwen or Zhipu. When quota or rate-limit errors are detected, the tool tries the next key or provider.

## Update Sources

Public update sources are configured in:

```text
knowledge_base/update_sources.json
```

Each source has:

- `name`: display name
- `url`: public source URL
- `type`: `html` or `rss`

Update output is written as Markdown snapshots. These are review candidates, not automatically merged into the topic files.

## Privacy And Git Hygiene

This repository is intended for public code and public knowledge-base content.

Ignored local-only files include:

- API key configuration
- generated update snapshots
- generated translations
- model catalog cache
- executable build outputs
- Go cache/temp directories
- private research notes

Before pushing to GitHub, check:

```powershell
git status --short --ignored
```

Files marked with `!!` are ignored and will not be committed unless forced manually.

## Notes

- Medical and scientific content is for research tracking only, not diagnosis, treatment, investment advice, or safety-critical decision-making.
- Update results should be reviewed against original sources before being merged into topic summaries.
- Network access, public model listings, and AI provider availability can change over time.
