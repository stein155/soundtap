#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

# The audio defaults every model starts from, the source bus's group and the
# Snapserver hand-over to soundtapd.
# Sourced by /etc/init.d/soundtap, whose globals (log, LOG and the path variables) it uses;
# it only defines, and main there runs the steps in order.

# Audio arbiter: TuneIn/AirPlay/BT/Spotify funnel through the source-bus FIFO so
# announcements duck every source. soundtapd writes the physical output directly and
# sends Snapserver a non-blocking copy; multiroom can never stall the local DAC.
set_audio_defaults() {
	# Only start_snapserver ever assigns this, and not every model reaches it. Under `set -u`
	# an unset value is not a falsy check, it is the end of the boot.
	SNAPSERVER_STARTED=0
	# The same for SNAPCLIENT_SAMPLEFORMAT, which start_snapserver expands: unset, it ends the
	# boot under `set -u`, and `|| true` cannot catch an expansion error. Seeded with a
	# model's value; every branch below assigns the real one before anything else reads it.
	SNAPCLIENT_SAMPLEFORMAT='46875:16:*'
	SOUNDTAP_FIRMWARE=1
	export SOUNDTAP_FIRMWARE
}

# bus_writers lets the media daemons, which run as their own users in group audio
# (ADR 0066), write the source bus. soundtapd reads it as a member of audio.
bus_writers() {
	{ chgrp audio "$1" && chmod 0660 "$1"; } || log "ERROR: $1 not writable for group audio; receivers stay silent"
}

start_snapserver() {
	local snap_rate
	SNAPSERVER_STARTED=0
	# The directory is soundtapd's: a link there or a FIFO at the probe goes first, or root
	# would write through it or the boot wait at it.
	if ! nv_dir "${NV_DIR}/soundtap/snapserver" \
		|| ! rm -rf "${NV_DIR}/soundtap/snapserver/.writable.$$" \
		|| ! true >"${NV_DIR}/soundtap/snapserver/.writable.$$" 2>/dev/null; then  # logged on the next line
		log "ERROR: snapserver disabled: settings directory is not writable"
		return 1
	fi
	rm -f "${NV_DIR}/soundtap/snapserver/.writable.$$"
	# What snapserver announces is the rate of the pipe it reads, and that pipe is the
	# Mixer's tap: audio.SampleRate, 48000, on every model. It is not the card's rate --
	# the ST10 and the Wireless Link both clock 46875 and ALSA's plug layer converts on
	# the way out, after the tap has already been written. Announcing 46875 here made
	# every remote Snapclient render 2.3 % slow. The edited copy goes to /run: / is read-only.
	snap_rate=${SOUNDTAP_BUS_RATE:-48000}
	sed "s|sampleformat=[0-9]*:16:2|sampleformat=${snap_rate}:16:2|" /etc/snapserver.conf \
		>/run/soundtap/snapserver.conf && log "snapserver stream announced at ${snap_rate} Hz"
	# Hold the tap open for the life of this script. snapserver reads it non-blocking and
	# takes a missing writer -- before soundtapd opens it, or while its mixer restarts --
	# as end of file, logging an error each time. This fd never writes.
	[ -p /run/soundtap/snapcast.pcm ] && exec 6<>/run/soundtap/snapcast.pcm
	# soundtapd runs snapserver and snapclient from here on (ADR 0121).
	SOUNDTAP_SNAPSERVER_CONF=/run/soundtap/snapserver.conf
	export SOUNDTAP_SNAPSERVER_CONF
	SNAPSERVER_STARTED=1
}
