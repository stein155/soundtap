#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

# dry-run.sh <package.stu> <commit> [sbom.cdx.json [package.stu.sig]]: every pre-publish
# check of a release on one machine, stopping before anything is published. The preview
# package (ADR 0133) is read from beside the package, <package>-preview.stu, and its .sig
# from beside the .sig; a missing one is reported like a missing .sig. So is the rescue bundle,
# SoundTap-<version>-recovery-* and its .SHA256SUMS beside the package.
# Never reads the private key (signing stays tools/release/sign.sh, run by the reviewer) and
# never talks to GitHub. Versions and the public key are read from <commit>; the checks run from this checkout. Exit 0 only when all steps ran
# and passed; a missing SBOM or .sig is reported and exits 3, never counted as a pass.
set -eu
stu=${1:?usage: dry-run.sh <package.stu> <commit> [sbom.cdx.json [package.stu.sig]]}
commit=${2:?usage: dry-run.sh <package.stu> <commit> [sbom.cdx.json [package.stu.sig]]}
sbom=${3:-}
sig=${4:-}
preview=${stu%.stu}-preview.stu
preview_sig=
[ -z "${sig}" ] || preview_sig=$(dirname "${sig}")/$(basename "${preview}").sig
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "${here}/../.." && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
incomplete=0
step() { printf '\n== %s\n' "$1"; }

step "version (ADR 0140)"
git -C "${root}" rev-parse --verify -q "${commit}^{commit}" >/dev/null ||
	{ echo "dry-run.sh: unknown commit ${commit}" >&2; exit 1; }
version=$(git -C "${root}" show "${commit}:os/VERSION" | tr -d ' \n')
printf '%s\n' "${version}" | grep -Eqx '[0-9]{1,9}\.[0-9]{1,9}\.[0-9]{1,9}(-alpha\.[1-9][0-9]{0,8})?' ||
	{ echo "dry-run.sh: bad version '${version}'" >&2; exit 1; }
[ -z "$(git -C "${root}" tag -l "v${version}" || true)" ] ||
	{ echo "dry-run.sh: tag v${version} exists: raise os/VERSION first" >&2; exit 1; }
echo "SoundTap ${version}, tag v${version} is free"
case ${version} in
*-alpha.*) echo "an alpha (ADR 0140): a GitHub prerelease, signed without the four hardware reports" ;;
*) ;;
esac
echo "package name for the release: SoundTap-${version}.stu"

step "CHANGELOG section (RELEASING.md, Changelog)"
python3 -I "${here}/changelog.py" check "v${version}" --commit "${commit}"

step "README screenshots (RELEASING.md, Steps)"
# Made by make screenshots from this commit's web UI, or the release would show an older one.
python3 -I "${here}/screenshots.py" check "${commit}"

step "package structure"
python3 "${root}/os/support/stu_check.py" accept "${stu}"

step "preview package (ADR 0133)"
if [ -f "${preview}" ]; then
	python3 "${root}/os/support/stu_check.py" accept "${preview}"
	python3 "${root}/os/support/stu_check.py" same-payloads "${stu}" "${preview}"
	echo "package name for the release: SoundTap-${version}-preview.stu"
else
	echo "INCOMPLETE: no ${preview}; make stu builds it beside the package"
	incomplete=1
	preview=
	preview_sig=
fi

step "hardware reports (release_approval.py, RELEASING.md, Steps)"
# What sign.yml checks before it signs: the four reports from releases/v<version> on main, made
# against these very bytes. A release needs them; an alpha is signed without them, but reports
# given for it are checked as well.
if [ -d "${root}/releases/v${version}" ]; then
	python3 -I "${here}/release_approval.py" --asset "${stu}" --reports "${root}/releases/v${version}"
else
	case ${version} in
	*-alpha.*) echo "an alpha: signed without the four hardware reports" ;;
	*)
		echo "INCOMPLETE: no releases/v${version} in this checkout; sign.yml refuses a release without its four hardware reports"
		incomplete=1
		;;
	esac
fi

step "rescue bundle (docs/owners/usb-backup.md)"
# What draft.sh attaches and sign.yml checks: SoundTap-<version>-recovery-* beside the package,
# built from <commit> (the Recovery bundle workflow, then recovery_bundle.py assemble).
beside=$(dirname "${stu}")
if [ -f "${beside}/SoundTap-${version}-recovery.SHA256SUMS" ]; then
	full=$(git -C "${root}" rev-parse "${commit}^{commit}")
	python3 -I "${here}/recovery_bundle.py" check --version "${version}" --commit "${full}" "${beside}"
else
	echo "INCOMPLETE: no SoundTap-${version}-recovery.SHA256SUMS beside the package; release.yml builds the bundle"
	incomplete=1
fi

step "SBOM against known CVEs"
if [ -n "${sbom}" ]; then
	python3 -I "${here}/os_cves.py" "${sbom}"
else
	echo "SKIPPED: no SBOM given (make legal-info writes SoundTap-${version}.cdx.json)"
	incomplete=1
fi

