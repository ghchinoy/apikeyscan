#!/usr/bin/env bash
set -euo pipefail

# apikeyscan Installation Script
# Downloads, verifies, and installs the latest apikeyscan binary for your OS
# and architecture from GitHub Releases.
#
# Usage:
#   curl -fsSL https://raw.githubusercontent.com/ghchinoy/apikeyscan/main/scripts/install.sh | bash

REPO="ghchinoy/apikeyscan"
BINARY="apikeyscan"
INSTALL_DIR="/usr/local/bin"

echo_info() {
    printf "\033[1;34m==>\033[0m %s\n" "$1"
}
echo_success() {
    printf "\033[1;32m==>\033[0m %s\n" "$1"
}
echo_err() {
    printf "\033[1;31mError:\033[0m %s\n" "$1" >&2
}

download_text() {
    local url="$1"
    if command -v curl >/dev/null 2>&1; then
        curl -fsSL "$url"
    else
        wget -qO- "$url"
    fi
}

download_file() {
    local url="$1"
    local dest="$2"
    if command -v curl >/dev/null 2>&1; then
        curl -fsSL "$url" -o "$dest"
    else
        wget -qO "$dest" "$url"
    fi
}

# 1. Environment Discovery
OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
ARCH="$(uname -m)"

case "$ARCH" in
    x86_64) ARCH="amd64" ;;
    arm64|aarch64) ARCH="arm64" ;;
    *)
        echo_err "Unsupported architecture: $ARCH"
        exit 1
        ;;
esac

# 2. Dependency Check
if ! command -v curl >/dev/null 2>&1 && ! command -v wget >/dev/null 2>&1; then
    echo_err "curl or wget is required to download apikeyscan."
    exit 1
fi

if ! command -v tar >/dev/null 2>&1; then
    echo_err "tar is required to extract the binary."
    exit 1
fi

# 3. Fetch Latest Release Metadata
LATEST_URL="https://api.github.com/repos/${REPO}/releases/latest"
echo_info "Checking GitHub for the latest release of ${REPO}..."

RELEASE_DATA="$(download_text "$LATEST_URL")"
TAG="$(printf '%s\n' "$RELEASE_DATA" | grep '"tag_name":' | head -n 1 | cut -d '"' -f 4 || true)"

if [ -z "$TAG" ]; then
    echo_err "Could not determine latest release tag from GitHub API."
    echo_err "Please install via Go instead: go install github.com/${REPO}@latest"
    exit 1
fi
echo_info "Found version: ${TAG}"

# 4. Construct Artifact Name (matches .goreleaser.yaml)
OS_TITLE="$(tr '[:lower:]' '[:upper:]' <<< "${OS:0:1}")${OS:1}"
if [ "$ARCH" = "amd64" ]; then
    ARCH_MAP="x86_64"
else
    ARCH_MAP="$ARCH"
fi

TARBALL="${BINARY}_${OS_TITLE}_${ARCH_MAP}.tar.gz"
DOWNLOAD_URL="$(printf '%s\n' "$RELEASE_DATA" | grep '"browser_download_url":' | grep "$TARBALL" | cut -d '"' -f 4 | head -n 1 || true)"

if [ -z "$DOWNLOAD_URL" ]; then
    echo_err "Could not find a pre-compiled binary for ${OS_TITLE} (${ARCH_MAP})."
    echo_err "Please install via Go source instead: go install github.com/${REPO}@latest"
    exit 1
fi

CHECKSUMS_URL="$(printf '%s\n' "$RELEASE_DATA" | grep '"browser_download_url":' | grep 'checksums.txt' | cut -d '"' -f 4 | head -n 1 || true)"

# 5. Download, Verify Checksum, and Extract
echo_info "Downloading ${TARBALL}..."
TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

download_file "$DOWNLOAD_URL" "$TMP_DIR/$TARBALL"

if [ -n "$CHECKSUMS_URL" ]; then
    download_file "$CHECKSUMS_URL" "$TMP_DIR/checksums.txt"
    EXPECTED_SHA="$(grep "  ${TARBALL}\$" "$TMP_DIR/checksums.txt" | awk '{print $1}' || true)"
    if [ -n "$EXPECTED_SHA" ]; then
        if command -v sha256sum >/dev/null 2>&1; then
            ACTUAL_SHA="$(sha256sum "$TMP_DIR/$TARBALL" | awk '{print $1}')"
        elif command -v shasum >/dev/null 2>&1; then
            ACTUAL_SHA="$(shasum -a 256 "$TMP_DIR/$TARBALL" | awk '{print $1}')"
        else
            ACTUAL_SHA=""
        fi
        if [ -n "$ACTUAL_SHA" ] && [ "$ACTUAL_SHA" != "$EXPECTED_SHA" ]; then
            echo_err "Checksum verification failed for ${TARBALL}."
            exit 1
        fi
        if [ -n "$ACTUAL_SHA" ]; then
            echo_info "Verified SHA-256 checksum."
        fi
    fi
fi

echo_info "Extracting binary..."
tar -xzf "$TMP_DIR/$TARBALL" -C "$TMP_DIR"

# 6. Final Installation
if [ ! -w "$INSTALL_DIR" ]; then
    echo_info "Sudo privileges required to install to ${INSTALL_DIR}"
    SUDO="sudo"
else
    SUDO=""
fi

echo_info "Installing ${BINARY} to ${INSTALL_DIR}..."
$SUDO mv "$TMP_DIR/$BINARY" "$INSTALL_DIR/$BINARY"
$SUDO chmod +x "$INSTALL_DIR/$BINARY"

# 7. Verification & Handoff
if command -v "$BINARY" >/dev/null 2>&1; then
    echo_success "Installation successful!"
    echo "Run 'apikeyscan --help' to get started."
else
    echo_err "Installation completed, but '${BINARY}' is not in your PATH."
    echo_err "Please add ${INSTALL_DIR} to your PATH or run the binary directly from there."
fi

# 8. Post-Install Helper (API Enablement — interactive TTY only)
if command -v gcloud >/dev/null 2>&1 && [ -z "${CI:-}" ] && [ -r /dev/tty ] && [ -t 1 ]; then
    echo ""
    echo_info "apikeyscan requires the 'apikeys.googleapis.com' API to be enabled on your GCP project."
    ENABLE_API=""
    if read -r -p "Would you like to enable it now using gcloud for your active project? (y/N): " ENABLE_API </dev/tty; then
        if [[ "$ENABLE_API" =~ ^[Yy]$ ]]; then
            ACTIVE_PROJECT="$(gcloud config get-value project 2>/dev/null || true)"
            if [ -n "$ACTIVE_PROJECT" ] && [ "$ACTIVE_PROJECT" != "(unset)" ]; then
                echo_info "Enabling API Keys API for project: ${ACTIVE_PROJECT}..."
                if gcloud services enable apikeys.googleapis.com --project="$ACTIVE_PROJECT"; then
                    echo_success "API enabled successfully!"
                else
                    echo_err "Failed to enable the API. You may not have sufficient permissions."
                    echo "You can enable it manually at: https://console.developers.google.com/apis/api/apikeys.googleapis.com/overview?project=${ACTIVE_PROJECT}"
                fi
            else
                echo_err "Could not determine your active gcloud project."
            fi
        fi
    fi
fi
