#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

# Prove the boot-count rollback on a bench speaker (layer 3; ADR 0010).
#
#   rollback-check.sh <speaker-ip> [<file.stu>]     (<file.stu>.sig next to it; production)
#
# Makes the slot under test fail to confirm its boot and checks that U-Boot falls back to
# the other slot, that soundtapd there selects it, and that it stays selected on the next
# reboot. Past bootlimit (4) U-Boot runs altbootcmd. Every model on our boot chain counts
# boots. Bounded waits only; a reboot not back in 300 s fails. Where the speaker ends
# depends on the image: on the alpha route it ends on the other slot, so install the
# candidate twice first (tools/hil/install-candidate.sh) if both slots should hold it; on
# the production route it ends on the slot it started from, with the candidate rolled
# back in the other slot.
#
# How a boot of the slot under test is kept from confirming depends on the image:
#   - alpha (root SSH): soundtapd is frozen (SIGSTOP) before its one-minute confirm
#     (bootconfirm.go), so the kernel watchdog resets the board warm, as a hang would.
#   - production (no SSH, ADR 0119): a power cut raises the boot count only while the
#     slot is an install's unconfirmed selection (upgrade_available=1, ADR 0010). On a
#     confirmed slot a cold reset clears the count, so a power cut there never leads to a
#     rollback. So the script starts from a fresh install: it installs <file.stu> into the
#     other slot and reboots into it through the API (each waits for the key held on the
#     speaker), and that slot is the one under test. Then, after each boot of it answers
#     and before soundtapd confirms it a minute after it started, it asks for a power cut
#     and waits for Enter once the power is back, or runs SOUNDTAP_HIL_POWER_CYCLE for a
#     switched socket (tools/hil/lib.sh). Cut at once: a boot that confirms first
#     clears the count, which the script reports as a failure (boot n reads count n).
#     /api/reboot cannot make boots unconfirmed: firmware.go clears the pending boot count
#     on every reboot request. It is used only to enter the slot under test and for the
#     final check that the fallback stays selected.
# SOUNDTAP_HIL_SERIAL keeps the console (tools/hil/lib.sh).
set -eu
ip=$1 stu=${2:-}
here=$(dirname "$0")
. "${here}/lib.sh"
hil_init "${ip}"

# Alpha: the boot is read over SSH, as soundtapd is frozen and its API silent.
sp() { hil_ssh_run "$1"; }
ssh_slot() { sp 'grep -o "ubi.mtd=[89]" /proc/cmdline | head -n 1'; }
# shellcheck disable=SC2310 # a probe of the speaker: its failure is handled right here
ssh_bootid() { sp 'cat /proc/sys/kernel/random/boot_id' || true; }
ssh_confirmed() { sp 'cat /tmp/soundtap.log* | grep -q "msg=\"boot confirmed\""'; }
# The next boot_id after $1, within the timeout.
ssh_next_boot() {
	t0=$(date +%s) b=$1
	while [ -z "${b}" ] || [ "${b}" = "$1" ]; do
		# shellcheck disable=SC2310,SC2312 # hil_since only prints the elapsed seconds
		[ "$(hil_since "${t0}")" -lt "${hil_timeout}" ] || hil_fail "not back ${hil_timeout} s after a reset"
		sleep "${hil_poll}"; b=$(ssh_bootid)
	done
	echo "${b}"
}

reboot_speaker() {
	code=$(hil_gated "$1" POST /api/reboot -m 90 -H 'Content-Type: application/json' -d '{"confirm":true}')
	echo
	[ "${code}" = 200 ] || hil_fail "reboot: HTTP ${code}"
}

