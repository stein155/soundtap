#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

# Swap just soundtapd on a bench speaker in seconds: no Core build, no ssh, no press.
#
#   tools/dev/swap-soundtapd.sh <speaker-ip>            build this tree's soundtapd, install it
#   tools/dev/swap-soundtapd.sh <speaker-ip> rollback   back to the firmware's own soundtapd
#
# It goes through POST and DELETE /api/soundtapd, as tools/hil/install-app.sh does, with a
# paired client's token in place of the press on the speaker. The upload is unsigned and
# the speaker checks it as any app upload (ELF, CPU, main package, Core level). It runs at
# once and stays the speaker's app after a reboot, until rollback or the next STU install;
# init.d/soundtap drops it by itself when it fails three times in a row or never runs 60 s.
#
# SOUNDTAP_CLIENT_TOKEN  a paired client's token; or SOUNDTAP_TOKEN_FILE, a file holding it,
#                        plain or as {"token": "..."}. Never printed.
# WEB_DIST     the built web UI to embed (output/web/dist, from `make web`)
# GO_IMAGE     the Go container (the Makefile's GO_IMAGE)
# SHAIRPORT_VERBOSITY  extra shairport-sync flags, such as -vv: its debug log then reaches
#              soundtapd's log and the /api/debug bundle (empty: none)
# SHAIRPORT_HOME_STATE  a suffix for shairport-sync's Apple Home state file, such as -2: the
#              speaker then starts as never added to a home (for one the Home app removed
#              while unreachable, which iOS otherwise refuses to add again; empty: none)
# SWAP_CACHE   Go's build and module caches (${TMPDIR:-/tmp}/soundtap-swap-$(id -u))
set -eu
ip=${1:?usage: swap-soundtapd.sh <speaker-ip> [rollback]}
action=${2:-install}
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
WEB_DIST=${WEB_DIST:-${ROOT}/output/web/dist}
GO_IMAGE=${GO_IMAGE:-golang:1.26.12-bookworm@sha256:3b99e9aac875be108f84977411858dff8155b1ee26f154a4c025139f7b3353ff}
SWAP_CACHE=${SWAP_CACHE:-${TMPDIR:-/tmp}/soundtap-swap-$(id -u)}

work=$(mktemp -d)
trap 'rm -rf "${work}"' EXIT INT TERM
token=${SOUNDTAP_CLIENT_TOKEN:-}
if [ -z "${token}" ]; then
	file=${SOUNDTAP_TOKEN_FILE:?set SOUNDTAP_CLIENT_TOKEN or SOUNDTAP_TOKEN_FILE}
	token=$(sed -n 's/.*"token"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' "${file}")
	[ -n "${token}" ] || token=$(tr -d ' \r\n' <"${file}")
fi
# The token goes to curl in a file, so it is not in any process's arguments.
umask 077
printf 'X-SoundTap-Client-Token: %s\nOrigin: http://%s\nX-SoundTap-Confirm: soundtapd\n' \
	"${token}" "${ip}" >"${work}/headers"
umask 022

version() { curl -s -m 5 "http://${ip}/api/version" || true; }
now() { date +%s || true; }
fail() { echo "$*" >&2; exit 1; }

# call METHOD [curl args]: the answer's body in ${work}/answer, its HTTP status on stdout.
call() {
	m=$1
	shift
	curl -sS -m 300 -o "${work}/answer" -w '%{http_code}' -X "${m}" -H @"${work}/headers" "$@" \
		"http://${ip}/api/soundtapd" || true
}

# settle TEXT: until /api/version answers and differs from ${before} (and holds TEXT when
# given), at most 120 s; prints the answer.
settle() {
	since=$(now)
	while :; do
		got=$(version)
		if [ -n "${got}" ] && [ "${got}" != "${before}" ]; then
			case ${got} in *"$1"*) echo "${got}"; return ;; *) ;; esac
		fi
		t=$(now)
		[ "$((t - since))" -lt 120 ] || fail "no new /api/version ${1:+with $1 }after 120 s"
		sleep 1
	done
}

t0=$(now)
before=$(version)
[ -n "${before}" ] || fail "no answer from http://${ip}/api/version"
echo "before: ${before}"

case ${action} in
rollback)
	code=$(call DELETE)
	case ${code} in 2??) ;; *) fail "rollback: HTTP ${code}" ;; esac
	after=$(settle '')
	t2=$(now)
	echo "after: ${after} ($((t2 - t0)) s)"
	exit 0
	;;
install) ;;
*) fail "unknown action ${action}: install or rollback" ;;
esac

[ -f "${WEB_DIST}/index.html" ] || fail "no web UI in ${WEB_DIST}: run make web, or set WEB_DIST"
# A version that differs at every build, so the restart shows in /api/version.
head=$(git -C "${ROOT}" rev-parse --short=7 HEAD) || fail "not a git checkout: ${ROOT}"
ver=dev-${head}-$(date +%H%M%S || true)
uid=$(id -u)
gid=$(id -g)
# The mount point of the web UI: git keeps none in a fresh checkout.
mkdir -p "${SWAP_CACHE}" "${ROOT}/app/internal/web/dist"
docker run --rm --user "${uid}:${gid}" -e HOME=/tmp -e GOCACHE=/cache/build -e GOMODCACHE=/cache/mod \
	-e CGO_ENABLED=0 -e GOOS=linux -e GOARCH=arm -e GOARM=7 -e GOTOOLCHAIN=local \
	-v "${ROOT}/app:/src:ro" -v "${WEB_DIST}:/src/internal/web/dist:ro" -v "${SWAP_CACHE}:/cache" \
	-v "${work}:/out" -w /src "${GO_IMAGE}" \
	go build -trimpath -ldflags "-s -w -X main.version=${ver} -X main.shairportVerbosity=${SHAIRPORT_VERBOSITY:-} -X main.shairportHomeState=${SHAIRPORT_HOME_STATE:-}" -o /out/soundtapd ./cmd/soundtapd
t1=$(now)
echo "built ${ver} in $((t1 - t0)) s"

code=$(call POST -H 'Content-Type: application/octet-stream' --data-binary @"${work}/soundtapd")
case ${code} in 2??) ;; *) fail "upload: HTTP ${code}: $(cat "${work}/answer" || true)" ;; esac
after=$(settle "${ver}")
t2=$(now)
echo "after: ${after}"
echo "build $((t1 - t0)) s, upload and restart $((t2 - t1)) s"
