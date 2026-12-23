#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

# The ST20's USB link to its BCO and the static eth0 on it.
# Sourced by /etc/init.d/soundtap, whose globals (log, LOG and the path variables) it uses;
# it only defines, and main there runs the steps in order.

# The ST20's eth0 is the link to the BCO, and it is static: DHCP on it was measured to
# make the main CPU unreachable. Which address is the BCO's business, so stock's own
# address is the right one -- stock runs the SCM on the BCO's LAN lease (the home
# network's address, prefix and gateway, shared with the BCO), and the proven RAM boot used
# exactly that. /mnt/nv/soundtap/st20-eth0 carries it across ("ADDR/PREFIX GATEWAY DNS",
# copied from stock before the switch). Without it, the BCO's internal link.
# The BCO's USB link (eth0). When the BCO is still in its boot loader while this host's
# musb probes, the host gives up on the port ("device not accepting address", -71) and no
# new connect event follows: the BCO cannot drop its D+ pull-up.
# One rebind of the host controller enumerates it again.
# Bounded: at most 20 s + 15 s, and only when eth0 is missing.
st20_bco_link() {
	local n
	n=0
	while [ ! -e "${SYS_DIR}/class/net/eth0" ] && [ "${n}" -lt 20 ]; do sleep 1; n=$((n + 1)); done
	if [ ! -e "${SYS_DIR}/class/net/eth0" ]; then
		log "st20: no BCO link after ${n}s, rebinding musb-hdrc.1"
		echo musb-hdrc.1 >"${SYS_DIR}/bus/platform/drivers/musb-hdrc/unbind" 2>>"${LOG}" || true
		echo musb-hdrc.1 >"${SYS_DIR}/bus/platform/drivers/musb-hdrc/bind" 2>>"${LOG}" || true
		n=0
		while [ ! -e "${SYS_DIR}/class/net/eth0" ] && [ "${n}" -lt 15 ]; do sleep 1; n=$((n + 1)); done
		[ -e "${SYS_DIR}/class/net/eth0" ] || log "ERROR: st20 BCO link still missing"
	fi
	# The own BCO app (ADR 0031) shows up as soundtap_bco's bcolink0 with wlan0 and eth0 on top;
	# stock's app is a plain USB Ethernet gadget, eth0 alone.
	if [ -e "${SYS_DIR}/class/net/bcolink0" ]; then
		BCO_OWN=1
		log "st20: own BCO link, wlan0 and eth0 are the BCO's ports"
	fi
}

# Retry only while the static address is still present; boot must not wait on nft.
st20_lan_allow() {
	local st20_retry_addr st20_delay st20_attempts
	st20_retry_addr=$1
	st20_delay=1
	st20_attempts=0
	while ! "${OPT_DIR}/lan-allow.sh" add eth0 "${st20_retry_addr}"; do
		st20_attempts=$((st20_attempts + 1))
		if [ "${st20_attempts}" -ge 8 ]; then
			log "WARNING: st20 eth0 LAN filter failed after ${st20_attempts} attempts"
			return 1
		fi
		sleep "${st20_delay}"
		[ -e "${SYS_DIR}/class/net/eth0" ] || return
		# The interface can disappear between the existence check and ip.
		ip -o -4 addr show dev eth0 2>/dev/null | awk '{print $4}' | grep -Fxq "${st20_retry_addr}" || return
		[ "${st20_delay}" -ge 60 ] || st20_delay=$((st20_delay * 2))
		[ "${st20_delay}" -le 60 ] || st20_delay=60
	done
}

st20_eth0() {
	local st20_addr st20_gw st20_dns f a= g= d=
	st20_addr=192.168.1.101/24 st20_gw=192.168.1.100 st20_dns=192.168.1.100
	for f in "${NV_DIR}/soundtap/st20-eth0" "${RUN_DIR}/st20-eth0"; do
		nv_file "${f}" || continue
		read -r a g d <"${f}" || true
		case "${a}" in */*) st20_addr=${a} st20_gw=${g} st20_dns=${d:-${g}}; break ;; *) ;; esac
	done
	ifconfig eth0 up 2>>"${LOG}" || true
	ip addr add "${st20_addr}" dev eth0 2>>"${LOG}" || true
	st20_lan_allow "${st20_addr}" &
	ip route replace default via "${st20_gw}" dev eth0 2>>"${LOG}" || true
	printf 'nameserver %s\n' "${st20_dns}" >"${ETC_DIR}/resolv.conf"
	log "st20 eth0: ${st20_addr} via ${st20_gw} dns ${st20_dns}"
}
