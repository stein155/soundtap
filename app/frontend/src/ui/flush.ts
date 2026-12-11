// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { createContext, useContext } from 'react';

// Inside a box whose own padding is the space above its buttons (a Save bar, a card): a
// wide button there keeps no top margin of its own.
export const Flush = createContext(false);

export const useFlush = (): boolean => useContext(Flush);
