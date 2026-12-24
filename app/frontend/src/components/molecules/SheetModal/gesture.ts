// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { Animated, PanResponder, type PanResponderGestureState } from 'react-native';
import { CURVE, MS } from '../../../ui/curves';
import { fromEdge } from '../../../ui/edgeSwipe';
import type { SheetVariant } from './variant';

// How far (px), or how fast (px/ms) at the end, a finger must pull a layer away to close it.
const CLOSE_DISTANCE = 110;
const CLOSE_SPEED = 0.5;

interface Setup {
  readonly variant: SheetVariant;
  // How far the layer travels between open and gone, in px.
  readonly size: number;
  readonly onClose: () => void;
  // Whether no other layer lies over it. In the app a sheet opened from another one hands its
  // touches to that one first (React's tree, not the windows'), and both would follow.
  readonly onTop: () => boolean;
}

const ease = (
  value: Animated.Value,
  toValue: number,
  duration: number,
  easing: typeof CURVE.ease
) => Animated.timing(value, { toValue, duration, easing, useNativeDriver: true });

// What the layer's responder answers, each with how far the finger has gone (gesture).
type Pull = (e: unknown, g: PanResponderGestureState) => boolean;
type Step = (e: unknown, g: PanResponderGestureState) => void;
type Moved = Pick<PanResponderGestureState, 'dx' | 'dy'>;
interface LayerHandlers {
  onMoveShouldSetPanResponderCapture: Pull;
  onMoveShouldSetPanResponder: Pull;
  onStartShouldSetPanResponder: () => boolean;
  onPanResponderTerminationRequest: Pull;
  onPanResponderMove: Step;
  onPanResponderRelease: Step;
  onPanResponderTerminate: () => void;
}

// A layer's motion: where it is between open (0) and gone (1), its dim with it, and a finger
// that pulls it away. A sheet follows a pull down, the drawer one to the left; the direction
// locks after a few pixels, so across stays a slider's or a tray's, and a list scrolled away
// from its top keeps the finger. Let go far or fast enough, it closes; otherwise it springs
// back.
export class LayerMotion {
  public readonly away = new Animated.Value(1);
  public readonly shade = new Animated.Value(0);
  // The responder's handlers, as their own object so a test can drive them with numbers.
  public readonly handlers: LayerHandlers = {
    // Asked on the way down, before a row's press or a list's scroll can take the finger:
    // a sheet follows a pull from anywhere on it, once its list (if any) is at its top.
    onMoveShouldSetPanResponderCapture: (_e, g) => this.claims(g),
    onMoveShouldSetPanResponder: (_e, g) => this.claims(g),
    // A touch nothing under it takes is the layer's from the start, so a pull on a blank
    // part of it (now playing's picture or title) goes somewhere.
    onStartShouldSetPanResponder: () => this.swipes(),
    // Only the way back from the edge may take the finger over.
    onPanResponderTerminationRequest: (_e, g) => fromEdge(g.x0),
    onPanResponderMove: (_e, g) => {
      if (this.pulls(g)) this.follow(this.along(g));
    },
    onPanResponderRelease: (_e, g) => {
      const a = this.pulls(g) ? this.along(g) : 0;
      const speed = this.drawer() ? -g.vx : g.vy;
      if (a > CLOSE_DISTANCE || (a > 30 && speed > CLOSE_SPEED)) {
        this.setup.onClose();
        return;
      }
      this.settle();
    },
    onPanResponderTerminate: () => {
      this.away.setValue(0);
      this.shade.setValue(1);
    },
  };

  public readonly pan = PanResponder.create(this.handlers);

  private atTop = true;
  private setup: Setup = {
    variant: 'sheet',
    size: 1,
    onClose: () => undefined,
    onTop: () => true,
  };

  // The layer's list says whether it stands at its top (SheetScroll).
  public readonly report = (top: boolean): void => {
    this.atTop = top;
  };

  // The web's (host.tsx): whether a touch that has moved this far pulls the layer toward
  // closing. Safari lets a move be cancelled only until a list under it starts to scroll,
  // so the page claims it from 2 px, before the responder's 8.
  public readonly pulling = (dx: number, dy: number): boolean =>
    this.swipes() && this.along({ dx, dy }) > 2 && this.pulls({ dx, dy });

  // A trackpad's (wheel.ts): two fingers have pulled the layer this far. It never says when
  // they let go, so the layer closes as soon as it is far enough; whether it did.
  public readonly tow = (dx: number, dy: number): boolean => {
    const a = this.along({ dx, dy });
    this.follow(a);
    if (a <= CLOSE_DISTANCE) return false;
    this.setup.onClose();
    return true;
  };

  // Springs back to where it stands open.
  public readonly settle = (): void => {
    Animated.parallel([
      ease(this.away, 0, MS.base, CURVE.enter),
      ease(this.shade, 1, MS.base, CURVE.enter),
    ]).start();
  };

  // Whether no other layer lies over this one.
  public readonly onTop = (): boolean => this.setup.onTop();

  public configure(setup: Setup): void {
    this.setup = setup;
  }

  // Comes in or leaves: a sheet slides on the enter curve, a page fades, a dialog pops, and
  // every exit runs on the exit curve; with less motion it is there or gone at once.
  public move(open: boolean, reduced: boolean): Animated.CompositeAnimation {
    const { variant } = this.setup;
    const quick = variant === 'page' || variant === 'dialog';
    const entry = variant === 'page' ? CURVE.ease : CURVE.enter;
    const curve = open ? entry : CURVE.exit;
    const coming = quick ? MS.base : MS.enter;
    const layer = open ? coming : MS.exit;
    const dim = open ? MS.enter : MS.exit;
    return Animated.parallel([
      ease(this.away, open ? 0 : 1, reduced ? 0 : layer, curve),
      ease(this.shade, open ? 1 : 0, reduced ? 0 : dim, curve),
    ]);
  }

  private follow(along: number): void {
    const a = Math.max(0, along) / this.setup.size;
    this.away.setValue(a);
    this.shade.setValue(Math.max(0, 1 - a));
  }

  private drawer(): boolean {
    return this.setup.variant === 'drawer';
  }

  private swipes(): boolean {
    const { variant, onTop } = this.setup;
    return (variant === 'sheet' || variant === 'full' || variant === 'drawer') && onTop();
  }

  // How far the finger has gone toward closing, and across that.
  private along(g: Moved): number {
    return this.drawer() ? -g.dx : g.dy;
  }

  private across(g: Moved): number {
    return this.drawer() ? g.dy : g.dx;
  }

  // Whether a touch the layer holds moves toward closing (across moves nothing).
  private pulls(g: Moved): boolean {
    return this.along(g) > Math.abs(this.across(g)) && (this.drawer() || this.atTop);
  }

  // Whether a move is a pull toward closing, once it is more than a twitch.
  private claims(g: PanResponderGestureState): boolean {
    if (!this.swipes()) return false;
    if (Math.abs(this.along(g)) < 8 && Math.abs(this.across(g)) < 8) return false;
    return this.pulls(g);
  }
}
