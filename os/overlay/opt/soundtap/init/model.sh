#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

# Which speaker this is: its model, its codec script, its identity and its
# Wi-Fi mode.
# Sourced by /etc/init.d/soundtap, whose globals (log, LOG and the path variables) it uses;
# it only defines, and main there runs the steps in order.

# Hardware identity wins over writable persistent settings. Stock lisa and mainline
# spotty are ST20, and so is mojo (the SoundTouch 30 Series I, the same board); rhino is
# ST10, and so are spotty3 and mojo3 (the ST20 and ST30 Series III, the ST10's module);
# binky is the Wireless Link Adapter, ginger is the SoundTouch 300 and bardeen the
# Lifestyle 600/650's module, which is the ST300's.
detect_model() {
	local field value value_model
	PROC_MODEL=""
	CMD_MODEL=""
	CMD_VARIANT=""
	IDENTITY_INVALID=0
	if [ -r "${PROC_DIR}/variant" ]; then
		read -r PROC_VARIANT <"${PROC_DIR}/variant" || PROC_VARIANT=""
		case "${PROC_VARIANT}" in
			spotty|lisa|mojo|taigan) PROC_MODEL=st20 ;;
			rhino|spotty3|mojo3|burns|lisa2) PROC_MODEL=st10 ;;
			binky) PROC_MODEL=wla ;;
			ginger|bardeen) PROC_MODEL=st300 ;;
			"") ;;
			*) IDENTITY_INVALID=1 ;;
		esac
	fi
	# shellcheck disable=SC2013 # the kernel command line is one line of words
	for field in $(cat "${PROC_DIR}/cmdline" 2>/dev/null); do  # always readable; quiet anyway
		case "${field}" in
			variant=*)
				value=${field#variant=}
				case "${value}" in spotty|lisa|mojo|taigan) value_model=st20;; rhino|spotty3|mojo3|burns|lisa2) value_model=st10;; binky) value_model=wla;; ginger|bardeen) value_model=st300;; *) IDENTITY_INVALID=1; continue;; esac
				if [ -n "${CMD_MODEL}" ] && [ "${CMD_MODEL}" != "${value_model}" ]; then IDENTITY_INVALID=1; fi
				CMD_MODEL=${value_model}
				CMD_VARIANT=${value}
				;;
			*) ;;
		esac
	done
	if [ "${IDENTITY_INVALID}" = 1 ] \
		|| { [ -n "${PROC_MODEL}" ] && [ -n "${CMD_MODEL}" ] && [ "${PROC_MODEL}" != "${CMD_MODEL}" ]; }; then
		MODEL=unknown
		log "ERROR: conflicting immutable hardware identity: proc=${PROC_MODEL} cmdline=${CMD_MODEL}"
	elif [ -n "${PROC_MODEL}${CMD_MODEL}" ]; then
		DETECTED_MODEL=${PROC_MODEL:-${CMD_MODEL}}
		if nv_file "${NV_DIR}/model" && [ "$(cat "${NV_DIR}/model" 2>/dev/null || true)" != "${DETECTED_MODEL}" ]; then  # unreadable reads as a conflict, logged below
			log "WARNING: ignored persisted model conflicting with hardware: $(cat "${NV_DIR}/model" 2>/dev/null || true)"  # same file as the line above
		fi
		MODEL=${DETECTED_MODEL}
	else
		MODEL=unknown
		log "ERROR: immutable hardware identity unavailable"
	fi
	export MODEL
	# The SM2 boards with no codec: the Wireless Link's line output and the ST300's S/PDIF
	# into its soundbar both come up as card 0 from a built-in driver and share one path.
	NOCODEC=0
	case "${MODEL}" in wla|st300) NOCODEC=1 ;; *) ;; esac
	# The SoundTouch adapter on the SM2 sends I2S to a converter: stock disables its AIC3256.
	[ "${CMD_VARIANT:-${PROC_VARIANT:-}}" = lisa2 ] && NOCODEC=1
	if [ "${MODEL}" = unknown ]; then
		log "ERROR: refusing hardware and network bring-up without one trusted model"
		exit 1
	fi
	# The codec scripts are Bose's (miniDSP program and speaker tuning), so the image carries
	# none (ADR 0012). The first boot after an install copies this speaker's own script out of
	# the slot it was installed from: stock's rootfs after the STU, the previous SoundTap image
	# after an update. Both hold it in /lib/firmware. From then on it lives in persistent
	# storage, which updates and factory resets leave alone.
	CODEC_DIR=/mnt/nv/soundtap/codec
}
codec_script_from_other_slot() {
	local name running other mnt in_other
	name=$1
	# The directory is soundtapd's: a link or a FIFO in place of the script is copied over.
	nv_dir "${CODEC_DIR}" 2>>"${LOG}" || true  # mkdir -p below says it again
	# shellcheck disable=SC2115 # CODEC_DIR is set above and name is a fixed script name; ${x:?} would end init
	nv_file "${CODEC_DIR}/${name}" || rm -rf "${CODEC_DIR}/${name}" 2>/dev/null || true  # read-only flash: not taken below
	nv_file "${CODEC_DIR}/${name}" && [ -s "${CODEC_DIR}/${name}" ] && return 0
	running=$(sed -n 's/.*ubi\.mtd=\([89]\),.*/\1/p' /proc/cmdline)
	[ -n "${running}" ] || { log "ERROR: codec script ${name}: running slot unknown"; return 1; }
	other=$((17 - running))
	mnt=/run/soundtap/other-slot
	in_other=
	mkdir -p "${mnt}" "${CODEC_DIR}"
	# -O 2048: ubiformat -s 2048 put the VID headers there; without it the attach fails.
	if ubiattach -m "${other}" -d 7 -O 2048 >>"${LOG}" 2>&1; then
		if mount -t ubifs -o ro ubi7:rootfs "${mnt}" >>"${LOG}" 2>&1; then
			[ -s "${mnt}/lib/firmware/${name}" ] && in_other=1
			rm -f "${CODEC_DIR}/${name}.tmp"  # the directory is soundtapd's: no link followed
			cp "${mnt}/lib/firmware/${name}" "${CODEC_DIR}/${name}.tmp" 2>>"${LOG}" \
				&& grep -q '^w ' "${CODEC_DIR}/${name}.tmp" && sync \
				&& mv "${CODEC_DIR}/${name}.tmp" "${CODEC_DIR}/${name}"
			umount "${mnt}"
		fi
		ubidetach -d 7 >>"${LOG}" 2>&1
	fi
	rm -f "${CODEC_DIR}/${name}.tmp"
	# The other slot holds the only lasting copy when it did not reach persistent storage:
	# soundtapd then refuses an update that would overwrite that slot and lose the script.
	if [ -n "${in_other}" ] && { [ ! -e /run/soundtap/persistent-storage ] || [ ! -s "${CODEC_DIR}/${name}" ]; }; then
		echo "mtd${other}" >/run/soundtap/codec-only-in-other-slot
		log "ERROR: codec script ${name} is only in mtd${other}; updates are refused until it is kept"
	fi
	if [ -s "${CODEC_DIR}/${name}" ]; then
		log "codec script ${name} copied from mtd${other}"
		return 0
	fi
	log "ERROR: no codec script ${name} in ${CODEC_DIR} or mtd${other}; audio stays muted"
	return 1
}
# The SoundTouch 30 Series I and the Portable run the ST20's board with their own codec scripts.
copy_codec_script() {
	ST20_CODEC=spotty_scm_normal.cfg
	grep -qw 'variant=mojo' /proc/cmdline 2>/dev/null && ST20_CODEC=mojo_scm_normal.cfg  # always readable; quiet anyway
	grep -qw 'variant=taigan' /proc/cmdline 2>/dev/null && ST20_CODEC=taigan_scm_normal.cfg  # always readable; quiet anyway
	grep -qw 'variant=lisa' /proc/cmdline 2>/dev/null && ST20_CODEC=lisa_scm_normal.cfg  # always readable; quiet anyway
	# The ST20 and ST30 Series III and the SA-5 run the ST10's board with theirs.
	ST10_CODEC=rhino_sm2_normal.cfg
	grep -qw 'variant=spotty3' /proc/cmdline 2>/dev/null && ST10_CODEC=spotty_sm2_normal.cfg  # always readable; quiet anyway
	grep -qw 'variant=mojo3' /proc/cmdline 2>/dev/null && ST10_CODEC=mojo_sm2_normal.cfg  # always readable; quiet anyway
	grep -qw 'variant=burns' /proc/cmdline 2>/dev/null && ST10_CODEC=burns_sm2_normal.cfg  # always readable; quiet anyway
	case "${MODEL}" in
	st10) [ "${NOCODEC}" = 1 ] || codec_script_from_other_slot "${ST10_CODEC}" || true ;;
	st20) codec_script_from_other_slot "${ST20_CODEC}" || true ;;
	*) ;;
	esac
}
# Light the Wireless Link's status lamp as soon as we know which box this is. The LED
# loop in soundtapd owns it from the moment the daemon is up, but that is seconds away,
# and a stock speaker is lit from early in its boot -- a dark lamp for those seconds
# reads as a speaker that did not start. Full brightness, because this is the "on"
# state; soundtapd replaces it with the connecting blink within a second or two.
light_wla_lamp() {
	if [ "${MODEL}" = wla ] && [ -w /sys/class/leds/wla:white:wifi/brightness ]; then
		echo 100 >/sys/class/leds/wla:white:wifi/brightness 2>/dev/null || true  # LED absent on early WLA trees
	fi
}
# soc_mac prints the AM335x's factory MAC (mac_id0_hi/lo at 0x44E10634/0x44E10630) as 12
# hex digits, or nothing when it cannot be read or is blank.
soc_mac() {
	local hi lo
	hi=$(devmem 0x44E10634 32 2>/dev/null) || return 0  # no devmem: the wlan0/eth0 fallback below
	lo=$(devmem 0x44E10630 32 2>/dev/null) || return 0  # same
	[ -n "${hi}" ] && [ -n "${lo}" ] && [ $((hi | (lo & 0xffff))) -ne 0 ] || return 0
	printf '%02X%02X%02X%02X%02X%02X' $((hi & 255)) $((hi >> 8 & 255)) $((hi >> 16 & 255)) \
		$((hi >> 24 & 255)) $((lo & 255)) $((lo >> 8 & 255))
}
device_identity() {
	local identity_label
	BCO_OWN=0
	if [ "${MODEL:-st10}" = st20 ]; then
		st20_bco_link
	fi
	if [ "${MODEL:-st10}" = st20 ] && [ "${BCO_OWN}" = 0 ]; then
		# shellcheck disable=SC2002 # cat keeps a missing node quiet and the status 0
		identity_mac=$(cat /sys/class/net/eth0/address 2>/dev/null | tr -d ':')  # no eth0 on this model: fall back below
	else
		# Stock's deviceID on these models is the AM335x's own MAC (control module mac_id0),
		# not the Wi-Fi chip's, as read on an ST10 and a WLA.
		identity_mac=$(soc_mac)
		# shellcheck disable=SC2002 # cat keeps a missing node quiet and the status 0
		[ -n "${identity_mac}" ] || identity_mac=$(cat /sys/class/net/wlan0/address 2>/dev/null | tr -d ':')  # no devmem: fall back to wlan0
		# shellcheck disable=SC2002 # cat keeps a missing node quiet and the status 0
		[ -n "${identity_mac}" ] || identity_mac=$(cat /sys/class/net/eth0/address 2>/dev/null | tr -d ':')  # no wlan0 yet: fall back to eth0
	fi
	if [ -n "${identity_mac}" ]; then
		SOUNDTAP_DEVICE_ID=$(printf '%s' "${identity_mac}" | tr '[:lower:]' '[:upper:]')
		# The name of its setup network too, so what the app and the manual tell the owner to
		# join: the model on the label, not the one it runs as.
		case "${CMD_VARIANT:-${PROC_VARIANT:-}}" in
			spotty3) identity_label=ST20 ;;
			mojo|mojo3) identity_label=ST30 ;;
			*) identity_label=$(printf '%s' "${MODEL:-st10}" | tr '[:lower:]' '[:upper:]') ;;
		esac
		SOUNDTAP_DEFAULT_NAME="SoundTap ${identity_label} ${SOUNDTAP_DEVICE_ID#??????}"
		export SOUNDTAP_DEVICE_ID SOUNDTAP_DEFAULT_NAME
	fi
}
# The snapcast host id, from the same identity everything else uses: groups are lists of
# the device ids /api/devices reports (the factory serial where it can be read), so the
# audio layer answers to the same name.
#
# soundtapd owns the manufacturing-partition layout and is asked for it rather than the
# parser being written a second time in shell. It is not running yet at this point in the
# boot, which is fine: -print-identity reads NAND and exits. The MAC keeps its place as
# the fallback, for a board with no readable serial and for a binary that will not run.
snapclient_id() {
	local id
	id=$(timeout 15 /opt/soundtap/soundtapd -print-identity 2>/dev/null | head -n1 | tr -cd 'A-Za-z0-9-')  # older soundtapd lacks the flag: MAC below
	if [ -z "${id}" ]; then
		# shellcheck disable=SC2002 # cat keeps a missing node quiet and the status 0
		id=$(cat /sys/class/net/wlan0/address 2>/dev/null | tr -d ':')  # no wlan0 yet: fall back to eth0
		# shellcheck disable=SC2002 # cat keeps a missing node quiet and the status 0
		[ -n "${id}" ] || id=$(cat /sys/class/net/eth0/address 2>/dev/null | tr -d ':')  # no eth0 either: empty, handled below
		[ -n "${id}" ] || id=local
		log "identity unavailable; snapcast host id falls back to the MAC"
	fi
	printf 'soundtap-%s' "${id}"
}

select_wifi_mode() {
	if [ "${MODEL:-st10}" = "st20" ]; then
		# ttyS0 is the BCO's bootloader UART (stock ttyO5) on every ST20, regardless of
		# which app runs. soundtapd needs it to install or restore the BCO app,
		# and that recovery path matters MOST once the own app runs (BCO_OWN=1): a dead own app
		# is reached only through this UART (bootloader L1->L2 TFTP, flash.go).
		SOUNDTAP_BCO_TTY=/dev/ttyS0
		if [ "${BCO_OWN}" = 0 ]; then
			SOUNDTAP_WIFI_MODE=bco
			SOUNDTAP_AIRPLAY_MODE=bco-ap1
		else
			SOUNDTAP_WIFI_MODE=scm
			SOUNDTAP_AIRPLAY_MODE=scm-ap2
		fi
	else
		SOUNDTAP_WIFI_MODE=scm
		SOUNDTAP_AIRPLAY_MODE=scm-ap2
	fi
	export SOUNDTAP_WIFI_MODE SOUNDTAP_AIRPLAY_MODE SOUNDTAP_BCO_TTY
}
