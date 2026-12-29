#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

# desktop-upload.sh <tag> <dir>: adds the desktop apps in <dir> to the release <tag>, with one
# SoundTap-X.Y.Z-desktop.SHA256SUMS over them (desktop.yml's release job). <dir> holds only the
# five app files a desktop build names; any other file fails the upload, so a build can never put
# a speaker package or anything else on the release.
# A draft takes the new files over old ones, but only apps of its own commit ($GITHUB_SHA must be
# the draft's target). A published release keeps every file it has: only the apps it lacks are
# added. Either way the checksum file keeps the lines of the apps not uploaded now and gets new
# ones for those that are, and an app the release keeps gets the digest of the release's copy,
# so a build that failed or was cancelled on one system can go in later without touching the rest.
set -eu
tag=${1:?usage: desktop-upload.sh <tag> <dir>}
dir=${2:?usage: desktop-upload.sh <tag> <dir>}
version=${tag#v}
sums=SoundTap-${version}-desktop.SHA256SUMS
apps=" SoundTap-${version}-macos.dmg SoundTap-${version}-windows-x64-setup.exe SoundTap-${version}-windows-x64.msix"
apps="${apps} SoundTap-${version}-linux-x86_64.AppImage SoundTap-${version}-linux-amd64.deb "
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
cd "${dir}"
rm -f "${sums}"
set --
for f in * .[!.]*; do
	[ -e "${f}" ] || continue
	case ${f} in
	*" "*) ;;
	*) case ${apps} in *" ${f} "*) set -- "$@" "${f}"; continue ;; *) ;; esac ;;
	esac
	echo "desktop-upload.sh: ${f} is not a desktop app of ${tag}; nothing uploaded" >&2
	exit 1
done
if [ $# -eq 0 ]; then
	echo "no apps were built for ${tag}" >&2
	exit 1
fi
draft=$(gh release view "${tag}" --json isDraft -q .isDraft)
if [ "${draft}" = true ]; then
	target=$(gh release view "${tag}" --json targetCommitish -q .targetCommitish)
	[ "${target}" = "${GITHUB_SHA:?}" ] || {
		echo "desktop-upload.sh: the draft ${tag} is of ${target}, these apps of ${GITHUB_SHA}:" \
			"use Re-run failed jobs on the run that made the draft" >&2
		exit 1
	}
fi
: >"${tmp}/old"
: >"${tmp}/kept"
: >"${tmp}/new"
gh release view "${tag}" --json assets -q '.assets[].name' >"${tmp}/have"
if grep -qxF "${sums}" "${tmp}/have"; then
	gh release download "${tag}" -p "${sums}" -D "${tmp}/dl"
	cp "${tmp}/dl/${sums}" "${tmp}/old"
fi
if [ "${draft}" != true ]; then
	# An app the release keeps gets the digest of the release's own copy: an old line can be
	# stale (an upload that went through without its checksum file, or with an older one).
	for f in "$@"; do
		shift
		if grep -qxF "${f}" "${tmp}/have"; then
			echo "${f}: already in ${tag}, kept as it is"
			gh release download "${tag}" -p "${f}" -D "${tmp}/dl"
			(cd "${tmp}/dl" && sha256sum "${f}") >>"${tmp}/kept"
			echo "${f}" >>"${tmp}/new"
		else
			set -- "$@" "${f}"
		fi
	done
fi
# The checksum file: its old lines but those of the apps kept or uploaded now, then theirs.
if [ $# -gt 0 ]; then printf '%s\n' "$@" >>"${tmp}/new"; fi
{
	awk 'NR == FNR { skip[$0] = 1; next } { name = $0; sub(/^[^ ]+ [ *]/, "", name) } !(name in skip)' "${tmp}/new" "${tmp}/old"
	cat "${tmp}/kept"
	if [ $# -gt 0 ]; then sha256sum "$@"; fi
} >"${sums}"
cat "${sums}"
if [ $# -eq 0 ]; then
	sort "${sums}" >"${tmp}/a"
	sort "${tmp}/old" >"${tmp}/b"
	if ! cmp -s "${tmp}/a" "${tmp}/b"; then gh release upload "${tag}" "${sums}" --clobber; fi
	echo "${tag} has every app already"
	exit 0
fi
if [ "${draft}" = true ]; then
	gh release upload "${tag}" "$@" --clobber
else
	gh release upload "${tag}" "$@"
fi
gh release upload "${tag}" "${sums}" --clobber
