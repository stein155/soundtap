#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors
#
# Group measurement, on the leading speaker: downloads to /dev/null on a fixed schedule,
# to see whether the leader's own downloads take the sound from its followers while it
# leads a web radio stream. The bytes come from dlserve.py on the test computer, which
# sets each download's rate, because busybox wget, the image's only downloader, cannot.
# Nothing is written but /tmp/dlload.txt and /tmp/dlload.pid; both live in RAM.
#
# The schedule, with the defaults (about 13 minutes; Spotify at 320 kbit/s plays 40 KB/s,
# a preload fetched about 180 KB/s and a fetch after a skip about 800 KB/s):
#   calm 2*CALM, full speed, calm, full speed, calm,
#   200 KB/s (5x), calm/2, 120 KB/s (3x), calm/2, 60 KB/s (1.5x), calm/2,
#   the same bytes as 128 KiB requests at full speed with 1 s between them, calm/2
# Every download is SIZE bytes. A failed download ends the script at once: dlserve.py's
# /stop makes every later request fail, so the runner stops the load without a shell.
#
# /tmp/dlload.txt, one line per event:
#   <uptime s> <UTC> <phase> start|end <wget exit status>
# The uptime matches linkwatch.sh's "t" lines; the UTC time matches the speaker's log.
#
#   sh dlload.sh <base URL of dlserve.py> [SIZE bytes, default 10000000] [CALM s, default 60]
set -u
base=${1:?base URL of dlserve.py, such as http://<test computer>:8765}
size=${2:-10000000}
calm=${3:-60}
out=/tmp/dlload.txt
echo $$ >/tmp/dlload.pid

mark() { # phase, start|end, status
	read -r up _ </proc/uptime
	echo "${up} $(date -u +%Y-%m-%dT%H:%M:%SZ) $1 $2 ${3:-}" >>"${out}"
}

fetch() { # phase, query; ends the script when the download fails
	mark "$1" start
	wget -q -O /dev/null "${base}/dl?$2&phase=$1"
	rc=$?
	mark "$1" end "${rc}"
	if [ "${rc}" -ne 0 ]; then
		mark stopped end "${rc}"
		rm -f /tmp/dlload.pid
		exit 1
	fi
}

: >"${out}"
mark calm start
sleep $((calm * 2))
fetch full1 "size=${size}&rate=0"
sleep "${calm}"
fetch full2 "size=${size}&rate=0"
sleep "${calm}"
fetch x5 "size=${size}&rate=200000"
sleep $((calm / 2))
fetch x3 "size=${size}&rate=120000"
sleep $((calm / 2))
fetch x1.5 "size=${size}&rate=60000"
sleep $((calm / 2))
mark pieces start
n=$((size / 131072))
while [ "${n}" -gt 0 ]; do
	fetch piece "size=131072&rate=0"
	sleep 1
	n=$((n - 1))
done
mark pieces end 0
sleep $((calm / 2))
mark finished end 0
rm -f /tmp/dlload.pid
