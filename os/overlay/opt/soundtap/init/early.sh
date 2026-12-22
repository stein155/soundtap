#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

# The first steps of the boot: the reboot mode, the reset cause, the RAM
# filesystems, the kernel parameters, logging and which root the kernel booted.
# Sourced by /etc/init.d/soundtap, whose globals (log, LOG and the path variables) it uses;
# it only defines, and main there runs the steps in order.

# The reboot mode, written once, as soon as /proc and /sys are there: warm, a plain PRM warm
# software reset, as Bose's own kernel always reboots (docs/hardware/stock-mpu-clock.md).
# A warm reset keeps RTC SCRATCH2, where U-Boot counts unconfirmed boots (ADR 0010); after the
# confirm soundtapd has cleared it, so U-Boot counts from 1 again. Before this line the kernel's
# own default applies, cold.
set_reboot_mode() {
	echo warm >"${SYS_DIR}/kernel/reboot/mode" 2>/dev/null || true  # a kernel without reboot mode
}

# What reset the SoC before this boot: the AM335x's PRM_RSTST (0x44E00F08; bit 0 cold,
# 1 warm software, 4 WDT1, 5 external warm, 9 ICEPick). Its bits stay set through warm
# resets until software writes 1 to them, and nothing in our SPL, U-Boot or kernel writes
# the register (ADR 0052). Kept for /api/health (boot.resetCause) and this
# boot's log, then cleared, so the next boot reads only what happened after this point: a
# start that hung in SPL, U-Boot or early Linux and that WDT1 reset shows as wdt1 beside the
# reset that began it.
record_reset_cause() {
	local rstst
	rstst=$(devmem 0x44e00f08 32 2>/dev/null) || return 0  # a build without devmem keeps nothing
	case "${rstst}" in
	0x*[!0-9A-Fa-f]*|0x) return 0 ;;
	0x*) ;;
	*) return 0 ;;
	esac
	log "reset status: PRM_RSTST ${rstst}"
	printf '%s\n' "${rstst}" >"${RUN_DIR}/reset-status" || log "WARNING: reset status not kept for /api/health"
	[ $((rstst)) -eq 0 ] || devmem 0x44e00f08 32 "${rstst}" >/dev/null 2>&1 \
		|| log "WARNING: reset status not cleared; the next boot reads this one's too"
}

# Mount a capped tmpfs. When that fails over a tmpfs already there (the kernel's own mount),
# remount it with the options so the cap still holds; otherwise boot goes on with the path on
# the root filesystem, as before. Each fallback that leaves the cap off is logged. Never
# fails: a speaker must boot either way.
mount_tmpfs() {
	local mountpoint options found target fstype
	mountpoint=$1
	options=$2
	mount -t tmpfs -o "${options}" tmpfs "${mountpoint}" && return 0
	# Read fields, rather than matching a device or options field containing the path.
	found=
	while read -r _ target fstype _; do
		if [ "${target}" = "${mountpoint}" ]; then
			found=1
			break
		fi
	done <"${PROC_DIR}/mounts" || true
	if [ -z "${found}" ]; then
		log "WARNING: ${mountpoint} tmpfs mount failed and nothing is mounted there; using the root filesystem" || true
	elif [ "${fstype}" != tmpfs ]; then
		log "WARNING: ${mountpoint} has unexpected filesystem ${fstype}" || true
	elif ! mount -o "remount,${options}" "${mountpoint}"; then
		log "WARNING: ${mountpoint} stays the tmpfs already there, without ${options}" || true
	fi
	return 0
}

mount_tmp() {
	mount_tmpfs "${TMP_DIR}" mode=1777,size=32m
}

# --- filesystems + busybox applets --------------------------------------------
# Mount /dev before using /dev/null: the static UBIFS cannot contain device nodes.
mount_filesystems() {
	/bin/busybox mount -t proc proc /proc
	/bin/busybox mount -t sysfs sys /sys
	/bin/busybox mount -t devtmpfs dev /dev || /bin/busybox mdev -s
	# What the last boot left in ramoops: its kernel log, and a panic or oops record.
	/bin/busybox mount -t pstore pstore /sys/fs/pstore 2>/dev/null || true
	# The hardware watchdog (omap_wdt.early_enable) is never disarmed: the kernel feeds it
	# until soundtapd opens /dev/watchdog (for at most 180 s, CONFIG_WATCHDOG_OPEN_TIMEOUT),
	# and then soundtapd feeds it while healthy (ADR 0052).
	# Nothing here may open it -- closing it with 'V' would stop it for good.
	set_reboot_mode
	mkdir -p /dev/pts /dev/shm
	mount -t devpts -o mode=0620,gid=5 devpts /dev/pts 2>/dev/null || true  # already mounted by the kernel
	mount_tmpfs /dev/shm mode=1777,size=2m
	# / stays read-only, as the bootargs mount it: A/B and the content digests vouch
	# for the slot, and wear on its UBI volume is wear on the boot path. What boot writes
	# lives under /run, behind links the image carries.
	# /tmp is capped on purpose: this board has 128 MiB total and /run, /dev/shm and
	# the mainline overlay upper all come out of the same pool. The only writers are
	# soundtap.log (256 KiB plus one rotated copy, see below), wpa_supplicant.conf, hostapd.conf,
	# udhcpd.conf and dnsd.conf -- and librespot, which with --disable-audio-cache streams the playing and
	# the preloaded track through temp files here, 8-10 MB each at 320 kbit/s, so 8 MiB is too
	# small. tmpfs only takes the RAM it holds; the cap stays a backstop against a runaway writer.
	mount_tmp
	mount_tmpfs /run mode=0755,size=4m
	mkdir -p /mnt/nv /run/soundtap
	set_kernel_params
}

