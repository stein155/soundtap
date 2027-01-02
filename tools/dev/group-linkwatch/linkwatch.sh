#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors
#
# Group measurement, on a speaker: once a second, the group stream's TCP sockets (port 1704)
# and the Wi-Fi link counters, into /tmp/linkwatch.txt, until the given seconds have passed
# or the file holds 1 MiB. It only reads /proc with the shell's own read, so it starts no
# program in the loop but sleep, and it runs at nice 19: it does not touch the audio path.
# The image has neither ss nor iw; /proc gives most of what they would:
#
#   t <uptime s>                        every sample starts with this line
#   /proc/net/tcp lines with :06B8      port 1704: tx_queue:rx_queue (unacked + unsent bytes
#                                       : unread bytes), tr:when, retrnsmt (RTOs in a row
#                                       now), ..., then after the inode: refcount, address,
#                                       rto and ato (1/100 s), quickack|pingpong, cwnd,
#                                       ssthresh (-1: none yet)
#   Tcp: ...                            /proc/net/snmp, RetransSegs among them (header at start)
#   wlan0: ... (/proc/net/wireless)     link, level, noise, nwid, crypt, frag, retry (tx
#                                       failed), misc, missed beacons
#   wlan0: ... (/proc/net/dev)          rx and tx bytes, packets, errors, drops
#
# /proc/net/netstat (TCPTimeouts, TCPLossProbes and the like) is written at the start and at
# the end only. The pid is in /tmp/linkwatch.pid, to stop it early with kill.
#
#   sh linkwatch.sh [seconds]   default 1200
set -u
out=/tmp/linkwatch.txt
secs=${1:-1200}
max=1048576
echo $$ >/tmp/linkwatch.pid

lines() { # the lines of $1 that match the case pattern $2
	while IFS= read -r l; do
		# shellcheck disable=SC2254 # $2 is a pattern on purpose
		case $l in $2) printf '%s\n' "$l" ;; esac
	done <"$1"
}

{
	date -u '+start %Y-%m-%dT%H:%M:%SZ'
	read -r up _ </proc/uptime && echo "uptime ${up}"
	lines /proc/net/tcp '*local_address*'
	lines /proc/net/snmp 'Tcp:*'
	lines /proc/net/wireless '*Inter-*' && lines /proc/net/wireless '*face*'
	lines /proc/net/netstat 'TcpExt:*'
} >"${out}"

n=0
size=0
while [ "${n}" -lt "${secs}" ] && [ "${size}" -lt "${max}" ]; do
	read -r up _ </proc/uptime
	sample=$(
		echo "t ${up}"
		lines /proc/net/tcp '*:06B8 *'
		lines /proc/net/snmp 'Tcp: [0-9]*'
		lines /proc/net/wireless '*wlan0:*'
		lines /proc/net/dev '*wlan0:*'
	)
	printf '%s\n' "${sample}" >>"${out}"
	size=$((size + ${#sample} + 1))
	n=$((n + 1))
	sleep 1
done

{
	date -u '+end %Y-%m-%dT%H:%M:%SZ'
	lines /proc/net/netstat 'TcpExt:*'
} >>"${out}"
rm -f /tmp/linkwatch.pid
