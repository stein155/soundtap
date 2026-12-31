# SoundTouch 300

The ST300 (`ginger`) runs the Wireless Link's module, kernel and boot chain with its own device
tree. soundtapd talks to the soundbar processor (LPM) over UART0
([ADR 0109](../../decisions/0109-st300-soundbar-processor-link.md)); U-Boot never listens there.
The processor's firmware is never written.

Its recovery routes: the USB stick, started from the remote
([ADR 0130](../../decisions/0130-usb-stick-recovery.md)): with the power off press SoundTouch once,
then hold CC alone while the power comes back. A SoundTap file installed that way on 2026-12-31;
Bose's file has had no run on a bar. Its ROM
answers over USB (seen 2026-11-16). The ROM-USB tool `soundtap-recovery` works on the bar: by the
owner's decision of 2026-12-02 its runs on the Wireless Link count for it
([backing up over USB](../../owners/usb-backup.md)).
[The contract](../../../CONTRIBUTING.md#soundtouch-300-ginger--sm2) lists what that rules out.

Its facts are spread over the shared pages:

- [Features: SoundTouch 300 only](../../owners/features.md#soundtouch-300-only): what
  works on the bar.
- [Install records: SoundTouch 300](../install-records.md#soundtouch-300): what has run on one.
- [Installing: SoundTouch 300](../../owners/install.md#soundtouch-300): what an owner needs to know.
- [Hardware test: SoundTouch 300 candidate validation](../hardware-test.md#soundtouch-300-candidate-validation):
  what a release must prove.
