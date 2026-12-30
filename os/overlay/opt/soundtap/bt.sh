#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

# Bluetooth A2DP audio sink for the SoundTap-only firmware.
#   TI WiLink BT radio → bluetoothd → bluealsa (A2DP sink) → ALSA → the Bose amp.
# In stock firmware the closed /opt/Bose/Bluetooth binary did the TI attach; here we use
# the standard open path. The TI attach (which ttyO*, TIInit firmware), pairing and audio
# are HARDWARE-ONLY (no BT controller in QEMU) — this script is what the speaker runs.
# The FIFO init.d/soundtap drains into syslogd; the file when there is no syslogd.
LOG=/run/soundtap/log.fifo
[ -p "${LOG}" ] || LOG=/tmp/soundtap.log
log() { echo "[bt] $*" >>"${LOG}" 2>&1; }

# Pairing policy -- the agent, the pairing window, the adapter's name, clearing pairings --
# is soundtapd's (internal/bluez, ADR 0114). This script starts the stack it talks to.

# bluetoothd, bluealsa and the ALSA bridge are one stack, not three daemons: bluealsa
# registers its A2DP endpoints with bluetoothd over D-Bus at startup and never re-registers.
# (soundtapd's agent watches bluetoothd on the bus and registers again by itself.)
# So if bluetoothd restarts -- a crash, an adapter reset -- everything above it keeps
# running and Bluetooth is silently dead: the phone still shows the speaker, still connects,
# and no audio arrives, with nothing in the log to say why. Start them together, and when
# bluetoothd goes, take the rest down with it and start the whole stack again.
# Buildroot installs bluetoothd under /usr/libexec, the Debian-built mainline rootfs under
# /usr/lib. Hardcoding the first left the ST10 restarting a daemon that was not there.
BLUETOOTHD=/usr/libexec/bluetooth/bluetoothd
[ -x "${BLUETOOTHD}" ] || BLUETOOTHD=/usr/lib/bluetooth/bluetoothd
# bluetoothd writes every message to syslog itself and again to stderr: with syslogd
# running (the FIFO above), its stderr would put each line in the log twice.
BT_OUT=${LOG}
[ -p "${LOG}" ] && BT_OUT=/dev/null
# bluealsa and bluealsa-aplay run as the user bluealsa, primary group audio, the one group that
# may write the source bus FIFO (ADR 0066); its D-Bus policy (bluealsa-user.conf) lets it own
# org.bluealsa and call BlueZ. bluetoothd stays root. as_bluealsa is only ever started with &:
# it execs over that background shell, and setuidgid execs in place, so the pids below stay
# the daemons' own and stop_bt_stack's kill reaches them. A missing user starts neither:
# falling back to root would silently undo that decision.
BLUEALSA_USER=${BLUEALSA_USER:-bluealsa}
# Bluetooth speakers and headphones the speaker plays to (ADR 0154): soundtapd keeps their
# addresses here, one a line, and removes the file when there are none. While there are any,
# bluealsa also takes the A2DP source role. Not otherwise: a stack that only receives is the
# one every speaker ran before, and the source role adds nothing a phone needs.
BT_OUTPUTS=${BT_OUTPUTS:-/mnt/nv/soundtap/bt-outputs}
want_source() { [ -s "${BT_OUTPUTS}" ]; }
BLUEALSA_STATE=${BLUEALSA_STATE:-/mnt/nv/bluealsa}
as_bluealsa() {
	if ! id -u "${BLUEALSA_USER}" >/dev/null 2>&1; then
		log "ERROR: no user ${BLUEALSA_USER}; $1 not started"
		return 1
	fi
	exec setuidgid "${BLUEALSA_USER}" "$@"
}
start_bt_stack() {
	# Its per-phone volumes, root's in every build before this one, become its own.
	chown -R "${BLUEALSA_USER}:audio" "${BLUEALSA_STATE}" 2>>"${LOG}" || log "ERROR: ${BLUEALSA_STATE} not ${BLUEALSA_USER}'s"
	"${BLUETOOTHD}" -n >>"${BT_OUT}" 2>&1 &
	BLUETOOTHD_PID=$!
	log "bluetoothd (pid ${BLUETOOTHD_PID})"
	sleep 1
	start_bluealsa
	bt_up_since=$(cut -d. -f1 /proc/uptime)
}

