// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { PanHandlers } from 'react-native';
import type { EdgeMenu } from './edgeMenu';

// The iPhone's swipe from the left edge (edgeSwipe.native.ts). In a browser that swipe is the
// browser's own way back, which useEscape.ts answers.
export const useEdgeSwipe = (_menu: EdgeMenu | undefined): PanHandlers => ({});

// Whether a touch that came down here may turn out to be that swipe.
export const fromEdge = (_x: number): boolean => false;
