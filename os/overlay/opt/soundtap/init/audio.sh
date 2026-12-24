#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

# The audio hardware: the output each model plays on, its codec and its
# amplifier lines.
# Sourced by /etc/init.d/soundtap, whose globals (log, LOG and the path variables) it uses;
# it only defines, and main there runs the steps in order.

# The ST20's codec and amplifier, called from the shared codec step below. The playback
# probe exposes standard ALSA rather than Bose's snd_shelby chardev; soundtapd's mixer
# stays the sole PCM writer.
st20_codec() {
	local chip gpio1_base= mute_gpio ampstby_gpio=
	if [ -c /dev/snd/pcmC0D0p ]; then
		for chip in /sys/class/gpio/gpiochip*; do
			case "$(readlink -f "${chip}")" in *4804c000*) gpio1_base=${chip##*gpiochip};; *) ;; esac
		done
		if [ -n "${gpio1_base:-}" ]; then
			mute_gpio=$((gpio1_base + 17))
			ampstby_gpio=$((gpio1_base + 23))
			echo "${mute_gpio}" >/sys/class/gpio/export 2>/dev/null || true  # already exported (EBUSY)
			echo "${ampstby_gpio}" >/sys/class/gpio/export 2>/dev/null || true  # already exported (EBUSY)
			echo low >"/sys/class/gpio/gpio${mute_gpio}/direction"
			echo low >"/sys/class/gpio/gpio${ampstby_gpio}/direction"
			MUTE_GPIO=/sys/class/gpio/gpio${mute_gpio}/value
			log "ST20 amplifier muted for codec setup (gpio${ampstby_gpio}=0 gpio${mute_gpio}=0)"
			# gpio1_24, the amplifier's active-low fault line (flat 56 on stock).
			AMP_FAULT_GPIO=$((gpio1_base + 24))
			export AMP_FAULT_GPIO
		fi
		if [ -x /usr/sbin/aic3256-bitbang ] && [ ! -e /dev/spidev0.1 ] && \
			/usr/sbin/aic3256-bitbang "${CODEC_DIR}/${ST20_CODEC}" >>"${LOG}" 2>&1; then
			AIC_GPIO_SPI=1
			log "ST20 AIC3256 initialized over GPIO SPI"
		elif /usr/sbin/aic3256-loader --probe-only >>"${LOG}" 2>&1; then
			log "ST20 inherited AIC3256 configuration verified"
		elif /usr/sbin/aic3256-loader >>"${LOG}" 2>&1; then
			log "ST20 AIC3256 initialized"
		else
			AUDIO_NOINIT=1
			log "ERROR: ST20 AIC3256 initialization failed; audio stays muted"
		fi
		export MUTE_GPIO AUDIO_NOINIT AIC_GPIO_SPI
		if [ "${AUDIO_NOINIT:-0}" != 1 ] && [ -n "${ampstby_gpio:-}" ]; then
			echo high >"/sys/class/gpio/gpio${ampstby_gpio}/direction"
			log "ST20 amplifier active (gpio${ampstby_gpio}=1), still muted"
		fi
	else
		AUDIO_NOINIT=1
		export AUDIO_NOINIT
		log "WARNING: ST20 ALSA playback device unavailable"
	fi
}
# sa5_amp_start <gpio2 base>: start the SA-5's amplifier controller as stock's shelby_sound
# does on variant burns: ampstby (gpio2_11, Bose's gpio75) low, 200 ms, stm32reset (gpio2_6,
# Bose's gpio70) low, 200 ms, stm32reset high. The STM32 then starts with the amplifier in
# standby, and soundtapd takes ampstby through AMP_POWER_GPIO, as stock's APServer drives it
# (PowerAmpWithStatus in APConfig-burns.xml): without that nothing ever raised the line, and
# the controller's ampState, which gates the unmute, had no reason to read 1. Not seen on an
# SA-5: the sequence and the lines are stock's, their effect is not measured.
sa5_amp_start() {
	local sa5_amp sa5_reset
	sa5_amp="${SYS_DIR}/class/gpio/gpio$(($1 + 11))"
	sa5_reset="${SYS_DIR}/class/gpio/gpio$(($1 + 6))"
	echo "$(($1 + 11))" >"${SYS_DIR}/class/gpio/export" 2>/dev/null || true  # already exported (EBUSY)
	echo "$(($1 + 6))" >"${SYS_DIR}/class/gpio/export" 2>/dev/null || true  # already exported (EBUSY)
	if echo low >"${sa5_amp}/direction" && sleep 0.2 && echo low >"${sa5_reset}/direction" && sleep 0.2 &&
		echo high >"${sa5_reset}/direction"; then
		AMP_POWER_GPIO=${sa5_amp}/value
		export AMP_POWER_GPIO
		log "SA-5 amplifier controller reset, amplifier in standby (${sa5_amp##*/}=0 ${sa5_reset##*/}=1)"
	else
		log "ERROR: SA-5 amplifier controller not reset: ${sa5_amp##*/} or ${sa5_reset##*/} cannot be driven"
	fi
}
# series3_amp_start <gpio2 base>: put the amplifier of a Series III in standby for the codec's
# setup and hand its standby line (ampstby, gpio2_11, Bose's gpio75) to soundtapd as its power
# line, as st20_codec does on the first series. Bose's APServer drives it on these two boards
# (PowerAmp in APConfig-spotty.xml and APConfig-mojo.xml) and not on the ST10, where the codec
# loader raises it once and it stays high. Not seen on a Series III.
series3_amp_start() {
	local s3_line s3_amp
	s3_line=$(($1 + 11))
	s3_amp="${SYS_DIR}/class/gpio/gpio${s3_line}"
	echo "${s3_line}" >"${SYS_DIR}/class/gpio/export" 2>/dev/null || true  # already exported (EBUSY)
	if echo low >"${s3_amp}/direction"; then
		AMP_POWER_GPIO=${s3_amp}/value
		export AMP_POWER_GPIO
		log "Series III amplifier in standby (${s3_amp##*/}=0); soundtapd powers it"
	else
		log "ERROR: Series III amplifier standby line ${s3_amp##*/} cannot be driven"
	fi
}
# st30_sync_out: start the ST30's sync-out clock, which stock's sync_out.ko runs on the ST30
# only (run = 1 in mojo_scm.dtb and mojo_sm2.dtb; 0 in the spotty and rhino trees). The timer
# and its pad are the sync-out-pwm node of the tree the board boots, the ST20's or the
# Series III's; the values are that node's comment's. 333 ns is 8 ticks of the 24 MHz system
# clock (stock's divider 8) and 125 ns is 3 ticks, which gives the kernel's driver stock's
# match register (0xfffffffa, NOT 5). What the clock feeds and which half of it is high are
# not known, and nobody has run this on an ST30: a failure is logged and the boot goes on.
st30_sync_out() {
	local sync_chip sync_node sync_period sync_duty sync_on
	for sync_chip in "${SYS_DIR}"/class/pwm/pwmchip*; do
		sync_node=$(tr -d '\000' <"${sync_chip}/device/of_node/name" 2>/dev/null) || continue  # a chip with no tree node is not ours
		[ "${sync_node}" = sync-out-pwm ] || continue
		echo 0 >"${sync_chip}/export" 2>/dev/null || true  # already exported (EBUSY)
		if echo 333 >"${sync_chip}/pwm0/period" && echo 125 >"${sync_chip}/pwm0/duty_cycle" &&
			echo 1 >"${sync_chip}/pwm0/enable"; then
			read -r sync_period <"${sync_chip}/pwm0/period" || sync_period=unread
			read -r sync_duty <"${sync_chip}/pwm0/duty_cycle" || sync_duty=unread
			read -r sync_on <"${sync_chip}/pwm0/enable" || sync_on=unread
			log "ST30 sync-out clock on (${sync_chip##*/}: period ${sync_period} ns, duty ${sync_duty} ns, enable ${sync_on})"
		else
			log "ERROR: ST30 sync-out clock not started: ${sync_chip##*/} refused the period, the duty cycle or the enable"
		fi
		return 0
	done
	log "ERROR: ST30 sync-out clock not started: no PWM chip of sync-out-pwm"
}
select_audio_output() {
	local i chip gpio2_base=
	if [ "${MODEL}" = st20 ]; then
		SNAPCLIENT_SOUNDCARD=plughw:0,0
		SNAPCLIENT_SAMPLEFORMAT='46875:16:*'
		AUDIO_EXTERNAL_INIT=1
		export AUDIO_EXTERNAL_INIT
	elif [ "${NOCODEC}" = 1 ]; then
		# The card is registered by a built-in driver during kernel boot, so the node is normally
		# here already. Wait a bounded moment anyway: losing that race disables audio for the whole
		# session, and the only trace is one warning line that reads the same as a board with no
		# driver at all. Ten seconds is paid once, and only on a board that really has no card.
		i=0
		while [ "${i}" -lt 10 ] && [ ! -c /dev/snd/pcmC0D0p ]; do
			i=$((i + 1))
			sleep 1
		done
		if [ -c /dev/snd/pcmC0D0p ]; then
			SNAPCLIENT_SOUNDCARD=plughw:0,0
			# Card 0 is the analog link on McASP0, which is the output the 3.5 mm jack
			# actually carries; its clock chain is AUXCLK 24 MHz / 2 / 4 over two 32-bit
			# slots, which is 46875 Hz and nothing else. Claiming 48000 here does not make
			# the hardware run at 48000, it just makes every timing calculation wrong.
			SNAPCLIENT_SAMPLEFORMAT='46875:16:*'
			AUDIO_EXTERNAL_INIT=1
			AUDIO_READY=1
			export AUDIO_EXTERNAL_INIT AUDIO_READY
			log "mainline ${MODEL}: PCM ready on card0"
			# No capture stream is held open: the analog stage does not need the McASP receiver.
			# mute_out alone (gpio552: low silent, high sound) decides, and soundtapd drives it
			# through MUTE_GPIO. See docs/hardware/wla/README.md.
		else
			AUDIO_NOINIT=1
			SOUNDTAPD_ARGS=-no-audio
			AUDIO_READY=0
			# Set even though nothing will open the card: the shared tail below builds
			# AUDIO_DEV from this, and under `set -u` an unset one ends the boot right
			# there -- before wifi, before ssh, before soundtapd. This branch is meant
			# to disable audio, not to leave a dark and unreachable box.
			SNAPCLIENT_SOUNDCARD=plughw:0,0
			SNAPCLIENT_SAMPLEFORMAT='48000:16:*'
			export AUDIO_NOINIT AUDIO_READY
			log "WARNING: mainline ${MODEL} PCM unavailable; audio services disabled"
		fi
	else
		SNAPCLIENT_SOUNDCARD=plughw:0,0
		SNAPCLIENT_SAMPLEFORMAT='46875:16:*'
		AUDIO_EXTERNAL_INIT=1
		for chip in /sys/class/gpio/gpiochip*; do
			case "$(readlink -f "${chip}")" in *481ac000*) gpio2_base=${chip##*gpiochip};; *) ;; esac
		done
		if [ -n "${gpio2_base:-}" ]; then
			MUTE_GPIO=/sys/class/gpio/gpio$((gpio2_base + 8))/value
			export MUTE_GPIO
			[ "${CMD_VARIANT:-${PROC_VARIANT:-}}" != burns ] || sa5_amp_start "${gpio2_base}"
			case "${CMD_VARIANT:-${PROC_VARIANT:-}}" in spotty3|mojo3) series3_amp_start "${gpio2_base}" ;; *) ;; esac
			# gpio2_24, the amplifier's active-low fault line (flat 88 on stock). soundtapd
			# watches it only where the model has one (not the SA-5 or the adapter).
			AMP_FAULT_GPIO=$((gpio2_base + 24))
			export AMP_FAULT_GPIO
		fi
		# The ST10's codec needs its supply and 9000-odd register writes from rhino_sm2_normal.cfg
		# before anything opens the card; AUDIO_EXTERNAL_INIT tells soundtapd that is not its job.
		# The load happens once, below, with the amplifier muted first.
		export AUDIO_EXTERNAL_INIT
		log "mainline local audio dev=${SNAPCLIENT_SOUNDCARD} mute=${MUTE_GPIO:-unavailable}"
	fi
	mkdir -p /run/soundtap
	if [ ! -p /run/soundtap/source.pcm ]; then
		mkfifo /run/soundtap/source.pcm 2>>"${LOG}" || true
	fi
	bus_writers /run/soundtap/source.pcm
	if [ ! -p /run/soundtap/snapcast.pcm ]; then
		rm -f /run/soundtap/snapcast.pcm
		mkfifo /run/soundtap/snapcast.pcm 2>>"${LOG}" || true
	fi
	# ALSA's hardware clock paces local output. Snapcast is only a best-effort tap: a full
	# broadcast pipe drops a block instead of blocking the speaker and causing an xrun.
	AUDIO_DEV="alsa:${SNAPCLIENT_SOUNDCARD}"
	AUDIO_TAP=/run/soundtap/snapcast.pcm
	unset AUDIO_PHYSICAL_RATE
	export AUDIO_DEV AUDIO_TAP
}

