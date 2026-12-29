#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

# desktop-upload.sh <tag> <dir>: adds the desktop apps in <dir> (SoundTap-*) to the release
# <tag>, with one SoundTap-X.Y.Z-desktop.SHA256SUMS over them (desktop.yml's release job).
# A draft takes the new files over old ones. A published release keeps every file it has: only
# the apps it lacks are added. Either way the checksum file keeps the lines of the apps not
# uploaded now and gets new ones for those that are, so a build that failed or was cancelled on
# one system can go in later without touching the rest.
set -eu
tag=${1:?usage: desktop-upload.sh <tag> <dir>}
dir=${2:?usage: desktop-upload.sh <tag> <dir>}
version=${tag#v}
sums=SoundTap-${version}-desktop.SHA256SUMS
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
cd "${dir}"
rm -f "${sums}"
set --
for f in SoundTap-*; do
	if [ -e "${f}" ]; then set -- "$@" "${f}"; fi
done
if [ $# -eq 0 ]; then
	echo "no apps were built for ${tag}" >&2
	exit 1
fi
: >"${tmp}/old"
: >"${tmp}/kept"
gh release view "${tag}" --json assets -q '.assets[].name' >"${tmp}/have"
if grep -qxF "${sums}" "${tmp}/have"; then
	gh release download "${tag}" -p "${sums}" -D "${tmp}/dl"
	cp "${tmp}/dl/${sums}" "${tmp}/old"
fi
draft=$(gh release view "${tag}" --json isDraft -q .isDraft)
if [ "${draft}" != true ]; then
	for f in "$@"; do
		grep -qxF "${f}" "${tmp}/have" || continue
		echo "${f}: already in ${tag}, kept as it is"
		rm "${f}"
		# An app whose upload went through without its checksum line: the line is the
		# release's own copy's.
		if ! grep -q "  ${f}\$" "${tmp}/old"; then
			gh release download "${tag}" -p "${f}" -D "${tmp}/dl"
			(cd "${tmp}/dl" && sha256sum "${f}") >>"${tmp}/kept"
		fi
	done
	set --
	for f in SoundTap-*; do
		if [ -e "${f}" ]; then set -- "$@" "${f}"; fi
	done
fi
# The checksum file: its old lines but those of the apps uploaded now, then theirs.
printf '%s\n' "$@" >"${tmp}/new"
{
	awk 'NR == FNR { skip[$0] = 1; next } { name = $0; sub(/^[^ ]+ [ *]/, "", name) } !(name in skip)' "${tmp}/new" "${tmp}/old"
	cat "${tmp}/kept"
	if [ $# -gt 0 ]; then sha256sum "$@"; fi
} >"${sums}"
cat "${sums}"
if [ $# -eq 0 ]; then
	if [ -s "${tmp}/kept" ]; then gh release upload "${tag}" "${sums}" --clobber; fi
	echo "${tag} has every app already"
	exit 0
fi
if [ "${draft}" = true ]; then
	gh release upload "${tag}" "$@" --clobber
else
	gh release upload "${tag}" "$@"
fi
gh release upload "${tag}" "${sums}" --clobber
