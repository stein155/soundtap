#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors
#
# A Home tile relay client that stops answering must not stall AirPlay for other senders
# (patch 0009). Builds shairport-sync 5.6 with SoundTap's patches in a container, sets up a
# relay stream that never reads its event channel, posts MediaRemote frames to it, and times
# OPTIONS from a second sender. PASS when each is answered within 1 s. Then, with
# shairport-sync built with AddressSanitizer, a second relay client disconnects while a post
# is stuck on the first: PASS when ASan reports nothing and OPTIONS is still answered.
#
#   tools/dev/mrp-relay-stall/check.sh          with every patch
#   SKIP=0009 tools/dev/mrp-relay-stall/check.sh without the fix: expect FAIL
#
# Uses whatever docker points at (DOCKER_HOST); build where builds belong, not on a speaker
# or a test computer.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
ctx=$(mktemp -d)
trap 'rm -rf "${ctx}"' EXIT INT TERM
cp "${here}/Dockerfile" "${here}/shairport-sync.conf" "${here}/stall.py" "${ctx}/"
mkdir "${ctx}/patches"
cp "${here}/../../../os/package/soundtap-shairport-sync/"*.patch "${ctx}/patches/"
tag=soundtap-mrp-relay-stall:${SKIP:-all}
docker build -q --build-arg "SKIP=${SKIP:-none}" -t "${tag}" "${ctx}" >/dev/null
docker run --rm -e MODE=stall "${tag}"
docker run --rm -e MODE=race "${tag}"
