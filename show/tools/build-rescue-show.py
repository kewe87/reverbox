#!/usr/bin/env python3
# SPDX-License-Identifier: MIT
"""Builds the Echo Show's rescue package: what the boot loader checks and starts from the slot store.

The programs come out of a Show's root filesystem tarball, so they are the ones the release was made with (the
wpa_supplicant above all: the MT7668 boards need theirs), with the libraries they ask for and no others. The
result is rescue.tar.gz, byte for byte the same for the same inputs; cmd/mkrescue signs it:

    python3 tools/build-rescue-show.py --rootfs ROOTFS.tar.gz --program techo5-rescue -o rescue.tar.gz
    (cd echod && go run ./cmd/mkrescue -package rescue.tar.gz -version vX -key SEEDFILE -out DIR)

The package goes into /store/techo5-rescue on the device (docs/rescue-show.md).
"""
import argparse
import gzip
import io
import os
import posixpath
import struct
import sys
import tarfile

HERE = os.path.dirname(os.path.abspath(__file__))
SCRIPTS = os.path.join(HERE, 'linux', 'rescue-show')

# By name, looked for in the usual folders. The rescue system cannot do without the first ones.
REQUIRED = ('busybox', 'wpa_supplicant', 'wpa_cli')
OPTIONAL = ('e2fsck', 'iw', 'iptables-legacy', 'ip6tables-legacy')
FOLDERS = ('bin', 'sbin', 'usr/bin', 'usr/sbin')
# Loaded by name at run time, so nothing names them: taken whole. The firewall's matches: started from a running
# system its rules are still up, and the page's port has to be opened in them.
PLUGINS = ('usr/lib/xtables/',)
FILES = ('etc/ssl/certs/ca-certificates.crt',)
# busybox applets the program and the scripts call by name.
APPLETS = ('sh', 'mount', 'umount', 'ifconfig', 'route', 'killall', 'udhcpc', 'ntpd', 'ip', 'modprobe', 'insmod',
           'rmmod', 'grep', 'sed', 'cat', 'sleep', 'mkdir', 'mv', 'uname', 'cut')
# What goes with the program: the repository's NOTICE, and the license of each font the screen carries.
FONTS = 'echod/internal/rescue/panel/fonts/'
LICENSES = (('NOTICE', 'NOTICE'), ('OFL-Oxanium.txt', FONTS + 'oxanium/OFL.txt'),
            ('OFL-Inter.txt', FONTS + 'inter/OFL.txt'), ('OFL-JetBrainsMono.txt', FONTS + 'jetbrainsmono/OFL.txt'))
# t5-sigverify holds the package in memory and refuses a larger one (maxPackage).
MAX_PACKAGE = 48 << 20


class Refused(Exception):
    pass


def elf_needs(data):
    """(loader or None, [libraries]) of an ELF program; (None, []) for anything else."""
    if data[:4] != b'\x7fELF':
        return None, []
    wide = data[4] == 2
    end = '<' if data[5] == 1 else '>'
    if wide:
        phoff, = struct.unpack_from(end + 'Q', data, 32)
        phsize, phnum = struct.unpack_from(end + 'HH', data, 54)
    else:
        phoff, = struct.unpack_from(end + 'I', data, 28)
        phsize, phnum = struct.unpack_from(end + 'HH', data, 42)
    loads, dynamic, loader = [], None, None
    for i in range(phnum):
        at = phoff + i * phsize
        if wide:
            kind, _, offset, vaddr, _, size = struct.unpack_from(end + 'IIQQQQ', data, at)
        else:
            kind, offset, vaddr, _, size = struct.unpack_from(end + 'IIIII', data, at)
        if kind == 1:
            loads.append((vaddr, offset, size))
        elif kind == 2:
            dynamic = (offset, size)
        elif kind == 3:
            loader = data[offset:offset + size].rstrip(b'\0').decode()
    if dynamic is None:
        return loader, []
    step, fmt = (16, end + 'qQ') if wide else (8, end + 'iI')
    needed, strtab = [], None
    for at in range(dynamic[0], dynamic[0] + dynamic[1], step):
        tag, value = struct.unpack_from(fmt, data, at)
        if tag == 0:
            break
        if tag == 1:
            needed.append(value)
        elif tag == 5:
            strtab = value
    for vaddr, offset, size in loads:
        if strtab is not None and vaddr <= strtab < vaddr + size:
            base = offset + strtab - vaddr
            return loader, [data[base + n:data.index(b'\0', base + n)].decode() for n in needed]
    if needed:
        raise Refused('a program whose string table cannot be found')
    return loader, []


