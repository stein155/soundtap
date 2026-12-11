// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import './intl';
import { registerRootComponent } from 'expo';
import { installEventSource } from './eventSource';
import App from '../App';

installEventSource();
registerRootComponent(App);
