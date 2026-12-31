#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors
#
# What clients send must not grow snapserver's status past what soundtapd reads (patch 0004).
# Builds snapserver 0.35 with SoundTap's patches in a container, connects a device that
# plays along, two clients with a 600 kB host name and a burst of 100 made-up ids to the
# stream port, and reads Server.GetStatus from the control port as soundtapd does. PASS when
# the status stays under soundtapd's 1 MiB, holds at most 64 clients, still has the device,
# and that device can connect again once the server is full.
#
#   tools/dev/snapserver-hello/check.sh          with every patch
#   SKIP=0004 tools/dev/snapserver-hello/check.sh without the bound: expect FAIL
#
# Uses whatever docker points at (DOCKER_HOST); build where builds belong, not on a speaker
# or a test computer.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
ctx=$(mktemp -d)
trap 'rm -rf "${ctx}"' EXIT INT TERM
cp "${here}/Dockerfile" "${here}/hello.py" "${ctx}/"
mkdir "${ctx}/patches"
cp "${here}/../../../os/package/soundtap-snapcast/"*.patch "${ctx}/patches/"
tag=soundtap-snapserver-hello:${SKIP:-all}
docker build -q --build-arg "SKIP=${SKIP:-none}" -t "${tag}" "${ctx}" >/dev/null
docker run --rm "${tag}"
