// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { afterEach, beforeEach, describe, it, expect, vi } from 'vitest';
import { act, render } from '@testing-library/react';
import { StationLogo } from '.';

// react-native-web loads an image through window.Image before it shows it; jsdom loads
// none, so this one loads (or fails) the moment it is asked, as the browser would.
let fail = false;
// react-native-web 0.22 waits for the decode before it shows the image.
const decoded = async (): Promise<void> => undefined;
class LoadingImage {
  public naturalWidth = 300;
  public naturalHeight = 100;
  public onload: ((e: { target: LoadingImage }) => void) | null = null;
  public onerror: (() => void) | null = null;
  public decode = decoded;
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

const settle = async (): Promise<void> => {
  await act(async () => {
    await vi.runAllTimersAsync();
  });
};

describe('StationLogo', () => {
  it('shows the lettermark until the image loads, then only the image', async () => {
    const { container, getByText } = render(<StationLogo src="/logo.png" initials="NR" />);
    expect(getByText('NR')).toBeVisible();
    await settle();
    expect(getByText('NR')).not.toBeVisible();
    expect(container.querySelector('img')).not.toBeNull();
  });

  it('keeps the lettermark when the image is broken or missing', async () => {
    fail = true;
    const { container, getByText, rerender } = render(
      <StationLogo src="/broken.png" initials="NR" />
    );
    await settle();
    expect(getByText('NR')).toBeVisible();
    expect(container.querySelector('img')).toBeNull();
    rerender(<StationLogo src={null} initials="KI" />);
    expect(container).toHaveTextContent('KI');
  });

  it('starts over for a new image', async () => {
    fail = true;
    const { getByText, rerender } = render(<StationLogo src="/a.png" initials="A" />);
    await settle();
    fail = false;
    rerender(<StationLogo src="/b.png" initials="B" />);
    await settle();
    expect(getByText('B')).not.toBeVisible();
  });
});
