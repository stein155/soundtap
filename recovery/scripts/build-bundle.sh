#!/bin/bash
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

# Build the rescue bundle soundtap-recovery boots a speaker with (maintainers; owners get the
# bundle with the release): one RAM U-Boot per session of the dump plan and its RAM SPL, which
# every model's ROM takes, and the one generic RAM U-Boot that restore and install boot. The
# session images only read NAND; the generic one writes only what its blob says.
#
#   recovery/scripts/build-bundle.sh [--loader] [--standalone] [OUT]
#
# OUT defaults to recovery/bundle and must not exist.
# --loader also builds recovery/loader/rom-usb-loader here (needs libusb, and OpenSSL off macOS)
# and puts it in OUT. --standalone copies the tool itself into OUT, so OUT alone is the whole
# tool: no checkout, no Docker, on the host that runs it.
#
# Each U-Boot is a full build in Docker (os/bootloader/build-uboot.sh): minutes each. Run
# it on the build host, never on the computer at the speaker bench.
set -euo pipefail

HERE=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
REPO=$(CDPATH= cd -- "${HERE}/.." && pwd)
LOADER=0 STANDALONE=0
while [[ "$#" -gt 0 ]]; do
  case "$1" in
    --loader) LOADER=1; shift;;
    --standalone) STANDALONE=1; shift;;
    -*) echo "unknown option $1" >&2; exit 2;;
    *) break;;
  esac
done
OUT=${1:-${HERE}/bundle}
test ! -e "${OUT}" || { echo "output already exists: ${OUT}" >&2; exit 1; }
ART=$(mktemp -d)
trap 'rm -rf "${ART}"' EXIT
mkdir -p "${OUT}"

SPECS=$(python3 "${HERE}/soundtap-recovery" bundle-spec)
while IFS=$'\t' read -r name spec; do
  [[ -n "${name}" ]] || continue
  rm -rf "${ART:?}/build"
  # The caller's other build switches must not reach the build: several replace the bootcmd,
  # and some of those erase and write NAND. The bundle is read-only.
  env -u SOUNDTAP_UBOOT_NAND_SCRIPT -u SOUNDTAP_UBOOT_NAND_BLOB -u SOUNDTAP_UBOOT_PING_BACKUP_PROBE -u ST10_UBOOT_KERNEL_INSTALL \
    -u SOUNDTAP_UBOOT_NAND_INSTALL -u SOUNDTAP_UBOOT_ENV_IN_NAND -u SOUNDTAP_UBOOT_FIT_NC_PROBE \
    -u SOUNDTAP_UBOOT_NAND_BOOT -u SOUNDTAP_UBOOT_POST_ENV_RESET -u SOUNDTAP_UBOOT_NO_WATCHDOG \
    SOUNDTAP_UBOOT_OUT="${ART}/build" SOUNDTAP_UBOOT_NAND_DUMP="${spec}" SOUNDTAP_UBOOT_NAND_DUMP_OOB=1 \
    "${REPO}/os/bootloader/build-uboot.sh"
  mkdir "${OUT}/${name}"
  cp "${ART}/build/u-boot.img" "${OUT}/${name}/u-boot.img"
  # The RAM SPL carries the session's boot command, so each session has its own.
  cp "${ART}/build/MLO" "${OUT}/${name}/MLO"
done <<<"${SPECS}"

# The one generic RAM U-Boot restore and install boot. It writes NAND, but only what the blob it is
# handed says, and only if the blob matches the length and crc32 in its own header.
rm -rf "${ART:?}/build"
env -u SOUNDTAP_UBOOT_NAND_SCRIPT -u SOUNDTAP_UBOOT_PING_BACKUP_PROBE -u ST10_UBOOT_KERNEL_INSTALL \
  -u SOUNDTAP_UBOOT_NAND_INSTALL -u SOUNDTAP_UBOOT_ENV_IN_NAND -u SOUNDTAP_UBOOT_FIT_NC_PROBE \
  -u SOUNDTAP_UBOOT_NAND_BOOT -u SOUNDTAP_UBOOT_POST_ENV_RESET -u SOUNDTAP_UBOOT_NO_WATCHDOG \
  -u SOUNDTAP_UBOOT_NAND_DUMP -u SOUNDTAP_UBOOT_NAND_DUMP_OOB \
  SOUNDTAP_UBOOT_OUT="${ART}/build" SOUNDTAP_UBOOT_NAND_BLOB=1 \
  "${REPO}/os/bootloader/build-uboot.sh"
mkdir "${OUT}/restore"
cp "${ART}/build/u-boot.img" "${ART}/build/MLO" "${OUT}/restore/"

python3 "${HERE}/soundtap-recovery" bundle-seal "${OUT}"

if [[ "${LOADER}" = 1 ]]; then
  make -C "${HERE}/loader" all
  cp "${HERE}/loader/rom-usb-loader" "${OUT}/rom-usb-loader"
fi
if [[ "${STANDALONE}" = 1 ]]; then
  mkdir -p "${OUT}/scripts"
  cp "${HERE}/soundtap-recovery" "${OUT}/"
  cp -R "${HERE}/soundtap_recovery" "${OUT}/"
  rm -rf "${OUT}/soundtap_recovery/__pycache__"
  cp "${HERE}/scripts/rom-usb-restore.py" "${OUT}/scripts/"
  # The udev rule that lets a user without sudo open the board (docs/owners/usb-backup.md).
  cp "${HERE}/loader/70-soundtap-rom-usb.rules" "${OUT}/"
  # What the folder holds is licensed, so it carries the texts and says where the source is.
  mkdir -p "${OUT}/LICENSES"
  for l in GPL-3.0-only GPL-2.0-or-later LicenseRef-PublicDomain; do
    cp "${REPO}/LICENSES/${l}.txt" "${OUT}/LICENSES/"
  done
  cat >"${OUT}/NOTICE" <<'NOTICE'
soundtap-recovery, SoundTap's rescue tool, and its rescue bundle.

soundtap-recovery, soundtap_recovery/, scripts/ and rom-usb-loader are SoundTap's own code:
GPL-3.0-only, LICENSES/GPL-3.0-only.txt.
The MLO and u-boot.img files are U-Boot with SoundTap's patches: GPL-2.0-or-later,
LICENSES/GPL-2.0-or-later.txt. They hold TweetNaCl, which is in the public domain,
LICENSES/LicenseRef-PublicDomain.txt.
rom-usb-loader uses the computer's own libusb 1.0 (LGPL-2.1-or-later) and, on Linux, OpenSSL 3
(Apache-2.0). Neither is in this folder.

The complete source: the release's SoundTap-X.Y.Z-recovery-sources.tar, or the SoundTap
repository (https://github.com/stein155/soundtap) at the commit SOURCE names (a bundle built by
the Recovery bundle workflow has that file), with the U-Boot
release archive that os/bootloader/build-uboot.sh names. recovery/scripts/build-bundle.sh
builds the bundle again; outside a git checkout, set SOUNDTAP_REPO_REVISION to the commit
SOURCE names first.
NOTICE
fi
echo "bundle in ${OUT}"
