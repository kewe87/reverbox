#!/usr/bin/env python3
# SPDX-License-Identifier: MIT
"""What a Show's root filesystem needs for its rescue system: slotctl with "rescue no-wifi" and
/usr/local/sbin/techo5-rescue-now, so that the running system can go there by itself, and the line
T5_ROOTFS_KEY=arm-<board> in etc/techo5/device.conf, without which the rescue system refuses to reinstall it.

    python3 -B tools/rescue_rootfs.py check ROOTFS.tar.gz
    python3 -B tools/rescue_rootfs.py add ROOTFS.tar.gz OUT.tar.gz

A package made by taking an older root filesystem and replacing the daemon does not get new scripts or lines,
and nothing fails until the rescue system is needed. So every Show package is put through "add" and then
"check" (docs/rescue-show.md; tools/repack_show.py does both). check names what is missing or not this tree's
and exits 1. add writes OUT with both scripts as this tree has them, the line added where device.conf lacks it,
and everything else as it was.
"""
import gzip
import io
import os
import posixpath
import sys
import tarfile

LINUX = os.path.join(os.path.dirname(os.path.abspath(__file__)), 'linux')
# The line of a device.conf that tells the board: an older Show 8's names no rootfs key.
BOARDS = {'T5_BOARD=athena': 'athena', 'T5_ROOTFS_KEY=arm-cronos618': 'cronos618',
          'T5_ROOTFS_KEY=arm-checkers618': 'checkers618'}
# The line echod/internal/rescue asks of a root filesystem before it installs it.
KEYS = {'athena': 'T5_ROOTFS_KEY=arm-athena', 'cronos618': 'T5_ROOTFS_KEY=arm-cronos618',
        'checkers618': 'T5_ROOTFS_KEY=arm-checkers618'}
CONF = 'etc/techo5/device.conf'
SLOTCTL = 'usr/local/sbin/slotctl'
NOW = 'usr/local/sbin/techo5-rescue-now'


class Refused(Exception):
    pass


def clean(name):
    return posixpath.normpath(name).lstrip('/')


def source(path):
    with open(path, 'rb') as f:
        return f.read().replace(b'\r\n', b'\n')


def read(rootfs):
    """{name: (member, bytes)} of the files that matter here."""
    found = {}
    with tarfile.open(rootfs, 'r:gz') as t:
        for m in t:
            name = clean(m.name)
            if name in (CONF, SLOTCTL, NOW):
                found[name] = m, t.extractfile(m).read() if m.isfile() else None
    return found


def board_of(found):
    conf = (found.get(CONF, (None, None))[1] or b'').decode().split('\n')
    board = next((BOARDS[line] for line in BOARDS if line in conf), None)
    if board is None:
        raise Refused('not the root filesystem of a Show with a rescue system (%s)' % CONF)
    return board


def wanted(found):
    """{name: bytes} of the scripts a root filesystem of this board has."""
    board = board_of(found)
    return {SLOTCTL: source(os.path.join(LINUX, 'slotctl')),
            NOW: source(os.path.join(LINUX, board, 'overlay', *NOW.split('/')))}


def keyed(found):
    """The device.conf with the board's rootfs key, or None where it has it already."""
    board = board_of(found)
    lines = found[CONF][1].split(b'\n')
    key = KEYS[board].encode()
    others = [line for line in lines if line.startswith(b'T5_ROOTFS_KEY=') and line != key]
    if others:
        raise Refused('/%s names another rootfs key: %s' % (CONF, others[0].decode()))
    if key in lines:
        return None
    at = next(i for i, line in enumerate(lines) if BOARDS.get(line.decode()) == board)
    return b'\n'.join(lines[:at + 1] + [key] + lines[at + 1:])


def check(rootfs):
    """The complaints, none for a root filesystem that has everything."""
    found = read(rootfs)
    bad = []
    try:
        if keyed(found) is not None:
            bad.append('missing in /%s: %s' % (CONF, KEYS[board_of(found)]))
    except Refused as e:
        board_of(found)  # not a Show at all is no complaint but a refusal
        bad.append(str(e))
    for name, data in sorted(wanted(found).items()):
        member, have = found.get(name, (None, None))
        if have is None:
            bad.append('missing: /%s' % name)
        elif have != data:
            bad.append('not the one of this tree: /%s' % name)
        elif not member.mode & 0o100:
            bad.append('not executable: /%s' % name)
    return bad


def add(rootfs, out):
    if os.path.exists(out):
        raise Refused(out + ' exists')
    found = read(rootfs)
    want, conf = wanted(found), keyed(found)
    with gzip.open(rootfs, 'rb') as g:
        gnu = g.read(512)[257:265] == b'ustar  \0'
    part = out + '.part'
    try:
        with tarfile.open(rootfs, 'r:gz') as t, open(part, 'wb') as raw:
            with gzip.GzipFile(filename='', fileobj=raw, mode='wb', compresslevel=9, mtime=0) as gz:
                with tarfile.open(fileobj=gz, mode='w', format=tarfile.GNU_FORMAT if gnu else tarfile.PAX_FORMAT) as o:
                    left, like = dict(want), None

                    def put(m, data, mode):
                        m.type, m.linkname, m.size, m.mode = tarfile.REGTYPE, '', len(data), mode
                        m.pax_headers.pop('size', None)
                        o.addfile(m, io.BytesIO(data))

                    for m in t:
                        name = clean(m.name)
                        if name in left:
                            if name == SLOTCTL:
                                like = m.replace(deep=True)
                            put(m, left.pop(name), 0o755)
                        elif name == CONF and conf is not None:
                            put(m, conf, m.mode)
                        elif m.isfile():
                            o.addfile(m, t.extractfile(m))
                        else:
                            o.addfile(m)
                    if left:
                        if like is None:
                            raise Refused('the root filesystem has no /%s' % SLOTCTL)
                        for name in list(left):
                            m = like.replace(name=like.name[:-len(posixpath.basename(SLOTCTL))] + posixpath.basename(name))
                            put(m, left.pop(name), 0o755)
        bad = check(part)
        if bad:
            raise Refused('; '.join(bad))
        os.replace(part, out)
    finally:
        if os.path.exists(part):
            os.remove(part)


def main(argv):
    try:
        if len(argv) == 2 and argv[0] == 'check':
            bad = check(argv[1])
            for line in bad:
                print('rescue_rootfs: ' + line, file=sys.stderr)
            if bad:
                return 1
            print('rescue_rootfs: ok')
        elif len(argv) == 3 and argv[0] == 'add':
            add(argv[1], argv[2])
            print('rescue_rootfs: written ' + argv[2])
        else:
            sys.exit('usage: rescue_rootfs.py check ROOTFS.tar.gz | add ROOTFS.tar.gz OUT.tar.gz')
    except (Refused, OSError, tarfile.TarError) as e:
        sys.exit('rescue_rootfs: %s' % e)
    return 0


if __name__ == '__main__':
    sys.exit(main(sys.argv[1:]))
