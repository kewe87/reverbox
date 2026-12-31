#!/usr/bin/env python3
"""Draw every Reverbox picture the build carries, from two sources: the mark's geometry below, traced
from the project banner, and wordmark.png, the banner's lettering as cream on transparency.

    python3 logo/reverbox/make.py                 write the SVG, the daemon's pictures and the boot logos
    python3 logo/reverbox/make.py --banner B.png  first cut wordmark.png out of the banner again

Needs Pillow and numpy. The pictures are committed; nothing runs this during a build.
"""
import argparse
import math
import os
import struct
import zlib

import numpy as np
from PIL import Image

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.normpath(os.path.join(HERE, '..', '..'))

# Colors measured in the banner.
GROUND = (15, 42, 44)
CREAM = (244, 238, 223)
HOUSE = (255, 181, 71)
RINGS = ((222, 143, 60), (163, 115, 58), (102, 90, 53))

# The mark in banner pixels: a pentagon (the house), rounded by ROUND, and three lines at these
# distances outside it.
CX, HALF, BOTTOM, SHOULDER, APEX = 250.0, 53.75, 245.25, 186.5, 142.5
ROUND = 11.75
OFFSETS = (22.0, 50.0, 78.0)
STROKE = 11.25
CORE = [(CX - HALF, BOTTOM), (CX - HALF, SHOULDER), (CX, APEX), (CX + HALF, SHOULDER), (CX + HALF, BOTTOM)]

# The mark's outer edge.
EDGE = ROUND + OFFSETS[-1] + STROKE / 2
BOX = (CX - HALF - EDGE, APEX - EDGE, CX + HALF + EDGE, BOTTOM + EDGE)

# Where the lettering is in the banner.
WORD_CROP = (490, 111, 977, 184)

# The bootloader's wordmark slot (tools/linux/patch-lk-logo.py): the image size, and the bytes the
# slot holds in the bootloaders the installers know.
LK_SIZE = (315, 170)
SLOT = 6105
START_WIDTH = 203


def outline(distance):
    """SVG path of the line this far outside the house: straight edges with round corners."""
    n = len(CORE)
    normals = []
    for i in range(n):
        (ax, ay), (bx, by) = CORE[i], CORE[(i + 1) % n]
        length = math.hypot(bx - ax, by - ay)
        normals.append(((by - ay) / length, -(bx - ax) / length))  # outward: CORE goes clockwise
    d = []
    for i in range(n):
        (ax, ay), (bx, by) = CORE[i], CORE[(i + 1) % n]
        nx, ny = normals[i]
        start = (ax + nx * distance, ay + ny * distance)
        end = (bx + nx * distance, by + ny * distance)
        d.append('%s%.2f %.2f' % ('M' if i == 0 else 'A%.2f %.2f 0 0 1 ' % (distance, distance), *start))
        d.append('L%.2f %.2f' % end)
    first = (CORE[0][0] + normals[0][0] * distance, CORE[0][1] + normals[0][1] * distance)
    d.append('A%.2f %.2f 0 0 1 %.2f %.2fZ' % (distance, distance, *first))
    return ''.join(d)


def svg():
    hexed = lambda c: '#%02X%02X%02X' % c
    x0, y0, x1, y1 = BOX
    lines = ['<svg xmlns="http://www.w3.org/2000/svg" viewBox="%.2f %.2f %.2f %.2f">' % (x0, y0, x1 - x0, y1 - y0),
             '<path fill="%s" d="%s"/>' % (hexed(HOUSE), outline(ROUND))]
    for offset, color in zip(OFFSETS, RINGS):
        lines.append('<path fill="none" stroke="%s" stroke-width="%s" d="%s"/>'
                     % (hexed(color), STROKE, outline(ROUND + offset)))
    return '\n'.join(lines + ['</svg>']) + '\n'


def mark(height):
    """The mark as RGBA, height pixels high, antialiased by its distance to each edge."""
    x0, y0, x1, y1 = BOX
    k = height / (y1 - y0)
    width = math.ceil((x1 - x0) * k)
    px, py = np.meshgrid((np.arange(width) + 0.5) / k + x0, (np.arange(height) + 0.5) / k + y0)
    dist = np.full(px.shape, 1e9)
    inside = np.zeros(px.shape, bool)
    for i in range(len(CORE)):
        (ax, ay), (bx, by) = CORE[i], CORE[(i + 1) % len(CORE)]
        ex, ey = bx - ax, by - ay
        t = np.clip(((px - ax) * ex + (py - ay) * ey) / (ex * ex + ey * ey), 0, 1)
        dist = np.minimum(dist, np.hypot(px - ax - t * ex, py - ay - t * ey))
        if ey:
            inside ^= ((ay > py) != (by > py)) & (px < ex * (py - ay) / ey + ax)
    signed = np.where(inside, -dist, dist) - ROUND
    out = np.zeros(px.shape + (4,))
    layers = [(HOUSE, -signed * k)]
    layers += [(c, (STROKE / 2 - np.abs(signed - o)) * k) for o, c in zip(OFFSETS, RINGS)]
    for color, inward in layers:  # the layers never touch, so each takes its own pixels
        a = np.clip(inward + 0.5, 0, 1)
        on = a > 0
        out[on] = np.dstack([np.full(px.shape, v, float) for v in color] + [a * 255])[on]
    return Image.fromarray(np.rint(out).astype(np.uint8), 'RGBA')


