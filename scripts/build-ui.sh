#!/usr/bin/env bash
# Builds the browser bundle into ui/dist (module.yaml and ui/), the layout the
# Prusa Plugin Marketplace's builder packs, after the UI library and the
# client SDK in .core. The builder runs this as its bundle-command; build.sh
# does the same as part of a full build.
set -euo pipefail
cd "$(dirname "$0")/.."

if ! command -v pnpm > /dev/null 2>&1; then
	if command -v corepack > /dev/null 2>&1; then corepack enable pnpm; else npm install -g pnpm@11.3.0; fi
fi

(cd .core/packages/typescript && pnpm install --frozen-lockfile --silent && pnpm run build > /dev/null)
(cd .core/packages/svelte && pnpm install --frozen-lockfile --silent && pnpm run build > /dev/null)
(cd ui && pnpm install --frozen-lockfile --silent && pnpm run build)
test -f ui/dist/ui/index.js && test -f ui/dist/module.yaml
