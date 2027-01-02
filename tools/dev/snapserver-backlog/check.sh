#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors
#
# A client that falls behind must get the audio it can still play, and its time replies,
# without first waiting for what it can no longer play (patch 0007). Builds snapserver 0.35
# with SoundTap's patches in a container, feeds its pipe in real time, and connects a client
# with a small receive buffer at a latency of 400 ms that reads nothing for 3 s and asks
# the time halfway. PASS when after the stall at most 300 ms of chunks come too late to play
# and the time reply comes before at most 64 KiB of audio.
#
#   tools/dev/snapserver-backlog/check.sh          with every patch
#   SKIP=0007 tools/dev/snapserver-backlog/check.sh without the drop: expect FAIL
#
# Uses whatever docker points at (DOCKER_HOST); build where builds belong, not on a speaker
# or a test computer.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
ctx=$(mktemp -d)
trap 'rm -rf "${ctx}"' EXIT INT TERM
cp "${here}/Dockerfile" "${here}/backlog.py" "${ctx}/"
mkdir "${ctx}/patches"
cp "${here}/../../../os/package/soundtap-snapcast/"*.patch "${ctx}/patches/"
tag=soundtap-snapserver-backlog:${SKIP:-all}
docker build -q --build-arg "SKIP=${SKIP:-none}" -t "${tag}" "${ctx}" >/dev/null
docker run --rm "${tag}"
