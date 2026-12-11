// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { afterEach, beforeEach, describe, it, expect, vi } from 'vitest';
import { act, render, screen } from '@testing-library/react';
import { Art, artLook } from './index';

const ART_RETRY_MS = 30_000;

// react-native-web loads an image through window.Image before it shows it; jsdom loads
// none, so this one loads (or fails) the moment it is asked, as the browser would.
let fail = false;
class LoadingImage {
  public naturalWidth = 100;
  public naturalHeight = 100;
  public onload: ((e: { target: LoadingImage }) => void) | null = null;
  public onerror: (() => void) | null = null;
  private uri = '';
  public get src(): string {
    return this.uri;
  }
  public set src(uri: string) {
    this.uri = uri;
    setTimeout(() => {
      if (fail) this.onerror?.();
      else this.onload?.({ target: this });
    }, 0);
  }
}

beforeEach(() => {
  fail = false;
  vi.useFakeTimers();
  vi.stubGlobal('Image', LoadingImage);
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

const advance = async (ms: number): Promise<void> => {
  await act(async () => {
    await vi.advanceTimersByTimeAsync(ms);
  });
};

describe('Art', () => {
  it('tries a failed picture again after a while', async () => {
    fail = true;
    const { container } = render(<Art src="/logo.png" name="Radio One" look={artLook.row} />);
    await advance(1);
    expect(container.querySelector('img')).toBeNull();
    expect(screen.getByText('RO')).toBeInTheDocument();
    fail = false;
    await advance(ART_RETRY_MS);
    expect(container.querySelector('img')).not.toBeNull();
  });
});
