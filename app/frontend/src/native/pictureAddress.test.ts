// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { afterEach, beforeEach, expect, it, vi } from 'vitest';

vi.mock('../lib/origin', async () => import('../lib/origin.native'));

import { setGateway } from '../lib/origin';
import { pictureAddress } from './pictureAddress';

beforeEach(() => setGateway('http://192.168.1.20'));
afterEach(() => setGateway(''));

it('has the speaker fetch a logo that iOS refuses over plain http', () => {
  expect(pictureAddress('http://cdn.example.com/a b.svg?x=1&y=2', 'ios')).toBe(
    'http://192.168.1.20/api/logo?u=http%3A%2F%2Fcdn.example.com%2Fa%20b.svg%3Fx%3D1%26y%3D2'
  );
  expect(pictureAddress('HTTP://cdn.example.com:8000/a.png', 'ios')).toContain('/api/logo?u=');
});

it.each([
  'https://cdn.example.com/a.png',
  'http://192.168.1.30:8200/cover.jpg',
  'http://nas.local/cover.jpg',
  'http://nas/cover.jpg',
  'http://[fe80::1]/cover.jpg',
  'data:image/png;base64,AAAA',
])('loads %s straight from where it is', (uri) => {
  expect(pictureAddress(uri, 'ios')).toBe(uri);
});

it('puts the speaker in front of its own artwork', () => {
  expect(pictureAddress('/api/artwork?id=1', 'ios')).toBe('http://192.168.1.20/api/artwork?id=1');
});

it('leaves plain http to Android, which allows it', () => {
  expect(pictureAddress('http://cdn.example.com/a.png', 'android')).toBe(
    'http://cdn.example.com/a.png'
  );
});
