// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// What Enter in a text field does: the form around it sends. React Native has no <form>, and
// react-native-web's buttons are never submit buttons, so a form hands its send to the
// fields in it through this.
import { createContext, useContext } from 'react';

export const SubmitContext = createContext<(() => void) | undefined>(undefined);

export function useSubmit(): (() => void) | undefined {
  return useContext(SubmitContext);
}
