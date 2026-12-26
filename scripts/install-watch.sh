#!/usr/bin/env bash
# install-watch.sh — make sure bin/nudge-watch (the overview popup) exists and is current.
#
# Order: build from source when Go is available (always matches this checkout), else
# download this version's release binary for this OS/arch and check it against the
# release's SHA256SUMS. --force rebuilds.
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
BIN="$ROOT/bin/nudge-watch"
REPO="harnessed-ai/tmux-nudge"

stale() {
	[ -x "$BIN" ] || return 0
	# Out of date when any Go source or VERSION is newer than the binary.
	[ -n "$(find "$ROOT/cmd" "$ROOT/internal" "$ROOT/go.mod" "$ROOT/VERSION" \( -name '*.go' -o -name go.mod -o -name VERSION \) -newer "$BIN" 2>/dev/null | head -1)" ]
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
file="nudge-watch_${os}_${arch}.tar.gz"
url="https://github.com/$REPO/releases/download/v$(cat "$ROOT/VERSION")"

sha256() {
	if command -v shasum >/dev/null 2>&1; then shasum -a 256 "$1"; else sha256sum "$1"; fi | awk '{ print $1 }'
}

if curl -fsSL "$url/$file" -o "$tmp/$file" && curl -fsSL "$url/SHA256SUMS" -o "$tmp/SHA256SUMS"; then
	want="$(awk -v f="$file" '$2 == f { print $1 }' "$tmp/SHA256SUMS")"
	if [ -z "$want" ] || [ "$want" != "$(sha256 "$tmp/$file")" ]; then
		echo "✗ $file doesn't match the release's checksum, so it was not installed." >&2
		exit 1
	fi
	tar -xzf "$tmp/$file" -C "$tmp" nudge-watch
	place
	echo "✓ downloaded $BIN (checksum verified)"
else
	echo "✗ The overview popup needs Go (to build it) or a release binary, and neither worked." >&2
	echo "  Tried: $url/$file" >&2
	echo "  Install Go (https://go.dev/dl) and try again. nudge's alerts work without it." >&2
	exit 1
fi
