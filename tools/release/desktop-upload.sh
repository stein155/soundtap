#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

# desktop-upload.sh <tag> <dir>: adds the desktop apps in <dir> (SoundTap-*) to the release
# <tag>, with one SoundTap-X.Y.Z-desktop.SHA256SUMS over them (desktop.yml's release job).
# A draft takes the new files over old ones. A published release keeps every file it has: only
# the apps it lacks are added, and its checksum file gains their lines and keeps the ones it has.
# So a build that failed or was cancelled on one system can go in later without touching the rest.
set -eu
tag=${1:?usage: desktop-upload.sh <tag> <dir>}
dir=${2:?usage: desktop-upload.sh <tag> <dir>}
version=${tag#v}
sums=SoundTap-${version}-desktop.SHA256SUMS
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
cd "${dir}"
rm -f "${sums}"
: >"${tmp}/old"
draft=$(gh release view "${tag}" --json isDraft -q .isDraft)
if [ "${draft}" != true ]; then
	gh release view "${tag}" --json assets -q '.assets[].name' >"${tmp}/have"
	for f in SoundTap-*; do
		[ -e "${f}" ] || continue
		if grep -qxF "${f}" "${tmp}/have"; then
			echo "${f}: already in ${tag}, kept as it is"
			rm "${f}"
		fi
	done
	if grep -qxF "${sums}" "${tmp}/have"; then
		gh release download "${tag}" -p "${sums}" -D "${tmp}/dl"
		cp "${tmp}/dl/${sums}" "${tmp}/old"
	fi
fi
set --
for f in SoundTap-*; do
	if [ -e "${f}" ]; then set -- "$@" "${f}"; fi
done
if [ $# -eq 0 ]; then
	echo "${tag} has every app already"
	exit 0
fi
{
	cat "${tmp}/old"
	sha256sum "$@"
} >"${sums}"
cat "${sums}"
if [ "${draft}" = true ]; then
	gh release upload "${tag}" "$@" --clobber
else
	gh release upload "${tag}" "$@"
fi
gh release upload "${tag}" "${sums}" --clobber
