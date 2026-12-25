#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors
# Start the classic receiver, play the numbered stream into it from the raop test, and
# compare what it played sample for sample (TestClassicReceiver).
shairport-sync -c /etc/shairport-sync.conf > /tmp/played.raw 2> /tmp/sps.log &
sleep 2
if SOUNDTAP_RAOP_RECEIVER=127.0.0.1:5000 SOUNDTAP_RAOP_OUTPUT=/tmp/played.raw \
	/raop.test -test.run '^TestClassicReceiver$' -test.count=1 -test.v; then
	echo "PASS: a classic shairport-sync played the stream unchanged"
	exit 0
fi
echo "--- shairport-sync"
tail -n 40 /tmp/sps.log
echo "FAIL: the classic receiver did not play the stream as sent"
exit 1
