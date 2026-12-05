#!/usr/bin/env bash
# Brings up Prusa Connect beta.3 with three simulated printers and this
# extension installed, on this computer, to play with.
#
#   scripts/play.sh            # build, install, start. Ctrl+C stops it.
#   scripts/play.sh --fresh    # forget the previous play data first
#
# Connect:        http://localhost:18080  (the account and password print below)
# Request portal: http://localhost:8090
#
# CONNECT_PORT and PORTAL_PORT change the ports, such as
#   CONNECT_PORT=18081 scripts/play.sh
set -euo pipefail

CONNECT_PORT=${CONNECT_PORT:-18080}
PORTAL_PORT=${PORTAL_PORT:-8090}

ROOT=$(cd "$(dirname "$0")/.." && pwd)
cd "$ROOT"
PLAY=$ROOT/.play
VERSION=$(sed -n 's/^version:[ ]*//p' module.yaml)

if [ "${1:-}" = "--fresh" ]; then rm -rf "$PLAY"; fi

# 0. Both ports must be free before the long build starts.
for port in "$CONNECT_PORT" "$PORTAL_PORT"; do
	if holder=$(lsof -nP -iTCP:"$port" -sTCP:LISTEN 2>/dev/null | awk 'NR==2 {print $1" (pid "$2")"}') && [ -n "$holder" ]; then
		echo "Port $port is taken by $holder." >&2
		echo "Stop it, or pick another port: CONNECT_PORT=... PORTAL_PORT=... scripts/play.sh" >&2
		exit 1
	fi
done

# 1. Build the release for this computer only.
PLATFORMS="$(go env GOOS)/$(go env GOARCH)" scripts/build.sh

# The program has the portal built in now. When the portal's sources did not
# change, put the committed build of it back, so the demo leaves git clean:
# the committed one is built against PRUSA_CONNECT_REF (see RELEASING.md).
if git diff --quiet -- internal/portal/static/SOURCES 2> /dev/null; then
	git checkout -q -- internal/portal/static && git clean -fq internal/portal/static
fi

# 2. A demo configuration whose record, modules and grants live in
#    .play/demo, which is where the demo looks for them.
mkdir -p "$PLAY/demo/config.d"
{
	echo "core:"
	echo "  overlay: $PLAY/demo/resources.json"
	echo "  modules: $PLAY/demo/modules"
	echo "  authz:"
	echo "    database: $PLAY/demo/config.d/authz.db"
} > "$PLAY/demo.yaml"

# 3. Install the extension into it, approving everything it asks for,
#    the portal's port included. core_url follows the Connect port so the
#    portal's camera snapshots reach this core.
printf '{"core_url": "http://127.0.0.1:%s"}\n' "$CONNECT_PORT" > "$PLAY/settings.json"
printf '\n\033[1m==> Installing print-requests %s into the demo\033[0m\n' "$VERSION"
(cd .core && go run ./cmd/prusa-connect module add "github.com/uf-cpe-design-lab/print-requests@$VERSION" \
	-config "$PLAY/demo.yaml" -from "$ROOT/release/print-requests" -settings "$PLAY/settings.json" \
	-approve -approve-listen -listen "portal=$PORTAL_PORT")

printf '\n\033[1m==> Starting Connect with three simulated printers\033[0m\n'
echo "    The first start builds the web app, which takes a few minutes."
echo
echo "    Connect:         http://localhost:$CONNECT_PORT  sign in with the account printed below"
echo "    Request portal:  http://localhost:$PORTAL_PORT   use any @example.edu address"
echo "    No mail server is set, so the portal shows its links on the page."
echo
echo "    Try: submit a request on the portal, approve it under Print requests,"
echo "    make a bed on the Beds tab, upload any .gcode, then send it to a"
echo "    simulated printer from the Beds tab and mark the bed done when it ends."
echo

# 4. Run the demo with that configuration. Ctrl+C stops everything.
cd .core
exec make demo DEMO_ARGS="-config $PLAY/demo.yaml -dir $PLAY/demo -addr 127.0.0.1:$CONNECT_PORT -log-level info"
