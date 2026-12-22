#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

# soundtapd's supervisor loop and the ST300's LPM heartbeat watch.
# Sourced by /etc/init.d/soundtap, whose globals (log, LOG and the path variables) it uses;
# it only defines, and main there runs the steps in order.

# Keeps soundtapd running. A failure is an exit within 120 s of starting or a liveness
# kill however long the process lived (a kill comes 210 s after the start at the earliest,
# past that window); 10 minutes of answers in a row clear the count. From 60 s after the
# start GET /api/info every 30 s is the liveness check: five misses in a row (10 s timeout each, so minutes, not one slow NAND write)
# and the process is killed. It never gives up, but a restart waits 2 s, doubling to
# 30 s while runs stay short, so a crash loop does not burn the CPU; a run over 60 s starts
# again at 2 s.
# On the ST300 the soundbar processor gives the module up for good after ~60 s without
# health answers (orange lamps until the bar is reset), far within the liveness check
# below. soundtapd's link to it counts up in ${LPM_ALIVE} every 5 s while it can still
# answer (a reader that heard the processor still runs, no tty write hangs, its silence
# check turns); once it has, a count that stays the same for 20 s (four looks 5 s apart)
# means a hung soundtapd, and it is killed so the loop starts it again in time. A
# soundtapd that never writes the file (another model, or an older app) is not watched.
LPM_ALIVE=${RUN_DIR}/lpm.alive
lpm_alive_watch() {
	local last now same
	last=""
	same=0
	while sleep 5 && kill -0 "$1" 2>/dev/null; do  # soundtapd gone: the watch ends
		now=$(cat "${LPM_ALIVE}" 2>/dev/null) || continue  # not written yet: not watched
		if [ "${now}" != "${last}" ]; then
			last=${now}
			same=0
			continue
		fi
		same=$((same + 1))
		if [ "${same}" -ge 4 ]; then
			log "soundtapd: lpm heartbeat stuck at ${now}, killing $1"
			: >"${ROOT_RUN_DIR}/soundtapd.hung"
			kill -9 "$1" 2>/dev/null  # may already have exited
			return 0
		fi
	done
}
soundtapd_loop() {
	local fails delay t0 pid miss ok rc ran
	fails=0
	delay=2
	while true; do
		t0=$(cut -d. -f1 /proc/uptime)
		rm -f "${WATCHDOG_DISARM}" "${LPM_ALIVE}"
		# shellcheck disable=SC2086 # SOUNDTAPD_EXEC is a command and its word, or nothing
		# shellcheck disable=SC2250 # os/support/rootfs_check.py or its test matches this text as written
		${SOUNDTAPD_EXEC:-} "$SOUNDTAPD_BIN" -home /mnt/nv/soundtap "$@" >>"$LOG" 2>&1 &
		pid=$!
		[ "${MODEL:-}" != st300 ] || lpm_alive_watch "${pid}" &
		(
			sleep 60
			miss=0
			ok=0
			while kill -0 "${pid}" 2>/dev/null; do  # soundtapd gone: the loop ends
				if wget -q -T 10 -O /dev/null http://127.0.0.1/api/info 2>/dev/null; then  # refused or no answer counts as a miss
					miss=0
					ok=$((ok + 1))
					[ "${ok}" -ne 20 ] || : >"${ROOT_RUN_DIR}/soundtapd.healthy"
				else
					ok=0
					miss=$((miss + 1))
					if [ "${miss}" -ge 5 ]; then
						log "soundtapd: no answer on /api/info 5 times, killing ${pid}"
						: >"${ROOT_RUN_DIR}/soundtapd.hung"
						kill "${pid}" 2>/dev/null  # may already have exited
						sleep 10
						kill -9 "${pid}" 2>/dev/null  # may already have exited
						exit 0
					fi
				fi
				sleep 30
			done
		) &
		wait "${pid}"
		rc=$?
		ran=$(($(cut -d. -f1 /proc/uptime) - t0))
		[ "${ran}" -le 60 ] || delay=2
		log "soundtapd exited (${rc}), restarting in ${delay}s"
		[ ! -e "${ROOT_RUN_DIR}/soundtapd.healthy" ] || fails=0
		if [ -e "${ROOT_RUN_DIR}/soundtapd.hung" ] || [ "${ran}" -lt 120 ]; then
			fails=$((fails + 1))
		fi
		rm -f "${ROOT_RUN_DIR}/soundtapd.healthy" "${ROOT_RUN_DIR}/soundtapd.hung"
		# A soundtapd that keeps dying never reaches its boot confirm, but as long as it binds
		# its listener first the boot watchdog is disarmed and no reboot comes, so U-Boot
		# never counts this slot out. Stock reboots when its main applications die too.
		# shellcheck disable=SC2250 # os/support/rootfs_check.py or its test matches this text as written
		if [ "$fails" -ge 5 ] && [ -n "$CRASH_REBOOT" ]; then
			case "$(devmem 0x44e3e068 2>/dev/null || echo 0)" in  # 0 once confirmed
			0x????01B0|0x????01b0)
				log "soundtapd: 5 failures on an unconfirmed boot, rebooting so U-Boot counts it"
				bootmark "soundtapd crash loop: rebooting towards rollback"
				sync
				reboot -f
				;;
			*) ;;
			esac
		fi
		sleep "${delay}"
		delay=$((delay * 2))
		[ "${delay}" -le 30 ] || delay=30
	done
}
