#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

# The network: the host name, the wired port, the Wi-Fi driver, the module lock
# and the hand-over of Wi-Fi to soundtapd.
# Sourced by /etc/init.d/soundtap, whose globals (log, LOG and the path variables) it uses;
# it only defines, and main there runs the steps in order.

# identity_mac, not wlan0: the ST20 behind stock's BCO has no wlan0. Set before the network
# comes up, because udhcpc hands it to the router.
# The room name wins, as stock gives the router its friendly name: soundtapd keeps
# it, already a DNS label, in /mnt/nv/soundtap/hostname.
set_hostname() {
	local mac room_host
	mac=${identity_mac}
	room_host=
	! nv_file "${NV_DIR}/soundtap/hostname" || room_host=$(head -c 64 "${NV_DIR}/soundtap/hostname" 2>/dev/null | head -n 1) || room_host=  # unreadable: the default name
	case ${room_host} in
	'' | *[!a-z0-9-]* | -*) room_host= ;;
	*) ;;
	esac
	if [ -n "${room_host}" ] && hostname "${room_host}" 2>/dev/null; then  # name rejected: the MAC name below
		:
	else
		[ -n "${mac}" ] && hostname "soundtap-${mac#??????}" 2>/dev/null || hostname "soundtap-${MODEL}" 2>/dev/null || true  # name rejected: try the model name
	fi
}

start_wired() {
	local m was idx now
	# --- network: loopback, wired, then WiFi (wl18xx) -----------------------------
	ifconfig lo 127.0.0.1 up 2>/dev/null
	# The CPSW switch is a module, and only the ST300, Series III (spotty3, mojo3) and SA-5 (burns)
	# trees enable it: stock wires the same rear port on all of them. TV audio starts about 30 s after a cold boot
	# with or without it (measured on the ST300).
	CPSW_PORT=0
	[ "${MODEL}" = st300 ] && CPSW_PORT=1
	grep -qwE 'variant=(spotty3|mojo3|burns|lisa2)' /proc/cmdline 2>/dev/null && CPSW_PORT=1  # always readable; quiet anyway
	if [ "${CPSW_PORT}" = 1 ]; then
		for m in phy-gmii-sel davinci_mdio ti_cpsw_new; do
			{ modprobe "${m}" 2>>"${LOG}" && log "loaded ${m}"; } || log "WARNING: ${m} did not load, no wired port"
		done
	fi
	if { [ "${MODEL}" = st20 ] && [ "${BCO_OWN}" = 1 ]; } || [ "${CPSW_PORT}" = 1 ]; then
		# The own BCO: wlan0 like on the ST10 (soundtapd's Wi-Fi manager); eth0 is the BCO's wired port.
		# The ST300 and the Series III: eth0 is the AM335x CPSW's rear port, on the same watcher.
		# DHCP in the background so a speaker without a cable goes on with Wi-Fi. Two things make
		# a running udhcpc wrong (measured), so it is restarted on either:
		# - a BCO reset or flash replaces the netdev: the new eth0 is down, and a udhcpc BOUND on
		#   the old one would not ask again for 12 hours;
		# - the cable comes out (carrier 0, the BCO's PHY): the address and its default route
		#   would stay and take traffic away from Wi-Fi. They go until the cable is back.
		(
			was=
			while :; do
				idx=$(cat /sys/class/net/eth0/ifindex 2>/dev/null)  # gone while the BCO resets
				if [ -n "${idx}" ]; then  # no eth0 (BCO resetting): wait for it
					# a new eth0, or one taken down: carrier is unreadable until it is up again
					cat /sys/class/net/eth0/carrier >/dev/null 2>&1 || ifconfig eth0 up 2>>"${LOG}"
					now=${idx}:$(cat /sys/class/net/eth0/carrier 2>/dev/null)  # empty while still down
					if [ "${now}" != "${was}" ]; then
						was=${now}
						[ -r /run/soundtap-udhcpc-eth0.pid ] && kill "$(cat /run/soundtap-udhcpc-eth0.pid || true)" 2>/dev/null  # may have exited
						ip addr flush dev eth0 2>>"${LOG}"
						if [ "${now#*:}" = 1 ]; then
							udhcpc -i eth0 -p /run/soundtap-udhcpc-eth0.pid -b -O ntpsrv -x "hostname:$(hostname || true)" >>"${LOG}" 2>&1
							log "dhcp eth0 (wired port, ifindex ${idx})"
						else
							log "eth0 has no link (no cable): Wi-Fi only"
						fi
					fi
				fi
				sleep 3
			done
		) &
	elif [ "${MODEL}" = st20 ]; then
		st20_eth0
		mark_network_ready
		# eth0 is the BCO's USB CDC-ECM function, so every BCO power cycle (its own reset, a
		# BCO flash) replaces the netdev, and the new one has no address: the main CPU drops
		# off the LAN for good. Put the address back. Bootloader level 2 is a
		# different USB device (5432:1235) and is left to the flasher.
		(
			while sleep 5; do
				[ -d /sys/class/net/eth0 ] || continue
				[ "$(cat /sys/class/net/eth0/device/../idProduct 2>/dev/null || true)" = 1235 ] && continue  # eth0 may vanish during a BCO reset
				ip -4 addr show dev eth0 2>/dev/null | grep -q 'inet ' && continue  # eth0 may vanish during a BCO reset
				log "st20 eth0 came back without an address (BCO reset)"
				st20_eth0
			done
		) &
	elif ifconfig eth0 up 2>/dev/null && udhcpc -i eth0 -b -O ntpsrv -x "hostname:$(hostname || true)" 2>>"${LOG}"; then  # no eth0: the else branch handles it
		log "dhcp eth0"
		for _ in $(seq 1 20); do
			if ip addr show dev eth0 2>/dev/null | grep -q 'inet '; then  # no eth0: no address
				mark_network_ready
				break
			fi
			sleep 1
		done
	fi
}

