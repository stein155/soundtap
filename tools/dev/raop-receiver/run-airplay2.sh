#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors
# Start the AirPlay 2 receiver: the mDNS daemon it needs, its PTP clock daemon, then
# shairport-sync writing what it plays to /out, which check.sh shares with the sender.
set -eu
mkdir -p /run/dbus
dbus-uuidgen --ensure
dbus-daemon --system
avahi-daemon --daemonize --no-chroot
nqptp > /out/nqptp.log 2>&1 &
while [ ! -f /run/avahi-daemon/pid ]; do sleep 1; done
exec shairport-sync -c /etc/shairport-sync.conf > /out/played.raw 2> /out/sps.log
