#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

# Boot the untested boards (ADR 0144) in QEMU, from the NAND a simulated install of this very
# package left (docs/contributors/testing/boot-test.md):
#
#   os/tests/boot/slot-boot-test.sh <package.stu> <exports> [--must-fail old-recipe|kernel]
#
# exports is what NANDSIM_EXPORT made os/tests/installer/nandsim-install-test.sh fill;
# `tools/ci/run-build.sh gate boot` does both. --must-fail puts a known fault on every chip and
# passes only when each is found.
#
# Per board and slot, from the bytes on the simulated chip: our U-Boot starts the installed
# kernel on the board's tree and name; after four starts nobody confirmed it goes back to the
# other slot by itself; one start with the count at the limit does the same, which is how a
# trial ends; and so does a slot whose kernel is damaged.
#
# Env:
#   SLOT_BOOT_IMAGE_CACHE  directory that keeps the image (QEMU, compiled) as a docker save
#               tarball between runs; CI restores it with actions/cache
set -eu
if [ "$#" -lt 2 ] || [ ! -f "$1" ] || [ ! -d "$2" ]; then
	echo "usage: slot-boot-test.sh <package.stu> <exports of the install gate> [--must-fail old-recipe|kernel]" >&2
	exit 2
fi
REPO=$(CDPATH= cd -- "$(dirname -- "$0")/../../.." && pwd)
PACKAGE=$(CDPATH= cd -- "$(dirname -- "$1")" && pwd)/${1##*/}
EXPORTS=$(CDPATH= cd -- "$2" && pwd)
shift 2
CONTEXT=${REPO}/os/tests/boot/qemu
# Named after all that goes into it, so a changed machine is a new image and never the cached one.
sums=$(cd "${CONTEXT}" && find . -type f ! -name '.*' -print | LC_ALL=C sort | xargs sha256sum)
KEY=$(printf %s "${sums}" | sha256sum | cut -c1-12)
ARCH=$(docker info --format '{{.Architecture}}')
IMAGE=soundtap-slot-boot:${ARCH}-${KEY}
CACHED=${SLOT_BOOT_IMAGE_CACHE:+${SLOT_BOOT_IMAGE_CACHE}/$(printf %s "${IMAGE}" | tr : _).tar}
if ! docker image inspect "${IMAGE}" >/dev/null 2>&1 && [ -n "${CACHED}" ] && [ -f "${CACHED}" ]; then
	docker load -i "${CACHED}" || echo "WARNING: cached boot test image did not load; building it" >&2
fi
if ! docker image inspect "${IMAGE}" >/dev/null 2>&1; then
	docker build --tag "${IMAGE}" "${CONTEXT}"
fi
if [ -n "${CACHED}" ] && [ ! -f "${CACHED}" ]; then
	# Only this one: the cache must not grow with every machine it has seen.
	mkdir -p "${SLOT_BOOT_IMAGE_CACHE}"
	find "${SLOT_BOOT_IMAGE_CACHE}" -maxdepth 1 -name '*.tar' -delete
	docker save -o "${CACHED}" "${IMAGE}"
fi
exec docker run --rm --init --network none -e PYTHONDONTWRITEBYTECODE=1 \
	-v "${REPO}/os":/repo/os:ro -v "${PACKAGE}":/package.stu:ro -v "${EXPORTS}":/exports:ro \
	-w /repo/os/tests "${IMAGE}" python3 -m boot.slot_boot /package.stu /exports "$@"
