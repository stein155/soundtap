// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { Room } from '../../../hooks/useRooms';
import type { Found } from './useAddSpeaker';

// Whether a room is the speaker the search found: by the id SoundTap answered with once it
// runs there, by the one Bose's software told, or else by its address. Apart from the page,
// which loads when it first opens: the home page finds the speaker it installed with it.
export const isRoom = (room: Room, p: Found): boolean =>
  [p.id, p.deviceID].some((id) => id?.toUpperCase() === room.id.toUpperCase()) || room.ip === p.ip;
