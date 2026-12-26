#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

# What the init script does when it is given a subcommand instead of booting:
# inittab's shutdown entries, soundtapd and soundtap-root call it so.
# Sourced by /etc/init.d/soundtap, whose globals (log, LOG and the path variables) it uses;
# it only defines, and main there runs the steps in order.

# The log lives on tmpfs and a reboot takes it along, so this keeps the tail of the log
# as /mnt/nv/soundtap/current-boot.log. It runs on a clean shutdown and, so a watchdog
# reset or panic leaves something too, every 15 minutes beside the clock save. Each
# boot rotates current-boot.log into previous-boot.log, .1.log, .2.log (the last three
# boots). 32 KiB like the boot trace: one overwrite per 15 minutes is ~3 MB/day of flash
# traffic, and the ST20 shares this flash with stock. Below 2 MiB free it writes nothing.
run_subcommand() {
	local free_kb now old
	NVLOG=${NV_DIR}/soundtap
	if [ "${1:-}" = rotate-logs ]; then
		[ -e "${RUN_DIR}/persistent-storage" ] && [ -s "${NVLOG}/current-boot.log" ] || exit 0
		rm -f "${NVLOG}/previous-boot.2.log"
		[ ! -e "${NVLOG}/previous-boot.1.log" ] || mv "${NVLOG}/previous-boot.1.log" "${NVLOG}/previous-boot.2.log"
		[ ! -e "${NVLOG}/previous-boot.log" ] || mv "${NVLOG}/previous-boot.log" "${NVLOG}/previous-boot.1.log"
		mv "${NVLOG}/current-boot.log" "${NVLOG}/previous-boot.log" && sync
		exit $?
	fi
	if [ "${1:-}" = save-log ]; then
		[ -e "${RUN_DIR}/persistent-storage" ] || exit 0
		# -P: plain df puts a long volume name (ubi1:persistent_volume) on a line of its own
		# and leaves free_kb empty.
		free_kb=$(df -kP "${NV_DIR}" 2>/dev/null | awk 'NR==2 {print $4}')
		[ "${free_kb:-0}" -ge 2048 ] 2>/dev/null || exit 0  # not a number when df failed: skip
		[ -f "${LOG}" ] || exit 0  # no log yet: the last snapshot stays
		# rm first: $NVLOG is soundtapd's (ADR 0066), and root writes no file through a link in it.
		rm -f "${NVLOG}/current-boot.log.tmp"
		# syslogd renames a full log to .0 and starts an empty one: right after that the
		# tail comes mostly from .0. Only a regular file: soundtapd can put a FIFO in /tmp.
		old=/dev/null
		! nv_file "${LOG}.0" || old=${LOG}.0
		cat "${old}" "${LOG}" 2>/dev/null | tail -c 32768 >"${NVLOG}/current-boot.log.tmp" &&  # a failed copy is retried at the next save
			mv "${NVLOG}/current-boot.log.tmp" "${NVLOG}/current-boot.log" && sync
		exit $?
	fi
	if [ "${1:-}" = save-clock ]; then
		[ -e "${RUN_DIR}/persistent-storage" ] || exit 0
		now=$(date +%s 2>/dev/null || echo 0)  # busybox date always works; 0 means unset
		[ "${now}" -ge 1577836800 ] 2>/dev/null || exit 0  # 0 is below the floor: skip
		# A name per process: the sync after a Wi-Fi join and init's background retry can save
		# at the same moment, and with one shared name each would take or truncate the other's file.
		rm -f "${NV_DIR}/soundtap-clock.tmp.$$"  # /mnt/nv is shared with soundtapd: no link followed
		printf '%s\n' "${now}" >"${NV_DIR}/soundtap-clock.tmp.$$" \
			&& mv "${NV_DIR}/soundtap-clock.tmp.$$" "${NV_DIR}/soundtap-clock" && sync
		exit $?
	fi
	# soundtapd's Wi-Fi manager runs this after a join: the clock from NTP now, instead of at
	# the boot's next retry. One sync loop at a time (clock.sh), whoever asks.
	if [ "${1:-}" = sync-clock ]; then
		[ ! -p "${RUN_DIR}/log.fifo" ] || LOG=${RUN_DIR}/log.fifo
		if sync_clock_and_save >>"${LOG}" 2>&1; then
			echo "[soundtap] clock synchronized after the Wi-Fi join" >>"${LOG}"
		else
			echo "[soundtap] WARNING: clock synchronization degraded; retrying" >>"${LOG}"
			sync_clock_in_background >>"${LOG}" 2>&1
		fi
		exit 0
	fi
	# Anything else would fall into the one-shot boot below: a second boot sequence and a
	# second soundtapd supervisor. There is no service restart here; killing
	# soundtapd is the daemon-only route, and its supervisor loop starts it again.
	if [ $# -gt 0 ]; then
		echo "usage: $0 (no argument: boot) | save-log | rotate-logs | save-clock | sync-clock; to restart only the daemon: kill \$(pidof soundtapd)" >&2
		exit 2
	fi
}
