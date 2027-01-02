#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors
#
# How much of a group's sound a follower loses when its Wi-Fi holds for 2 to 5 s. Builds
# snapserver and snapclient 0.35 with SoundTap's patches in one container, streams FLAC at
# the speakers' rate with the buffer from os/overlay/etc/snapserver.conf, and runs the link
# between them at a limited rate with 1500-byte packets. Then it drops every packet for 2,
# 3, 4 and 5 s in turn (tc netem), so TCP backs off as on a Wi-Fi link that goes away, and
# counts the silence snapclient writes after each hold. PASS when a 2 s hold is inaudible.
# With BULK_S the leader downloads instead, and PASS means the stream went ahead of its ACKs.
#
#   tools/dev/group-outage/check.sh                    the branch's buffer
#   BUFFER_MS=1000 tools/dev/group-outage/check.sh     another buffer, to compare
#   RATE=2mbit HOLDS="2 5" tools/dev/group-outage/check.sh
#   SYSCTL=net.ipv4.tcp_thin_linear_timeouts=1 tools/dev/group-outage/check.sh
#   SHOWLOG=1 tools/dev/group-outage/check.sh          and print snapclient's info lines
#   BULK_S=20 tools/dev/group-outage/check.sh          a 20 s download next to the stream
#   SKIP=0009 BULK_S=20 tools/dev/group-outage/check.sh   the same without patch 0009
#
# Needs a docker that grants NET_ADMIN (DOCKER_HOST); build where builds belong, not on a
# speaker or a test computer.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
ctx=$(mktemp -d)
trap 'rm -rf "${ctx}"' EXIT INT TERM
cp "${here}/Dockerfile" "${here}/outage.py" "${here}/../../../os/overlay/etc/snapserver.conf" "${ctx}/"
mkdir "${ctx}/patches"
cp "${here}/../../../os/package/soundtap-snapcast/"*.patch "${ctx}/patches/"
if [ -n "${SKIP:-}" ]; then rm "${ctx}/patches/${SKIP}"-*.patch; fi
tag=soundtap-group-outage:${SKIP:-all}
docker build -q -t "${tag}" "${ctx}" >/dev/null
# the kernel's default unless SYSCTL names another setting
docker run --rm --cap-add NET_ADMIN --sysctl="${SYSCTL:-net.ipv4.tcp_thin_linear_timeouts=0}" --env "BUFFER_MS=${BUFFER_MS:-}" --env "RATE=${RATE:-}" \
	--env "HOLDS=${HOLDS:-2 3 4 5}" --env "LATENCY_MS=${LATENCY_MS:-400}" --env "SHOWLOG=${SHOWLOG:-}" \
	--env "BULK_S=${BULK_S:-}" "${tag}"
