#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

set -eu

loader=$1
source=$(dirname "${loader}")/rom-usb-loader.c
hash=ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad
tmp=$(mktemp -d "${TMPDIR:-/tmp}/rom-usb-loader-test.XXXXXX")
trap 'rm -rf "$tmp"' EXIT HUP INT TERM
printf abc > "${tmp}/MLO"
printf abc > "${tmp}/u-boot.img"
printf abc > "${tmp}/soundtap-ram-nand.itb"
printf abc > "${tmp}/soundtap-ram-capture.itb"

if "${loader}" --usb-spl --uboot-sha256 "${hash}" "${tmp}/MLO" "${tmp}/u-boot.img" --check >/dev/null 2>&1; then
	printf '%s\n' 'unpinned USB SPL MLO accepted' >&2
	exit 1
fi
if "${loader}" --mlo-sha256 "${hash}" --uboot-sha256 "${hash}" "${tmp}/MLO" "${tmp}/u-boot.img" --check >/dev/null 2>&1; then
	printf '%s\n' 'explicit MLO hash accepted outside USB SPL mode' >&2
	exit 1
fi
if "${loader}" --usb-spl --mlo-sha256 "${hash%?}0" --uboot-sha256 "${hash}" "${tmp}/MLO" "${tmp}/u-boot.img" --check >/dev/null 2>&1; then
	printf '%s\n' 'mismatched explicit MLO hash accepted' >&2
	exit 1
fi
"${loader}" --usb-spl --mlo-sha256 "${hash}" --uboot-sha256 "${hash}" "${tmp}/MLO" "${tmp}/u-boot.img" --check >/dev/null
"${loader}" --usb-spl --legacy-uboot --mlo-sha256 "${hash}" --uboot-sha256 "${hash}" "${tmp}/MLO" "${tmp}/u-boot.img" --check >/dev/null
"${loader}" --usb-spl --fit-payload --mlo-sha256 "${hash}" --uboot-sha256 "${hash}" "${tmp}/MLO" "${tmp}/u-boot.img" --payload "${hash}" "${tmp}/soundtap-ram-nand.itb" --check >/dev/null
"${loader}" --usb-spl --capture-payload --mlo-sha256 "${hash}" --uboot-sha256 "${hash}" "${tmp}/MLO" "${tmp}/u-boot.img" --payload "${hash}" "${tmp}/soundtap-ram-capture.itb" --check >/dev/null
if "${loader}" --usb-spl --fit-payload --capture-payload --mlo-sha256 "${hash}" --uboot-sha256 "${hash}" "${tmp}/MLO" "${tmp}/u-boot.img" --payload "${hash}" "${tmp}/soundtap-ram-capture.itb" --check >/dev/null 2>&1; then
	printf '%s\n' 'mutually exclusive payload aliases accepted' >&2
	exit 1
fi
# Uploads: refused unless a real directory is named, and off entirely by default.
if "${loader}" --usb-spl --mlo-sha256 "${hash}" --uboot-sha256 "${hash}" "${tmp}/MLO" \
	"${tmp}/u-boot.img" --upload-dir "${tmp}/not-a-directory" --check >/dev/null 2>&1; then
	printf '%s\n' 'upload directory that does not exist accepted' >&2
	exit 1
fi
if "${loader}" --usb-spl --mlo-sha256 "${hash}" --uboot-sha256 "${hash}" "${tmp}/MLO" \
	"${tmp}/u-boot.img" --upload-dir "${tmp}/MLO" --check >/dev/null 2>&1; then
	printf '%s\n' 'upload directory that is a plain file accepted' >&2
	exit 1
fi
"${loader}" --usb-spl --mlo-sha256 "${hash}" --uboot-sha256 "${hash}" "${tmp}/MLO" \
	"${tmp}/u-boot.img" --upload-dir "${tmp}" --check >/dev/null
# The two command lines soundtap-recovery builds (session.loader_command): a read and a write.
"${loader}" --usb-spl --mlo-sha256 "${hash}" --uboot-sha256 "${hash}" "${tmp}/MLO" \
	"${tmp}/u-boot.img" --watch 240 --watch-marker DP-end --upload-dir "${tmp}" --check >/dev/null
printf abc > "${tmp}/soundtap-rom-usb"
"${loader}" --usb-spl --mlo-sha256 "${hash}" --uboot-sha256 "${hash}" "${tmp}/MLO" \
	"${tmp}/u-boot.img" --watch 240 --watch-file soundtap-rom-usb "${hash}" "${tmp}/soundtap-rom-usb" \
	--watch-marker RU-complete --check >/dev/null
