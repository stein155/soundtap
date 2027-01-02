#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors
#
# A time sync reply that comes 4 s late must not make snapclient reconnect, replies that
# come slowly must not set its clock, and a clock that has none takes the first even so
# (patch 0006).
# Builds snapclient 0.35 with SoundTap's patches in a container and runs it against a
# stand-in for snapserver that holds 30 quick syncs back 0.8 s and one later reply 4 s, as a
# leader's Wi-Fi uplink that falls behind holds up the whole stream, and then a new
# snapclient against one that holds every reply 0.8 s. PASS when snapclient keeps its
# connection, its clock ends the quick syncs within 50 ms, and with all replies slow it
# takes the first into its empty clock.
#
#   tools/dev/snapclient-timesync/check.sh          with every patch
#   SKIP=0006 tools/dev/snapclient-timesync/check.sh without the longer wait: expect FAIL
#
# Uses whatever docker points at (DOCKER_HOST); build where builds belong, not on a speaker
# or a test computer.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
ctx=$(mktemp -d)
trap 'rm -rf "${ctx}"' EXIT INT TERM
cp "${here}/Dockerfile" "${here}/timesync.py" "${ctx}/"
mkdir "${ctx}/patches"
cp "${here}/../../../os/package/soundtap-snapcast/"*.patch "${ctx}/patches/"
tag=soundtap-snapclient-timesync:${SKIP:-all}
docker build -q --build-arg "SKIP=${SKIP:-none}" -t "${tag}" "${ctx}" >/dev/null
docker run --rm "${tag}"