start_bluealsa() {
	# A2DP sink: accept audio, decode SBC, play to ALSA.
	#
	# --a2dp-volume puts AVRCP absolute volume in native mode: the phone's volume keys set
	# the PCM's Volume property and bluealsa does NOT attenuate the stream itself. The
	# speaker's own volume stays the single control, so the amp, the UI and the OLED move
	# with the phone instead of a second, invisible attenuation sitting in front of them.
	# The poll loop below is what carries that property across to /api/volume.
	# Both ways need BlueZ to accept a phone's volume registration: 5.79 refuses it, so the
	# image patches it (os/board/common/patches/bluez5_utils).
	# a2dp-source: send to a Bluetooth speaker. soundtapd scales the stream itself, so the
	# speaker's own volume is left where it is.
	BT_SOURCE_ROLE=0
	want_source && BT_SOURCE_ROLE=1
	if [ "${BT_SOURCE_ROLE}" = 1 ]; then
		as_bluealsa bluealsa -p a2dp-sink -p a2dp-source --a2dp-volume >>"${LOG}" 2>&1 &
	else
		as_bluealsa bluealsa -p a2dp-sink --a2dp-volume >>"${LOG}" 2>&1 &
	fi
	BLUEALSA_PID=$!
	log "bluealsa a2dp-sink, source role ${BT_SOURCE_ROLE} (pid ${BLUEALSA_PID})"
	sleep 1
}

# The restart budget is for a boot loop, not for the speaker's whole uptime. A bluetoothd that
# had run BT_STABLE_SECONDS before it died was working, so the count starts over; only deaths in
# quick succession add up. Without that, the sixth crash in weeks left Bluetooth down for good.
BT_STABLE_SECONDS=${BT_STABLE_SECONDS:-300}
note_bt_death() {
	now_up=$(cut -d. -f1 /proc/uptime)
	[ $((now_up - bt_up_since)) -lt "${BT_STABLE_SECONDS}" ] || restarts=0
	restarts=$((restarts + 1))
}

# The device class comes from /etc/bluetooth/main.conf (Class = 0x240414, Loudspeaker),
# which bluetoothd 5.79 reads at start. Without it iOS took the speaker for a headphone and
# sent the stream about 22 dB down. btmgmt is not used for it: run from here at boot it hung
# and held the management socket.

# Bluetooth plays only while it is the selected source. soundtapd alone writes SELECTED_SOURCE,
# the selected source on one line, and wakes the loop when it changes (ADR 0138). A phone that
# starts streaming under another source asks soundtapd to select Bluetooth, which it does once
# the stream carries sound: from standby or when nothing plays the sound is enough, over a source
# that plays only from a phone that was also started (its AVRCP status turning to playing, which
# soundtapd follows itself).
SELECTED_SOURCE=${SELECTED_SOURCE:-/run/soundtap/selected-source}

bt_selected() {
	_selected=
	read -r _selected 2>/dev/null <"${SELECTED_SOURCE}" # missing: soundtapd has not started
	[ "${_selected}" = BLUETOOTH ]
}

# BT_ROUTED exists while bluealsa-aplay runs. When another source takes the amp, soundtapd
# writes it to SELECTED_SOURCE, wakes this loop and waits for BT_ROUTED to go before the new source
# writes: two writers on the bus chop each other's audio into a crackle.
BT_ROUTED=${BT_ROUTED:-/run/soundtap/bt-routed}
# How long bluealsa-aplay gets to exit on TERM before it is killed.
APLAY_STOP_SECONDS=${APLAY_STOP_SECONDS:-2}

