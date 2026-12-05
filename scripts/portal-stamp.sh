#!/usr/bin/env bash
# Prints the fingerprint of the portal's sources: the SHA-256 of every file
# under portal-ui/ that git keeps, outside node_modules. scripts/build.sh writes
# it beside the built portal in internal/portal/static/SOURCES, and CI checks
# that the committed one matches, so the built portal is never older than its
# sources. The fingerprint is the same on every machine; the build is not.
set -euo pipefail
cd "$(dirname "$0")/.."
if command -v sha256sum > /dev/null 2>&1; then SHA="sha256sum"; else SHA="shasum -a 256"; fi
git ls-files -co --exclude-standard -- portal-ui | grep -v '/node_modules/' | LC_ALL=C sort |
	while IFS= read -r file; do $SHA "$file"; done | $SHA | cut -d' ' -f1
