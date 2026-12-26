#!/usr/bin/env bash
# install-watch.sh — make sure bin/nudge-watch (the overview popup) exists and is current.
#
# Order: build from source when Go is available (always matches this checkout), else
# download the release binary for this OS/arch. --force rebuilds.
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
BIN="$ROOT/bin/nudge-watch"
REPO="harnessed-ai/tmux-nudge"

stale() {
	[ -x "$BIN" ] || return 0
	# Out of date when any Go source is newer than the binary.
	[ -n "$(find "$ROOT/cmd" "$ROOT/internal" "$ROOT/go.mod" \( -name '*.go' -o -name go.mod \) -newer "$BIN" 2>/dev/null | head -1)" ]
}

if [ "${1:-}" != "--force" ] && ! stale; then exit 0; fi

tmp="$(mktemp -d)"
# Installed under a temporary name first, so nothing ever runs a half-written binary.
trap 'rm -rf "$tmp" "$BIN.new.$$"' EXIT
place() {
	install -m 0755 "$tmp/nudge-watch" "$BIN.new.$$"
	mv -f "$BIN.new.$$" "$BIN"
}

if command -v go >/dev/null 2>&1; then
	version="$(git -C "$ROOT" describe --tags --always --dirty 2>/dev/null || echo dev)"
	if (cd "$ROOT" && go build -trimpath -ldflags "-s -w -X main.version=$version" -o "$tmp/nudge-watch" ./cmd/nudge-watch); then
		place
		echo "✓ built $BIN"
		exit 0
	fi
	echo "Building with Go failed; trying the release download instead." >&2
fi

os="$(uname -s | tr '[:upper:]' '[:lower:]')"
arch="$(uname -m)"
case "$arch" in x86_64|amd64) arch=amd64 ;; arm64|aarch64) arch=arm64 ;; esac
url="https://github.com/$REPO/releases/latest/download/nudge-watch_${os}_${arch}.tar.gz"
if curl -fsSL "$url" -o "$tmp/a.tgz" && tar -xzf "$tmp/a.tgz" -C "$tmp" && [ -f "$tmp/nudge-watch" ]; then
	place
	echo "✓ downloaded $BIN"
else
	echo "✗ The overview popup needs Go (to build it) or a release binary, and neither worked." >&2
	echo "  Tried: $url" >&2
	echo "  Install Go (https://go.dev/dl) and try again. nudge's alerts work without it." >&2
	exit 1
fi