class Rootfs:
    def __init__(self, path):
        self.tar = tarfile.open(path, 'r:*')
        self.members = {}
        for m in self.tar.getmembers():
            name = posixpath.normpath(m.name).lstrip('/')
            self.members[name] = m

    def resolve(self, name):
        """(links passed on the way as {name: target}, final name) or None when there is no such file."""
        links = {}
        for _ in range(16):
            # A folder on the way may itself be a link.
            parts, at = name.split('/'), ''
            for i, part in enumerate(parts):
                at = posixpath.join(at, part)
                m = self.members.get(at)
                if m is not None and m.issym() and i < len(parts) - 1:
                    links[at] = m.linkname
                    target = m.linkname.lstrip('/') if m.linkname.startswith('/') else posixpath.join(posixpath.dirname(at), m.linkname)
                    name = posixpath.normpath(posixpath.join(target, *parts[i + 1:]))
                    break
            else:
                m = self.members.get(name)
                if m is None:
                    return None
                if m.issym():
                    links[name] = m.linkname
                    target = m.linkname.lstrip('/') if m.linkname.startswith('/') else posixpath.join(posixpath.dirname(name), m.linkname)
                    name = posixpath.normpath(target)
                    continue
                return links, name
        raise Refused('%s is a link that leads nowhere' % name)

    def read(self, name):
        m = self.members[name]
        if m.islnk():
            m = self.members[posixpath.normpath(m.linkname).lstrip('/')]
        return self.tar.extractfile(m).read()


def collect(rootfs):
    """{name: bytes} of the files and {name: target} of the links the rescue system takes out of rootfs."""
    files, links, queue = {}, {}, []

    def take(name, needed):
        found = rootfs.resolve(name)
        if found is None:
            if needed:
                raise Refused('the root filesystem has no %s' % name)
            return False
        way, final = found
        links.update(way)
        if final not in files:
            files[final] = rootfs.read(final)
            queue.append(final)
        return True

    for tool in REQUIRED + OPTIONAL:
        for folder in FOLDERS:
            if take(posixpath.join(folder, tool), False):
                break
        else:
            if tool in REQUIRED:
                raise Refused('the root filesystem has no %s' % tool)
    for name in FILES:
        take(name, True)
    for name in sorted(rootfs.members):
        m = rootfs.members[name]
        if name.startswith(PLUGINS) and (m.isfile() or m.issym() or m.islnk()):
            take(name, True)
    while queue:
        loader, libraries = elf_needs(files[queue.pop()])
        if loader:
            take(loader.lstrip('/'), True)
        for lib in libraries:
            for folder in ('lib', 'usr/lib'):
                if take(posixpath.join(folder, lib), False):
                    break
            else:
                raise Refused('the root filesystem has no library %s' % lib)
    return files, links


def check_program(data):
    """techo5-rescue: for 32-bit ARM, needing no loader."""
    if data[:4] != b'\x7fELF' or data[4:6] != b'\x01\x01' or struct.unpack_from('<H', data, 18)[0] != 40:
        raise Refused('the program is not one for 32-bit ARM (GOOS=linux GOARCH=arm GOARM=7)')
    if elf_needs(data)[0]:
        raise Refused('the program needs a dynamic loader; build it with CGO_ENABLED=0')


def open_lf(path):
    with open(path, 'rb') as f:
        return f.read().replace(b'\r\n', b'\n')


def script(name):
    return open_lf(os.path.join(SCRIPTS, name))


