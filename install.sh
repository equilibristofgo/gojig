#!/usr/bin/env bash
set -euo pipefail

# gojig installer (SDKMAN-style)
# Usage:
#   ./install.sh [workspace_path]
#   ./install.sh --workspace /path/to/repo [--version latest|vX.Y.Z] [--install-dir ~/.local/bin] [--local] [--update] [--uninstall]

REPO="${GOJIG_REPO:-equilibristofgo/gojig}"
VERSION="latest"
INSTALL_DIR="${GOJIG_INSTALL_DIR:-$HOME/.local/bin}"
WORKSPACE=""
FORCE_LOCAL=0
UPDATE=0
UNINSTALL=0
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

while [[ $# -gt 0 ]]; do
  case "$1" in
    --workspace|-w) WORKSPACE="$2"; shift 2 ;;
    --version|-v)   VERSION="$2"; shift 2 ;;
    --install-dir)  INSTALL_DIR="$2"; shift 2 ;;
    --local)        FORCE_LOCAL=1; shift ;;
    --update|-u)    UPDATE=1; shift ;;
    --uninstall)    UNINSTALL=1; shift ;;
    --help|-h)
      echo "Usage: install.sh [--workspace <path>] [--version latest|vX.Y.Z] [--install-dir <dir>] [--local] [--update] [--uninstall]"
      exit 0
      ;;
    *)
      if [[ -z "$WORKSPACE" ]]; then
        WORKSPACE="$1"; shift
      else
        echo "Unknown argument: $1" >&2; exit 2
      fi
      ;;
  esac
done

WORKSPACE="${WORKSPACE:-$PWD}"

ok()   { printf "  \033[32m✓\033[0m %s\n" "$1"; }
warn() { printf "  \033[33m!\033[0m %s\n" "$1"; }
fail() { printf "  \033[31m✗\033[0m %s\n" "$1"; }

if [[ "$UNINSTALL" -eq 1 ]]; then
  BIN_PATH="${INSTALL_DIR}/gojig"
  CONTINUE_MCP="${WORKSPACE}/.continue/mcpServers/gojig.yaml"
  echo ""
  echo "╔══════════════════════════════════════════════╗"
  echo "║             gojig uninstaller                ║"
  echo "╚══════════════════════════════════════════════╝"
  echo ""

  if [[ -f "$BIN_PATH" ]]; then
    rm -f "$BIN_PATH"
    ok "Removed binary: ${BIN_PATH}"
  else
    warn "Binary not found: ${BIN_PATH}"
  fi

  if [[ -f "$CONTINUE_MCP" ]]; then
    rm -f "$CONTINUE_MCP"
    ok "Removed Continue MCP config: ${CONTINUE_MCP}"
  else
    warn "Continue MCP config not found: ${CONTINUE_MCP}"
  fi

  echo ""
  echo "Uninstall complete."
  echo ""
  exit 0
fi

if [[ "$UPDATE" -eq 1 ]]; then
  echo ""
  echo "╔══════════════════════════════════════════════╗"
  echo "║               gojig updater                  ║"
  echo "╚══════════════════════════════════════════════╝"
  echo ""
  OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
  ARCH="$(uname -m)"
  case "$ARCH" in
    x86_64|amd64) ARCH="amd64" ;;
    aarch64|arm64) ARCH="arm64" ;;
  esac
  mkdir -p "$INSTALL_DIR"
  BIN_PATH="${INSTALL_DIR}/gojig"
  if [[ "$FORCE_LOCAL" -eq 0 ]] && command -v curl >/dev/null 2>&1; then
    if [[ "$VERSION" == "latest" ]]; then
      URL="https://github.com/${REPO}/releases/latest/download/gojig_${OS}_${ARCH}.tar.gz"
    else
      URL="https://github.com/${REPO}/releases/download/${VERSION}/gojig_${OS}_${ARCH}.tar.gz"
    fi
    TMP_TAR="$(mktemp)"
    if curl -fsSL "$URL" -o "$TMP_TAR" 2>/dev/null; then
      tar -xzf "$TMP_TAR" -C "$INSTALL_DIR" gojig
      chmod +x "$BIN_PATH"
      rm -f "$TMP_TAR"
      ok "Updated gojig from ${URL}"
      exit 0
    else
      rm -f "$TMP_TAR"
      warn "No downloadable release found at ${URL}; trying local rebuild..."
    fi
  fi
  if [[ -f "${SCRIPT_DIR}/go.mod" ]] && command -v go >/dev/null 2>&1; then
    (cd "$SCRIPT_DIR" && go build -o "$BIN_PATH" ./cmd/gojig)
    chmod +x "$BIN_PATH"
    ok "Rebuilt and updated gojig from local checkout"
    exit 0
  fi
  fail "Could not update gojig."
  exit 1
