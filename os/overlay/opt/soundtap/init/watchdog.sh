#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

# The boot watchdog, U-Boot's count of unconfirmed boots, and the log's bound
# without syslogd.
# Sourced by /etc/init.d/soundtap, whose globals (log, LOG and the path variables) it uses;
# it only defines, and main there runs the steps in order.

# Mainline boot watchdog. This is a one-shot RAM boot, so a failed bring-up must not
# leave the speaker sitting there needing a power cycle. It is a real watchdog, not a
# timer: soundtapd touches the boot file once it has bound its listener, and its Wi-Fi
# manager touches the network file only after station DHCP or setup-AP DHCP succeeds. Both are
# required; otherwise the speaker is running but unreachable and must return to stock.
#
# The dot is escaped: unescaped it is a regex metacharacter and would also match e.g.
# soundtapXwatchdog=90.
read_boot_watchdog() {
	local word seconds
	WATCHDOG_DISARM=/run/soundtap/booted
	NETWORK_READY=/run/soundtap/network-ready
	rm -f "${WATCHDOG_DISARM}" "${NETWORK_READY}"
	WATCHDOG_SECONDS=
	WATCHDOG_NETWORK=1
	CRASH_REBOOT=
	# shellcheck disable=SC2013 # the kernel command line is one line of words
	for word in $(cat "${PROC_DIR}/cmdline" 2>/dev/null); do  # always readable; quiet anyway
		case "${word}" in
		soundtap.watchdog=[1-9]*)
			seconds=${word#soundtap.watchdog=}
			case "${seconds}" in *[!0-9]*) ;; *) WATCHDOG_SECONDS=${seconds};; esac
			;;
		*) ;;
		esac
	done
	# Never arm this on a NAND boot. Rebooting is only a way out when the next boot lands
	# somewhere else, which is true for a one-shot RAM boot and false for an installed
	# slot: there the same image comes back and the reboot becomes a loop, with the
	# speaker unreachable for a different reason than the one being guarded against. On
	# the WLA that loop is invisible too — no UART, and no gadget console for long enough
	# to read anything.
	if [ "${NANDROOT}" = 1 ] && [ -n "${WATCHDOG_SECONDS}" ]; then
		log "nand boot: boot watchdog not armed (a reboot would return to this same slot)"
		WATCHDOG_SECONDS=
	fi
}
# Except where U-Boot counts boots (every model on our boot chain; ADR 0010): there an unconfirmed reboot
# does land elsewhere once the count passes bootlimit. Only soundtapd answering counts
# here, not the network, so a router outage is not a reboot loop. Once both slots have
# had their tries the speaker stays up as it is, so whatever is wrong can still be looked
# at: counts 1 to bootlimit boot the selected slot, and from bootlimit+1 on altbootcmd
# boots the other, which gets as many tries plus the one that brought it up, up to
# 2*bootlimit+1. With bootlimit=4 (internal/flash BootLimit, ADR 0010) that is 9.
# The count's magic in SCRATCH2 says whether this bootloader counts, not the module name:
# every model runs the same boot chain.
unconfirmed_boot_guard() {
	local scratch2 count
	if [ "${NANDROOT}" = 1 ]; then
		scratch2=$(devmem 0x44e3e068 2>/dev/null || echo 0)  # /dev/mem refused or no such register: 0
		case "${scratch2}" in
		0x????01B0|0x????01b0)
			count=$(( (scratch2 >> 24 & 0xff) | (scratch2 >> 8 & 0xff00) ))
			# For /api/health (boot.ubootCount): soundtapd's boot confirm clears SCRATCH2, and
			# a count above 1 means a start before this one never reached a confirm.
			printf '%s\n' "${count}" >"${RUN_DIR}/uboot-boot-count" || log "WARNING: boot count not kept for /api/health"
			# set_reboot_mode made the reboot warm already, so the count survives the
			# reboot below. U-Boot stores the count it booted by here either way.
			# shellcheck disable=SC2250 # os/support/rootfs_check.py or its test matches this text as written
			if [ "$count" -le 9 ]; then
				WATCHDOG_SECONDS=300
				WATCHDOG_NETWORK=0
				CRASH_REBOOT=1
				log "nand boot: boot watchdog armed, U-Boot boot count ${count}"
			else
				log "nand boot: boot count ${count}, both slots tried; boot watchdog not armed"
			fi
			;;
		*) ;;
		esac
	fi
}
start_boot_watchdog() {
	if [ -n "${WATCHDOG_SECONDS}" ]; then
		WATCHDOG_LOG=/media/usb/soundtap-ram-watchdog.log
		watchdog_log() {
			log "$*"
			[ -d /media/usb ] && printf '%s %s\n' "$(date 2>/dev/null)" "$*" >>"${WATCHDOG_LOG}" 2>/dev/null || true  # stick may be pulled at any moment
		}
		(
			watchdog_log "mainline watchdog: armed for ${WATCHDOG_SECONDS}s"
			for _ in $(seq 1 "${WATCHDOG_SECONDS}"); do
				if [ -e "${WATCHDOG_DISARM}" ] && { [ "${WATCHDOG_NETWORK}" = 0 ] || [ -e "${NETWORK_READY}" ]; }; then
					watchdog_log "mainline watchdog: disarmed, soundtapd and network came up"
					exit 0
				fi
				sleep 1
			done
			watchdog_log "mainline watchdog: soundtapd=$([ -e "${WATCHDOG_DISARM}" ] && echo ready || echo missing || true) network=$([ -e "${NETWORK_READY}" ] && echo ready || echo missing || true), rebooting"
			sync
			reboot -f
		) &
	fi
}

# Without syslogd the shared file still needs a bound. Copy-truncate loses the lines
# written in between, which is why syslogd's rotation is the normal path.
trim_log_without_syslogd() {
	local bytes
	[ "${LOG}" = "${LOG_FILE}" ] && (
		while sleep 60; do
			bytes=$(wc -c <"${LOG}" 2>/dev/null || echo 0)  # log may be rotated meanwhile: 0
			if [ "${bytes}" -gt 524288 ]; then
				tail -c 262144 "${LOG}" >"${LOG}.trim" 2>/dev/null && cat "${LOG}.trim" >"${LOG}"  # a failed trim is retried in 60 s
				rm -f "${LOG}.trim"
			fi
		done
	) &
}
