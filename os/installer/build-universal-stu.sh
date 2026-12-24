#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

# Build the universal package, the one STU for the ST10, ST20, Wireless Link and ST300. Our
# installer, model-suffixed payloads, Bose magic.
#
# The only shape is target soundtap-tri: rhino + binky + spotty, which every model installs
# (the ST300 takes the binky payloads). The script fails without the ST20 kernel.
#
# Kernel names select model where needed. Rootfs is shared. The WLA gets its SPL and U-Boot in
# place of Bose's, and so do the ST10 and the ST300, the same sm2 module; the ST20 gets the same SPL
# (from its own module, soundtap-spl.spotty) in all four SPL copies and its U-Boot twice in NAND.U-Boot (installer.c).
#
# Beside it, the preview package (ADR 0133): <name>-preview.stu, the same payloads with module 0
# swapped for the installer built with SOUNDTAP_PREVIEW=1, the only one a Preview board installs
# from. Each package gets its own .sha256; stu_check.py checks that the two differ in module 0
# alone.
#
set -eu

HERE=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
REPO=$(CDPATH= cd -- "${HERE}/../.." && pwd)
DIST=${SOUNDTAP_STU_OUT:-${REPO}/dist/Update-soundtap.stu}
PREVIEW_DIST=${DIST%.stu}-preview.stu

RHINO_KERNEL=${SOUNDTAP_RHINO_KERNEL:-${HERE}/build/out-nand/uImage-st10}
RHINO_ROOTFS=${SOUNDTAP_RHINO_ROOTFS:-${HERE}/build/out-nand/rootfs-nand.ubi}
BINKY_KERNEL=${SOUNDTAP_BINKY_KERNEL:-${RHINO_KERNEL}}
SPOTTY_KERNEL=${SOUNDTAP_SPOTTY_KERNEL:-${HERE}/build/out-nand-st20/uImage-st20}
TARGET=soundtap-tri
# SOUNDTAP_BINKY_MLO and SOUNDTAP_BINKY_UBOOT are the names before alpha.13 and still count.
MLO=${SOUNDTAP_BOOT_MLO:-${SOUNDTAP_BINKY_MLO:-${HERE}/build/out-product-spl/MLO}}
UBOOT=${SOUNDTAP_BOOT_UBOOT:-${SOUNDTAP_BINKY_UBOOT:-${HERE}/build/out-uboot/u-boot.img}}
for input in "${SPOTTY_KERNEL}" "${RHINO_KERNEL}" "${RHINO_ROOTFS}" \
	"${BINKY_KERNEL}" "${MLO}" "${UBOOT}"; do
	test -f "${input}" || { echo "missing ${TARGET} input: ${input}" >&2; exit 2; }
done

SOUNDTAP_NAND=1 SOUNDTAP_BOOTLOADERS=1 sh "${REPO}/os/installer/module/build.sh" \
	"${REPO}/os/installer/module/build" >/dev/null
INSTALLER=${REPO}/os/installer/module/build/soundtap-installer-full
test -f "${INSTALLER}" || { echo "installer binary ${INSTALLER} is missing" >&2; exit 2; }
SOUNDTAP_NAND=1 SOUNDTAP_BOOTLOADERS=1 SOUNDTAP_PREVIEW=1 sh "${REPO}/os/installer/module/build.sh" \
	"${REPO}/os/installer/module/build" >/dev/null
PREVIEW_INSTALLER=${REPO}/os/installer/module/build/soundtap-installer-full-preview
test -f "${PREVIEW_INSTALLER}" || { echo "installer binary ${PREVIEW_INSTALLER} is missing" >&2; exit 2; }

mkdir -p "$(dirname -- "${DIST}")"
# package <installer> <out>: the one package, with that installer as module 0.
package() {
	python3 "${REPO}/os/installer/build-stu.py" --tri-model --target "${TARGET}" \
		--installer "$1" \
		--rhino-kernel "${RHINO_KERNEL}" --rhino-rootfs "${RHINO_ROOTFS}" \
		--binky-kernel "${BINKY_KERNEL}" \
		--spotty-kernel "${SPOTTY_KERNEL}" \
		--mlo "${MLO}" --u-boot "${UBOOT}" --out "$2"
}
package "${INSTALLER}" "${DIST}"
package "${PREVIEW_INSTALLER}" "${PREVIEW_DIST}"

python3 "${REPO}/os/support/stu_check.py" accept "${DIST}" "${TARGET}"
python3 "${REPO}/os/support/stu_check.py" accept "${PREVIEW_DIST}" "${TARGET}"
python3 "${REPO}/os/support/stu_check.py" same-payloads "${DIST}" "${PREVIEW_DIST}" "${TARGET}"
if [ "${SOUNDTAP_SKIP_DRY_RUN:-0}" != 1 ]; then
	(cd "${REPO}/os/tests" && python3 -m unittest installer.test_installer_offline.TestTriModelDispatch)
	echo "${TARGET} dispatch dry run: passed"
	# And the route stock would take: our installer is module 0, which stock runs by
	# position, so this replays stock's half of :17008 from the package's own bytes and
	# lets the real installer run its whole transaction against partition-sized files.
	#
	# As binky, because that is the model this dry run knows: it checks the boot chain
	# order and the mainline recipes, and those are the Wireless Link's. The ST10 takes the
	# same sm2 chain, which TestTriModelDispatch above covers.
	# The runs share nothing (each has its own flash files and listening port) and
	# take minutes each, so they run side by side.
	dryrun() { python3 -B "${REPO}/os/support/installer_dryrun.py" --bootloaders "$@" >/dev/null; }
	dryrun --variant binky "${DIST}" &
	binky=$!
	dryrun --variant spotty "${DIST}" &
	spotty=$!
	# The untested boards (ADR 0144) take this package too: the Series III as Bose's software
	# names them, on the ST10's module, and the SoundTouch 30 on the ST20's.
	dryrun --variant spotty3 "${DIST}" &
	spotty3=$!
	dryrun --variant mojo3 "${DIST}" &
	mojo3=$!
	dryrun --variant mojo "${DIST}" &
	mojo=$!
	# The preview package's installer on a supported model: it installs there as the main
	# one does. Its payloads are the main package's (same-payloads above); the Preview
	# boards themselves are the offline gate's (test_installer_offline.py).
	dryrun --preview --variant binky "${PREVIEW_DIST}" &
	preview=$!
	wait "${binky}"
	echo "stock-route dry run on binky: installs cleanly"
	wait "${spotty}"
	echo "stock-route dry run on spotty: installs cleanly"
	wait "${spotty3}"
	echo "stock-route dry run on spotty3 (untested): installs cleanly"
	wait "${mojo3}"
	echo "stock-route dry run on mojo3 (untested): installs cleanly"
	wait "${mojo}"
	echo "stock-route dry run on mojo (untested): installs cleanly"
	wait "${preview}"
	echo "preview package, stock-route dry run on binky: installs cleanly"
fi
for stu in "${DIST}" "${PREVIEW_DIST}"; do
	(cd "$(dirname -- "${stu}")" && sha256sum "$(basename -- "${stu}")" >"$(basename -- "${stu}").sha256")
	cat "${stu}.sha256"
done
