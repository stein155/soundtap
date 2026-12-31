#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

# sign-release.sh <tag> [reports-dir]: the signing half of a release (ADR 0140), which
# .github/workflows/sign.yml runs in the release environment with the release key in
# SOUNDTAP_RELEASE_KEY_FILE. release.yml publishes a draft with the asset and its .sha256; this
# downloads it, checks the digest, signs it with that key (sign.sh) and uploads <asset>.sig.
# The release stays a draft: the maintainer installs the signed asset on their own speakers
# first (RELEASING.md, "Steps").
#
# sign-release.sh --publish <tag>: makes that signed draft public, once the own speakers took
# it. A stable release becomes "latest" (ADR 0140). An alpha, a tag
# whose version is X.Y.Z-alpha.N, is published as a GitHub prerelease and never as latest.
# An OS release gets its two first-install feeds, `soundtouch` and `soundtouch-preview`, as assets
# in the same step, built from the signed bytes and checked, before the draft goes public.
#
# An OS release is one STU for every model, so it is signed only when reports-dir holds
# hardware-{st10,st20,wla,st300}.json reports made against these exact bytes, every check passed
# or accepted with a known limit (release_approval.py, which lists those apart); sign.yml takes them from releases/<tag>/ on main. An alpha is signed without them, and says so; reports given for an
# alpha are still checked.
#
# An OS release also carries the rescue bundle, SoundTap-X.Y.Z-recovery-*, checked by
# recovery_bundle.py against the tag's commit before signing and again before publishing, and
# each tar's provenance verified (gh attestation verify: signed by release.yml for that commit);
# the release key signs no statement over it (a speaker never installs it).
#
# An OS release also carries the preview package (ADR 0133), <asset minus .stu>-preview.stu
# with its own .sha256: the same payloads with the preview build of the installer as module 0,
# the only package a Preview board installs from. It is signed with the same statement fields
# (core, production, the tag's version) over its own digest, only when stu_check.py finds
# every byte after module 0 equal to the main asset's, whose reports cover those payloads.
# --publish requires both statements.
#
# A release that is not an alpha is refused while release.ReservePublicKey is empty in the
# commit it is made of (RELEASING.md, "Release keys"): a speaker trusts only the keys it was
# installed with. With SOUNDTAP_PUBLISHING=true (sign.yml with publish) a package whose .sig is
# already on the draft is signed again only when that .sig states these very bytes: bytes
# replaced after the signing are refused, not signed.
set -eu
publish=
if [ "${1:-}" = --publish ]; then
	publish=1
	shift
fi
tag=${1:?usage: sign-release.sh [--publish] <tag> [reports-dir]}
reports=${2:-}
here=$(cd "$(dirname "$0")" && pwd)
dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT

# The statement in the .sig names the kind and the version from the tag, so a speaker can
# tell an older release from a newer one and an app from a Core package (ADR 0048).
case ${tag} in
v*) kind=core version=${tag#v} latest=--latest ;;
*) echo "sign-release.sh: ${tag} is not v*" >&2; exit 1 ;;
esac
# An alpha (ADR 0140): a GitHub prerelease, never latest. sign.sh checks the version itself.
alpha=
pre=--prerelease=false
case ${version} in
*-alpha.*) alpha=1 pre=--prerelease latest=--latest=false ;;
*) ;;
esac
[ "$(gh release view "${tag}" --json isDraft -q .isDraft || true)" = true ] ||
	{ echo "sign-release.sh: ${tag} is not a draft" >&2; exit 1; }
repo=${GH_REPO:-$(gh repo view --json nameWithOwner -q .nameWithOwner)}
target=$(gh release view "${tag}" --json targetCommitish -q .targetCommitish)
if [ -z "${alpha}" ]; then
	keys=$(gh api -H 'Accept: application/vnd.github.raw+json' \
		"repos/${repo}/contents/app/internal/release/release.go?ref=${target}")
	reserve=$(printf '%s\n' "${keys}" | sed -n 's/^const ReservePublicKey = "\(.*\)"$/\1/p')
	[ -n "${reserve}" ] || {
		echo "sign-release.sh: release.ReservePublicKey is empty in ${target}, the commit of ${tag}:" \
			"fill it in before a release (RELEASING.md, Release keys)" >&2
		exit 1
	}