if [ "${hil_ssh}" = 1 ]; then
	# shellcheck disable=SC2312 # a reading of the speaker; a failed one reads as empty
	boot=$(ssh_bootid) bad=$(ssh_slot)
	[ -n "${boot}" ] && [ -n "${bad}" ] || { echo "no root ssh to ${ip}" >&2; exit 2; }
	echo "slot under test: ${bad}"
	reboot_speaker "reboot into the slot under test"
	# bootlimit is 4, so at most five boots land on the slot under test before altbootcmd.
	n=0
	while :; do
		boot=$(ssh_next_boot "${boot}")
		# shellcheck disable=SC2310,SC2312 # a reading of the speaker; a failed one reads as empty
		[ "$(ssh_slot)" = "${bad}" ] || break
		n=$((n + 1))
		[ "${n}" -le 6 ] || hil_fail "still on ${bad} after ${n} unconfirmed boots"
		# soundtapd confirms a minute after it starts; ssh answers well before that.
		t0=$(date +%s)
		# shellcheck disable=SC2016,SC2310 # the speaker expands $(pidof); a failed freeze is retried right here
		until sp 'kill -STOP $(pidof soundtapd)'; do
			# shellcheck disable=SC2310,SC2312 # hil_since only prints the elapsed seconds
			[ "$(hil_since "${t0}")" -lt 40 ] || hil_fail "could not freeze soundtapd in time"
			sleep 2
		done
		# shellcheck disable=SC2310 # a probe of the speaker: its failure is handled right here
		! ssh_confirmed || hil_fail "boot ${n} on ${bad} confirmed before the freeze"
		echo "boot ${n} on ${bad}: soundtapd frozen, waiting for the watchdog"
	done
	good=$(ssh_slot)
	[ -n "${good}" ] || hil_fail "the fallback boot runs from no NAND slot"
	echo "fell back to ${good} after ${n} unconfirmed boots"
	t0=$(date +%s)
	# shellcheck disable=SC2310 # a probe of the speaker: its failure is handled right here
	until ssh_confirmed; do
		# shellcheck disable=SC2310,SC2312 # hil_since only prints the elapsed seconds
		[ "$(hil_since "${t0}")" -lt "${hil_timeout}" ] || hil_fail "fallback boot not confirmed"
		sleep "${hil_poll}"
	done
	# shellcheck disable=SC2310 # a probe of the speaker: its failure is handled right here
	sp 'cat /tmp/soundtap.log* | grep -q "booted by fallback"' || hil_fail "soundtapd did not see the fallback"
	# The selection must survive a normal reboot.
	reboot_speaker "a normal reboot, which must stay on ${good}"
	boot=$(ssh_next_boot "${boot}")
	# shellcheck disable=SC2310,SC2312 # a reading of the speaker; a failed one reads as empty
	[ "$(ssh_slot)" = "${good}" ] || hil_fail "the next reboot went back to ${bad}"
	echo "PASS: ${bad} -> ${good}, kept after a reboot"
	exit 0
fi

[ -s "${stu}.sig" ] || { echo "a production image needs <file.stu> with <file.stu>.sig next to it: a power cut counts only on an unconfirmed install" >&2; exit 2; }
# shellcheck disable=SC2310 # a probe of the speaker: its failure is handled right here
hil_boot || { echo "no running boot in http://${ip}/api/health (an image older than that report needs root ssh)" >&2; exit 2; }
old=${boot_slot}
[ -n "${old}" ] || hil_fail "the speaker runs from no NAND slot"
code=$(hil_gated "install $(basename "${stu}") into the other slot" POST "/api/firmware?install=1" -m 900 \
	-H 'Content-Type: application/octet-stream' -H 'X-SoundTap-Confirm: install' \
	-H "X-SoundTap-Signature: $(cat "${stu}.sig" || true)" --data-binary @"${stu}")
echo
case ${code} in 2??) ;; *) hil_fail "install: HTTP ${code}" ;; esac
reboot_speaker "reboot into the new slot"
bad='' n=0
while :; do
	hil_wait_boot "${boot_id}"
	if [ -z "${bad}" ]; then
		bad=${boot_slot}
		[ -n "${bad}" ] || hil_fail "the new boot runs from no NAND slot"
		[ "${bad}" != "${old}" ] || hil_fail "the install did not select the other slot"
		echo "slot under test: ${bad}"
	fi
	[ "${boot_slot}" = "${bad}" ] || break
	n=$((n + 1))
	[ "${n}" -le 6 ] || hil_fail "still on ${bad} after ${n} unconfirmed boots"
	[ "${boot_confirmed}" = false ] || hil_fail "boot ${n} on ${bad} confirmed before the script saw it"
	[ "${boot_count}" = "${n}" ] || hil_fail "boot ${n} on ${bad} reads boot count ${boot_count:-none}, not ${n}: an earlier cut came after its boot confirm"
	echo "boot ${n} on ${bad}: cutting the power before soundtapd confirms it"
	hil_power_cycle "Cut the power of the speaker now (boot ${n}), wait 10 s, switch it on again and press Enter. Cut at once, before the boot confirm."
done
[ "${n}" = 4 ] || hil_fail "fell back after ${n} unconfirmed boots, not 4"
good=${boot_slot}
[ -n "${good}" ] || hil_fail "the fallback boot runs from no NAND slot"
echo "fell back to ${good} after ${n} unconfirmed boots"
hil_wait_confirmed
# soundtapd selects the slot it fell back to when it confirms; a normal reboot shows it did.
reboot_speaker "a normal reboot, which must stay on ${good}"
hil_wait_boot "${boot_id}"
[ "${boot_slot}" = "${good}" ] || hil_fail "the next reboot went back to ${bad}"
echo "PASS: ${bad} -> ${good}, kept after a reboot"
