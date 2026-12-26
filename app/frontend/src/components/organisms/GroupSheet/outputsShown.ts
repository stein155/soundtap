// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Whether the Group page shows the outputs a leader plays to itself, AirPlay speakers of
// other makers, Cast devices and Bluetooth speakers, with the Bluetooth search. Not in 1.0:
// they are set through the API only, which works as before. True shows them again; the
// speaker then has to keep them on over a restart again too (OffAtStart in soundtapd's startOutputs).
// Snapcast devices show either way.
export const OUTPUTS_SHOWN = false as boolean;

// The kinds of row this hides.
export const OUTPUT_KINDS: readonly string[] = ['airplay', 'cast', 'bluetooth'];
