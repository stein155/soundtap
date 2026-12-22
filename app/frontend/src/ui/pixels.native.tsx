// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// A picture's pixels in the app, which has no canvas to draw one on and read it back (the
// web's way, lib/artColor.ts): a photo or logo is made small natively and handed over as a
// PNG; an SVG (the demo's artwork, some logos) is drawn off screen by react-native-svg and
// read the same way. Small on purpose: what reads them (the wash colour, the blur) needs
// no detail.
import type * as Manipulator from 'expo-image-manipulator';
import { useEffect, useRef, useState, type ReactElement } from 'react';
import { View } from 'react-native';
import Svg, { parse, type JsxAST } from 'react-native-svg';
import { decodePng, fromBase64, type Pixels } from '../native/png';

// The width a picture is read at; its height follows its shape.
const READ_WIDTH = 96;

interface Drawing {
  ast: JsxAST;
  width: number;
  height: number;
  done: (png: string | null) => void;
}

// The SVGs waiting to be drawn, and the host that draws them (PixelHost) when it is there.
const queue: Drawing[] = [];
let wake: (() => void) | null = null;
let drawn = 0;

// The SVG's own shape, from its viewBox or its size: 1:1 when it gives neither.
function shapeOf(ast: JsxAST): number {
  const props = ast.props as { viewBox?: string; width?: string; height?: string };
  const box = props.viewBox?.split(/[\s,]+/u).map(Number);
  if (box && box.length === 4 && (box[2] ?? 0) > 0) return (box[3] ?? 0) / (box[2] ?? 1);
  const w = Number.parseFloat(props.width ?? '');
  const h = Number.parseFloat(props.height ?? '');
  return w > 0 && h > 0 ? h / w : 1;
}

async function svgPixels(uri: string): Promise<Pixels | null> {
  const res = await fetch(uri);
  if (!res.ok) return null;
  const ast = parse(await res.text());
  if (!ast) return null;
  const height = Math.max(1, Math.round(READ_WIDTH * shapeOf(ast)));
  const png = await new Promise<string | null>((done) => {
    queue.push({ ast, width: READ_WIDTH, height, done });
    wake?.();
  });
  return png ? decodePng(fromBase64(png)) : null;
}

// Loaded when first needed: a build of the app without the module reads no photos, but
// still starts.
async function bitmapPixels(uri: string): Promise<Pixels | null> {
  // eslint-disable-next-line @typescript-eslint/no-require-imports -- an import would load it at start
  const { manipulateAsync, SaveFormat } = require('expo-image-manipulator') as typeof Manipulator;
  const out = await manipulateAsync(uri, [{ resize: { width: READ_WIDTH } }], {
    format: SaveFormat.PNG,
    base64: true,
  });
  return out.base64 ? decodePng(fromBase64(out.base64)) : null;
}

const read = new Map<string, Promise<Pixels | null>>();

// The picture at `uri` as pixels, READ_WIDTH wide; null when it cannot be read. Read once
// per address.
export function readPixels(uri: string): Promise<Pixels | null> {
  let pixels = read.get(uri);
  if (!pixels) {
    const svg = /\.svg(?:[?#]|$)/iu.test(uri);
    pixels = (svg ? svgPixels(uri) : bitmapPixels(uri).catch(async () => svgPixels(uri))).catch(
      () => null
    );
    read.set(uri, pixels);
  }
  return pixels;
}

// One SVG drawn off screen until it is read.
function Draw({ job, onDone }: { readonly job: Drawing; readonly onDone: () => void }) {
  const [svg, setSvg] = useState<Svg | null>(null);
  const latest = useRef({ job, onDone });
  latest.current = { job, onDone };
  useEffect(() => {
    if (!svg) return undefined;
    // A frame after it is laid out, so its paths are there to be drawn.
    const frame = requestAnimationFrame(() => {
      const { job: drawn } = latest.current;
      svg.toDataURL(
        (png) => {
          drawn.done(png);
          latest.current.onDone();
        },
        { width: drawn.width, height: drawn.height }
      );
    });
    return () => cancelAnimationFrame(frame);
  }, [svg]);
  const { props, children } = job.ast;
  return (
    <Svg ref={setSvg} {...props} width={job.width} height={job.height}>
      {children}
    </Svg>
  );
}

// Where the SVGs are drawn: out of sight, once in the app (native/App.tsx).
export function PixelHost(): ReactElement {
  const [job, setJob] = useState<Drawing | null>(null);
  useEffect(() => {
    const next = () => setJob((current) => current ?? queue.shift() ?? null);
    wake = next;
    next();
    return () => {
      wake = null;
    };
  }, []);
  return (
    <View
      pointerEvents="none"
      aria-hidden
      style={{ position: 'absolute', left: -10000, top: 0, opacity: 0 }}
    >
      {job && (
        <Draw
          key={drawn}
          job={job}
          onDone={() => {
            drawn += 1;
            setJob(queue.shift() ?? null);
          }}
        />
      )}
    </View>
  );
}