# Refused command lines: exit status 1, nothing on stdout, and exactly this on stderr, the log's
# elapsed time cut. The usage names argv[0] as it stands once the mode options, and any
# --mlo-sha256 pair, are taken off.
options='[--serialized-usbip|--same-session-usbip|--same-session-usb-spl|--rom-only-usbip|--spl-only-usbip|--uart-handoff|--usb-spl|--stock-wla] [--fit-payload|--capture-payload] [--legacy-uboot] [--mlo-sha256 HEX] --uboot-sha256 HEX /path/to/MLO /path/to/u-boot.img [--payload HEX /path/to/file] [--watch SECONDS] [--watch-file NAME HEX /path/to/NAME] [--watch-marker TEXT] [--upload-dir DIR] [--rounds N] [--check]'
refuses() {
	expected=$1
	shift
	rc=0
	"${loader}" "$@" >"${tmp}/out" 2>"${tmp}/err" || rc=$?
	got=$(sed 's/^\[ *[0-9]*ms\] //' "${tmp}/err")
	if [ "${rc}" != 1 ] || [ -s "${tmp}/out" ] || [ "${got}" != "${expected}" ]; then
		printf 'exit %s for: %s\n%s\n' "${rc}" "$*" "${got}" >&2
		exit 1
	fi
}
images="--uboot-sha256 ${hash} ${tmp}/MLO ${tmp}/u-boot.img"
# shellcheck disable=SC2086 # images is split into its four words on purpose
{
refuses "usage: ${loader} ${options}"
refuses "usage: ${loader} ${options}" --bogus ${images} --check
refuses "usage: ${loader} ${options}" --uboot-sha256 "${hash%?}" "${tmp}/MLO" "${tmp}/u-boot.img" --check
refuses "usage: ${loader} ${options}" --uboot-sha256 "${hash}" "${tmp}/MLO" --check
refuses "usage: ${loader} ${options}" --mlo-sha256 "${hash}" ${images} --check
refuses "usage: --usb-spl ${options}" --usb-spl --usb-spl ${images} --check
refuses "usage: --legacy-uboot ${options}" --legacy-uboot --usb-spl ${images} --check
refuses "usage: --fit-payload ${options}" --fit-payload --legacy-uboot ${images} --check
refuses "usage: --capture-payload ${options}" --fit-payload --capture-payload ${images} --check
refuses "usage: --capture-payload ${options}" --capture-payload --fit-payload ${images} --check
refuses "usage: --usb-spl ${options}" --usb-spl --mlo-sha256 bad ${images} --check
refuses "usage: ${hash} ${options}" --usb-spl --mlo-sha256 "${hash}" ${images} --watch-marker DP-end --check
refuses "usage: ${hash} ${options}" --usb-spl --mlo-sha256 "${hash}" ${images} --watch 240 --watch-marker '' --check
refuses "usage: ${hash} ${options}" --usb-spl --mlo-sha256 "${hash}" ${images} --watch 0 --check
refuses "usage: ${hash} ${options}" --usb-spl --mlo-sha256 "${hash}" ${images} --watch 3601 --check
refuses "usage: ${hash} ${options}" --usb-spl --mlo-sha256 "${hash}" ${images} --payload "${hash}" \
	"${tmp}/soundtap-ram-nand.itb" --rounds 33 --check
refuses "usage: ${hash} ${options}" --usb-spl --mlo-sha256 "${hash}" ${images} --payload bad \
	"${tmp}/soundtap-ram-nand.itb" --check
refuses "usage: ${hash} ${options}" --usb-spl --mlo-sha256 "${hash}" ${images} --watch 240 \
	--watch-file soundtap-rom-usb bad "${tmp}/soundtap-rom-usb" --check
refuses 'stage=startup session=0 artifact basename must be exactly other' --usb-spl --mlo-sha256 "${hash}" \
	${images} --watch 240 --watch-file other "${hash}" "${tmp}/soundtap-rom-usb" --check
refuses 'stage=startup session=0 --upload-dir must name an existing directory' --usb-spl \
	--mlo-sha256 "${hash}" ${images} --upload-dir "${tmp}/none" --check
}
grep -Fq 'static const char *upload_dir;' "${source}"
grep -Fq 'refusing upload of unsafe file name' "${source}"
grep -Fq 'fit_payload ? "soundtap-ram-nand.itb"' "${source}"
grep -Fq 'capture_payload ? "soundtap-ram-capture.itb"' "${source}"
grep -Fq '#define PAYLOAD_MAX_SIZE (32U * 1024U * 1024U)' "${source}"
grep -Fq 'rejected USB device %04x:%04x on expected path before %04x:%04x matcher' "${source}"
grep -Fq 'install recovery/loader/70-soundtap-rom-usb.rules and reload udev rules' "${source}"
grep -Fq 'TFTP serving complete for u-boot.img; board copy and branch unproven' "${source}"
if grep -Fq 'RAM handoff complete' "${source}"; then
	printf '%s\n' 'live loader log claims RAM handoff completion' >&2
	exit 1
fi
printf '%s\n' 'loader approval tests passed'