# Routes a phone to the amp while Bluetooth is selected. Not running otherwise, or a phone
# pressing play would write into the bus under another source's audio.
follow_selection() {
	if bt_selected; then
		[ -n "${APLAY_PID}" ] && kill -0 "${APLAY_PID}" 2>/dev/null && return 0 # gone means start it again
		# --single-audio: one phone plays at a time, as on stock; a second one waits rather than
		# mixing into the first (round-2 gap review).
		# --volume=none: the phone's volume reaches the amp through /api/volume (the loop
		# below); without it bluealsa-aplay looks for a Master control on card 0 to set, and
		# soundtapd is the card's only writer (ADR 0012).
		as_bluealsa bluealsa-aplay --single-audio --volume=none 00:00:00:00:00:00 >>"${LOG}" 2>&1 &
		APLAY_PID=$!
		: >"${BT_ROUTED}"
	else
		[ -z "${APLAY_PID}" ] || stop_aplay
		rm -f "${BT_ROUTED}"
	fi
}

# stop_aplay ends bluealsa-aplay and reaps it, so that it has written its last period when
# BT_ROUTED goes. The guard kills a writer that does not exit on TERM in time.
stop_aplay() {
	kill "${APLAY_PID}" 2>/dev/null # already exited
	(
		sleep "${APLAY_STOP_SECONDS}"
		kill -KILL "${APLAY_PID}" 2>/dev/null # exited on TERM
	) &
	guard=$!
	wait "${APLAY_PID}" 2>/dev/null || : # its status is the TERM's, or it was reaped already
	kill "${guard}" 2>/dev/null || :     # the guard's sleep runs out on its own
	wait "${guard}" 2>/dev/null || :    # the guard ended by the kill above
	APLAY_PID=
}

stop_bt_stack() {
	for pid in "${APLAY_PID}" "${BLUEALSA_PID}" "${BLUETOOTHD_PID}"; do
		[ -n "${pid}" ] && kill "${pid}" 2>/dev/null # already exited
	done
	# No `wait` here: this shell also owns the watchers and the poll loop, so waiting
	# for every child would wait forever.
	sleep 1
	APLAY_PID= BLUEALSA_PID= BLUETOOTHD_PID=
	rm -f "${BT_ROUTED}"
}

# follow_role starts bluealsa again when the role it runs with is no longer the one wanted: the
# first Bluetooth speaker was kept, or the last one forgotten. Never while a phone streams or
# Bluetooth is selected (ADR 0154: one role at a time, and a phone plays first): the restart
# waits until the phone is done. bluetoothd keeps running: a speaker that was only found, not
# yet paired, lives in its memory alone, and the pairing soundtapd is about to start needs it.
# bluealsa registers its endpoints with the running bluetoothd again when it starts. A phone
# that is only connected loses its audio link and comes back. Not a death, so it does not count
# against the restart budget.
follow_role() {
	if want_source; then _want=1; else _want=0; fi
	[ "${_want}" != "${BT_SOURCE_ROLE}" ] || return 0
	[ "${streaming}" = 0 ] || return 0
	! bt_selected || return 0
	log "Bluetooth speakers to play to changed; restarting bluealsa"
	if [ "${prev}" = 1 ]; then
		bt_source disconnected
		prev=0
	fi
	stop_bt_watchers
	[ -z "${APLAY_PID}" ] || stop_aplay
	if [ -n "${BLUEALSA_PID}" ]; then
		kill "${BLUEALSA_PID}" 2>/dev/null || : # already exited
		wait "${BLUEALSA_PID}" 2>/dev/null || : # its own child: the name org.bluealsa is free once it is gone
	fi
	start_bluealsa
	start_bt_watchers
	meta=
}

# check_bluealsa starts bluealsa again when it is gone: a start after a role change that failed,
# or a crash. Phones lose their audio input with it, so it is looked after like bluetoothd and
# counts against the same restart budget. A connected phone is told it left first, as when
# bluetoothd dies. Returns 1 when Bluetooth is left down.
check_bluealsa() {
	! kill -0 "${BLUEALSA_PID}" 2>/dev/null || return 0 # running: nothing to do
	note_bt_death
	if [ "${prev}" = 1 ]; then
		bt_source disconnected
		prev=0
		streaming=0
	fi
	stop_bt_watchers
	[ -z "${APLAY_PID}" ] || stop_aplay
	if [ "${restarts}" -gt 5 ]; then
		log "bluealsa died ${restarts} times; leaving Bluetooth down"
		stop_bt_stack
		return 1
	fi
	log "bluealsa gone; starting it again (${restarts})"
	wait "${BLUEALSA_PID}" 2>/dev/null || : # reaped already
	start_bluealsa
	bt_up_since=$(cut -d. -f1 /proc/uptime)
	start_bt_watchers
	meta=
}

