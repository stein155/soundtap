#!/usr/bin/env bash
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

# draft.sh: release.yml's release step, run from the checkout's root. It checks the candidate
# Build made from this commit (BUILD_RUN, or the newest green Build of it) and publishes it
# as a draft (ADR 0140) with the rescue bundle the recovery jobs built from it (in
# RECOVERY_BUILT, default recovery-build), and writes tag=<tag> to GITHUB_OUTPUT. gh reads GH_TOKEN.
set -eo pipefail
: "${GITHUB_REPOSITORY:?}" "${GITHUB_SHA:?}" "${GITHUB_SERVER_URL:?}" "${GITHUB_RUN_ID:?}" "${GITHUB_OUTPUT:?}"
version=$(tr -d ' \n' < os/VERSION)
[[ "${version}" =~ ^[0-9]+\.[0-9]+\.[0-9]+(-alpha\.[1-9][0-9]*)?$ ]] ||
	{ echo "os/VERSION must be X.Y.Z or X.Y.Z-alpha.N" >&2; exit 2; }
tag=v${version} stu=SoundTap-${version}.stu preview=SoundTap-${version}-preview.stu
pre=()
if [[ "${version}" == *-alpha.* ]]; then pre=(--prerelease); fi
! git rev-parse -q --verify "refs/tags/${tag}" >/dev/null ||
	{ echo "${tag} exists: raise os/VERSION first" >&2; exit 1; }
python3 tools/release/changelog.py check "${tag}"
run=${BUILD_RUN:-$(gh run list -R "${GITHUB_REPOSITORY}" -w build.yml --commit "${GITHUB_SHA}" \
	--status success -L 1 --json databaseId -q '.[0].databaseId')}
test -n "${run}" || { echo "no successful Build run on ${GITHUB_SHA}: run Build first" >&2; exit 1; }
gh run download "${run}" -R "${GITHUB_REPOSITORY}" -n candidate -D dist
built=$(cat dist/commit)
test "${built}" = "${GITHUB_SHA}" || {
	echo "candidate was built from ${built}, not ${GITHUB_SHA}: run Build first" >&2
	exit 1
}
# Only the production profile is released (ADR 0011): alpha has root SSH and a
# root shell on the USB gadget. Dispatch Build with profile=production first.
profile=$(cat dist/profile 2>/dev/null || echo alpha)
test "${profile}" = production || {
	echo "candidate is the ${profile} profile: run Build with profile=production" >&2
	exit 1
}
# The preview package (ADR 0133): built with the candidate, the only package a
# Preview board installs from, and the main package's bytes but for module 0.
test -s "dist/${preview}" || { echo "candidate lacks ${preview}: Build from this commit makes it" >&2; exit 1; }
(cd dist && sha256sum -c "${stu}.sha256" && sha256sum -c "${preview}.sha256")
python3 os/support/stu_check.py accept "dist/${stu}"
python3 os/support/stu_check.py accept "dist/${preview}"
python3 os/support/stu_check.py same-payloads "dist/${stu}" "dist/${preview}"
stu_sum=$(cut -d ' ' -f 1 "dist/${stu}.sha256")
preview_sum=$(cut -d ' ' -f 1 "dist/${preview}.sha256")
# What changed is the tag's CHANGELOG.md section, written for owners (RELEASING.md, Changelog).
python3 tools/release/notes.py "${version}" "${stu}" "${stu_sum}" \
	--preview "${preview}" "${preview_sum}" > dist/notes.md
# The GPL's sources and the SBOM travel with every release that ships the binaries.
for f in "SoundTap-${version}-sources.tar" "SoundTap-${version}.cdx.json"; do
	test -s "dist/${f}" || { echo "candidate lacks ${f}: Build with profile=production makes it" >&2; exit 1; }
done
# The rescue bundle (docs/owners/usb-backup.md) of this commit, from this run's recovery jobs:
# its two tars, sources, SBOM and sums, checked. No bundle, no draft.
python3 tools/release/recovery_bundle.py assemble --version "${version}" --commit "${GITHUB_SHA}" \
	--built "${RECOVERY_BUILT:-recovery-build}" --sources "dist/SoundTap-${version}-sources.tar" --out dist
recovery=()
for f in linux-x64.tar linux-arm64.tar sources.tar; do recovery+=("dist/SoundTap-${version}-recovery-${f}"); done
recovery+=("dist/SoundTap-${version}-recovery.cdx.json" "dist/SoundTap-${version}-recovery.SHA256SUMS")
# Again, right before the create: a draft left meanwhile, or main's workflows changed
# during the wait (GitHub then refuses the release with a 403), stop here.
main=$(python3 tools/release/release_guard.py "${tag}")
if ! out=$(gh release create "${tag}" --target "${GITHUB_SHA}" --title "SoundTap ${version}" \
	--notes-file dist/notes.md --draft "${pre[@]}" \
	"dist/${stu}" "dist/${stu}.sha256" "dist/${preview}" "dist/${preview}.sha256" \
	"dist/SoundTap-${version}-sources.tar" "dist/SoundTap-${version}.cdx.json" "${recovery[@]}" 2>&1); then
	echo "${out}" >&2
	if grep -q 'HTTP 403' <<<"${out}"; then
		echo "GitHub refused the release: target ${GITHUB_SHA}, main ${main}, run ${GITHUB_SERVER_URL}/${GITHUB_REPOSITORY}/actions/runs/${GITHUB_RUN_ID}" >&2
	fi
	exit 1
fi
echo "${out}"
echo "tag=${tag}" >> "${GITHUB_OUTPUT}"