step "release keys (RELEASING.md, Release keys)"
reserve=$(git -C "${root}" show "${commit}:app/internal/release/release.go" |
	sed -n 's/^const ReservePublicKey = "\(.*\)"$/\1/p')
if [ -n "${reserve}" ]; then
	echo "the reserve key is filled in"
else
	echo "INCOMPLETE: release.ReservePublicKey is the empty placeholder; fill it in before a public release"
	incomplete=1
fi

step "signature against release.PublicKey"
if [ -n "${sig}" ]; then
	key=$(git -C "${root}" show "${commit}:app/internal/release/release.go" |
		sed -n 's/^const PublicKey = "\(.*\)"$/\1/p')
	# An ed25519 public key in DER is this fixed prefix plus the 32 raw bytes.
	python3 -I -c 'import base64, sys; sys.stdout.buffer.write(bytes.fromhex("302a300506032b6570032100") + base64.b64decode(sys.argv[1]))' "${key}" |
		openssl pkey -pubin -inform DER -out "${tmp}/pub.pem"
	# verify <package> <sig>: the one statement a release may carry (ADR 0048): these
	# bytes, this version, production. The preview package carries the same over its own.
	verify() {
		openssl dgst -sha256 -binary "$1" >"${tmp}/digest"
		hex=$(od -An -v -tx1 "${tmp}/digest" | tr -d ' \n')
		expected="soundtap-package v1 kind=core profile=production version=${version} sha256=${hex}"
		line=$(cat "$2")
		statement=${line% sig=*}
		[ "${statement}" = "${expected}" ] ||
			{ echo "dry-run.sh: $2 states '${statement}'; this release needs '${expected}'" >&2; exit 1; }
		printf '%s' "${line##* sig=}" | base64 -d >"${tmp}/s"
		printf '%s' "${statement}" >"${tmp}/statement"
		openssl pkeyutl -verify -pubin -inkey "${tmp}/pub.pem" -rawin -in "${tmp}/statement" -sigfile "${tmp}/s"
	}
	verify "${stu}" "${sig}"
	if [ -n "${preview}" ]; then
		if [ -f "${preview_sig}" ]; then
			verify "${preview}" "${preview_sig}"
		else
			echo "INCOMPLETE: no ${preview_sig} for the preview package"
			incomplete=1
			preview_sig=
		fi
	fi
else
	echo "SKIPPED: no .sig given; the reviewer signs offline with tools/release/sign.sh"
	incomplete=1
fi

step "static update feed (into ${tmp}/updates)"
mkdir "${tmp}/updates"
python3 "${root}/tools/release/mock_update_server.py" --serve "${stu}" \
	--write-index "${tmp}/updates/soundtouch" --host https://github.com \
	--urlpath "stein155/soundtap/releases/download/v${version}"
python3 -I - "${tmp}/updates/soundtouch" "${stu}" <<'PY'
import os, sys, xml.etree.ElementTree as ET, zlib
tree = ET.parse(sys.argv[1])
devices = tree.findall("DEVICE")
image = tree.find(".//IMAGE")
assert devices, "feed has no DEVICE"
assert int(image.get("LENGTH")) == os.path.getsize(sys.argv[2]), "feed length differs from the package"
assert int(image.get("CRC"), 16) == zlib.crc32(open(sys.argv[2], "rb").read()), "feed CRC differs"
print(f"feed parses: {len(devices)} devices, {image.get('FILENAME')}, {image.get('LENGTH')} bytes")
PY
# The check the feed PR gets (feed.yml), on the local files: release URL, length, CRC and
# a .sig that verifies with the keys compiled into soundtapd.
mkdir "${tmp}/assets"
if [ -n "${sig}" ]; then
	name=$(basename "${stu}")
	ln -s "$(cd "$(dirname "${stu}")" && pwd || true)/${name}" "${tmp}/assets/${name}"
	cp "${sig}" "${tmp}/assets/${name}.sig"
	python3 "${here}/feed_check.py" "${tmp}/updates/soundtouch" --assets "${tmp}/assets"
fi
# And the preview feed, for the preview models (ADR 0133).
if [ -n "${preview}" ]; then
	python3 "${root}/tools/release/mock_update_server.py" --serve "${preview}" --preview \
		--write-index "${tmp}/updates/soundtouch-preview" --host https://github.com \
		--urlpath "stein155/soundtap/releases/download/v${version}"
	echo "preview feed written: $(grep -c '<DEVICE ' "${tmp}/updates/soundtouch-preview" || true) devices"
	if [ -n "${preview_sig}" ]; then
		name=$(basename "${preview}")
		ln -s "$(cd "$(dirname "${preview}")" && pwd || true)/${name}" "${tmp}/assets/${name}"
		cp "${preview_sig}" "${tmp}/assets/${name}.sig"
		python3 "${here}/feed_check.py" --preview "${tmp}/updates/soundtouch-preview" --assets "${tmp}/assets"
	fi
fi

if [ "${incomplete}" -ne 0 ]; then
	printf '\nDRY RUN INCOMPLETE: the skipped steps above are not passes\n'
	exit 3
fi
printf '\nDRY RUN OK: nothing was published\n'
