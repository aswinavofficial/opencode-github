# opencode-github

> A GitHub App that brings [opencode](https://opencode.ai) AI intelligence to your repositories — automatic PR reviews, command-driven code tasks, and issue triage.

---

## Features

| Feature | Trigger | Description |
|---|---|---|
| **Automatic PR review** | PR opened / updated | opencode reviews the diff and posts a detailed comment |
| **Command agent** | `/opencode <task>` or `/oc <task>` in any comment | opencode performs coding tasks directly in the repo |
| **Issue triage** | Issue opened | opencode summarises the issue and suggests labels |

---

## Quick start — GitHub Actions (recommended)

The easiest way to use this plugin is through the included GitHub Actions workflows.  No server required.

### 1. Add the workflows

Copy the files in `.github/workflows/` into your target repository:

```
.github/workflows/
├── opencode-pr-review.yml    # auto-reviews every PR
├── opencode-agent.yml        # handles /opencode commands
└── opencode-issue-triage.yml # triages new issues
```

### 2. Configure secrets

Go to **Repository → Settings → Secrets and variables → Actions** and add:

| Secret | Required | Description |
|---|---|---|
| `ANTHROPIC_API_KEY` | Yes (if using Anthropic) | Anthropic API key |
| `OPENAI_API_KEY` | Yes (if using OpenAI) | OpenAI API key |

To change the AI provider or model, set a **repository variable** (not a secret):

| Variable | Default | Example |
|---|---|---|
| `AI_MODEL` | `anthropic/claude-opus-4-5` | `openai/gpt-4o` |

### 3. Usage

**PR review** — open or push to any pull request and opencode will automatically comment.

**Commands** — post a comment on any issue or PR:

```
/opencode explain the authentication flow
/oc add unit tests for the UserService class
/opencode refactor src/utils.go to reduce duplication
```

**Issue triage** — open a new issue and opencode will triage it automatically.

---

## Advanced — webhook server (self-hosted GitHub App)

For production use, you can run the included Go webhook server as a proper GitHub App.

### Architecture

```
GitHub ──webhook──▶ opencode-github server
                         │
                         ├── validates signature
                         ├── routes event
                         │
                         ├── PR event ──▶ opencode run -p "<review prompt>"
                         ├── comment   ──▶ opencode run -p "<user task>"
                         └── issue     ──▶ opencode run -p "<triage prompt>"
                                │
                         posts result back to GitHub via App installation token
```

### 1. Create a GitHub App

1. Go to **GitHub → Settings → Developer settings → GitHub Apps → New GitHub App**
2. Configure:
   - **Webhook URL**: `https://<your-domain>/webhook`
   - **Webhook secret**: a random string you will set as `GITHUB_WEBHOOK_SECRET`
   - **Permissions**: Pull requests (Read & Write), Issues (Read & Write), Contents (Read & Write)
   - **Subscribe to events**: Pull request, Issue comment, Pull request review comment, Issues
3. Generate and download a **Private key** (.pem file)
4. Note your **App ID**

### 2. Environment variables

| Variable | Required | Description |
|---|---|---|
| `GITHUB_APP_ID` | ✅ | GitHub App ID (numeric) |
| `GITHUB_PRIVATE_KEY` | ✅ | PEM content of the App private key (or use `GITHUB_PRIVATE_KEY_PATH`) |
| `GITHUB_PRIVATE_KEY_PATH` | | Path to the .pem file (alternative to above) |
| `GITHUB_WEBHOOK_SECRET` | ✅ | Webhook secret configured in the App |
| `AI_PROVIDER` | | `opencode` (default), `openai`, or `anthropic` |
| `AI_MODEL` | | Model name (e.g. `anthropic/claude-opus-4-5`) |
| `AI_API_KEY` | | API key for the selected provider |
| `OPENCODE_BIN` | | Path to opencode binary (default: `opencode`) |
| `PORT` | | HTTP port (default: `8080`) |
| `DEBUG` | | Set to `true` for verbose logging |

### 3. Run with Docker

```bash
docker build -t opencode-github .

docker run -p 8080:8080 \
  -e GITHUB_APP_ID=12345 \
  -e GITHUB_PRIVATE_KEY="$(cat private-key.pem)" \
  -e GITHUB_WEBHOOK_SECRET=your-secret \
  -e AI_PROVIDER=anthropic \
  -e AI_API_KEY=sk-ant-... \
  opencode-github
```

### 4. Run locally

```bash
# Install opencode
npm install -g opencode-ai@latest

# Build
go build -o opencode-github .

# Set env vars and run
export GITHUB_APP_ID=12345
export GITHUB_PRIVATE_KEY_PATH=./private-key.pem
export GITHUB_WEBHOOK_SECRET=your-secret
export AI_PROVIDER=anthropic
export AI_API_KEY=sk-ant-...

./opencode-github
```

Use [smee.io](https://smee.io) or [ngrok](https://ngrok.com) to forward GitHub webhooks to your local server during development.

### Health check

```
GET /health  →  {"status":"ok"}
```

---

## opencode configuration

`opencode.json` at the repository root configures the opencode agent:

```json
{
  "model": "anthropic/claude-opus-4-5",
  "providers": {
    "anthropic": { "apiKey": "${ANTHROPIC_API_KEY}" },
    "openai":    { "apiKey": "${OPENAI_API_KEY}" }
  },
  "instructions": "You are an intelligent GitHub assistant…"
}
```

See the [opencode docs](https://opencode.ai/docs) for all available options.

---

## Supported AI providers

| Provider | `AI_PROVIDER` value | Example model |
|---|---|---|
| opencode (default) | `opencode` | Configured in `opencode.json` |
| Anthropic | `anthropic` | `claude-opus-4-5` |
| OpenAI | `openai` | `gpt-4o` |

---

## Development

```bash
# Install dependencies
go mod download

# Build
go build ./...

# Run tests
go test ./...
```

---

## Disclaimer

This project is not built by or affiliated with the opencode team.  
[opencode](https://opencode.ai) is an open-source project by [SST](https://sst.dev).
