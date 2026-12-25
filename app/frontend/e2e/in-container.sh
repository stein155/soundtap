#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

# Runs the end-to-end tests inside the Makefile's PLAYWRIGHT_IMAGE, with /e2e (this
# directory), /tools (docs/tools, for the demo speaker) and /dist (the built web UI) mounted
# read-only: `make test-e2e`. The test runner is the one whose browsers the image carries:
# PLAYWRIGHT_VERSION, which the Makefile reads from the image's name.
# With UPDATE_SCREENS=1 and /e2e writable (`make update-e2e-screens`), it takes new reference
# shots for visual.spec.mjs and copies them back to /e2e/screenshots.
# E2E_PART names one part of the tests instead of all of them: CI runs the four parts on four
# runners side by side, each against a demo speaker of its own.
set -eu
PARTS='visual-phone-light visual-phone-dark visual-wide rest'

# Playwright on the tests of one part (or `all`), with the arguments that follow the part.
# visual.spec.mjs is two thirds of the run, so three parts share it by the test's name
# (`<scene> <size> <scheme>`): the phone in light, the phone in dark, and whatever is neither,
# so a size or scheme added later lands in the third. `rest` is every other file.
run_part() {
	part=$1
	shift
	case ${part} in
	all) ;;
	visual-phone-light) set -- "$@" visual.spec.mjs --grep ' phone light$' ;;
	visual-phone-dark) set -- "$@" visual.spec.mjs --grep ' phone dark$' ;;
	visual-wide) set -- "$@" visual.spec.mjs --grep-invert ' phone (light|dark)$' ;;
	rest)
		for spec in *.spec.mjs; do
			[ "${spec}" = visual.spec.mjs ] || set -- "$@" "${spec}"
		done
		;;
	*)
		echo "unknown E2E_PART ${part}; parts: ${PARTS}" >&2
		return 2
		;;
	esac
	npx playwright test --config playwright.config.mjs "$@"
}

# The number of tests a part holds, by Playwright's own list, into ${counted}.
count() {
	run_part "$1" --list >/tmp/w/list
	counted=$(sed -n 's/^Total: \([0-9]*\) tests\{0,1\} in .*/\1/p' /tmp/w/list)
	[ -n "${counted}" ] || { echo "no test count for ${1}" >&2; return 1; }
}

mkdir /tmp/w && cd /tmp/w
npm i --no-audit --no-fund "@playwright/test@${PLAYWRIGHT_VERSION:?}" >/dev/null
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
	# Only the shots the comparison would fail, and new ones: a shot with the same pixels keeps
	# its bytes, which the PNG encoder of another host would write differently.
	npx playwright test --config playwright.config.mjs --update-snapshots=changed visual.spec.mjs
	mkdir -p /e2e/screenshots && cp screenshots/*.png /e2e/screenshots/
else
	# The parts together are the whole suite, test for test: a test that fell between them
	# would run nowhere in CI. One part checks it, before it runs its own tests.
	if [ "${E2E_PART:-all}" = rest ]; then
		count all
		whole=${counted}
		sum=0
		for part in ${PARTS}; do
			count "${part}"
			sum=$((sum + counted))
		done
		[ "${sum}" = "${whole}" ] || { echo "the parts hold ${sum} tests, the suite ${whole}" >&2; exit 1; }
		echo "the ${whole} tests of the suite are the parts' ${sum}"
	fi
	rc=0
	# shellcheck disable=SC2310 # run_part ends in Playwright, whose status is the run's
	run_part "${E2E_PART:-all}" "$@" || rc=$?
	# What Playwright kept of a failed test, for a shot the actual and the diff image, to
	# whoever mounted /results (make test-e2e: output/e2e-results, which CI uploads).
	[ "${rc}" = 0 ] || [ ! -d /results ] || [ ! -d test-results ] || cp -R test-results/. /results/
	exit "${rc}"
fi