load_wifi_driver() {
	local wilink f m
	# --- WiLink8 Wi-Fi driver (ADR 0047) -------------------------------------------
	# wlcore, wlcore_sdio and wl18xx are modules so the driver probes once / is mounted: it reads
	# wl18xx-conf.bin once, at probe, and built in it found none and ran TI's defaults. First
	# soundtap-root links the board configuration of this speaker's region (the region is a
	# decision, made in Go: ADR 0115) under a directory only root writes, the firmware loader is
	# pointed there, then the driver loads. Only where the WiLink's SDIO function is (TI
	# 0x0097:0x4076: ST10, WLA, ST300); the ST20's radio is its BCO. Before lock_modules.
	wilink=0
	for f in "${SYS_DIR}"/bus/sdio/devices/*; do
		[ "$(cat "${f}/vendor" 2>/dev/null || true)" = 0x0097 ] && [ "$(cat "${f}/device" 2>/dev/null || true)" = 0x4076 ] && wilink=1  # not an SDIO function: skipped
	done
	[ "${wilink}" = 1 ] || return 0
	"${ROOT_HELPER}" wifi-board >>"${LOG}" 2>&1 || log "WARNING: no region board configuration linked; the image's DF one loads"
	echo "${ROOT_RUN_DIR}/firmware" >"${SYS_DIR}/module/firmware_class/parameters/path" 2>>"${LOG}" || log "WARNING: firmware loader path not set; the image's DF board configuration loads"
	for m in wl18xx wlcore_sdio; do
		{ modprobe "${m}" 2>>"${LOG}" && log "loaded ${m}"; } || log "ERROR: ${m} did not load, no Wi-Fi"
	done
	bootmark "WiLink driver loaded"
}

lock_modules() {
	# --- kernel modules: none after this point (ADR 0048) --------------------------
	# The kernel checks no module signature: its build would make a new key every time, and
	# no two builds would be the same (ADR 0011). What keeps a module from outside the image
	# out is that loading ends here, once start_wired has the ST300's CPSW modules in and
	# load_wifi_driver the WiLink driver; every modprobe of a mainline boot belongs before this step. One way, until the next boot.
	if echo 1 >"${PROC_DIR}/sys/kernel/modules_disabled" 2>>"${LOG}"; then
		log "module loading closed"
	else
		log "WARNING: module loading stays open"
	fi
}
# Wi-Fi is soundtapd's (internal/wifi): it joins the saved network or opens the setup AP once
# it runs, and keeps the setup AP's marker here. Always named: a speaker whose join fails
# opens its setup AP long after soundtapd started.
start_wifi() {
	SOUNDTAP_SETUP_AP_MARKER=${RUN_DIR}/setup-ap
	export SOUNDTAP_SETUP_AP_MARKER
	if [ "${SOUNDTAP_WIFI_MODE}" = "scm" ]; then
		log "wifi: soundtapd brings it up"
	else
		log "wifi skipped (st20 BCO owns WiFi)"
	fi
	netwatch
}
