#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

# Persistent storage, the clock kept on it, the boot logs and trace kept there,
# and the network watch that writes its findings there.
# Sourced by /etc/init.d/soundtap, whose globals (log, LOG and the path variables) it uses;
# it only defines, and main there runs the steps in order.

# nv_file <path>: a regular file, not a link. soundtapd may put anything at a path in its own
# /mnt/nv/soundtap, and at one missing from /mnt/nv: a FIFO, which blocks a read until a writer
# comes and so the boot; a device; a link to a file of root's, which init would read into
# the log. Init reads such a path only when it is a regular file, not a link.
nv_file() { [ -f "$1" ] && [ ! -L "$1" ]; }
# nv_dir <dir>: a directory, not a link, made when missing; anything else in its place is
# removed first. At boot, before soundtapd runs, so nothing can put it back in between.
nv_dir() {
	{ [ -d "$1" ] && [ ! -L "$1" ]; } && return 0
	rm -f "$1" 2>/dev/null || true  # a directory or read-only flash: mkdir says what went wrong
	mkdir "$1"
}
# nv_writable <dir>: whether a file can be made in it. A FIFO at the probe's name would hold the
# write, so whatever is there goes first, and what cannot go is an answer too. `true`, not `:`:
# a failed redirection on a special built-in ends a non-interactive shell, and read-only flash
# is the case this has to survive. In braces: the shell opens > before a 2> on the same command
# applies, and would name the failed write on init's stderr at every boot of read-only flash.
nv_writable() {
	rm -rf "$1/.writable.$$" 2>/dev/null || return 1  # read-only flash: the caller says what follows
	{ true >"$1/.writable.$$"; } 2>/dev/null || return 1  # read-only flash: the caller says what follows
	rm -f "$1/.writable.$$" 2>/dev/null || true  # it was made, which was the question
}