# phone_pcms lists the PCMs of phones that play to the speaker. A Bluetooth speaker the speaker
# plays to has a PCM too (a2dpsrc); it is soundtapd's, and no phone.
phone_pcms() { bluealsa-cli list-pcms 2>/dev/null | grep '/a2dpsnk/' || :; } # bluealsa not up yet, or no phone: nothing

# bt_source tells soundtapd what the phone did: on, playing, pause or disconnected.
bt_source() { /opt/soundtap/bt-source.sh "$1"; }

# follow_phone is one poll pass over the phone: it lists the PCMs and reports each edge of the
# connection, the selection and the stream to soundtapd.
follow_phone() {
	pcms=$(phone_pcms)
	[ -n "${pcms}" ] && n=1 || n=0
	if [ "${n}" != "${prev}" ]; then
		# A lost phone pauses Bluetooth rather than releasing it: the source
		# waits for the phone, `on` resumes it, and the idle auto-off ends the wait.
		[ "${n}" = 1 ] || bt_source disconnected
		# Stock chimes when a device connects; soundtapd debounces and mutes in standby.
		[ "${n}" = 0 ] || wget -qO /dev/null -T 2 --post-data= http://127.0.0.1/api/bluetooth/connected >/dev/null 2>&1 || true
		[ "${n}" = 0 ] || timeout 60 /opt/soundtap/bt-ctl.sh trim || true # bounded; keeps the eight newest pairings
		prev=${n}
		meta=
		btvol= btsent= btsent_t= btfirst=1
		streaming=0
	fi
	# Streaming: any PCM whose transport is active. The poll loop's metadata and volume wait for
	# it and for Bluetooth to be selected, so a phone that is only connected, or streams
	# under another source, cannot move the speaker's volume or overwrite the track of
	# what is really playing.
	# Selecting Bluetooth while the phone already streams, by hand or by its own claim, reports
	# that it plays, and claims nothing: a claim this late would take back a source started in
	# between. Leaving Bluetooth reports nothing, or a phone still streaming would take the
	# speaker out of the standby that was just chosen.
	if bt_selected; then nsel=1; else nsel=0; fi
	resel=
	[ "${nsel}" = "${sel}" ] || { [ "${nsel}" = 0 ] || resel=1; sel=${nsel}; }
	s=0 running=
	for p in ${pcms}; do
		bluealsa-cli info "${p}" 2>/dev/null | grep -q '^Running: true' && s=1 running=${p} && break # PCM went away between list and info
	done
	if [ "${s}" != "${streaming}" ] || [ "${resel}${s}" = 11 ]; then
		# Idle again while still connected: the phone paused. Without an AVRCP player
		# nothing else tells soundtapd, and the UI kept PLAY_STATE.
		if [ "${s}" = 0 ]; then
			bt_source pause
		elif [ -n "${resel}" ]; then
			bt_source playing
		else
			bt_source on
		fi
		streaming=${s}
		meta=
		btvol= btsent= btsent_t= btfirst=1
	fi
}

# soundtapd wakes this loop on every source change, and runs as its own user: a
# root-only FIFO made its open fail unseen and the loop only noticed a change on its 10 s tick.
# BT_WAKE is the caller's: the loop below sets it, a test its own.
make_wake_fifo() {
	rm -f "${BT_WAKE}"
	mkfifo "${BT_WAKE}" || return 1
	chgrp soundtapd "${BT_WAKE}" 2>/dev/null || : # no such group: only root can wake it, as before
	chmod 0660 "${BT_WAKE}"
}

