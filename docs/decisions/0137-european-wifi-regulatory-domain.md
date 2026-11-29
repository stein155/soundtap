# 0137. The EU manufacturing code uses Germany’s Wi-Fi regulatory rules

Status: accepted — 2026-11-29

## Context

Some SoundTouch 20 units report `EU` in Manufacturing-Data or the U-Boot environment.
Linux’s wireless regulatory database has country entries and has no `EU` entry.
The kernel can acknowledge `iw reg set EU` while leaving the radio on the world domain.
The BCO then treats channels 12 and 13 as passive, and a channel 13 AP failed to join
on the bench.

## Decision

Map `EU` to `DE` when selecting the Wi-Fi domain. Germany’s rules allow active scans
on channels 1–13 in the 2.4 GHz band. Continue to prefer a country_code override
over Manufacturing-Data and leave the WiLink board configuration’s region independent.
After soundtapd requests a country, it reads the global domain back with `iw reg get`.
A request for a country that leaves the world domain in effect logs an error.
Speaker health warns while the observed domain is `00`.

## Consequences

Devices carrying the regional code request one specific country’s rules. The BCO
receives the domain through the existing kernel notifier
([ADR 0135](0135-bco-standard-firmware-features.md)). The
[hardware checklist](../hardware/hardware-test.md) covers the BCO’s effective channel
mask and a sustained connection to a channel 13 AP.
