#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

# Build SoundTap, package it and put it through the install gate: the steps Build
# (build.yml), the OS build of a pull request (build-stu.yml) and a build host or laptop
# run, from this one script (ADR 0011).
#
#   tools/ci/run-build.sh [--reuse] [step ...]      steps in order; default: os stu
#
#   os     make os: kernel, root filesystem and bootloaders in output/os/images
#   stu    make stu, then the candidate in dist/: SoundTap-<os/VERSION>.stu, the preview
#          package SoundTap-<os/VERSION>-preview.stu (ADR 0133), each with its .sha256,
#          the commit and profile it was built from, SHA256SUMS and kernel.config
#   run    install-gate layer 2: the shipped soundtapd from the candidate's own rootfs
#   gate   install-gate layer 1: the candidate into simulated NAND, in the cells the model
#          table gives (os/support/gate_cells.py); SCENARIOS, when set, names the cells instead
#   boot   the boards marked untested in the model table (ADR 0146): the same install into
#          simulated NAND, and then our U-Boot, in QEMU, on what it left (output/boot-nand)
#
# --reuse keeps what tools/ci/buildroot-reuse.sh allows of a previous Buildroot tree:
# a build host's warm tree, minutes instead of an hour. CI never passes it: a hosted runner
# starts empty, and a release is built from an empty tree (ADR 0140).
# SOUNDTAP_PROFILE picks the profile (alpha or production) as for make.
# One build per checkout at a time: a second run waits for the first (where flock exists).
set -eu
ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/../.." && pwd)
cd "${ROOT}"
MAKE=${MAKE:-make}
reuse=
if [ "${1:-}" = --reuse ]; then reuse=1; shift; fi
steps=${*:-os stu}

for step in ${steps}; do
	case ${step} in
	os | stu | run | gate | boot) ;;
	*) echo "unknown step ${step}; steps: os stu run gate boot" >&2; exit 2 ;;
	esac
done

mkdir -p output dist
if command -v flock >/dev/null 2>&1; then
	exec 9>output/.build.lock
	flock 9
fi

version=$(tr -d ' \n' <os/VERSION)
stu=dist/SoundTap-${version}.stu
preview=dist/SoundTap-${version}-preview.stu
for step in ${steps}; do
	echo "== run-build: ${step}"
	case ${step} in
	os)
		[ -z "${reuse}" ] || sh tools/ci/buildroot-reuse.sh auto
		${MAKE} os
		# Only after a build that worked, so the next run never keeps half a tree.
		[ -z "${reuse}" ] || sh tools/ci/buildroot-reuse.sh record
		;;
	stu)
		${MAKE} stu
		# Named after the version it will be released as (ADR 0140); release.yml publishes
		# exactly this package, and only for the commit it names.
		mv dist/Update-soundtap-buildroot.stu "${stu}"
		mv dist/Update-soundtap-buildroot-preview.stu "${preview}"
		(cd dist && sha256sum "${stu#dist/}" >"${stu#dist/}.sha256")
		(cd dist && sha256sum "${preview#dist/}" >"${preview#dist/}.sha256")
		echo "${SOUNDTAP_COMMIT:-$(git rev-parse HEAD || true)}" >dist/commit
		echo "${SOUNDTAP_PROFILE:-alpha}" >dist/profile
		cp output/os/images/SHA256SUMS output/os/images/kernel.config dist/
		;;
	run)
		sh os/tests/installer/rootfs-run-test.sh "${stu}"
		;;
	gate)
		if [ -z "${SCENARIOS:-}${MODEL:-}" ]; then
			echo "Simulated NAND: SM2 · ST10, WLA (Wireless Link), ST300 | SCM · ST20 Gen 1–2"
		fi
		sh os/tests/installer/nandsim-install-test.sh "${stu}"
		;;
	boot)
		if [ -z "${SCENARIOS:-}${MODEL:-}" ]; then
			echo "Simulated NAND and QEMU boot: SM2 · ST20 Gen 3 (spotty3), ST30 Gen 3 (mojo3) | SCM · ST30 Gen 1–2 (mojo)"
		fi
		# The script replaces the chips of an earlier package itself.
		NANDSIM_EXPORT=output/boot-nand sh os/tests/installer/nandsim-install-test.sh "${stu}"
		sh os/tests/boot/slot-boot-test.sh "${stu}" output/boot-nand
		# And the test itself: it has to find the fault it was written for, on every chip.
		sh os/tests/boot/slot-boot-test.sh "${stu}" output/boot-nand --must-fail old-recipe
		;;
	*) ;;
	esac
done