# Persistent UBI is shared by both A/B rootfs slots. Find it by label: partition numbers
# are layout details, and stock misspells "Persistent" on some images. Never format it
# automatically: failed persistence must not become data loss. Use tmpfs as a recoverable,
# non-persistent fallback so setup and diagnostics still boot.
mount_persistent() {
	PERSIST_MTD=$(sed -n -e 's/^mtd\([0-9][0-9]*\):.*"NAND\.Persistent-Storage"$/\1/p' \
		-e 's/^mtd\([0-9][0-9]*\):.*"NAND\.Persistant-Storage"$/\1/p' \
		/proc/mtd 2>/dev/null | head -n 1)  # no /proc/mtd means no persistent storage, handled below
	if [ "${NANDROOT}" = 1 ] && [ -n "${PERSIST_MTD}" ] \
		&& [ -c /dev/ubi_ctrl ] && [ -c "/dev/mtd${PERSIST_MTD}" ]; then
		# The installer puts ubi.mtd=<persistent>,2048 on the kernel command line, so on a slot it
		# selected the volume is already ubi1 and there is nothing to attach. Try anyway when it is
		# not, but expect it to fail here: BusyBox's ubiattach prints -O in its usage and then
		# rejects it, and without the 2048-byte VID header offset UBI_IOCATT answers EINVAL.
		if [ ! -d /sys/class/ubi/ubi1 ]; then
			ubiattach -m "${PERSIST_MTD}" -O 2048 -d 1 /dev/ubi_ctrl >>"${LOG}" 2>&1 || true
		fi
		mount -t ubifs ubi1:persistent_volume /mnt/nv >>"${LOG}" 2>&1 || true
	fi
	PERSISTENT_CLOCK=0
	rm -f /run/soundtap/persistent-storage
	if grep -q ' /mnt/nv ubifs ' /proc/mounts 2>/dev/null &&  # no /proc/mounts means not mounted
		nv_dir "${NV_DIR}/soundtap" 2>/dev/null &&  # read-only flash: tmpfs fallback below
		nv_writable "${NV_DIR}/soundtap"; then
		PERSISTENT_CLOCK=1
		: >/run/soundtap/persistent-storage
		log "persistent storage mounted read-write (mtd${PERSIST_MTD})"
	else
		# An older ST20 DTB keeps persistent storage read-only, so the read-write mount above
		# fails there. Stock's eth0 address lives on it, and without it the SCM comes up on the
		# 192.168.1.101 default that nothing on the LAN can reach: read it before the tmpfs
		# goes over the top.
		mount -t ubifs -o ro ubi1:persistent_volume /mnt/nv 2>/dev/null || true
		! nv_file "${NV_DIR}/soundtap/st20-eth0" || cp "${NV_DIR}/soundtap/st20-eth0" /run/soundtap/st20-eth0 2>/dev/null || true  # absent on a new ST20: plain DHCP
		umount /mnt/nv 2>/dev/null || true  # may already be unmounted
		if mount -t tmpfs -o mode=0755,size=8m tmpfs /mnt/nv 2>>"${LOG}"; then
			log "WARNING: persistent storage unavailable or read-only; using volatile /mnt/nv"
		else
			log "ERROR: persistent storage unavailable and volatile /mnt/nv mount failed"
		fi
	fi
}
restore_clock() {
	local now build_time saved_time
	CLOCK_FILE=${NV_DIR}/soundtap-clock
	now=$(date +%s 2>/dev/null || echo 0)  # busybox date always works; 0 means unset
	if [ "${now}" -lt 1577836800 ] 2>/dev/null && read -r build_time </etc/soundtap-build-epoch; then  # not a number reads as unset
		case "${build_time}" in
		''|*[!0-9]*) ;;
		*) [ "${build_time}" -ge 1577836800 ] 2>/dev/null && date -u -s "@${build_time}" >>"${LOG}" 2>&1 || true;;  # not a number: no clock set
		esac
	fi
	if [ "${PERSISTENT_CLOCK}" = 1 ] && nv_file "${CLOCK_FILE}"; then
		read -r saved_time <"${CLOCK_FILE}" || saved_time=
		case "${saved_time}" in
			''|*[!0-9]*) ;;
			*)
				now=$(date +%s 2>/dev/null || echo 0)  # busybox date always works; 0 means unset
				if [ "${saved_time}" -ge 1577836800 ] 2>/dev/null &&  # not a number: no clock set
					[ "${saved_time}" -le 4102444800 ] 2>/dev/null &&  # not a number: no clock set
					[ "${saved_time}" -gt "${now}" ] 2>/dev/null; then  # not a number: no clock set
					date -u -s "@${saved_time}" >>"${LOG}" 2>&1 || true
				fi
				;;
		esac
	fi
	log "boot $(date 2>/dev/null || true)"  # date output is decoration only
}
save_clock() {
	[ "${PERSISTENT_CLOCK}" != 1 ] || "${INIT_SCRIPT}" save-clock
}
start_clock_saver() {
	if [ "${PERSISTENT_CLOCK}" = 1 ]; then
		(
			trap 'save_clock; exit 0' HUP INT TERM
			while sleep 900; do
				save_clock || log "WARNING: persistent clock save failed"
				"${INIT_SCRIPT}" save-log || true
			done
		) &
	fi
}
# BlueZ owns /var/lib/bluetooth, a link the image carries to /mnt/nv/bluetooth: pairings
# survive boots and factory reset has one persistent tree to remove.
rotate_boot_logs() {
	mkdir -p "${NV_DIR}/soundtap" "${NV_DIR}/bluetooth" "${NV_DIR}/bluealsa"
	# What the last boot left, clean shutdown or not, becomes previous-boot.log.
	"${INIT_SCRIPT}" rotate-logs || true
	BOOT_TRACE=${NV_DIR}/soundtap-boot.log
	# soundtapd may make the trace after a factory reset: a FIFO there would hold the boot at
	# the wc below, and a link would take every bootmark as root. Gone, the next mark makes it
	# root's, before soundtapd runs.
	nv_file "${BOOT_TRACE}" || rm -f "${BOOT_TRACE}" 2>/dev/null || true  # a directory stays: no mark lands, the boot goes on
	# Flash, and on the ST20 shared with stock and nearly full: keep the last 32 KiB. The
	# trace is soundtapd's to write, so it can make it long, and the .tmp name its link.
	[ "$(wc -c <"${BOOT_TRACE}" 2>/dev/null || echo 0 || true)" -le 65536 ] \
		|| { rm -rf "${BOOT_TRACE}.tmp" && tail -c 32768 "${BOOT_TRACE}" >"${BOOT_TRACE}.tmp" && mv "${BOOT_TRACE}.tmp" "${BOOT_TRACE}"; } 2>/dev/null  # trim failure leaves the old trace
}
bootmark() { printf '%s %s\n' "$(date 2>/dev/null)" "$*" >>"${BOOT_TRACE}" 2>/dev/null || true; }  # flash full or absent: the RAM log has it
mark_storage_ready() {
	bootmark "persistent storage ready"
	# A speaker that "never came back" after a reboot may have booted fine with a dead network.
	# netwatch marks when the default route appears; if it does not, it keeps the network state
	# and the end of the log, which is otherwise lost in /tmp. One file, overwritten, small.
	NETFAIL_LOG=${NV_DIR}/soundtap-netfail.log
}
# Bose's updater keeps the last update URL on /mnt/nv and retries it when its network comes
# up: after an install from stock that is SoundTap, which Bose, once back, would install
# again unasked. soundtap-root removes it when it is SoundTap's; every way back to Bose
# starts from a SoundTap that booted through here.
forget_bose_retry() {
	[ -x "${ROOT_HELPER}" ] || return 0
	"${ROOT_HELPER}" bose-retry >>"${LOG}" 2>&1 || log "WARNING: Bose's update retry not checked; Bose may install SoundTap again once back"
}
netwatch() {
	local n route
	(
		n=0
		while [ "${n}" -lt 180 ]; do
			route=$(ip -4 route show default 2>/dev/null | head -n 1)  # no route yet: retry
			[ -z "${route}" ] || { bootmark "network up after ${n}s: ${route}"; exit 0; }
			sleep 5
			n=$((n + 5))
		done
		if [ -e /run/soundtap/setup-ap ]; then
			bootmark "no default route after ${n}s (setup AP)"
			exit 0
		fi
		bootmark "no default route after ${n}s; state in ${NETFAIL_LOG}"
		# The file, not $LOG: with syslogd that is the FIFO, which never ends and whose
		# lines a second reader would take away from the logger.
		{ date; ip addr; ip route; cat /proc/net/wireless; tail -n 150 "${LOG_FILE}"; } >"${NETFAIL_LOG}" 2>&1
	) &
}
