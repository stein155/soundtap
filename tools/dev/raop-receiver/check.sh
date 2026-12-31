#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors
#
# The AirPlay sender for speakers of other makers (app/internal/raop) against a receiver it
# was not written with: an unpatched shairport-sync 5.6, built for classic RAOP only or, with
# airplay2, for AirPlay 2 with its PTP clock daemon. The raop test plays a stream whose every
# frame carries its own number for 3 s; PASS when the receiver played at least 2 s of it
# unchanged and in order, with nothing else but silence.
#
#   make raop-check                                           builds the test binary, then
#   make raop-check-airplay2                                  runs this
#   tools/dev/raop-receiver/check.sh <raop.test> [airplay2]   with a test binary built for linux
#
# The AirPlay 2 receiver takes PTP only from another address than its own, so the sender runs
# in a second container on a network of their own, and they share what was played through a
# volume. Uses whatever docker points at (DOCKER_HOST); build where builds belong, not on a
# speaker or a test computer.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
binary=${1:?usage: check.sh <raop.test> [airplay2]}
mode=${2:-classic}
ctx=$(mktemp -d)
trap 'rm -rf "${ctx}"' EXIT INT TERM
cp "${binary}" "${ctx}/raop.test"
if [ "${mode}" = classic ]; then
	cp "${here}/Dockerfile" "${here}/shairport-sync.conf" "${here}/run.sh" "${ctx}/"
	tag=soundtap-raop-receiver:check
	docker build -q -t "${tag}" "${ctx}" >/dev/null
	docker run --rm "${tag}"
	exit
fi
[ "${mode}" = airplay2 ] || { echo "usage: check.sh <raop.test> [airplay2]"; exit 2; }
cp "${here}/Dockerfile.airplay2" "${here}/shairport-sync-airplay2.conf" "${here}/run-airplay2.sh" "${ctx}/"
tag=soundtap-raop-receiver:airplay2
docker build -q -t "${tag}" -f "${ctx}/Dockerfile.airplay2" "${ctx}" >/dev/null
name=soundtap-raop-airplay2-$$
trap 'docker rm -f "${name}" >/dev/null 2>&1 || true; docker network rm "${name}" >/dev/null 2>&1 || true
	docker volume rm "${name}" >/dev/null 2>&1 || true; rm -rf "${ctx}"' EXIT INT TERM
docker network create "${name}" >/dev/null
docker volume create "${name}" >/dev/null
docker run -d --name "${name}" --network "${name}" -v "${name}:/out" "${tag}" >/dev/null
sleep 3
at=$(docker inspect -f '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' "${name}")
if docker run --rm --network "${name}" -v "${name}:/out" -e "SOUNDTAP_RAOP_RECEIVER=${at}:7000" \
	-e SOUNDTAP_RAOP_OUTPUT=/out/played.raw "${tag}" \
	/raop.test -test.run '^TestAirPlay2Receiver$' -test.count=1 -test.v; then
	echo "PASS: an AirPlay 2 shairport-sync played the stream unchanged"
	exit 0
fi
echo "--- shairport-sync"
docker exec "${name}" tail -n 40 /out/sps.log
echo "--- nqptp"
docker exec "${name}" tail -n 20 /out/nqptp.log
echo "FAIL: the AirPlay 2 receiver did not play the stream as sent"
exit 1
