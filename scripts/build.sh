#!/usr/bin/env bash
# Builds the print-requests module into release/print-requests, the folder
# Prusa Connect installs from.
#
#   scripts/build.sh                 # linux arm64 + amd64 (Pi, server, Docker) and this Mac
#   PLATFORMS="linux/arm64" scripts/build.sh
#   SKIP_TESTS=1 scripts/build.sh    # build without running the tests
#
# Needs: git, Go 1.26 or newer, Node 22 or newer. pnpm is installed when missing.
#
# The extension SDK and the UI library are not published yet, so the script
# keeps a checkout of prusa-connect in .core, at PRUSA_CONNECT_REF.
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
cd "$ROOT"

REF=${PRUSA_CONNECT_REF:-v0.1.0-beta.3}
PLATFORMS=${PLATFORMS:-"linux/arm64 linux/amd64 $(go env GOOS)/$(go env GOARCH)"}
NAME=print-requests
RELEASE=release/$NAME

say() { printf '\n\033[1m==> %s\033[0m\n' "$*"; }
need() { command -v "$1" > /dev/null 2>&1 || { echo "Missing $1. $2"; exit 1; }; }

need git "Install the Xcode command line tools: xcode-select --install"
need go "Install Go 1.26 or newer: brew install go"
need node "Install Node 22 or newer: brew install node"

GO_MINOR=$(go env GOVERSION | sed -E 's/^go1\.([0-9]+).*/\1/')
if [ "$GO_MINOR" -lt 26 ]; then
	echo "Go $(go env GOVERSION) is too old; the SDK needs 1.26. brew upgrade go"
	exit 1
fi

if ! command -v pnpm > /dev/null 2>&1; then
	say "Installing pnpm"
	# Node 25 and later ship no corepack, so npm installs pnpm.
	if command -v corepack > /dev/null 2>&1; then corepack enable pnpm; else npm install -g pnpm@11.3.0; fi
	command -v pnpm > /dev/null 2>&1 || { echo "pnpm is still missing. Run: npm install -g pnpm@11.3.0"; exit 1; }
fi

# --- the prusa-connect checkout -------------------------------------------
if [ -L .core ]; then
	say "Using the prusa-connect checkout .core points at: $(readlink .core)"
elif [ -d .core/.git ]; then
	say "Updating .core to $REF"
	git -C .core fetch --depth 1 origin "$REF" && git -C .core checkout -q FETCH_HEAD
else
	say "Fetching prusa-connect $REF into .core"
	rm -rf .core
	if ! git clone --depth 1 --branch "$REF" https://github.com/prusa3d/prusa-connect .core; then
		echo "No ref $REF; taking main. Set PRUSA_CONNECT_REF to choose another."
		git clone --depth 1 https://github.com/prusa3d/prusa-connect .core
	fi
fi

echo "prusa-connect at $(git -C .core describe --tags --always 2> /dev/null || echo unknown), version $(cat .core/VERSION)"

# --- the browser half --------------------------------------------------------
# A package is rebuilt only when its dist is missing or something it is built
# from is newer than it; FORCE_LIBS=1 rebuilds both. This takes the build from
# about 12 seconds to none when prusa-connect has not changed.
stale() {
	[ -n "${FORCE_LIBS:-}" ] && return 0
	[ -d "$1/dist" ] || return 1
	[ -n "$(find "$1/src" "$1/package.json" "$1/pnpm-lock.yaml" "$1/scripts" "$1/locales" -newer "$1/dist" -type f 2> /dev/null | head -1)" ]
}

say "Building the UI library and the client SDK (first run takes a minute)"
for pkg in typescript svelte; do
	dir=.core/packages/$pkg
	if [ ! -d "$dir/dist" ] || stale "$dir"; then
		(cd "$dir" && pnpm install --frozen-lockfile --silent && pnpm run build > /dev/null)
	else
		echo "$pkg is up to date (FORCE_LIBS=1 rebuilds it)"
	fi
done

say "Building the staff pages"
(cd ui && pnpm install --frozen-lockfile --silent && pnpm run build)
test -f ui/dist/ui/index.js || { echo "The bundle did not build"; exit 1; }

say "Building the public portal"
# A page of its own, built into internal/portal/static, which the Go binary embeds.
(cd portal-ui && pnpm install --frozen-lockfile --silent && pnpm run build > /dev/null)
test -f internal/portal/static/index.html || { echo "The portal did not build"; exit 1; }
scripts/portal-stamp.sh > internal/portal/static/SOURCES

# --- the Go half ----------------------------------------------------------------
if [ -n "${SKIP_TESTS:-}" ]; then
	say "Skipping the tests (SKIP_TESTS is set)"
else
	say "Testing the staff pages and the portal"
	(cd ui && pnpm run --if-present test)
	(cd portal-ui && pnpm run --if-present test)

	say "Testing the Go half"
	go test ./...
fi

rm -rf "$RELEASE"
mkdir -p "$RELEASE"
cp -R ui/dist/. "$RELEASE"/

for platform in $PLATFORMS; do
	goos=${platform%/*}
	goarch=${platform#*/}
	ext=""
	[ "$goos" = windows ] && ext=".exe"
	out="$RELEASE/${NAME}_${goos}_${goarch}${ext}"
	say "Building $out"
	CGO_ENABLED=0 GOOS=$goos GOARCH=$goarch go build -trimpath -ldflags "-s -w" -o "$out" .
	chmod +x "$out"
done

# --- checksums ------------------------------------------------------------
if command -v sha256sum > /dev/null 2>&1; then SHA="sha256sum"; else SHA="shasum -a 256"; fi
(
	cd "$RELEASE"
	find . -type f ! -name checksums.txt | sed 's|^\./||' | LC_ALL=C sort | while IFS= read -r file; do
		$SHA "$file"
	done > checksums.txt
)

VERSION=$(sed -n "s/^version:[ ]*//p" module.yaml)
ARCHIVE=release/$NAME-$VERSION.tar.gz
tar -C release -czf "$ARCHIVE" "$NAME"

say "Done: $RELEASE and $ARCHIVE"
ls -la "$RELEASE"
cat << EOF

Next:
  * Docker (server or Pi):  see deploy/README.md
  * Or straight into a server you run with the binary:
      prusa-connect module add github.com/uf-cpe-design-lab/print-requests@$(sed -n 's/^version:[ ]*//p' module.yaml) \\
        -config <your config.yaml> -from $RELEASE -approve -approve-listen
EOF
