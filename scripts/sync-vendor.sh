#!/usr/bin/env bash
# Copies the components borrowed from @prusa/connect-ui (ui/src/vendor) to the
# portal, which builds on its own. Edit ui/src/vendor, then run this.
set -euo pipefail
cd "$(dirname "$0")/.."
rm -rf portal-ui/src/vendor
mkdir -p portal-ui/src/vendor
cp -R ui/src/vendor/connect-ui portal-ui/src/vendor/
find portal-ui/src/vendor -name '*.test.ts' -delete
