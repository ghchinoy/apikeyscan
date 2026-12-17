# apikeyscan

[![CI](https://github.com/ghchinoy/apikeyscan/actions/workflows/ci.yaml/badge.svg)](https://github.com/ghchinoy/apikeyscan/actions/workflows/ci.yaml)
[![Release](https://img.shields.io/github/v/release/ghchinoy/apikeyscan)](https://github.com/ghchinoy/apikeyscan/releases)
[![License](https://img.shields.io/badge/License-Apache_2.0-blue.svg)](LICENSE)

`apikeyscan` is a standalone Go CLI that audits Google Cloud API keys in a project, sorting unrestricted keys to the top of the output so security risks are immediately visible.

It runs natively via the [Google Cloud Go SDK](https://pkg.go.dev/cloud.google.com/go/apikeys/apiv2) with no runtime dependency on `gcloud`, truncates raw key strings by default to prevent accidental credential leaks, and supports deterministic `--json` output for scripts and AI agents.

## Table of Contents

- [Prerequisites](#prerequisites)
- [Installation](#installation)
- [Quick Start & Commands](#quick-start--commands)
- [Project Discovery & Agent Interoperability](#project-discovery--agent-interoperability)
- [Performance & Cost](#performance--cost)
- [Troubleshooting](#troubleshooting)
- [Local Development](#local-development)
- [Releasing](#releasing)
- [Contributing](#contributing)
- [License](#license)
- [Disclaimer](#disclaimer)

## Prerequisites

1. **Google Cloud Credentials:** Authenticate with Application Default Credentials (ADC):
   ```bash
   gcloud auth application-default login
   ```
2. **API Enabled:** Enable the API Keys API on the target project:
   ```bash
   gcloud services enable apikeys.googleapis.com --project=YOUR_PROJECT_ID
   ```
3. **IAM Role:** Ensure your identity has `roles/serviceusage.apiKeysViewer` (or equivalent read permissions) on the target project.

## Installation

### Option 1: Quick Install (`curl | bash`)

Downloads, verifies the SHA-256 checksum against `checksums.txt`, and installs the latest pre-compiled binary from [GitHub Releases](https://github.com/ghchinoy/apikeyscan/releases) to `/usr/local/bin`:

```bash
curl -fsSL https://raw.githubusercontent.com/ghchinoy/apikeyscan/main/scripts/install.sh | bash
```

### Option 2: Go Install

Requires **Go 1.27+**:

```bash
go install github.com/ghchinoy/apikeyscan@latest
```

### Option 3: Build from Source

```bash
git clone https://github.com/ghchinoy/apikeyscan.git
cd apikeyscan
go build -o apikeyscan .
```

## Quick Start & Commands

### `list` — Audit all API keys

Lists every API key in the project, placing unrestricted keys first so open keys stand out immediately.

```bash
# Human-readable table (semantically colored; respects NO_COLOR)
apikeyscan list

# Target a specific project
apikeyscan list --project=my-project-id

# Deterministic JSON array for scripts and AI agents
apikeyscan list --json | jq '.'
```

**Example Output:**

```text
Fetching API Keys for project: your-project-id

Display Name                        | Created      | API Restrictions               | API Key
---------------------------------------------------------------------------------------------------------
Developer Key (Testing)             | 2023-11-12   | Unrestricted (ALL APIs)        | AIzaSy...xZ19A
Internal Server Key                 | 2023-10-05   | Restricted (5 APIs)            | AIzaSy...pQ82B
Maps Integration Key                | 2024-01-20   | maps-backend.googleapis.com    | AIzaSy...mN34C

Total API keys found: 3
```

### `details` — Inspect a single API key

Displays application restrictions (HTTP referrers, IP addresses, Android apps, iOS bundle IDs) and explicit API targets. Accepts a full resource name, key ID, UID, or Display Name.

By default, the key string is truncated to avoid leaking secrets in terminal logs or screenshots. Pass `--full` to print the raw key.

```bash
# Truncated key string (safe by default)
apikeyscan details 1234abcd-5678-efgh-9012-ijklmnop

# Reveal the full unmasked API key string
apikeyscan details "Internal Server Key" --full

# Machine-readable JSON
apikeyscan details 1234abcd-5678-efgh-9012-ijklmnop --json | jq '.serverIps'
```

**Example Output:**

```text
=== API Key Details ===
Name:         projects/your-project-id/locations/global/keys/1234abcd-5678-efgh-9012-ijklmnop
Display Name: Internal Server Key
UID:          1234abcd-5678-efgh-9012-ijklmnop
Key String:   AIzaSy...pQ82B
Created:      2023-10-05 14:48:00 +0000 UTC

--- Restrictions ---
API Restrictions: Restricted to 5 API(s):
  - compute.googleapis.com
  - storage.googleapis.com
...
App Restrictions: Server (IP Addresses)
  - 192.168.1.100
  - 10.0.0.5
```

## Project Discovery & Agent Interoperability

`apikeyscan` resolves the target Google Cloud project in this order of precedence:

1. `--project` (`-p`) command-line flag
2. `GOOGLE_CLOUD_PROJECT` environment variable
3. `GOOGLE_CLOUD_PROJECT` defined in `~/.env`
4. Application Default Credentials (`ProjectID`, falling back to `quota_project_id` in user ADC JSON)

```bash
# Export your active gcloud project for the current shell
export GOOGLE_CLOUD_PROJECT="$(gcloud config get-value project)"

# Or persist it in ~/.env
echo "GOOGLE_CLOUD_PROJECT=$(gcloud config get-value project)" >> ~/.env
```

**Agent-First Design:**

- **Deterministic JSON:** Pass `--json` to `list` or `details` for stable, parseable JSON (`list --json` always emits `[]` when no keys exist, never `null`).
- **Safe Color Degradation:** Terminal colors automatically degrade when piped or when `NO_COLOR` is set.

## Performance & Cost

- **Cost:** The Google Cloud API Keys API is **free of charge**. Listing, viewing, and auditing keys incurs no API billing; billing only occurs when an API key is used to call a paid Google Cloud service.
- **Performance:** `apikeyscan` iterates through keys via the Go SDK and retrieves each key's string and restriction metadata, so runtime scales linearly with key count and network latency.
  - **Benchmark:** In a standard environment, `apikeyscan` checks **66 keys in 5.6 seconds** (~8.5 seconds per 100 keys) — significantly faster than inspecting keys one by one in the Google Cloud Console.

## Troubleshooting

- **`the API Keys API is disabled for project ...`:** Enable the service with `gcloud services enable apikeys.googleapis.com --project=YOUR_PROJECT_ID`.
- **`permission denied accessing API Keys ...`:** Grant `roles/serviceusage.apiKeysViewer` on the project or verify your active ADC account with `gcloud auth application-default print-access-token`.
- **`could not determine project ID from credentials`:** Pass `--project=YOUR_PROJECT_ID`, export `GOOGLE_CLOUD_PROJECT`, or set a quota project with `gcloud auth application-default set-quota-project YOUR_PROJECT_ID`.

## Local Development

Requires **Go 1.27.5+** (see [`go.mod`](go.mod)), plus [`golangci-lint`](https://golangci-lint.run/) v2.16+ and [`goreleaser`](https://goreleaser.com/) v2 for lint and release checks.

```bash
git clone https://github.com/ghchinoy/apikeyscan.git
cd apikeyscan

# Run tests with the race detector
go test -race -v ./...

# Static analysis, linting, and vulnerability scan
go vet ./...
golangci-lint run ./...
go run golang.org/x/vuln/cmd/govulncheck@latest ./...

# Build locally
go build -o apikeyscan .
./apikeyscan --help
```

## Releasing

Releases are automated via [GoReleaser](.goreleaser.yaml) and [GitHub Actions](.github/workflows/release.yaml) whenever a `v*` tag is pushed:

```bash
# Validate release configuration locally
goreleaser check

# Tag and push a semantic version release
git tag -a v0.1.3 -m "Release v0.1.3"
git push origin main v0.1.3
```

GitHub Actions builds cross-platform archives (`linux`, `darwin`, `windows` for `amd64`/`arm64`), generates `checksums.txt`, and publishes the GitHub Release consumed by [`scripts/install.sh`](scripts/install.sh).

## Contributing

Pull requests and issues are welcome. For larger behavioral changes, please open an issue first to discuss the proposal.

Before submitting a PR, ensure all checks pass locally:

1. `gofmt -s -w .`
2. `go test -race ./...`
3. `golangci-lint run ./...`
4. `go run golang.org/x/vuln/cmd/govulncheck@latest ./...`

New Go source files should include the Apache 2.0 license header (e.g., `addlicense -c "Google LLC" -l apache .`).

## License

Apache 2.0; see [`LICENSE`](LICENSE) for details.

## Disclaimer

This project is not an official Google project. It is not supported by Google and Google specifically disclaims all warranties as to its quality, merchantability, or fitness for a particular purpose.
