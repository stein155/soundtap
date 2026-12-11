// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

export interface PickerProps<V extends string> {
  readonly label: string;
  readonly value: V;
  readonly options: { value: V; label: string }[];
  readonly onChange: (value: V) => void;
  readonly disabled?: boolean | undefined;
  // Ties the select to a visible label, which then replaces aria-label.
  readonly id?: string | undefined;
}
