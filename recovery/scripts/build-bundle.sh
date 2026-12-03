#!/bin/bash
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

# Build the rescue bundle soundtap-recovery boots a speaker with (maintainers; owners get the
# bundle with the release): one RAM U-Boot per session of the dump plan, its RAM SPL and,
# with --st20-mlo, the ST20's raw SPL. Read-only on the speaker: these images only read NAND.
#
#   recovery/scripts/build-bundle.sh [--st20-mlo MLO] [--loader] [--standalone] [OUT]
#
# OUT defaults to recovery/bundle and must not exist. --st20-mlo is the release's st20-spl/MLO.
# --loader also builds recovery/loader/rom-usb-loader here (needs libusb, and OpenSSL off macOS)
# and puts it in OUT. --standalone copies the tool itself into OUT, so OUT alone is the whole
# tool: no checkout, no Docker, on the host that runs it.
#
# Each U-Boot is a full build in Docker (os/bootloader/build-wla-uboot.sh): minutes each. Run
# it on the build host, never on the speaker bench Pi.
set -euo pipefail

HERE=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
REPO=$(CDPATH= cd -- "${HERE}/.." && pwd)
ST20_MLO= LOADER=0 STANDALONE=0
while [[ "$#" -gt 0 ]]; do
  case "$1" in
    --st20-mlo) ST20_MLO=${2:?--st20-mlo needs a file}; shift 2;;
    --loader) LOADER=1; shift;;
    --standalone) STANDALONE=1; shift;;
    -*) echo "unknown option $1" >&2; exit 2;;
    *) break;;
  esac
done
OUT=${1:-${HERE}/bundle}
test ! -e "${OUT}" || { echo "output already exists: ${OUT}" >&2; exit 1; }
[[ -z "${ST20_MLO}" ]] || test -f "${ST20_MLO}" || { echo "no such file: ${ST20_MLO}" >&2; exit 1; }
ART=$(mktemp -d)
trap 'rm -rf "${ART}"' EXIT
mkdir -p "${OUT}"

SPECS=$(python3 "${HERE}/soundtap-recovery" bundle-spec)
while IFS=$'\t' read -r name spec; do
  [[ -n "${name}" ]] || continue
  rm -rf "${ART:?}/build"
  # The caller's other build switches must not reach the build: several replace the bootcmd,
  # and some of those erase and write NAND. The bundle is read-only.
  env -u WLA_UBOOT_NAND_SCRIPT -u WLA_UBOOT_PING_BACKUP_PROBE -u ST10_UBOOT_KERNEL_INSTALL \
    -u WLA_UBOOT_NAND_INSTALL -u WLA_UBOOT_ENV_IN_NAND -u WLA_UBOOT_FIT_NC_PROBE \
    -u WLA_UBOOT_NAND_BOOT -u WLA_UBOOT_POST_ENV_RESET -u WLA_UBOOT_NO_WATCHDOG \
    WLA_UBOOT_OUT="${ART}/build" WLA_UBOOT_NAND_DUMP="${spec}" WLA_UBOOT_NAND_DUMP_OOB=1 \
    "${REPO}/os/bootloader/build-wla-uboot.sh"
  mkdir "${OUT}/${name}"
  cp "${ART}/build/u-boot.img" "${OUT}/${name}/u-boot.img"
  # The RAM SPL carries the session's boot command, so each session has its own.
  cp "${ART}/build/MLO" "${OUT}/${name}/MLO"
done <<<"${SPECS}"

SEAL=("${OUT}")
[[ -z "${ST20_MLO}" ]] || SEAL+=(--st20-mlo "${ST20_MLO}")
python3 "${HERE}/soundtap-recovery" bundle-seal "${SEAL[@]}"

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
fi
echo "bundle in ${OUT}"
