#!/usr/bin/env python3
# SPDX-License-Identifier: MIT
"""A new Show package from an older one: the same root filesystem with a new daemon.

    python3 -B tools/repack_show.py BASE.tar.gz DAEMON OUT.tar.gz --version vX

BASE is a Show's root filesystem, DAEMON the echod built for it (the Reverbox edition: -tags reverbox).
The daemon is run to ask for its version, directly or with qemu-arm (--qemu names another one), and has to say
VERSION. OUT is BASE with the daemon and etc/techo5-release replaced, and with what the rescue system needs
(tools/rescue_rootfs.py, add and then check). Everything else is copied as it was, with its mode, owner and
mtime. Where anything fails there is no OUT.
"""
import argparse
import io
import os
import shutil
import subprocess
import sys
import tarfile
import tempfile
import time
import gzip

import rescue_rootfs

DAEMON = 'usr/local/bin/techo5'
RELEASE = 'etc/techo5-release'


class Refused(Exception):
    pass


def says(daemon, qemu=None):
    """The daemon's version line."""
    path = os.path.abspath(daemon)
    emulator = shutil.which(qemu or 'qemu-arm')
    command = [emulator, path, '--version'] if emulator else [path, '--version']
    try:
        run = subprocess.run(command, capture_output=True, text=True, timeout=60)
    except (OSError, subprocess.TimeoutExpired) as e:
        raise Refused('the daemon does not run here: %s' % e)
    lines = run.stdout.strip().split('\n')
    if run.returncode or not lines[0]:
        raise Refused('the daemon does not tell its version: %s' % (run.stderr.strip() or run.returncode))
    return lines[0].strip()


def replace(base, out, want, mtime):
    """OUT is BASE with the files of want {name: bytes} replaced."""
    with gzip.open(base, 'rb') as g:
        gnu = g.read(512)[257:265] == b'ustar  \0'
    left = dict(want)
    with tarfile.open(base, 'r:gz') as t, open(out, 'wb') as raw:
        with gzip.GzipFile(filename='', fileobj=raw, mode='wb', compresslevel=9, mtime=0) as gz:
            with tarfile.open(fileobj=gz, mode='w', format=tarfile.GNU_FORMAT if gnu else tarfile.PAX_FORMAT) as o:
                for m in t:
                    name = rescue_rootfs.clean(m.name)
                    if name in left:
                        if not m.isfile():
                            raise Refused('/%s is not a file in %s' % (name, base))
                        data = left.pop(name)
                        m.size, m.mtime = len(data), mtime
                        m.pax_headers.pop('size', None)
                        m.pax_headers.pop('mtime', None)
                        o.addfile(m, io.BytesIO(data))
                    elif m.isfile():
                        o.addfile(m, t.extractfile(m))
                    else:
                        o.addfile(m)
    if left:
        raise Refused('%s has no /%s' % (base, ', /'.join(sorted(left))))


def repack(base, daemon, out, version, qemu=None, now=None):
    if os.path.exists(out):
        raise Refused(out + ' exists')
    line = says(daemon, qemu)
    if version not in line.split():
        raise Refused('the daemon says "%s", not %s' % (line, version))
    now = int(time.time() if now is None else now)
    with open(daemon, 'rb') as f:
        binary = f.read()
    release = 'techo5 rootfs %s built %s, daemon %s\n' % (version, time.strftime('%Y-%m-%dT%H:%MZ', time.gmtime(now)), line)
    with tempfile.TemporaryDirectory(dir=os.path.dirname(os.path.abspath(out))) as d:
        swapped, ready = os.path.join(d, 'swapped.tar.gz'), os.path.join(d, 'ready.tar.gz')
        replace(base, swapped, {DAEMON: binary, RELEASE: release.encode()}, now)
        rescue_rootfs.add(swapped, ready)
        bad = rescue_rootfs.check(ready)
        if bad:
            raise Refused('; '.join(bad))
        os.replace(ready, out)


def main(argv):
    p = argparse.ArgumentParser(prog='repack_show.py')
    p.add_argument('base')
    p.add_argument('daemon')
    p.add_argument('out')
    p.add_argument('--version', required=True)
    p.add_argument('--qemu', help='the qemu-arm to run the daemon with')
    a = p.parse_args(argv)
    try:
        repack(a.base, a.daemon, a.out, a.version, a.qemu)
    except (Refused, rescue_rootfs.Refused, OSError, tarfile.TarError) as e:
        sys.exit('repack_show: %s' % e)
    print('repack_show: written ' + a.out)
    return 0


if __name__ == '__main__':
    sys.exit(main(sys.argv[1:]))
