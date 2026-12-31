#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors
#
# A follower's latency change must not click (snapclient patch 0003). Builds snapserver and
# snapclient 0.35 with SoundTap's patches in a container, plays a sine through them the way a
# group does (a pipe source at 46875 Hz, snapclient's file player at 48 kHz), changes the
# client's latency four times as a leader does, and looks for steps in the client's output
# that the sine cannot make. Then it walks the latency 1 ms per 3 s tick, as a leader
# follows a drifting follower. PASS when every change made snapclient hard sync, no walk
# step did, and nothing stepped. First fadein.cpp drives snapclient's Stream directly: a
# sync that resumes the sound late in a buffer must fade it in on into the next one.
#
#   tools/dev/snapclient-resync/check.sh          with every patch
#   SKIP=0003 tools/dev/snapclient-resync/check.sh without the fade: expect FAIL
#
# Uses whatever docker points at (DOCKER_HOST); build where builds belong, not on a speaker
# or a test computer.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
ctx=$(mktemp -d)
trap 'rm -rf "${ctx}"' EXIT INT TERM
cp "${here}/Dockerfile" "${here}/resync.py" "${here}/fadein.cpp" "${ctx}/"
mkdir "${ctx}/patches"
cp "${here}/../../../os/package/soundtap-snapcast/"*.patch "${ctx}/patches/"
tag=soundtap-snapclient-resync:${SKIP:-all}
docker build -q --build-arg "SKIP=${SKIP:-none}" -t "${tag}" "${ctx}" >/dev/null
docker run --rm "${tag}"
