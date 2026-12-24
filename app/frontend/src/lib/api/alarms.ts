// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { WakeAlarm } from '../types';
import { send } from './http';

// The speaker's alarms are read with its settings (getSettings) and written one by one. The
// speaker gives a new one its id, and an alarm without days the date it goes off.
export async function addAlarm(alarm: Omit<WakeAlarm, 'id'>, speaker?: string): Promise<unknown> {
  return send('/api/alarms', 'POST', alarm, speaker);
}

export async function putAlarm(alarm: WakeAlarm, speaker?: string): Promise<unknown> {
  return send(`/api/alarms/${encodeURIComponent(alarm.id)}`, 'PUT', alarm, speaker);
}

export async function deleteAlarm(id: string, speaker?: string): Promise<unknown> {
  return send(`/api/alarms/${encodeURIComponent(id)}`, 'DELETE', undefined, speaker);
}