fi
gh release download "${tag}" -D "${dir}"
# shellcheck disable=SC2012 # release asset names are plain file names
assets=$(cd "${dir}" && ls ./*.sha256 | sed 's|^\./||; s|\.sha256$||')
asset=$(printf '%s\n' "${assets}" | grep -v -e '-preview\.stu$' || true)
[ -n "${asset}" ] && [ "$(echo "${asset}" | wc -l || true)" -eq 1 ] ||
	{ echo "sign-release.sh: expected exactly one asset with a .sha256 in ${tag}" >&2; exit 1; }
[ "${asset}" = "SoundTap-${version}.stu" ] ||
	{ echo "sign-release.sh: unexpected asset ${asset}" >&2; exit 1; }
# The preview package (ADR 0133): on an OS release exactly the main asset's -preview twin,
# with the same version.
preview=${asset%.stu}-preview.stu
{ [ "$(printf '%s\n' "${assets}" | grep -c -e '-preview\.stu$' || true)" -eq 1 ] &&
	printf '%s\n' "${assets}" | grep -qxF "${preview}"; } ||
	{ echo "sign-release.sh: ${tag} needs the preview package ${preview} with its .sha256, and no other" >&2; exit 1; }
(cd "${dir}" && sha256sum -c "${asset}.sha256")
(cd "${dir}" && sha256sum -c "${preview}.sha256")
# The rescue bundle the owner docs promise (docs/owners/usb-backup.md), built from the tag's own
# commit: a draft without it, or with one altered, is neither signed nor published. The check
# finds a missing or damaged bundle; the provenance release.yml's recovery-attest job signed for
# each tar is what ties its bytes to the tag's commit, so a tar replaced on the draft fails here.
python3 "${here}/recovery_bundle.py" check --version "${version}" --commit "${target}" "${dir}"
for arch in x64 arm64; do
	gh attestation verify "${dir}/SoundTap-${version}-recovery-linux-${arch}.tar" -R "${repo}" \
		--signer-workflow "${repo}/.github/workflows/release.yml" --source-digest "${target}" >/dev/null ||
		{ echo "sign-release.sh: SoundTap-${version}-recovery-linux-${arch}.tar on ${tag} has no provenance from release.yml at ${target}" >&2; exit 1; }
done

# How ${1}.sig starts when it states these bytes as this release: the kind, production, the
# tag's version.
statement() {
	hex=$(sha256sum "${dir}/$1" | cut -d ' ' -f 1)
	echo "soundtap-package v1 kind=${kind} profile=production version=${version} sha256=${hex} sig="
}

if [ -n "${publish}" ]; then
	# Publish only the draft that carries this release's own statements: the bytes the
	# maintainer's speakers took, signed as this tag, the preview package's included.
	for a in "${asset}" "${preview}"; do
		[ -s "${dir}/${a}.sig" ] ||
			{ echo "sign-release.sh: ${tag} has no ${a}.sig: sign it first" >&2; exit 1; }
		want=$(statement "${a}")
		case $(head -n 1 "${dir}/${a}.sig") in
		"${want}"*) ;;
		*) echo "sign-release.sh: ${a}.sig does not state ${kind} ${version} production for these bytes" >&2; exit 1 ;;
		esac
	done
	# An OS release carries its own first-install feeds as assets (RELEASING.md): written from these
	# very bytes, checked against them and their statements like feed.yml checks a feed on main,
	# and attached while the release is still a draft, so they go public with it, never later.
	feeds="${dir}/feeds"
	mkdir "${feeds}"
	urlpath="${repo}/releases/download/${tag}"
	python3 "${here}/mock_update_server.py" --serve "${dir}/${asset}" \
		--write-index "${feeds}/soundtouch" --host https://github.com --urlpath "${urlpath}"
	python3 "${here}/mock_update_server.py" --serve "${dir}/${preview}" --preview \
		--write-index "${feeds}/soundtouch-preview" --host https://github.com --urlpath "${urlpath}"
	python3 "${here}/feed_check.py" "${feeds}/soundtouch" --assets "${dir}"
	python3 "${here}/feed_check.py" --preview "${feeds}/soundtouch-preview" --assets "${dir}"
	gh release upload --clobber "${tag}" "${feeds}/soundtouch" "${feeds}/soundtouch-preview"
	gh release edit "${tag}" --draft=false "${pre}" "${latest}"
	if [ -n "${alpha}" ]; then
		echo "published ${tag} as a prerelease, not latest"
	else
		echo "published ${tag}"
	fi
	exit 0
fi

if [ "${SOUNDTAP_PUBLISHING:-}" = true ]; then
	for a in "${asset}" "${preview}"; do
		[ -e "${dir}/${a}.sig" ] || continue
		want=$(statement "${a}")
		case $(head -n 1 "${dir}/${a}.sig") in
		"${want}"*) ;;
		*)
			echo "sign-release.sh: ${a} on ${tag} is not the bytes its .sig states: the draft changed" \
				"after it was signed; refusing to sign it again before publishing" >&2
			exit 1
			;;
		esac
	done
fi
if [ -n "${alpha}" ] && [ -z "${reports}" ]; then
	echo "sign-release.sh: ${tag} is an alpha: signing it WITHOUT the four hardware reports;" \
		"it is published as a prerelease, never latest (ADR 0140)" >&2
else
	[ -n "${reports}" ] ||
		{ echo "sign-release.sh: an OS release needs the hardware reports directory" >&2; exit 1; }
	python3 "${here}/release_approval.py" --asset "${dir}/${asset}" --reports "${reports}"
fi
python3 "${here}/../../os/support/stu_check.py" same-payloads "${dir}/${asset}" "${dir}/${preview}" ||
	{ echo "sign-release.sh: ${preview} is not ${asset} with only its installer swapped" >&2; exit 1; }
rm -f "${dir}/${asset}.sig" "${dir}/${preview}.sig"
SOUNDTAP_SIGN_PROFILE=production SOUNDTAP_PACKAGE_KIND=${kind} SOUNDTAP_PACKAGE_VERSION=${version} \
	"${here}/sign.sh" "${dir}/${asset}" "${dir}/${preview}"
gh release upload --clobber "${tag}" "${dir}/${asset}.sig" "${dir}/${preview}.sig"
echo "signed ${tag}${alpha:+ as an alpha}, still a draft: install it on your own speakers, then: sign-release.sh --publish ${tag}"