fi

echo ""
echo "╔══════════════════════════════════════════════╗"
echo "║       gojig installer (SDKMAN-style)         ║"
echo "╚══════════════════════════════════════════════╝"
echo ""

echo "1) Checking prerequisites..."
OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
ARCH="$(uname -m)"
case "$ARCH" in
  x86_64|amd64) ARCH="amd64" ;;
  aarch64|arm64) ARCH="arm64" ;;
esac
ok "Platform: ${OS}/${ARCH}"

for tool in git curl; do
  command -v "$tool" >/dev/null 2>&1 && ok "$tool found" || warn "$tool not found (recommended)"
done

HAS_GO=0
if command -v go >/dev/null 2>&1; then
  ok "$(go version)"
  HAS_GO=1
else
  fail "Go toolchain not found. Install from https://go.dev/dl/"
fi
command -v gopls >/dev/null 2>&1 && ok "gopls found" || warn "gopls missing (optional LSP)"
command -v golangci-lint >/dev/null 2>&1 && ok "golangci-lint found" || warn "golangci-lint missing (optional linter)"
command -v dlv >/dev/null 2>&1 && ok "dlv (Delve) found" || warn "dlv missing (optional debugger)"

echo ""
echo "2) Installing gojig binary into ${INSTALL_DIR}..."
mkdir -p "$INSTALL_DIR"
BIN_PATH="${INSTALL_DIR}/gojig"

INSTALLED=0
if [[ "$FORCE_LOCAL" -eq 0 ]] && command -v curl >/dev/null 2>&1; then
  if [[ "$VERSION" == "latest" ]]; then
    URL="https://github.com/${REPO}/releases/latest/download/gojig_${OS}_${ARCH}.tar.gz"
  else
    URL="https://github.com/${REPO}/releases/download/${VERSION}/gojig_${OS}_${ARCH}.tar.gz"
  fi
  TMP_TAR="$(mktemp)"
  if curl -fsSL "$URL" -o "$TMP_TAR" 2>/dev/null; then
    tar -xzf "$TMP_TAR" -C "$INSTALL_DIR" gojig
    chmod +x "$BIN_PATH"
    rm -f "$TMP_TAR"
    ok "Downloaded release binary from ${URL}"
    INSTALLED=1
  else
    rm -f "$TMP_TAR"
    warn "No downloadable release found at ${URL}; trying local build..."
  fi
fi

if [[ "$INSTALLED" -eq 0 ]]; then
  if [[ -f "${SCRIPT_DIR}/bin/gojig" ]]; then
    cp "${SCRIPT_DIR}/bin/gojig" "$BIN_PATH"
    chmod +x "$BIN_PATH"
    ok "Installed prebuilt local binary from ${SCRIPT_DIR}/bin/gojig"
    INSTALLED=1
  elif [[ "$HAS_GO" -eq 1 && -f "${SCRIPT_DIR}/go.mod" ]]; then
    (cd "$SCRIPT_DIR" && go build -o "$BIN_PATH" ./cmd/gojig)
    chmod +x "$BIN_PATH"
    ok "Built and installed from local checkout"
    INSTALLED=1
  else
    fail "Could not install gojig binary."
    exit 1
  fi
fi

echo ""
echo "3) Running gojig CLI self-check..."
"$BIN_PATH" -h 2>&1 | head -n 5 || true

echo ""
echo "4) Configuring Continue MCP in workspace: ${WORKSPACE}"
"$BIN_PATH" -init -workspace "$WORKSPACE"

echo ""
echo "Done! Add ${INSTALL_DIR} to your PATH if needed:"
echo "  export PATH=\"${INSTALL_DIR}:\$PATH\""
echo ""
