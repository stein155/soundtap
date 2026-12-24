#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

# Runs the end-to-end tests inside the Makefile's PLAYWRIGHT_IMAGE, with /e2e (this
# directory), /tools (docs/tools, for the demo speaker) and /dist (the built web UI) mounted
# read-only: `make test-e2e`. The test runner is the one whose browsers the image carries.
# With UPDATE_SCREENS=1 and /e2e writable (`make update-e2e-screens`), it takes new reference
# shots for visual.spec.mjs and copies them back to /e2e/screenshots.
set -eu
mkdir /tmp/w && cd /tmp/w
npm i --no-audit --no-fund @playwright/test@1.64.1 >/dev/null 2>&1
cp /e2e/*.mjs .
[ ! -d /e2e/screenshots ] || cp -R /e2e/screenshots .
node /tools/demo-server.mjs /dist 8080 &
server=$!
# The website's demo, made from the same build: site-demo.spec.mjs opens it on :8081.
node /tools/build-demo.mjs /dist /tmp/w/site/demo
node /tools/demo-server.mjs /tmp/w/site 8081 &
site=$!
trap 'kill "$server" "$site"' EXIT
# The server is up when it serves the page.
i=0
until node -e "fetch('http://127.0.0.1:8080/').then((r) => process.exit(r.ok ? 0 : 1), () => process.exit(1))"; do
	i=$((i + 1))
	[ "${i}" -lt 50 ] || { echo 'demo server did not start' >&2; exit 1; }
	sleep 0.2
done
if [ "${UPDATE_SCREENS:-}" = 1 ]; then
	npx playwright test --config playwright.config.mjs --update-snapshots=all visual.spec.mjs
	mkdir -p /e2e/screenshots && cp screenshots/*.png /e2e/screenshots/
else
	npx playwright test --config playwright.config.mjs "$@"
fi
