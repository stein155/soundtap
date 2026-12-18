# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""Draws the desktop app's icon from the phone app's (app/frontend/assets/icon.png).

The phone's icon fills its square: iOS and Android round it themselves. macOS and Windows show
the picture as it is, so the desktop's gets the macOS shape: a rounded square of 824 on a
1024 canvas, with a soft shadow below. `npx tauri icon` then makes every size from it.

Usage: python3 icon.py <phone icon.png> <out.png>
"""

import sys

from PIL import Image, ImageDraw, ImageFilter

CANVAS = 1024
BODY = 824
RADIUS = 185
SHADOW_BLUR = 14
SHADOW_DROP = 10
SHADOW_ALPHA = 80


def main() -> None:
    """Write the desktop icon drawn from the phone icon named on the command line."""
    src, out = sys.argv[1], sys.argv[2]
    offset = (CANVAS - BODY) // 2
    # PIL draws a rectangle up to and including its last corner.
    box = (offset, offset, offset + BODY - 1, offset + BODY - 1)

    mask = Image.new("L", (CANVAS, CANVAS), 0)
    ImageDraw.Draw(mask).rounded_rectangle(box, RADIUS, fill=255)

    shadow = Image.new("RGBA", (CANVAS, CANVAS), (0, 0, 0, 0))
    shadow_mask = mask.point(lambda v: v * SHADOW_ALPHA // 255)
    dropped = shadow_mask.transform(
        shadow_mask.size,
        Image.Transform.AFFINE,
        (1, 0, 0, 0, 1, -SHADOW_DROP),
    )
    shadow.putalpha(dropped.filter(ImageFilter.GaussianBlur(SHADOW_BLUR)))

    body = Image.new("RGBA", (CANVAS, CANVAS), (0, 0, 0, 0))
    art = Image.open(src).convert("RGBA").resize((BODY, BODY), Image.Resampling.LANCZOS)
    body.paste(art, (offset, offset))
    body.putalpha(mask)

    Image.alpha_composite(shadow, body).save(out)


if __name__ == "__main__":
    main()