def wordmark(width):
    """The lettering, width pixels wide."""
    src = Image.open(os.path.join(HERE, 'wordmark.png')).convert('RGBA')
    alpha = src.getchannel('A').resize((width, round(src.height * width / src.width)), Image.LANCZOS)
    out = Image.new('RGBA', alpha.size, CREAM + (0,))
    out.putalpha(alpha)
    return out


def cut_wordmark(banner):
    a = np.array(Image.open(banner).convert('RGB').crop(WORD_CROP)).astype(float)
    way = np.array(CREAM, float) - GROUND
    alpha = np.clip(((a - GROUND) @ way) / (way @ way), 0, 1)
    alpha[alpha < 0.04] = 0
    out = Image.new('RGBA', (a.shape[1], a.shape[0]), CREAM + (0,))
    out.putalpha(Image.fromarray(np.rint(alpha * 255).astype(np.uint8), 'L'))
    out.crop(out.getchannel('A').getbbox()).save(os.path.join(HERE, 'wordmark.png'), optimize=True)


def stacked(size, mark_top, mark_height, word_width, word_top, ground=(0, 0, 0, 0), middle=None):
    """The mark over the lettering, both centered on middle (the picture's own by default)."""
    out = Image.new('RGBA', size, ground)
    middle = size[0] / 2 if middle is None else middle
    for part, top in ((mark(mark_height), mark_top), (wordmark(word_width), word_top)):
        out.alpha_composite(part, (round(middle - part.width / 2), top))
    return out


def start_picture():
    """What the bootloader paints, on black, in the 16 colors that fit its slot."""
    img = stacked(LK_SIZE, 5, 118, 190, 134, ground=(0, 0, 0, 255))
    return img.convert('RGB').quantize(16, dither=Image.NONE).convert('RGBA')


def bundle(img):
    z = zlib.compress(img.tobytes('raw', 'BGRA'), 9)
    out = struct.pack('<III', 1, 12 + len(z), 12) + z
    if len(out) > SLOT:
        raise SystemExit('the boot logo is %d bytes, the slot holds %d' % (len(out), SLOT))
    return out + bytes(SLOT - len(out))


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument('--banner', help='cut wordmark.png out of this banner first')
    a = ap.parse_args()
    if a.banner:
        cut_wordmark(a.banner)

    assets = os.path.join(ROOT, 'echod', 'internal', 'feature', 'display', 'assets')
    brand = os.path.join(ROOT, 'echod', 'internal', 'lib', 'brand')
    for folder in (HERE, brand):
        with open(os.path.join(folder, 'reverbox-mark.svg'), 'w', newline='\n') as f:
            f.write(svg())

    start = start_picture()
    # The daemon keeps only the middle, START_WIDTH wide as TECHO5's is: the splash's arcs are centered
    # for that width and show beside it.
    left = (LK_SIZE[0] - START_WIDTH) // 2
    start.crop((left, 0, left + START_WIDTH, LK_SIZE[1])).save(os.path.join(assets, 'reverbox-start.png'), optimize=True)
    # The large mark: its middle where the splash's arcs start from (arcCenterX, arcCenterY), and
    # narrow enough that they start outside it.
    stacked((330, 276), 29, 152, 250, 210, middle=164).save(os.path.join(assets, 'reverbox.png'), optimize=True)
    stacked((660, 560), 0, 400, 600, 460).save(os.path.join(assets, 'reverbox-lockup.png'), optimize=True)
    wordmark(360).save(os.path.join(assets, 'reverbox-word.png'), optimize=True)

    slot = bundle(start)
    for name in ('cronos-reverbox.bin', 'athena-reverbox.bin'):
        with open(os.path.join(ROOT, 'tools', 'boot-logo', name), 'wb') as f:
            f.write(slot)
    print('bundle: %d bytes before padding to %d' % (struct.unpack_from('<I', slot, 4)[0], SLOT))


if __name__ == '__main__':
    main()