# Volume between the phone and the speaker. AVRCP absolute volume is a level, 0-127,
# not a step, and is handled as one: each phone event maps straight to a speaker level
# (0-127 against our 0-100), applied at once.
#   btvol    the speaker's level as last synced either way; empty until the first sync
#            of a connection, and phone events count only after it.
#   btsent   the last two raw levels SoundTap itself wrote to the phone, the newest at
#            btsent_t (seconds since boot). bluealsa reports our own write as a change,
#            and the phone answers it, the one before still in flight after a quick
#            second key press: an event equal to one of them within btecho_s is that
#            echo. Only two, so a real phone step after a run of speaker keys still
#            counts. Any other level is the phone's own and ends the run: from then on
#            an equal level is a real step again.
#   btfirst  set until the first phone event of a connection or a stream resume, which
#            may raise the level by one phone step only: a phone left at 100% does not
#            blast the room, as on stock, and a deliberate Vol+ still counts.
#   pcm      the phone's PCM that streams; another one starts all of the above anew.
# soundtapd caps every raise from the phone (POST /api/bluetooth/volume) and applies it
# only while its level is still btvol, so a speaker key or the app wins over a stale
# phone event. A capped or refused level is written back, so the phone's slider shows
# what plays.
btecho_s=3
# Whole seconds since boot, for the echo window: it does not jump with the clock.
uptime_s() {
	read -r up _ </proc/uptime
	echo "${up%%.*}"
}
# send_phone_level writes speaker level $1 to the phone and remembers it as synced and
# sent. The +50 rounds so the phone's echo maps back to the same level.
send_phone_level() {
	bt127=$((($1 * 127 + 50) / 100))
	bluealsa-cli volume "${pcm}" "${bt127}" >/dev/null 2>&1 || return 0 # PCM gone; the next pass retries
	btvol=$1
	t_now=$(uptime_s)
	[ -n "${btsent_t}" ] && [ $((t_now - btsent_t)) -le "${btecho_s}" ] || btsent=
	btsent="${btsent##* } ${bt127}" btsent_t=${t_now}
}
# The speaker's level to the phone: stock sends it over AVRCP so the phone's slider
# follows Vol+/Vol-. Sent when it differs from the one last synced, and as the first
# sync of a connection (btvol empty), as stock answers a phone's volume registration
# with the speaker's level.
push_speaker_volume() {
	cur=$(wget -qO- -T 2 http://127.0.0.1/api/volume 2>/dev/null | sed -n 's/.*"volume": *\([0-9][0-9]*\).*/\1/p') # soundtapd restarting: keep the last volume
	case "${cur}" in '' | *[!0-9]*) return 0 ;; *) ;; esac
	[ "${cur}" = "${btvol}" ] || send_phone_level "${cur}"
}
# phone_volume takes one line from the wake FIFO; a Volume change of the PCM being
# synced moves the speaker. bluealsa-cli monitor prints it as
# "PropertyChanged <pcm> Volume 0xLLRR": left channel in the high byte, its top bit the
# mute flag. Only the left channel is read: the speaker has one volume.
phone_volume() {
	case ${1} in "PropertyChanged ${pcm} Volume 0x"*) ;; *) return 0 ;; esac
	hex=${1##* 0x}
	case ${hex} in *[!0-9A-Fa-f]* | ?????*) return 0 ;; ????) ;; *) return 0 ;; esac
	raw=$(((0x${hex} >> 8) & 127))
	# Not before the first sync, nor while Bluetooth is not what plays.
	[ -n "${btvol}" ] && [ "${streaming}" = 1 ] && bt_selected || return 0
	t_now=$(uptime_s)
	if [ -n "${btsent}" ] && [ $((t_now - btsent_t)) -le "${btecho_s}" ]; then
		case " ${btsent} " in *" ${raw} "*) return 0 ;; *) ;; esac
	fi
	btsent=
	want=$(((raw * 100 + 63) / 127))
	first=false
	[ -z "${btfirst}" ] || first=true
	btfirst=
	[ "${want}" != "${btvol}" ] || return 0
	got=$(wget -qO- -T 2 --header='Content-Type: application/json' \
		--post-data="{\"volume\":${want},\"expected\":${btvol},\"first\":${first}}" \
		http://127.0.0.1/api/bluetooth/volume 2>/dev/null | sed -n 's/.*"volume": *\([0-9][0-9]*\).*/\1/p') # refused or soundtapd away: resynced below
	case "${got}" in
	'' | *[!0-9]*)
		# The speaker's level moved meanwhile (409), or soundtapd is away: the speaker
		# wins, and its level goes to the phone.
		btvol=
		push_speaker_volume
		;;
	*)
		btvol=${got}
		[ "${got}" = "${want}" ] || send_phone_level "${got}"
		;;
	esac
}

