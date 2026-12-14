#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors
# Start nqptp and shairport-sync (which registers with nqptp), stop it, then start it again
# while every sendto to nqptp fails. PASS when it is still running after 5 s.
nqptp &
sleep 1
shairport-sync -c /etc/shairport-sync.conf > /tmp/first.log 2>&1 &
sleep 4
kill $!
sleep 1
touch /tmp/fail-ptp
LD_PRELOAD=/shim.so shairport-sync -c /etc/shairport-sync.conf > /tmp/sps.log 2>&1 &
pid=$!
sleep 5
if kill -0 "${pid}" 2>/dev/null; then
	echo "PASS: shairport-sync survived a failed send to NQPTP"
	grep -i "nqptp" /tmp/sps.log | head -3
	exit 0
fi
echo "FAIL: shairport-sync exited"
tail -5 /tmp/sps.log
exit 1
