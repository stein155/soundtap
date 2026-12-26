// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { afterEach, describe, expect, it, vi } from 'vitest';
import { NativeEventSource } from './eventSource';
import { must } from '../test/must';

type Fn = (e: { type: string; data?: string | null }) => void;

// react-native-sse: one connection each, which keeps all it read until it is closed.
const { FakeSSE } = vi.hoisted(() => {
  class Fake {
    public static all: Fake[] = [];
    public listeners: [string, Fn][] = [];
    public closed = false;
    public constructor() {
      Fake.all.push(this);
    }
    public addEventListener(type: string, fn: Fn) {
      this.listeners.push([type, fn]);
    }
    public removeAllEventListeners() {
      this.listeners = [];
    }
    public close() {
      this.closed = true;
    }
    public emit(type: string, data?: string) {
      for (const [t, fn] of this.listeners) if (t === type) fn({ type, data });
    }
  }
  return { FakeSSE: Fake };
});

vi.mock('react-native-sse', () => ({ default: FakeSSE }));

const conn = (i: number) => must(FakeSSE.all[i], `connection ${String(i)}`);

afterEach(() => {
  vi.useRealTimers();
  FakeSSE.all = [];
});

// An app left open for days held one connection, and with it every ping it had read.
describe('NativeEventSource', () => {
  it('moves to a fresh connection now and then, without the page noticing', () => {
    vi.useFakeTimers();
    const es = new NativeEventSource('http://speaker/api/events');
    const onerror = vi.fn();
    const onopen = vi.fn();
    const got: (string | null)[] = [];
    es.onerror = onerror;
    es.onopen = onopen;
    es.addEventListener('state', (e) => got.push(e.data));
    conn(0).emit('open');
    conn(0).emit('state', 'a');
    vi.advanceTimersByTime(30 * 60 * 1000);
    expect(FakeSSE.all).toHaveLength(2);
    conn(1).emit('open');
    expect(conn(0).closed).toBe(true);
    conn(1).emit('state', 'b');
    expect(got).toEqual(['a', 'b']);
    expect(es.readyState).toBe(NativeEventSource.OPEN);
    expect(onerror).not.toHaveBeenCalled();
    expect(onopen).toHaveBeenCalledTimes(1);
    // The connection now in use failing is the stream failing.
    conn(1).emit('error');
    expect(onerror).toHaveBeenCalledTimes(1);
    expect(es.readyState).toBe(NativeEventSource.CLOSED);
  });

  it('keeps the old connection when the fresh one does not open', () => {
    vi.useFakeTimers();
    const es = new NativeEventSource('http://speaker/api/events');
    const onerror = vi.fn();
    const got: (string | null)[] = [];
    es.onerror = onerror;
    es.addEventListener('state', (e) => got.push(e.data));
    conn(0).emit('open');
    vi.advanceTimersByTime(30 * 60 * 1000);
    conn(1).emit('error');
    expect(conn(1).closed).toBe(true);
    expect(conn(0).closed).toBe(false);
    conn(0).emit('state', 'still');
    expect(got).toEqual(['still']);
    expect(onerror).not.toHaveBeenCalled();
    es.close();
    expect(conn(0).closed).toBe(true);
    vi.advanceTimersByTime(60 * 60 * 1000);
    expect(FakeSSE.all).toHaveLength(2);
  });
});
