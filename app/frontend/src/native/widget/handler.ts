// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { WidgetTaskHandlerProps } from 'react-native-android-widget';
import { TAP } from './parts';
import { chosenSpeaker, forgetWidget } from './store';
import { redraw, refresh, tapButton, tapPreset, tapRefresh } from './update';

async function onTap(
  speaker: string,
  { clickAction, clickActionData }: WidgetTaskHandlerProps
): Promise<void> {
  if (clickAction === TAP.refresh) return tapRefresh(speaker);
  if (clickAction === TAP.button) return tapButton(speaker);
  const index = clickActionData?.['index'];
  if (clickAction === TAP.preset && typeof index === 'number') return tapPreset(speaker, index);
  return undefined;
}

// Everything Android tells about a widget comes here, also with the app closed: it was
// placed, resized, removed or tapped, or its half hour is over.
export async function onWidget(props: WidgetTaskHandlerProps): Promise<void> {
  const { widgetId } = props.widgetInfo;
  if (props.widgetAction === 'WIDGET_DELETED') return forgetWidget(widgetId);
  const speaker = await chosenSpeaker(widgetId);
  if (props.widgetAction === 'WIDGET_CLICK') return onTap(speaker, props);
  if (props.widgetAction === 'WIDGET_RESIZED') return redraw(speaker);
  // A new widget has something to show before the speaker has answered.
  if (props.widgetAction === 'WIDGET_ADDED') await redraw(speaker);
  return refresh(speaker);
}
