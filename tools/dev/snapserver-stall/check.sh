#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors
#
# A stall of snapserver's pipe reader must not leave a lasting backlog in the tap (patch 0001).
# Builds snapserver 0.35 with SoundTap's patches in a container, feeds its pipe in real time
# the way soundtapd's tap does (a 256 KiB pipe, written without blocking), stops snapserver
# for 0.8 s (caught up) and for 3 s (longer than the pipe holds), and times how long the
# pipe takes to drain each time. A writer pause must still keep the audio after it. PASS
# when every stall drains within 1 s and stays drained.
#
#   tools/dev/snapserver-stall/check.sh          with every patch
#   SKIP=0001 tools/dev/snapserver-stall/check.sh without the catch-up: expect FAIL
#
# Uses whatever docker points at (DOCKER_HOST); build where builds belong, not on a speaker
# or a test computer.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
ctx=$(mktemp -d)
trap 'rm -rf "${ctx}"' EXIT INT TERM
cp "${here}/Dockerfile" "${here}/stall.py" "${ctx}/"
mkdir "${ctx}/patches"
cp "${here}/../../../os/package/soundtap-snapcast/"*.patch "${ctx}/patches/"
tag=soundtap-snapserver-stall:${SKIP:-all}
docker build -q --build-arg "SKIP=${SKIP:-none}" -t "${tag}" "${ctx}" >/dev/null
docker run --rm "${tag}"
