// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import './intl';
import { registerRootComponent } from 'expo';
import { installEventSource } from './eventSource';
import { whenMeasured } from './whenMeasured';
import { registerWidgets } from './widget';

installEventSource();
registerRootComponent(whenMeasured(async () => import('../App')));
registerWidgets();
