#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

# soundtapd's own user (ADR 0066): what it is handed, and soundtap-root, which
# starts it.
# Sourced by /etc/init.d/soundtap, whose globals (log, LOG and the path variables) it uses;
# it only defines, and main there runs the steps in order.

# --- soundtapd's own user (ADR 0066) -----------------------------------------------------
# soundtapd runs as the user soundtapd, with the few capabilities soundtap-root starts it
# with; what only root may do it asks soundtap-root for. What it must reach as that user is
# handed over here, once the hardware is up and before the network: device nodes by group,
# its own state by owner, the shared runtime directories group-writable and sticky, so it
# can create its own files there and not touch root's. Without the user (an older image)
# nothing changes and soundtapd runs as root, as before.
SOUNDTAPD_USER=
SOUNDTAPD_EXEC=
soundtapd_user() {
	id soundtapd >/dev/null 2>&1 && SOUNDTAPD_USER=soundtapd  # no user: soundtapd stays root
}
# shared_dir <dir>: root's, group soundtapd may add its own entries, never touch root's.
shared_dir() {
	{ mkdir -p "$1" && chgrp "${SOUNDTAPD_USER}" "$1" && chmod 1775 "$1"; } || log "ERROR: $1 not shared with soundtapd"
}
# shared_file <file>: root's (the sticky directory's owner, so protected_regular lets both
# open it), writable by group soundtapd. For what root and soundtapd's DHCP both write.
shared_file() {
	[ ! -L "$1" ] || rm -f "$1"
	# true, not ':': a failed redirection on a special builtin ends the whole init script.
	[ -e "$1" ] || true >"$1" || :
	# chown, not chgrp: one that soundtapd created is root's again.
	{ chown "root:${SOUNDTAPD_USER}" "$1" && chmod 0664 "$1"; } || log "ERROR: $1 not writable for soundtapd"
}
# grant <mode> <node...>: device nodes that exist go to group soundtapd with mode.
grant() {
	local mode node
	mode=$1
	shift
	for node in "$@"; do
		[ -e "${node}" ] || continue  # a glob with no match, or a node this model lacks
		[ ! -d "${node}" ] || continue  # /dev/snd/by-path and the like: nodes only
		{ chgrp "${SOUNDTAPD_USER}" "${node}" && chmod "${mode}" "${node}"; } || log "ERROR: ${node} not granted to soundtapd"
	done
}
grant_soundtapd() {
	local f line a
	[ -n "${SOUNDTAPD_USER}" ] || { log "no soundtapd user: soundtapd runs as root"; return 0; }
	# Runtime directories. /run is the pid files' and wpa_supplicant's and hostapd's control
	# directories'; the lock file is libubootenv's.
	shared_dir "${VAR_RUN}"
	shared_dir "${RUN_DIR}"
	# The log FIFO: the scripts soundtapd runs (udhcpc's) log into it as soundtapd.
	[ ! -p "${RUN_DIR}/log.fifo" ] || { chgrp "${SOUNDTAPD_USER}" "${RUN_DIR}/log.fifo" && chmod 0620 "${RUN_DIR}/log.fifo"; } || log "ERROR: the log FIFO is not writable for soundtapd"
	mkdir -p "${VAR_RUN}/lock" && shared_file "${VAR_RUN}/lock/fw_printenv.lock" && chmod 0666 "${VAR_RUN}/lock/fw_printenv.lock"
	{ mkdir -p "${ROOT_RUN_DIR}" && chgrp "${SOUNDTAPD_USER}" "${ROOT_RUN_DIR}" && chmod 0750 "${ROOT_RUN_DIR}"; } || log "ERROR: ${ROOT_RUN_DIR} not reachable for soundtapd"
	for f in ntp-servers lan-net.eth0 lan-net.wlan0 lan-net.wlan1; do shared_file "${RUN_DIR}/${f}"; done
	shared_file "${TMP_DIR}/resolv.conf"
	# The tap stays root's and soundtapd writes it as its group. Owned by soundtapd, it would be
	# a FIFO root does not own in a group-writable sticky directory: protected_fifos=2 then
	# refuses root the O_CREAT open of start_snapserver's exec 6<>, and a failed redirection
	# on exec ends this script, before soundtapd and the network (2026-11-22, WLA).
	[ ! -p "${RUN_DIR}/snapcast.pcm" ] || { chgrp "${SOUNDTAPD_USER}" "${RUN_DIR}/snapcast.pcm" && chmod 0664 "${RUN_DIR}/snapcast.pcm"; } || log "ERROR: snapcast tap not writable for soundtapd"
	# The media daemons' runtime directories, made before soundtapd (which cannot chown).
	{ mkdir -p "${RUN_DIR}/spotify" && chown spotify:audio "${RUN_DIR}/spotify" && chmod 0711 "${RUN_DIR}/spotify"; } || log "ERROR: ${RUN_DIR}/spotify not librespot's"
	# snapserver rewrites the server.json soundtapd seeds and keeps (snapserver_state.go).
	{ mkdir -p "${RUN_DIR}/snapserver" && chown "snapcast:${SOUNDTAPD_USER}" "${RUN_DIR}/snapserver" && chmod 2770 "${RUN_DIR}/snapserver"; } || log "ERROR: ${RUN_DIR}/snapserver not shared"
	# Devices. Read-write: the watchdog, keypad and buttons, IR, the panel's and the codec's SPI,
	# the serial links to the BCO and the soundbar processor, ALSA, the stock lamps and panel.
	grant 0660 "${DEV_DIR}"/watchdog "${DEV_DIR}"/watchdog0 "${DEV_DIR}"/lirc0 "${DEV_DIR}"/ir "${DEV_DIR}"/shelby-keypad \
		"${DEV_DIR}"/input/event* "${DEV_DIR}"/spidev* "${DEV_DIR}"/i2c-* "${DEV_DIR}"/ttyS0 "${DEV_DIR}"/snd/* \
		"${DEV_DIR}"/shelby-leds/* "${DEV_DIR}"/fb0
	# The SCM adapter's Bose link: ttyS0 is its BCO, as on every SCM board, and UART0 is ttyS1.
	[ "${CMD_VARIANT:-${PROC_VARIANT:-}}" != lisa ] || grant 0660 "${DEV_DIR}"/ttyS1
	# The ST30's sync-out clock: mojo and mojo3 only, as stock. A mojo whose variant resistor
	# was not read is a spotty to U-Boot and gets none.
	case "${CMD_VARIANT:-${PROC_VARIANT:-}}" in mojo|mojo3) st30_sync_out ;; *) ;; esac
	# NAND read-only: the readback of every write, fw_printenv, the serial and the Wi-Fi
	# calibration. A write needs soundtap-root.
	grant 0640 "${DEV_DIR}"/mtd[0-9]*
	# sysfs: the lamps, GPIO export (the lines' attributes are handed over by soundtap-root,
	# or below for those init exported), pstore's records.
	grant 0664 "${SYS_DIR}"/class/leds/*/brightness "${SYS_DIR}"/class/leds/*/trigger
	grant 0220 "${SYS_DIR}"/class/gpio/export "${SYS_DIR}"/class/gpio/unexport
	for line in "${SYS_DIR}"/class/gpio/gpio[0-9]*; do
		[ -d "${line}" ] || continue
		for a in value direction active_low edge; do
			[ ! -e "${line}/${a}" ] || chown "${SOUNDTAPD_USER}:${SOUNDTAPD_USER}" "${line}/${a}" || log "ERROR: ${line}/${a} not soundtapd's"
		done
	done
	[ ! -d "${SYS_DIR}/fs/pstore" ] || { chgrp -R soundtapd "${SYS_DIR}/fs/pstore" && chmod -R g+rwX "${SYS_DIR}/fs/pstore"; } || log "WARNING: pstore records stay root's"
	migrate_nv_owner
}

# The state soundtapd writes on /mnt/nv was root's under every earlier build (ADR 0120: it
# survives the update). Each boot hands what is not soundtapd's yet to it: the first boot
# after the update does the work, later boots find nothing and write nothing. /mnt/nv itself
# stays root's, shared (wifi.conf*), so soundtapd cannot remove what BlueZ or librespot own.
# The media daemons' trees go to their users the same way, which soundtapd did as root.
# The tmpfs that stands in for flash that would not mount gets the same: root's alone,
# soundtapd could save no Wi-Fi network and no setting on it, and setup went nowhere.
migrate_nv_owner() {
	local f
	shared_dir "${NV_DIR}"
	# The boot trace is init's, but soundtapd adds to it too: a Wi-Fi join and the reboot of an
	# ST20 trial boot. As root's alone those lines were refused, and nothing said so.
	shared_file "${NV_DIR}/soundtap-boot.log"
	mkdir -p "${NV_DIR}/soundtap"
	# The boot logs are the init script's, written anew each boot; soundtapd reads them, and
	# before it reboots an ST300's bar it renames its own current-boot.log over init's.
	find "${NV_DIR}/soundtap" ! -user "${SOUNDTAPD_USER}" ! -name "current-boot.log*" ! -name "previous-boot*.log" -exec chown -h "${SOUNDTAPD_USER}:${SOUNDTAPD_USER}" {} + 2>>"${LOG}" || log "ERROR: ${NV_DIR}/soundtap not all soundtapd's"
	for f in "${NV_DIR}"/wifi.conf "${NV_DIR}"/wifi.conf.good "${NV_DIR}"/wifi.conf.known "${NV_DIR}"/.wifi.conf*.tmp-*; do
		[ ! -e "${f}" ] || [ -L "${f}" ] || chown "${SOUNDTAPD_USER}:${SOUNDTAPD_USER}" "${f}" || log "ERROR: ${f} not soundtapd's"
	done
	# The tree is librespot's, which takes its input from the internet: a link it left in place of
	# one of its directories would have the chmod below, as root, land on what the link names.
	# nv_dir puts a directory there instead; without all three nothing is chmodded.
	if { nv_dir "${NV_DIR}/spotify" && nv_dir "${NV_DIR}/spotify/cache" && nv_dir "${NV_DIR}/spotify/system"; } 2>>"${LOG}"; then
		find "${NV_DIR}/spotify" ! -user spotify -exec chown -h spotify:audio {} + 2>>"${LOG}" || log "ERROR: ${NV_DIR}/spotify not librespot's"
		chmod 0700 "${NV_DIR}/spotify" "${NV_DIR}/spotify/system"
	else
		log "ERROR: ${NV_DIR}/spotify is not a directory tree; librespot's state is left as it is"
	fi
	# shairport-sync keeps its Apple Home pairings here (home_state_file).
	{ mkdir -p "${NV_DIR}/airplay" && chown -R airplay:audio "${NV_DIR}/airplay" && chmod 0700 "${NV_DIR}/airplay"; } || log "ERROR: ${NV_DIR}/airplay not shairport's"
}

# mark_network_ready tells the boot watchdog the network is up. soundtapd's Wi-Fi manager
# removes it again on a network change, so it is soundtapd's.
mark_network_ready() {
	# Once handed over the marker is soundtapd's: protected_regular=2 refuses root's O_CREAT
	# open of it in this sticky directory, and a failed redirection on : ends the shell, so true.
	[ -e "${NETWORK_READY}" ] || true >"${NETWORK_READY}" || true
	[ -z "${SOUNDTAPD_USER}" ] || chown "${SOUNDTAPD_USER}" "${NETWORK_READY}" 2>/dev/null || true  # gone already: nothing to hand over
}

# soundtap-root answers soundtapd (ADR 0066). Supervised like soundtapd: it never gives up,
# and soundtapd's requests fail while it restarts. soundtapd is started through it, already
# as its own user, once the socket is there.
start_root_helper() {
	[ -n "${SOUNDTAPD_USER}" ] && [ -x "${ROOT_HELPER}" ] || return 0
	(
		trap 'exit 0' HUP INT TERM
		while true; do
			"${ROOT_HELPER}" serve >>"${LOG}" 2>&1
			log "soundtap-root exited ($?), restarting in 2s"
			sleep 2
		done
	) &
	for _ in $(seq 1 50); do
		[ ! -S "${ROOT_RUN_DIR}/sock" ] || break
		sleep 0.1
	done
	[ -S "${ROOT_RUN_DIR}/sock" ] || log "ERROR: soundtap-root not listening; soundtapd starts without it"
	SOUNDTAPD_EXEC="${ROOT_HELPER} exec-soundtapd"
	log "soundtap-root up; soundtapd runs as soundtapd"
}
