#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors
#
# The AirPlay sender for speakers of other makers (app/internal/raop) against a receiver it
# was not written with: an unpatched shairport-sync 5.6 built for classic RAOP only. The raop
# test plays a stream whose every frame carries its own number for 3 s; PASS when the
# receiver played at least 2 s of it unchanged and in order, with nothing else but silence.
#
#   make raop-check                                  builds the test binary, then runs this
#   tools/dev/raop-receiver/check.sh <raop.test>     with a test binary built for linux
#
# Uses whatever docker points at (DOCKER_HOST); build where builds belong, not on a speaker
# or a lab Pi.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
binary=${1:?usage: check.sh <raop.test>}
ctx=$(mktemp -d)
trap 'rm -rf "${ctx}"' EXIT INT TERM
cp "${here}/Dockerfile" "${here}/shairport-sync.conf" "${here}/run.sh" "${ctx}/"
cp "${binary}" "${ctx}/raop.test"
tag=soundtap-raop-receiver:check
docker build -q -t "${tag}" "${ctx}" >/dev/null
docker run --rm "${tag}"
