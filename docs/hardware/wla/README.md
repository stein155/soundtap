# Wireless Link adapter

The Wireless Link (`binky`, model `wla`) shares the ST10's `sm2` module type and STU module
names, but it is a separate model: line out and AUX in instead of a speaker, Bluetooth on the
WL1835's UART side, two buttons and two lamps, and no codec on a control bus: init releases
its DAC/ADC and DSP resets and raises `ampstby` as stock does, and soundtapd drives `mute_out`
(Bose gpio72) as its mute. It has
no serial port, so its console is the USB gadget. It has no USB-stick recovery (dropped
2026-12-01): it recovers over ROM USB with `soundtap-recovery`
([owner page](../../owners/usb-backup.md)), proven on this model.

- [buttons](buttons.md): the two buttons, read as gpio-keys-polled.
- [led-behaviour](led-behaviour.md): the two lamps and their timings.
- [bluetooth-and-analog-output](bluetooth-and-analog-output.md): Bluetooth and the line output.
- [audio-config](audio-config.md): stock's audio configuration for this board.

## USB

The micro-B port is `usb0`. The mask ROM enumerates through it as `0451:6141`
([ST10 notes](../st10/usb-recovery-and-rom.md)), the gadget console runs on it, `usb0` being
the board's only gadget controller, and SoundTap's U-Boot makes it a host for the stick
([ADR 0130](../../decisions/0130-usb-stick-recovery.md)).

- **Stock.** `binky_sm2.dtb` of Bose's 27.0.6 software ([provenance](../../../os/stock/PROVENANCE.md)):
  `usb0` with `dr_mode = "otg"`, `usb1` and its PHY disabled, and a pad group for
  `usb0_drvvbus` (pad `0x21c`, mode 0, pulls off) that no node references. Its USB nodes are
  the same as `rhino_sm2.dtb`'s. Stock's U-Boot on this model has no USB-stick update.
- **SoundTap's kernel tree.** `usb0` peripheral; `usb1` and its PHY disabled, as in stock.
  `am33xx.dtsi` leaves both controllers on, and as a host `usb1` (`musb-hdrc.1`) logged
  `VBUS_ERROR in a_wait_vrise (81, <SessEnd)` with three retries. Neither `usb0_drvvbus` nor
  `usb1_drvvbus` is muxed (the ST10's tree muxes `usb0_drvvbus`).
  `musb-dsps 47401400.usb: error -ENXIO: IRQ vbus not found` is `usb0`'s: the tree gives it no
  `vbus` interrupt, which the driver treats as optional and then polls VBUS instead.

### The stick on the Wireless Link: dropped

The owner dropped the Wireless Link's stick route on 2026-12-01; the board recovers over ROM USB.
The run below is kept as the record of why.

With a FAT stick holding a SoundTap `Update.stu` in the micro-B port through an OTG adapter and
both buttons held at power-on, the Wireless Link booted normally, wrote nothing and had
`soundtap.recovery=-19` on its command line: U-Boot saw the gesture and found no USB storage
device ([USB stick runs](../install-records.md#usb-stick-runs)).

From the gesture on, U-Boot takes the path the ST10 took when it read its stick: one source and
one control tree for every model, `usb0` rewritten to `host` and bound to `ti-musb-host`,
`usb_init`, then the stick as `usb 0:1` or `usb 0`. On no model but the ST20 does it mux
`usb0_drvvbus`, and on none does it touch the controller's ID override (`USB0MODE`,
`0x474010e8`: bit 7 selects the override, bit 8 is its ID level). U-Boot 2026.07's `musb_dsps`
has no `set_mode`, so the role comes from whatever `USB0MODE` holds when U-Boot starts: the ID
level the PHY reports unless something earlier set the override. Linux's `musb-dsps` sets it,
ID low, for a host.

Not known: whether the connector's ID pin reaches the SoC's `USB0_ID`, and whether and how the
board puts 5 V on the connector's VBUS. Evidence that settles it, read-only, on a development
build over SSH, once with the port empty and once with the OTG adapter and stick in:

- `cat /proc/cmdline`, `dmesg | grep -i -E 'musb|usb|vbus'`, `ls /sys/class/udc`,
  `cat /sys/class/udc/*/state`, `cat /sys/bus/platform/devices/musb-hdrc.0/mode`.
- `devmem 0x44e10a1c 32` (`conf_usb0_drvvbus`, which nothing in Linux writes on this board, so
  it holds what the boot chain left), `devmem 0x44e10a34 32` (`conf_usb1_drvvbus`),
  `devmem 0x44e10620 32` and `0x44e10624 32` (`USB_CTRL0`, `USB_STS0`), `devmem 0x474010e0 32`
  and `0x474010e8 32` (the `usb0` wrapper's PHY/UTMI and mode registers),
  `devmem 0x47401460 8` (`usb0` `DEVCTL`: bit 7 B-device, bits 4:3 the VBUS level, bit 2 host).
- Whether the stick's own lamp, if it has one, lights while it is in the port.
