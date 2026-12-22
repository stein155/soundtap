// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Package btstandby handles the grace after a Bluetooth phone leaves.
package btstandby

import (
	"context"
	"log/slog"
	"time"

	"github.com/stein155/soundtap/app/internal/speakerstate"
)

const sourceBluetooth = "BLUETOOTH"

// WhenPhoneLeft is the hook for a phone that lost its link: when Bluetooth was the
// source then, and after the grace it is still that same selection (not another source the
// user picked meanwhile, and not a group this speaker follows), no phone is connected and
// no firmware install or network card update runs, the speaker goes to standby the way
// auto-off and the power key do. A timed-out link may also be recalled.
//
//nolint:gocognit,cyclop // cancellation and the final lookup must share the same selection
func WhenPhoneLeft(
	ctx context.Context, speaker *speakerstate.Speaker, connected func() (bool, bool), updating func() bool,
	grace time.Duration, log *slog.Logger,
) func(<-chan struct{}) func() {
	return func(back <-chan struct{}) func() {
		source, selection := speaker.SourceSelection()
		if source != sourceBluetooth {
			return nil
		}

		return func() {
			select {
			case <-ctx.Done():
				return
			case <-back:
				return
			case <-time.After(grace):
			}

			for {
				changed := speaker.Changed()

				currentSource, currentSelection := speaker.SourceSelection()
				if currentSource != source || currentSelection != selection {
					return
				}

				phoneConnected, known := connected()
				if known {
					if phoneConnected || updating() {
						return
					}

					break
				}

				select {
				case <-ctx.Done():
					return
				case <-back:
					return
				case <-changed:
				case <-time.After(time.Second):
				}
			}

			select {
			case <-back:
				return
			default:
			}

			log.Info("bluetooth: the phone disconnected, entering standby")

			err := speaker.EnterStandbyForSelection(ctx, sourceBluetooth, selection)
			if err != nil {
				log.Warn("standby after the phone left", "err", err)
			}
		}
	}
}
