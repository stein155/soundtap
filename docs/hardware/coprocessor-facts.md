# Co-processor facts read back from stock

Three preview models talk to a part SoundTap has never met: the SA-5's amplifier controller,
the Portable's battery pack and the adapter's host product. What SoundTap sends them was first
written down from the stock packages. This page records a second reading, from the
disassembly of the stock binaries, and the tests that now hold the code to it. Nothing here
was seen on hardware.

The binaries come from Bose's 27.0.6 packages
([source register](../../os/stock/PROVENANCE.md#reverse-engineering-source-register)) and are
not in this repository.

| Binary | SHA-256 |
| --- | --- |
| `snd-burnspa.ko` | `709988868d0c0306daa9dad1f79313b5e2e2aecda288f7b7ed830abc7847ea3b` |
| `BatteryMonitor` | `93b23730a3ac66f3331f63711d4a1d1d60704ccb03635b7ab8210c1f084f4fa0` |
| `abl.ko` | `77fabb343fe166304364ef0513079c78a63b12005fcb0c01e97028944ae948db` |

## SA-5 amplifier controller (`snd-burnspa.ko`)

The module keeps its symbols. Its register table gives, per register, the number and the size:

| Register | Number | Bytes |
| --- | --- | --- |
| version | 0x01 | 64 |
| serialNumber | 0x02 | 32 |
| mfgTestStatus | 0x03 | 32 |
| ampState | 0x04 | 1 |
| disableDCOffsetCheck | 0x05 | 1 |
| i2sClocksValid | 0x06 | 1 |
| thermalAttenuation | 0x10 | 4 |
| sourceSelect | 0x11 | 1 |
| interruptStatus | 0x12 | 1 |
| thermalDashboard | 0x13 | 12 |
| muteState | 0x14 | 1 |
| powerState | 0x15 | 1 |
| mfgData | 0x20 to 0x30 | 32 each |

- A read sends `[0x00, register]` and then receives in a separate message. A write sends
  `[register, value]`, the value little endian.
- `i2c_delay` is 200 µs and `max_retry` is 5.
- thermalAttenuation is decibels times 2^24, unsigned, 12 dB at most. The controller's own firmware
  (`STM32_Burns_v1.0.2.182.hex`, 0x0800373c) stores it so, and APServer reads it back so (0x12e44c)
  and takes it off as 10^(dB/20).
- sourceSelect is a number, 1 to 3. The controller starts at 0, which picks no input.
- In interruptStatus, bit 0 is the amplifier-state notice and bit 4 the amplifier fault.
- The probe drives gpio75 low, waits 200 ms, drives gpio70 low, waits 200 ms and drives gpio70
  high.
- Writes go through sysfs: one store function per register calls a shared one that ends in
  `i2c_master_send`. Stock can write 0x04 ampState, 0x05 disableDCOffsetCheck, 0x06
  i2sClocksValid, 0x10 thermalAttenuation, 0x11 sourceSelect, 0x12 interruptStatus, 0x14
  muteState and 0x15 powerState.
- The address, 0x1d, is not in the module: it comes from stock's device tree (`burnspa@1d` in
  `burns_sm2.dts`).

SoundTap writes only 0x06 and 0x11. That is SoundTap's own choice, not stock's limit.

Pinned by `TestRegistersAreStocks` in `app/internal/hw/stm32amp`, for the registers SoundTap
uses, the two sizes, the delay, the retry count and SoundTap's two writable registers.
`TestFiveRoundsAndNoMore` checks that a read gives up after the fifth round and not before.

## Portable battery (`BatteryMonitor`)

The binary is stripped C++, so functions are named here by address and by the log line next to
them. The two pack personalities, `BOSE_ICC` and `BOSE_SANYO`, each have a table of functions;
the values below are the same in both, except the fault codes ([list](portable/README.md)).

- **Over-voltage.** `MonitorVoltage` asks the personality whether the voltage is too high; that
  function (0x2b4c8, 0x2b5e8) answers yes above 13000 mV, and not at 13000.
- **Hold before SHIP.** In the HighVoltageFault state it compares the seconds since the state
  began with a personality value, which is 1 (0x2b4c0, 0x2b5e0), and ships when at least that
  many have passed ("HighVoltageFault state waited %d sec; now going to SHIP mode!").
- **Critically discharged.** In the Discharging state, a stripped function whose log lines
  name `ChargeMonitor::MonitorCharge` loads a 16-bit reading and compares it with 1 (the `ldrh`
  and `cmp #1` at 0x2aad8 to 0x2aadc, not the start of the function), and goes to
  CriticallyDischarged when it is 1 or less. That
  reading is taken to be RSOC: it sits beside the voltage reading and the next log line is
  "Battery is fully discharged".
- **Deep sleep.** The usage text gives the defaults: a nap of 30 minutes, and SHIP mode after
  8 days asleep. The personality tables hold 30 and 11520 (8 days in minutes).

Pinned by `TestThresholdsAreStocks` in `app/internal/hw/battery`: 13000 mV, 1 s and 1 %.
`TestStockBoundaries` checks the edges: on DC, 13000 mV held for the second does not ship the
pack and 13001 mV does; on battery, 2 % does not and 1 % does.

Not traced in this reading, so still as first written down and not pinned: the low-battery warning
at 20 %, the four read tries 5 ms apart, the one-second poll (a personality value of 1000 may
be it, in milliseconds), and the SHIP command bytes.

## Adapter host link (`abl.ko`)

The module keeps its symbols. The lisa.sm2 and lisa.scm packages carry the same file.

- **Baud rate.** `ABLDrvInit` sets 19200. `ABLDrvSetBaudRate` also takes 57600, 115200, 230400,
  460800, 500000, 576000, 921600, 1000000 and 1152000.
- **Tick.** `ABLTimerSetCount` multiplies its count by 100000 ns: one tick is 100 µs.
- **Sync.** `ablDrvResync` starts a receive with a timeout of 14, which at that tick is the
  1.4 ms of silence. That the receive timeout counts in the same tick is assumed, not traced.
- **After a sync.** `ablDrvSyncComplete` starts the timer with the first value of the table for
  the baud rate: 100 ticks at 19200, the 10 ms before the master slot.
- **Reply slot.** `ablDrvRxMasterFinal` starts the timer with the table's fourth value: 4 ticks,
  0.4 ms.
- The table for 19200 also holds 150 and 600. What they time was not worked out.

Pinned by `TestTimingIsStocks` in `app/internal/abl`: the sync gap and the reply slot.
`TestOwnFrameWaitsTheReplySlot` checks that the master waits the 4 ticks between polling its
own room and sending its own frame. SoundTap
drives this bus from userspace, so it cannot keep these times as a kernel timer does; whether a
host product accepts that is not known.