# Stock's kernel parameters: reboot 5 s after a panic (the command line's panic=10
# covers the boot before this), and an OOM is a panic rather than a half-dead speaker; the
# A/B boot count still rolls a build back that keeps doing it. A larger free-memory reserve
# and early dentry/inode reclaim keep the 128 MB box clear of allocation stalls.
# The fs/protected_* keys stop root from following a link, or writing into a file or FIFO,
# that another user planted in /tmp or a sticky directory soundtapd may write (/run,
# /run/soundtap, /mnt/nv; grant_soundtapd): a decoder or a soundtapd exploit could otherwise
# redirect a write of root's.
# IPv6 (ADR 0134): connections out use a temporary address, so a radio station or an update
# server does not see the stable one, which carries the interface's MAC. Set on every
# interface that is already there (the built-in Wi-Fi) and on the default for later ones.
# The ICMPv6 echo keys leave echo requests to a multicast or anycast address unanswered
# (CVE-2010-4563): the answer would tell a host on the LAN whether an interface listens
# promiscuously. Unicast pings are still answered, and neighbour discovery and multicast
# DNS are not echo replies, so they go on.
set_kernel_params() {
	local kv f
	for kv in kernel/panic=5 vm/panic_on_oom=2 vm/min_free_kbytes=2000 vm/vfs_cache_pressure=500 \
		fs/protected_symlinks=1 fs/protected_hardlinks=1 fs/protected_regular=2 fs/protected_fifos=2 \
		net/ipv6/icmp/echo_ignore_multicast=1 net/ipv6/icmp/echo_ignore_anycast=1; do
		echo "${kv#*=}" >"${PROC_DIR}/sys/${kv%%=*}" 2>/dev/null || true  # key absent on older kernels
	done
	for f in "${PROC_DIR}"/sys/net/ipv6/conf/*/use_tempaddr; do
		[ -e "${f}" ] || continue  # no IPv6: a stock kernel
		echo 2 >"${f}" 2>/dev/null || true  # an interface that went away meanwhile
	done
}

# --- logging (ADR 0066) ----------------------------------------------------------------
# syslogd owns /tmp/soundtap.log and rotates it by rename at 256 KiB, keeping one old copy:
# bounded RAM, and no line lost to a truncate. Everyone else writes to $LOG, a FIFO one
# logger drains into syslogd.
# This shell and every background job it starts keep the FIFO open read-write (fd 9), so a
# writer never blocks on open and never takes SIGPIPE while the drain restarts. Without
# syslogd (an older busybox) the file is written directly.
start_logging() {
	LOG_FILE=/tmp/soundtap.log
	LOG_FIFO=/run/soundtap/log.fifo
	if syslogd -O "${LOG_FILE}" -s 256 -b 1 -S 2>/dev/null && rm -f "${LOG_FIFO}" && mkfifo "${LOG_FIFO}"; then  # no syslogd: the else branch logs to the file
		exec 9<>"${LOG_FIFO}"
		LOG=${LOG_FIFO}
		(
			trap 'exit 0' HUP INT TERM
			while true; do logger -t soundtap <"${LOG}" || sleep 1; done
		) &
	fi
}
detect_kernel() {
	local audio_bins src
	NANDROOT=0
	SOUNDTAPD_BIN=/opt/soundtap/soundtapd
	grep -qw 'soundtap\.nandroot=1' "${PROC_DIR}/cmdline" 2>/dev/null && NANDROOT=1  # always readable; quiet anyway
	# Keep the realtime path off xz-compressed USB: cold page faults there underrun the DAC
	# whenever a receiver or decoder starts. From NAND they do not, and RAM copies would pin
	# 20 MB more and push the kernel into direct reclaim, so on NAND only soundtapd is
	# copied. tmpfs only takes what is used, so the 48m limit costs no RAM.
	audio_bins="/usr/bin/librespot /usr/bin/ffmpeg /usr/bin/mpg123 /usr/bin/aplay /usr/bin/shairport-sync /usr/bin/snapserver /usr/bin/snapclient"
	[ "${NANDROOT}" = 0 ] || audio_bins=
	mkdir -p /run/audio-bin
	if mount -t tmpfs -o mode=0755,size=48m tmpfs /run/audio-bin 2>/dev/null; then  # no room: the else branch runs from flash
		for src in ${audio_bins}; do
			[ ! -x "${src}" ] || cp "${src}" /run/audio-bin/
		done
		PATH=/run/audio-bin:${PATH}
		export PATH
		# soundtapd's own copy sits apart, off root's PATH.
		mkdir -p "${APP_DIR}" && cp /opt/soundtap/soundtapd "${APP_DIR}/" && SOUNDTAPD_BIN=${APP_DIR}/soundtapd
	fi
}
