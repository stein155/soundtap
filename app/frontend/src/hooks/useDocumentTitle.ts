// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect } from 'react';

// The tab title follows the selected room ("Keuken · SoundTap"). The home-screen label
// does not: iOS takes it from apple-mobile-web-app-title in index.html, always "SoundTap".
function showTitle(name: string) {
  document.title = name ? `${name} · SoundTap` : 'SoundTap';
}

export function useDocumentTitle(name: string): void {
  useEffect(() => showTitle(name), [name]);
}