# Wait for the next event. A phone's volume is applied on its own event, at once; the
# rest of the pass (metadata, streaming, the speaker's level to the phone) waits for a
# burst to settle so it costs one pass, not one per line (dbus-monitor prints several
# per signal), and for at most 20 lines, so key presses cannot hold it off. The
# selection is followed at once on every line: a source change waits on it.
wait_events() {
	# shellcheck disable=SC3045 # BusyBox ash has read -t
	if read -r -t 10 line <&8; then
		follow_selection
		phone_volume "${line}"
		lines=0
		# shellcheck disable=SC3045 # BusyBox ash has read -t
		while [ "${lines}" -lt 20 ] && read -r -t 1 line <&8; do
			follow_selection
			phone_volume "${line}"
			lines=$((lines + 1))
		done
	fi
}

# Sourced with SOUNDTAP_BT_LIB=1, the script defines the functions above and starts nothing.
[ "${SOUNDTAP_BT_LIB:-}" != 1 ] || return 0

# TI WiLink shared-transport BT is attached over the ST10 UART proven by the stock IRQ map.
# No ST20 BT transport is proven; never probe other UARTs because ST20 uses one for BCO control.
# If ti-st is built into the kernel the HCI may already exist — hciattach then no-ops.
if [ "${MODEL:-st10}" = st10 ] && [ ! -e /sys/class/bluetooth/hci0 ] && command -v hciattach >/dev/null 2>&1; then
	for tty in ${BT_UARTS:-/dev/ttyO2}; do
		[ -e "${tty}" ] || continue
		hciattach -s 115200 "${tty}" texas 3000000 2>>"${LOG}" && { log "hciattach ${tty} texas 3000000"; break; }
	done
fi

for _ in 1 2 3 4 5; do
	[ -e /sys/class/bluetooth/hci0 ] && break
	sleep 1
done

if [ ! -e /sys/class/bluetooth/hci0 ]; then
	log "no bluetooth adapter detected"
	exit 0
fi

mkdir -p /run/dbus

start_bt_stack

