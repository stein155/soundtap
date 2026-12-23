// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

export function folderOf(lang: string): string;
export function stringsXml(lang: string): string;
export function iosWidgets(): {
  widgets: {
    id: string;
    displayName: Record<string, string>;
    description: Record<string, string>;
  }[];
};
