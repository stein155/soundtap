#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors
#
# A failed control message to NQPTP must not end shairport-sync (patch 0014). Builds
# shairport-sync 5.6 with SoundTap's patches and nqptp in a container, then starts
# shairport-sync with every sendto to nqptp failing (ENOBUFS, through LD_PRELOAD). PASS when
# it keeps running.
#
#   tools/dev/nqptp-send-fail/check.sh          with every patch
#   SKIP=0014 tools/dev/nqptp-send-fail/check.sh without the fix: expect FAIL
#
# Uses whatever docker points at (DOCKER_HOST); build where builds belong, not on a speaker
# or a test computer.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
ctx=$(mktemp -d)
trap 'rm -rf "${ctx}"' EXIT INT TERM
cp "${here}/Dockerfile" "${here}/shairport-sync.conf" "${here}/shim.c" "${here}/run.sh" "${ctx}/"
mkdir "${ctx}/patches"
cp "${here}/../../../os/package/soundtap-shairport-sync/"*.patch "${ctx}/patches/"
tag=soundtap-nqptp-send-fail:${SKIP:-all}
docker build -q --build-arg "SKIP=${SKIP:-none}" -t "${tag}" "${ctx}" >/dev/null
docker run --rm "${tag}"