# --- audio hardware init -------------------------------------------------------
# 1. TLV320AIC3256 codec: load the variant's normal config (DAC gain, routing). The config is
#    <variant>_<module>_normal.cfg — rhino_sm2 on ST10, spotty_scm on ST20 — and the kernel
#    puts variant= on /proc/cmdline. Glob /lib/firmware for it; fall back to rhino_sm2 if the
#    variant is unknown or its blob isn't shipped. Wait up to 5 s; soundtapd re-checks on play.
init_audio_hardware() {
	local codec_ok clock_pid mute_n
	if [ "${NOCODEC}" = 1 ]; then
		log "mainline ${MODEL}: no AIC3256 codec"
	elif [ "${MODEL}" = st20 ]; then
		st20_codec
	else
		[ -n "${MUTE_GPIO:-}" ] && printf '%s' 0 >"${MUTE_GPIO}" 2>/dev/null || true  # no mute line on this model
		codec_ok=0
		if [ -z "${MUTE_GPIO:-}" ]; then
			:
		elif [ "${AIC_GPIO_SPI:-0}" = 1 ] || /usr/sbin/aic3256-loader >>"${LOG}" 2>&1; then
			codec_ok=1
		# The ST10's codec answers 0xff on every register, in all four SPI modes and either reset
		# polarity -- a part whose SDOUT is not wired to the SoC. Writes still land, so the blind
		# pass is the fallback rather than silence (measured). Remember it: every
		# readback then costs 200 polls ending in ETIMEDOUT, and soundtapd applies the gain more
		# than once.
		elif /usr/sbin/aic3256-loader --blind >>"${LOG}" 2>&1; then
			codec_ok=1
			mkdir -p /run/soundtap && : >/run/soundtap/codec-blind
			log "mainline: AIC3256 configured blind (it reads back 0xff)"
		fi
		if [ "${codec_ok}" = 1 ]; then
			# The DSP gain pass is a separate, non-fatal step. Chaining it into the same
			# && meant a failure there set AUDIO_NOINIT, which makes setMute a no-op — so
			# the amp would never unmute and the speaker would be silent, over what is
			# only a volume-trim failure.
			#
			# Clock the muted DAC long enough to apply gain before any user audio starts.
			# This prevents a codec buffer flip from interrupting live PCM and cracking.
			dd if=/dev/zero bs=384000 count=5 2>/dev/null \
				| aplay -q -D hw:0,0 -t raw -f S32_LE -r 48000 -c 2 \
					--buffer-time=1000000 --period-time=80000 >>"${LOG}" 2>&1 &
			clock_pid=$!
			sleep 1
			if [ "${AIC_GPIO_SPI:-0}" = 1 ]; then
				/usr/sbin/aic3256-bitbang --volume >>"${LOG}" 2>&1
			else
				/usr/sbin/aic3256-loader --volume >>"${LOG}" 2>&1 \
					|| /usr/sbin/aic3256-loader --volume-blind >>"${LOG}" 2>&1
			fi
			# shellcheck disable=SC2181 # the status of whichever loader ran in the if above
			if [ $? -eq 0 ]; then
				mkdir -p /run/soundtap
				: >/run/soundtap/codec-gain-ready
				log "mainline codec ready at normal DSP gain (muted)"
			else
				log "mainline codec at default gain; soundtapd applies it once audio flows"
			fi
			wait "${clock_pid}" 2>/dev/null || true  # clock job may already be reaped
		else
			AUDIO_NOINIT=1
			export AUDIO_NOINIT
			log "ERROR: mainline codec init unavailable; unmute disabled"
		fi
	fi

	# 2. Amp GPIOs.
	#    gpio72 = mute line (deassert_muteoutn): start muted (0), player sets 1 to unmute.
	#    gpio75 = amp power: keep high (amp always active on ST10 — confirmed by probe).
	if [ "${MODEL}" = wla ]; then
		# Not "no codec" after all. The only connector on this box is a 3.5 mm pair, aux
		# in and aux out, and behind it is a DAC/ADC with a reset line -- Bose's gpiodev
		# table for this variant names mute_out 72, dac_adc_reset 74, ampstby 75 and
		# dsp_reset 86, with exactly the values below. The two reset lines have no
		# trailing n, and the one that does in the same table (auth_resetn) is driven the
		# other way, so 0 here is released, not held.
		# Bose's table numbers the four AM335x banks as one flat space -- mute_out 72 is bank 2
		# line 8 -- but Linux numbers a line as its chip's base plus the offset, with the bases
		# handed out in registration order rather than by address. On this kernel that order is
		#
		#   4804c000 (bank 1) 512    481ac000 (bank 2) 544
		#   481ae000 (bank 3) 576    44e07000 (bank 0) 610
		#
		# so mute_out is 552; gpio_num maps one to the other. See
		# docs/hardware/wla/README.md.
		gpio_num() {
			local bank line addr chip dev
			bank=$(($1 / 32))
			line=$(($1 % 32))
			case ${bank} in
				0) addr=44e07000 ;;
				1) addr=4804c000 ;;
				2) addr=481ac000 ;;
				3) addr=481ae000 ;;
				*) return 1 ;;
			esac
			for chip in /sys/class/gpio/gpiochip*; do
				dev=$(readlink -f "${chip}/device" 2>/dev/null) || continue  # chip without a device link: skip
				if [ "${dev##*/}" = "${addr}.gpio" ]; then
					echo $(($(cat "${chip}/base" || true) + line))
					return 0
				fi
			done
			return 1
		}
		gpio_set() { # gpio_set <bose-number> <value> <what>
			local n
			n=$(gpio_num "$1") || { log "amp GPIO $3: no chip for Bose gpio$1"; return 1; }
			[ -d "/sys/class/gpio/gpio${n}" ] || echo "${n}" > /sys/class/gpio/export 2>/dev/null  # already exported (EBUSY)
			echo out > "/sys/class/gpio/gpio${n}/direction" 2>/dev/null  # write failure shows on the value write below
			if ! printf '%s' "$2" > "/sys/class/gpio/gpio${n}/value" 2>/dev/null; then  # logged in the branch below
				log "amp GPIO $3: cannot write gpio${n} (Bose gpio$1)"
				return 1
			fi
			log "amp GPIO $3: Bose gpio$1 = linux gpio${n} := $2"
			return 0
		}
		gpio_set 74 0 dac_adc_reset   # DAC/ADC out of reset
		gpio_set 86 0 dsp_reset       # DSP out of reset
		gpio_set 75 1 ampstby         # analog stage active
		gpio_set 72 0 mute_out        # muted; soundtapd unmutes
		mute_n=$(gpio_num 72) && [ -e "/sys/class/gpio/gpio${mute_n}/value" ] &&
			MUTE_GPIO=/sys/class/gpio/gpio${mute_n}/value
		[ -n "${MUTE_GPIO:-}" ] && export MUTE_GPIO
		log "amp GPIOs: wla mute=${MUTE_GPIO:-unavailable}"
	elif [ "${MODEL}" = st300 ]; then
		# Held by gpio-hogs in the device tree at the values stock holds on a running ST300.
		# The amplifiers are the soundbar's, not this module's.
		log "amp GPIOs: st300 held by the device tree"
	else
		[ -n "${MUTE_GPIO:-}" ] && printf '%s' 0 >"${MUTE_GPIO}" 2>/dev/null || true  # no mute line on this model
		log "amp GPIOs: mainline muted"
	fi
	bootmark "codec and amplifier initialized"

	# 3. ALSA PCM plugin: install config so ALSA apps (shairport-sync, bluealsa, librespot)
	#    route audio: they write the source bus FIFO and soundtapd mixes into Snapserver.
	#    Say out loud that it was installed, and shout if it was not: without /etc/asound.conf
	#    ALSA falls back to the raw card, and every client opens hw:0,0 behind soundtapd's
	#    own aplay.
	ASOUND_SRC=/etc/asound.conf.bus
	# /etc/asound.conf is the image's link to this copy: / is read-only.
	if cp "${ASOUND_SRC}" /run/soundtap/asound.conf 2>>"${LOG}"; then
		log "ALSA config: ${ASOUND_SRC}"
	else
		log "WARNING: ${ASOUND_SRC} could not be installed as /etc/asound.conf;"
		log "WARNING: ALSA clients will open the card directly instead of the source bus"
	fi
}
