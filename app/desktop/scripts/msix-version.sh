#!/usr/bin/env bash
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors
#
# Prints the MSIX version of a SoundTap version, for the Microsoft Store: four numbers of at most
# 65535, the first not 0 and the last 0 (the Store's own), rising with every release as Play's
# versionCode does (app/frontend/app.config.js): the major plus one, the minor, then the patch
# times 1000 plus the pre-release (alpha 1-299, beta 300-599, rc 600-898, the release 999).
# 0.1.0-alpha.36 is 1.1.36.0, 0.1.0 is 1.1.999.0, 1.0.0 is 2.0.999.0.
#
# Usage: msix-version.sh <version>
set -euo pipefail
re='^([0-9]+)\.([0-9]+)\.([0-9]+)(-(alpha|beta|rc)\.([0-9]+))?$'
[[ ${1-} =~ $re ]] || { echo "not a SoundTap version: ${1-}" >&2; exit 1; }
major=$((10#${BASH_REMATCH[1]})) minor=$((10#${BASH_REMATCH[2]})) patch=$((10#${BASH_REMATCH[3]}))
stage=${BASH_REMATCH[5]} n=$((10#${BASH_REMATCH[6]:-0}))
case $stage in
  alpha) pre=$n max=299 ;;
  beta) pre=$((300 + n)) max=299 ;;
  rc) pre=$((600 + n)) max=298 ;;
  *) pre=999 max=0 ;;
esac
if [ -n "$stage" ] && { [ "$n" -lt 1 ] || [ "$n" -gt "$max" ]; }; then
  echo "$1: the $stage number must be 1-$max" >&2; exit 1
fi
build=$((patch * 1000 + pre))
if [ $((major + 1)) -gt 65535 ] || [ "$minor" -gt 65535 ] || [ "$build" -gt 65535 ]; then
  echo "$1 does not fit an MSIX version" >&2; exit 1
fi
echo "$((major + 1)).$minor.$build.0"