# Signal soundtapd the BLUETOOTH source only WHILE a phone is actually connected — not at
# boot, which would leave standby into a phantom BLUETOOTH source held forever. Poll
# bluealsa for connected PCMs and emit on/off transitions. If bluealsa-cli is missing we
# don't signal at all (safe: no false claim).
#
# A phone that starts streaming claims the source: a PCM exists as soon as A2DP is connected,
# but its Running property only turns true when BlueZ reports the transport active, i.e. the
# phone sent AVDTP start. soundtapd listens to that stream without routing it, and once it
# carries sound wakes the speaker into Bluetooth, or moves it there when nothing plays. While
# another source plays it takes the speaker only for a phone that was started too (owner
# decision, 2026-12-30): a notification sound streams and takes nothing. A phone that reports
# playing while it streams silence, as Spotify's remote control does, takes nothing either. A
# phone that only connects claims nothing. A disconnect pauses the source; it stays BLUETOOTH
# until the phone is back.
if command -v bluealsa-cli >/dev/null 2>&1; then
	prev=0
	streaming=0
	sel=0
	meta=
	btvol= btsent= btsent_t= btfirst=1 pcm=
	restarts=0
	# The loop wakes on events instead of every 3 s: bluealsa-cli monitor says
	# when a phone's PCM comes or goes and when its Volume changes, dbus-monitor when
	# AVRCP changes the track or play status. Each prints a line into one FIFO; the
	# loop reads it with a 10 s timeout, which is also how often bluetoothd's health is
	# looked at when nothing happens. The FIFO is held open read-write so neither side
	# blocks or gets SIGPIPE when the other is away.
	BT_WAKE=/run/soundtap-bt.wake
	make_wake_fifo && exec 8<>"${BT_WAKE}"
	start_bt_watchers() {
		BT_WATCH_PIDS=
		bluealsa-cli monitor --properties=Volume,Running >&8 2>/dev/null & # ends with the stack; restarted with it below
		BT_WATCH_PIDS=$!
		if command -v dbus-monitor >/dev/null 2>&1; then
			dbus-monitor --system \
				"type='signal',interface='org.freedesktop.DBus.Properties',member='PropertiesChanged',arg0='org.bluez.MediaPlayer1'" \
				>&8 2>/dev/null & # ends with the stack; restarted with it below
			BT_WATCH_PIDS="${BT_WATCH_PIDS} $!"
		fi
	}
	stop_bt_watchers() {
		# shellcheck disable=SC2086 # a list of our own pids
		[ -z "${BT_WATCH_PIDS}" ] || kill ${BT_WATCH_PIDS} 2>/dev/null
		BT_WATCH_PIDS=
	}
	start_bt_watchers
	while :; do
		# The stack's health check rides on the poll loop that is already running rather
		# than a watchdog process of its own. kill -0 on a pid we started ourselves, never
		# a match against the process table: a pattern wide enough to find bluetoothd is
		# also wide enough to find the shell that is looking for it.
		if ! kill -0 "${BLUETOOTHD_PID}" 2>/dev/null; then
			# Bounded, because an adapter that never initialises turns this into a
			# fork bomb on a speaker with 128 MB: the OOM killer takes soundtapd and
			# the watchdog reboots the speaker over a radio nobody is using.
			note_bt_death
			# The connection went with the daemon. Say so before anything else: with
			# prev reset to 0 and no phone back yet, follow_phone never saw the
			# 1 -> 0 edge, and BLUETOOTH kept playing with nothing behind it.
			# A pause, as follow_phone reports a lost link: the phone comes back after the restart.
			if [ "${prev}" = 1 ]; then
				bt_source disconnected
				prev=0
				streaming=0
			fi
			stop_bt_watchers
			if [ "${restarts}" -gt 5 ]; then
				log "bluetoothd died ${restarts} times; leaving Bluetooth down"
				stop_bt_stack
				return 0
			fi
			log "bluetoothd gone; restarting the Bluetooth stack (${restarts})"
			stop_bt_stack
			start_bt_stack
			start_bt_watchers
			meta=
		fi
		check_bluealsa || return 0
		follow_role
		follow_selection
		follow_phone
		# What the phone is playing. BlueZ already has it -- AVRCP fills a MediaPlayer1
		# object with title, artist, album and play status -- and nothing was reading it,
		# so the UI showed BLUETOOTH with an empty track and STOP_STATE while music was
		# audibly playing. Pushed the same way librespot pushes Spotify's metadata, and
		# only on a change, because /api/nowplaying is also what flips playStatus to
		# PLAY_STATE and there is no reason to do that forty times a minute.
		if [ "${streaming}" = 1 ] && bt_selected; then
			now=$(/opt/soundtap/bt-nowplaying.sh 2>/dev/null) # no player connected
			# Remembered only once soundtapd took it: a push refused while soundtapd
			# restarts is sent again on the next pass.
			if [ -n "${now}" ] && [ "${now}" != "${meta}" ]; then
				/opt/soundtap/bt-nowplaying.sh --push "${now}" >/dev/null 2>&1 && meta=${now}
			fi
			# The speaker's level to the phone; the phone's level comes as events, below.
			# Another phone's PCM is a connection of its own: first sync and first event again.
			[ "${running}" = "${pcm}" ] || btvol= btsent= btsent_t= btfirst=1
			pcm=${running}
			[ -z "${pcm}" ] || push_speaker_volume
		fi
		wait_events
	done
else
	log "bluealsa-cli absent; BT source signalling disabled"
fi