def package(rootfs, program):
    """The package's tarball."""
    check_program(program)
    r = Rootfs(rootfs)
    try:
        files, links = collect(r)
    finally:
        r.tar.close()
    modes = {name: 0o755 for name in files}
    for name in FILES:
        for n in list(modes):
            if n == name or n.startswith('etc/') or n.startswith('usr/share/'):
                modes[n] = 0o644
    files['start.sh'], modes['start.sh'] = script('start.sh'), 0o755
    files['usr/local/bin/techo5-rescue'], modes['usr/local/bin/techo5-rescue'] = program, 0o755
    files['usr/local/bin/rescue-ap-on'], modes['usr/local/bin/rescue-ap-on'] = script('rescue-ap-on'), 0o755
    for name, source in LICENSES:
        name = 'usr/share/licenses/techo5-rescue/' + name
        files[name], modes[name] = open_lf(os.path.join(HERE, os.pardir, *source.split('/'))), 0o644
    busybox = next(n for n in files if posixpath.basename(n) == 'busybox')
    for applet in APPLETS:
        name = 'bin/' + applet
        if name not in files and name != busybox:
            links[name] = '/' + busybox

    # The verifier takes only what is below a folder the tarball made itself, so every folder is named.
    folders = set()
    for name in list(files) + list(links):
        while posixpath.dirname(name):
            name = posixpath.dirname(name)
            if name not in links:
                folders.add(name)
    out = io.BytesIO()
    with tarfile.open(fileobj=out, mode='w', format=tarfile.USTAR_FORMAT) as t:
        for name in sorted(folders | set(files) | set(links)):
            h = tarfile.TarInfo(name)
            h.uid = h.gid = h.mtime = 0
            if name in files:
                h.size, h.mode = len(files[name]), modes[name]
                t.addfile(h, io.BytesIO(files[name]))
                continue
            if name in links:
                h.type, h.linkname, h.mode = tarfile.SYMTYPE, links[name], 0o777
            else:
                h.type, h.mode = tarfile.DIRTYPE, 0o755
            t.addfile(h)
    packed = gzip.compress(out.getvalue(), 9, mtime=0)
    if len(packed) > MAX_PACKAGE:
        raise Refused('the package is %d bytes, and the loader takes %d' % (len(packed), MAX_PACKAGE))
    return packed, len(out.getvalue())


def boot_package(sigverify):
    """What tools/linux/athena/update-init puts on a Show 8 that is already set up."""
    check_program(sigverify)
    linux = os.path.join(HERE, 'linux')
    files = {'init': (os.path.join(linux, 'athena', 'init'), 0o755),
             'rescue-loader.sh': (os.path.join(SCRIPTS, 'loader.sh'), 0o644)}
    out = io.BytesIO()
    with tarfile.open(fileobj=out, mode='w', format=tarfile.USTAR_FORMAT) as t:
        entries = [(name, open_lf(path), mode) for name, (path, mode) in files.items()]
        for name, data, mode in sorted(entries + [('t5-sigverify', sigverify, 0o755)]):
            h = tarfile.TarInfo(name)
            h.uid = h.gid = h.mtime = 0
            h.size, h.mode = len(data), mode
            t.addfile(h, io.BytesIO(data))
    return gzip.compress(out.getvalue(), 9, mtime=0), len(out.getvalue())


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument('--rootfs', help="a Show's root filesystem tarball")
    ap.add_argument('--program', help='techo5-rescue for 32-bit ARM, built with -tags reverbox')
    ap.add_argument('--boot', action='store_true', help="the Show 8's boot package instead: its /init, loader and check")
    ap.add_argument('--sigverify', help='with --boot: t5-sigverify for 32-bit ARM, built with -tags reverbox')
    ap.add_argument('-o', '--output', required=True)
    a = ap.parse_args(argv)
    if not (a.sigverify if a.boot else a.rootfs and a.program):
        ap.error('--rootfs and --program, or --boot and --sigverify')
    try:
        with open(a.sigverify if a.boot else a.program, 'rb') as f:
            program = f.read()
        packed, unpacked = boot_package(program) if a.boot else package(a.rootfs, program)
    except (Refused, OSError, tarfile.TarError) as e:
        sys.exit('build-rescue-show: %s' % e)
    with open(a.output + '.new', 'wb') as f:
        f.write(packed)
    os.replace(a.output + '.new', a.output)
    print('%s: %d bytes (%d unpacked)' % (a.output, len(packed), unpacked))


if __name__ == '__main__':
    main()
