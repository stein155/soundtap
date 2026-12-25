#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

# The services that start once the network is up, soundtapd's supervisor last.
# Sourced by /etc/init.d/soundtap, whose globals (log, LOG and the path variables) it uses;
# it only defines, and main there runs the steps in order.

# ALPHA only: root SSH with no password, absent from a production image (ADR 0011).
# shellcheck disable=SC2086 # SOUNDTAPD_ARGS is a word list. On the function, as os/support/rootfs_check.py wants start_root_helper right above soundtapd_loop
start_services() {
	local rc server
	[ ! -x /opt/soundtap/ssh.sh ] || /opt/soundtap/ssh.sh
	# Never hold the boot back for the clock. A router that lost power with the speaker is the
	# common case, and soundtapd, the keys and the setup flow waited up to 30 s for its route
	# (seen on the ST20). Until NTP answers the clock is the one saved at the last shutdown.
	sync_clock_in_background >>"${LOG}" 2>&1
	log "clock sync running in the background"

	# --- the open stack (replaces BoseApp) ----------------------------------------
	mkdir -p /run/dbus /var/run/dbus
	dbus-daemon --system --fork 2>>"${LOG}" && log "dbus up" || true
	avahi-daemon -D 2>>"${LOG}" && log "avahi up (mDNS)" || true
	bootmark "dbus and avahi started"
	# nqptp, AirPlay 2's clock, is soundtapd's to start and restart (ADR 0121).

	# The WLA's Bluetooth evidence is in now: its WL1835 -- the same chip that carries the
	# Wi-Fi -- has its BT radio on UART2, and the device tree instantiates the HCI through
	# serdev at probe time, so there is an hci0 before this line runs and no hciattach is
	# needed (bt.sh only attaches by hand on st10). bluealsa-aplay opening a PCM is safe
	# here too: ALSA's default is the source-bus FIFO, not the card.
	# If the adapter is missing for any reason bt.sh says so and exits 0.
	"${OPT_DIR}/bt.sh" &
	bootmark "bluetooth started"
	# The infrared receiver, when the kernel gave us one. rc-core boots with only the raw lirc
	# interface enabled, so without this a remote reaches /dev/lirc0 and nothing else -- no key
	# events, no input device that means anything. Enabling every decoder costs nothing on a
	# silent line and means the first press is already decoded, whatever the remote speaks.
	for rc in /sys/class/rc/rc*; do
		[ -w "${rc}/protocols" ] || continue
		{ echo "+nec +rc-5 +rc-6 +jvc +sony +sharp" >"${rc}/protocols" 2>>"${LOG}" \
			&& log "ir: decoders enabled on ${rc##*/}"; } \
			|| log "ir: could not enable decoders on ${rc##*/}"
	done

	log "bluetooth auto-detect"
	bootmark "ir set up"

	nv_dir "${NV_DIR}/spotify" && nv_dir "${NV_DIR}/spotify/cache" && nv_dir "${NV_DIR}/spotify/system"

	# Audio distribution is opt-in, but discovery must always be available so a clean install
	# can show clients before the user adds one to this speaker.
	SOUNDTAP_MULTIROOM="${SOUNDTAP_MULTIROOM:-0}"
	[ -f /mnt/nv/soundtap/multiroom-enabled ] && SOUNDTAP_MULTIROOM=1
	export SOUNDTAP_MULTIROOM
	bootmark "spotify state ready"
	if [ "${NOCODEC}" != 1 ] || [ "${AUDIO_READY:-0}" = 1 ]; then
		start_snapserver && log "snapserver handed to soundtapd" || true
	else
		log "snapserver disabled: ${MODEL} PCM unavailable"
	fi

	# Give soundtapd the exact local Snapclient ID so its multiroom API can anchor groups.
	bootmark "snapserver configured"
	SOUNDTAP_SNAPCLIENT_ID=$(snapclient_id)
	export SOUNDTAP_SNAPCLIENT_ID

	# soundtapd — speaker API + marge + web UI on :80, plus player/buttons/LEDs/AirPlay.
	# Respawn on exit: a panic must not brick the speaker until a power-cycle. The bring-up
	# above (modules/network/audio) is one-shot; only the daemon is kept alive.
	bootmark "snapserver set up"
	# Read before soundtapd runs: its file, and once it runs it could put a FIFO there.
	server=own
	! nv_file "${NV_DIR}/soundtap/multiroom-server" || server=$(head -n 1 "${NV_DIR}/soundtap/multiroom-server" 2>/dev/null) || server=own  # unreadable: as if none
	start_root_helper
	soundtapd_loop ${SOUNDTAPD_ARGS:-} &
	log "soundtapd :80 supervised (pid $!)"
	bootmark "soundtapd supervisor launched"

	if [ "${SNAPSERVER_STARTED}" = 1 ]; then
		log "snapclient handed to soundtapd, format=${SNAPCLIENT_SAMPLEFORMAT} (server: ${server:-own})"  # no file means this speaker serves itself
	else
		log "snapclient disabled: local snapserver unavailable"
	fi

	log "stack up"
}
