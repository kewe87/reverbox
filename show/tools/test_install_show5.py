#!/usr/bin/env python3
# SPDX-License-Identifier: MIT
"""install-show5.py against a made-up Echo Show 5: a unit in TWRP that keeps its partitions in memory,
with real ext4 file systems in system and userdata, and notes every write.

    python tools/test_install_show5.py

Needs e2fsprogs (mke2fs, debugfs): on Windows the one in WSL. Optional, against real files:
T5_SHOW5_PACKAGE=<folder of a built checkers package>, T5_SHOW5_SYSTEM_IMAGE=<a raw Android system.img>.
"""
import base64
import gzip
import hashlib
import importlib.util
import io
import json
import os
import re
import shlex
import shutil
import struct
import subprocess
import sys
import tarfile
import tempfile
import unittest

sys.dont_write_bytecode = True
HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)


def load(name, file):
    spec = importlib.util.spec_from_file_location(name, os.path.join(HERE, file))
    module = importlib.util.module_from_spec(spec)
    sys.modules[name] = module
    spec.loader.exec_module(module)
    return module


m = load('install_show5', 'install-show5.py')
techo5lib = m.techo5lib

SERIAL = 'G090FAKE00000001'
MAC = '02:00:00:12:34:56'
SSID = 'Testnetz Nord'
# made anew each run: what the tests look for where it must not be
PASSWORD = os.urandom(8).hex()
KREL = '6.18.71-mt8163-show'
BUILD = '4242'
PANEL = 'st7701s_wsvga_dsi_vdo_checkers_st_kd_hsd'
MIB = 1048576
SIZES = {9: 4 * MIB, 10: MIB, 12: 48 * MIB, 16: 24 * MIB}
NAMES = {1: 'proinfo', 2: 'nvram', 3: 'protect1', 4: 'protect2', 5: 'lk', 6: 'tee1', 7: 'tee2', 8: 'MISC',
         9: 'boot', 10: 'recovery', 11: 'expdb', 12: 'system', 13: 'cache', 14: 'persist', 15: 'metadata',
         16: 'userdata'}


def sha(data):
    return hashlib.sha256(data).hexdigest()


# ------------------------------------------------------------------------------- Linux, for ext4 and sh

def lpath(path):
    """A path on this computer as the Linux that runs the shell names it."""
    if os.name != 'nt':
        return path
    path = os.path.abspath(path)
    return '/mnt/%s%s' % (path[0].lower(), path[2:].replace('\\', '/'))


def linux(script, check=True):
    cmd = (['wsl.exe', '-e'] if os.name == 'nt' else []) + ['sh', '-c', 'export PATH="$PATH:/usr/sbin:/sbin"; ' + script]
    r = subprocess.run(cmd, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
    out = r.stdout.decode('utf-8', 'replace')
    if check and r.returncode:
        raise AssertionError('%s\n%s%s' % (script, out, r.stderr.decode('utf-8', 'replace')))
    return out


def tree_tar(tree, path):
    """tree: {path: ('d'|'f'|'l', content, mode)}."""
    with tarfile.open(path, 'w') as t:
        for name in sorted(tree):
            kind, content, mode = tree[name]
            info = tarfile.TarInfo(name)
            info.mode = mode
            if kind == 'd':
                info.type = tarfile.DIRTYPE
                t.addfile(info)
            elif kind == 'l':
                info.type, info.linkname = tarfile.SYMTYPE, content
                t.addfile(info)
            else:
                info.size = len(content)
                t.addfile(info, io.BytesIO(content))


def tar_tree(path):
    tree = {}
    with tarfile.open(path) as t:
        for i in t:
            name = i.name[2:] if i.name.startswith('./') else i.name
            if name in ('', '.'):
                continue
            if i.isdir():
                tree[name] = ('d', None, i.mode)
            elif i.issym():
                tree[name] = ('l', i.linkname, i.mode)
            else:
                tree[name] = ('f', t.extractfile(i).read(), i.mode)
    return tree


def build_ext4(tree, size, label, options=''):
    with tempfile.TemporaryDirectory() as td:
        tar, img = os.path.join(td, 't.tar'), os.path.join(td, 'i.img')
        tree_tar(tree, tar)
        linux('set -e; d=$(mktemp -d); tar -xf %s -C "$d"; mke2fs -q -F -t ext4 %s -L %s -d "$d" %s %dk; rm -rf "$d"'
              % (shlex.quote(lpath(tar)), options, label, shlex.quote(lpath(img)), size // 1024))
        with open(img, 'rb') as f:
            return f.read()


def read_ext4(image):
    """The files of an image, as debugfs (not the installer's own reader) sees them."""
    with tempfile.TemporaryDirectory() as td:
        img, tar = os.path.join(td, 'i.img'), os.path.join(td, 't.tar')
        with open(img, 'wb') as f:
            f.write(image)
        linux('set -e; d=$(mktemp -d); debugfs -R "rdump / $d" %s >/dev/null 2>&1; tar -cf %s -C "$d" .; rm -rf "$d"'
              % (shlex.quote(lpath(img)), shlex.quote(lpath(tar))))
        return tar_tree(tar)


def label_of(image):
    return image[1144:1160].rstrip(b'\0').decode('latin-1')


def files(spec):
    """{path: bytes or ('l', target)} with the folders above them."""
    tree = {}
    for path, content in spec.items():
        parts = path.split('/')
        for i in range(1, len(parts)):
            tree['/'.join(parts[:i])] = ('d', None, 0o755)
        if isinstance(content, tuple):
            tree[path] = ('l', content[1], 0o777)
        else:
            tree[path] = ('f', content, 0o755 if '/bin/' in '/' + path or path.startswith('sbin/') else 0o644)
    return tree


# ------------------------------------------------------------------------------- the made-up files

def boot_image(kernel_text, ramdisk=b'', cmdline='console=tty0 bootopt=64S3,32N2,64N2 clk_ignore_unused',
               extra_kernel=b''):
    kernel = gzip.compress(kernel_text + extra_kernel, mtime=0)

    def pad(b):
        return b + b'\0' * (-len(b) % 2048)
    h = hashlib.sha1()
    for part in (kernel, ramdisk, b''):
        h.update(part)
        h.update(struct.pack('<I', len(part)))
    head = bytearray(2048)
    head[:8] = b'ANDROID!'
    struct.pack_into('<9I', head, 8, len(kernel), 0x40080000, len(ramdisk), 0x44000000, 0, 0, 0x40000100, 2048, 0)
    head[64:64 + len(cmdline)] = cmdline.encode()
    head[576:596] = h.digest()
    return bytes(head) + pad(kernel) + pad(ramdisk)


def cpio(entries):
    out = io.BytesIO()
    for i, (name, mode, data) in enumerate(entries + [('TRAILER!!!', 0, b'')]):
        n = name.encode() + b'\0'
        fields = (i + 1, mode, 0, 0, 1, 0, len(data), 0, 0, 0, 0, len(n), 0)
        out.write(b'070701' + b''.join(b'%08X' % v for v in fields) + n)
        out.write(b'\0' * (-(110 + len(n)) % 4))
        out.write(data + b'\0' * (-len(data) % 4))
    return out.getvalue()


def ramdisk(loader=True):
    entries = [('init', 0o100755, b'#!/bin/busybox sh\n'), ('board', 0o100644, b'checkers\n')]
    if loader:
        entries += [('sbin', 0o040755, b''), ('sbin/t5-sigverify', 0o100755, b'\x7fELF'),
                    ('lib/rescue-loader.sh', 0o100644, b'# loader\n')]
    return gzip.compress(cpio(entries), mtime=0)


def fpga_program():
    head = b'\xff\x00Lattice\x00 Part: iCE40UL1K-SWG16 '
    return (head + bytes(range(256)) * 122)[:30961]


class Release:
    """A signed package folder, as the release would lay it out."""

    def __init__(self, folder, seed, loader=True, pr2h=None):
        self.folder, self.seed = folder, seed
        os.makedirs(folder, exist_ok=True)
        table = m.BOARDS['checkers']['table']
        self.boot = boot_image(('Linux version %s (a@b) #%s SMP\0' % (KREL, BUILD)).encode(), ramdisk(loader))
        rootfs = {'sbin/init': ('l', '/bin/busybox'), 'bin/busybox': b'busybox',
                  'etc/techo5/device.conf': ('T5_ROOTFS_KEY=arm-checkers618\nKERNEL_UPDATE=1\n%s\n'
                                             % '\n'.join(table.conf_lines)).encode(),
                  'etc/techo5/kernel-release': KREL.encode() + b'\n',
                  'etc/techo5/kernel-build': BUILD.encode() + b'\n',
                  'usr/local/bin/techo5': b'daemon unit-4.9.sha256 arm-checkers618',
                  table.slot_boot: self.boot,
                  table.slot_boot + '.sha256': ('%s  boot-checkers.img\n' % sha(self.boot)).encode()}
        for part in table.parts:
            rootfs[part.replace('*', 'x')] = b'part h264_mp4toannexb hevc_mp4toannexb'
        for module in table.modules:
            rootfs['lib/modules/%s/%s' % (KREL, module)] = b'module'
        self.rootfs = 'reverbox-rootfs-checkers618-test.tar.gz'
        plain = os.path.join(folder, 'plain.tar')
        tree_tar(files(rootfs), plain)
        with open(plain, 'rb') as f:
            self.write(self.rootfs, gzip.compress(f.read(), 1, mtime=0))
        os.remove(plain)
        rescue = 'reverbox-show-rescue-checkers618'
        self.write(rescue + '.tar.gz', b'rescue package')
        said = json.dumps({'boards': ['checkers'], 'format': 1, 'kind': 'reverbox-rescue',
                           'sha256': sha(b'rescue package'), 'size': 14, 'version': 'v1'}).encode()
        self.write(rescue + '.manifest.json', said)
        self.write(rescue + '.manifest.json.sig', base64.b64encode(sign(seed, said)))
        self.assets = [rescue + '.tar.gz', rescue + '.manifest.json', rescue + '.manifest.json.sig']
        if pr2h:
            self.write(m.PR2H, pr2h)
            self.assets.append(m.PR2H)
        self.manifest()

    def write(self, name, data):
        with open(os.path.join(self.folder, name), 'wb') as f:
            f.write(data)

    def manifest(self):
        def entry(name):
            with open(os.path.join(self.folder, name), 'rb') as f:
                data = f.read()
            return {'url': 'https://example/download/v1/' + name, 'sha256': sha(data), 'size': len(data)}
        raw = json.dumps({'version': 'v1', 'rootfs': {'arm-checkers618': entry(self.rootfs)},
                          'assets': {n: entry(n) for n in self.assets}}).encode()
        self.write('manifest.json', raw)
        self.write('manifest.json.sig', base64.b64encode(sign(self.seed, raw)) + b'\n')


def public_point(point):
    x, y, z, _ = point
    inverse = pow(z, -1, techo5lib._P)
    x, y = x * inverse % techo5lib._P, y * inverse % techo5lib._P
    return (y | (x & 1) << 255).to_bytes(32, 'little')


def keypair(seed):
    """A throwaway ed25519 key from a seed: (scalar, prefix, public half)."""
    h = hashlib.sha512(seed).digest()
    a = int.from_bytes(h[:32], 'little') & ((1 << 254) - 8) | (1 << 254)
    return a, h[32:], public_point(techo5lib._point_mul(a, techo5lib._G))


def sign(seed, message):
    a, prefix, public = keypair(seed)
    r = int.from_bytes(hashlib.sha512(prefix + message).digest(), 'little') % techo5lib._L
    big_r = public_point(techo5lib._point_mul(r, techo5lib._G))
    k = int.from_bytes(hashlib.sha512(big_r + public + message).digest(), 'little') % techo5lib._L
    return big_r + ((r + k * a) % techo5lib._L).to_bytes(32, 'little')


def kaeru_expdb():
    kaeru = (hashlib.sha256(b'kaeru').digest() * 700)[:20000]
    return kaeru, kaeru + b'\0' * (64 * 1024 - len(kaeru))


def system_tree(wifi=True):
    """A system partition laid out as Android's system-as-root, the vendor files under system/vendor."""
    spec = {'vendor': ('l', '/system/vendor'), 'system/build.prop': b'ro.build=1\n',
            'system/vendor/build.prop': b'vendor\n',
            'system/vendor/firmware/wifi.cfg': b'RegP2pIfAtProbe 1\nOther 1\n',
            'system/vendor/firmware/mt7668_patch_e2_hdr.bin': b'patch' * 100,
            'system/vendor/etc/audio-algorithms/AFE.cfg': b'afe',
            'system/vendor/etc/audio-algorithms/EQ.cfg': b'eq',
            'system/vendor/etc/alias.cfg': ('l', 'audio-algorithms/EQ.cfg'),
            'system/vendor/lib64/libmtk_drvb.so': b'the 64-bit one, not wanted'}
    for lib in m.VIDEO_LIBS:
        spec['system/vendor/lib/' + lib] = ('lib ' + lib).encode()
    if wifi:
        spec['system/vendor/firmware/' + m.WIFI_RAM_CODE] = bytes(range(256)) * 2000
    for i in range(700):        # enough for the folder to get a hash index
        spec['system/app/file-with-a-long-enough-name-%04d' % i] = b'x'
    return files(spec)


# ------------------------------------------------------------------------------- the made-up unit

class Unit:
    """The adb the installer talks to. It knows only the commands the installer and the logo code send,
    and fails on any other. writes holds every one that changes something."""

    def __init__(self, parts, fw_env, product='checkers'):
        self.serial, self.product, self.fw_env = SERIAL, product, fw_env
        self.parts = dict(parts)        # device name -> bytes
        self.writes, self.commands = [], []
        self.vfs = {}                   # what is in /tmp
        self.mounted = {}               # mount point -> [device, tree, changed]
        self.offline = 0
        self.dead_on = None             # a command or push containing this cuts the cable
        self.dead = False
        self.booted = False
        self.truncate = None            # a device whose dump arrives short
        self.damage_boot = 0            # this many writes of boot arrive wrong
        self.encrypt_data = False
        self.cmdline = ('console=tty0 lcm=1-%s androidboot.serialno=%s androidboot.wifimac=%s'
                        % (PANEL, SERIAL, MAC))
        self.mount('/dev/block/mmcblk0p12', '/system_root')

    # what the installer calls
    def state(self):
        if self.offline:
            self.offline -= 1
            return ''
        return 'recovery'

    def reboot(self, target=None):
        self.writes.append('reboot %s' % (target or ''))
        for point in list(self.mounted):
            self.umount(point)
        self.offline = 1
        self.vfs = {}
        if target == 'recovery':
            if label_of(self.parts['mmcblk0p16'][:2048]) == 'userdata':
                self.mount('/dev/block/mmcblk0p16', '/data')
        else:
            self.booted = True

    def push(self, local, remote):
        self.cable(remote)
        with open(local, 'rb') as f:
            data = f.read()
        self.writes.append('push ' + remote)
        self.put(remote, data)

    def exec_out_to_file(self, command, path):
        args = shlex.split(command.replace('2>/dev/null', ''))
        assert args[0] == 'dd', command
        opts = dict(a.split('=', 1) for a in args[1:])
        data = self.read(opts['if'])
        bs = int(opts.get('bs', 512))
        data = data[int(opts.get('skip', 0)) * bs:]
        if 'count' in opts:
            data = data[:int(opts['count']) * bs]
        if self.truncate == self.device(opts['if']):
            data = data[:len(data) // 2]
        with open(path, 'wb') as f:
            f.write(data if not self.dead else b'')
        return 0

    def sh(self, command):
        if self.dead:
            return ''
        self.commands.append(command)
        try:
            self.cable(command)
        except m.Fail:
            return ''
        if command == 'getprop ro.twrp.version':
            return '3.7.0'
        if command == 'getprop ro.product.device':
            return self.product
        if command.startswith('for t in '):
            return ''
        if command.startswith('for f in /sys/class/block/'):
            return '/sys/class/block/mmcblk0p11/uevent'
        if command.startswith('grep -H . '):
            if 'uevent' in command:
                return '\n'.join('/sys/class/block/mmcblk0p%d/uevent:PARTNAME=%s' % (n, v) for n, v in NAMES.items())
            return '\n'.join('/sys/class/block/%s/size:%d' % (d, len(b) // 512) for d, b in self.parts.items())
        lex = shlex.shlex(command, posix=True, punctuation_chars=';&>')
        lex.whitespace_split = True
        out, args, ok, joiner = [], [], True, ';'
        for token in list(lex) + [';']:
            if token not in (';', '&&'):
                args.append(token)
                continue
            if joiner == ';' or ok:
                ok = self.one(args, out)
            args, joiner = [], token
        return '\n'.join(out).strip()

    # the unit's insides
    def cable(self, what):
        if self.dead_on and self.dead_on in what:
            self.dead, self.dead_on = True, None
        if self.dead:
            raise m.Fail('the cable is out')

    def device(self, path):
        hit = re.fullmatch(r'/dev/block/(mmcblk0[a-z0-9]*)', path)
        return hit.group(1) if hit else None

    def where(self, path):
        for point in sorted(self.mounted, key=len, reverse=True):
            if path == point or path.startswith(point + '/'):
                return self.mounted[point], path[len(point) + 1:]
        return None, path

    def put(self, path, data, mode=0o644):
        fs, name = self.where(path)
        if fs:
            fs[1][name], fs[2] = ('f', data, mode), True
        else:
            assert path.startswith('/tmp/'), 'a write to %s, which nothing is mounted at' % path
            self.vfs[path] = ('f', data, mode)

    def get(self, path):
        fs, name = self.where(path)
        return fs[1].get(name) if fs else self.vfs.get(path)

    def read(self, path):
        if self.device(path):
            return self.parts[self.device(path)]
        if path == '/proc/cmdline':
            return self.cmdline.encode()
        if path == '/proc/device-tree/version':
            return b'dvt\0'
        if path == '/proc/mounts':
            return ''.join('%s %s ext4 rw 0 0\n' % (v[0], k) for k, v in self.mounted.items()).encode()
        entry = self.get(path)
        assert entry and entry[0] == 'f', 'no file %s' % path
        return entry[1]

    def mount(self, device, point):
        image = self.parts[self.device(device)]
        assert image[1080:1082] == b'\x53\xef', 'mount of %s, which has no file system' % device
        self.mounted[point] = [device, read_ext4(image), False]

    def umount(self, point):
        if point not in self.mounted:
            return False
        device, tree, changed = self.mounted.pop(point)
        if changed:
            name = self.device(device)
            self.parts[name] = build_ext4(tree, len(self.parts[name]), label_of(self.parts[name][:2048]))
        return True

    def run_script(self, script, args):
        """A shell script from the unit's /tmp, run by a real sh with /data in a folder here."""
        fs, _ = self.where('/data')
        assert fs, '/data is not mounted'
        with tempfile.TemporaryDirectory() as td:
            tar, out = os.path.join(td, 'in.tar'), os.path.join(td, 'out.tar')
            tree_tar(fs[1], tar)
            text = script.decode().replace('/data/', '"$D"/').replace('-p /data ', '-p "$D" ')
            with open(os.path.join(td, 'script'), 'w', encoding='utf-8', newline='\n') as f:
                f.write(text)
            arg_files = []
            for i, a in enumerate(args):
                if a.startswith('/tmp/'):
                    with open(os.path.join(td, 'arg%d' % i), 'wb') as f:
                        f.write(self.read(a))
                    a = lpath(os.path.join(td, 'arg%d' % i))
                arg_files.append(shlex.quote(a))
            env = 'T5_FPGA_TEST=1 T5_FPGA_LEN=%d T5_FPGA_SHA=%s T5_FW_DIR="$D/techo5-linux/fw"' % self.fw_env
            said = linux('D=$(mktemp -d); export D; tar -xf %s -C "$D"; %s sh %s %s; r=$?; tar -cf %s -C "$D" .; '
                         'rm -rf "$D"; echo "rc=$r"' % (shlex.quote(lpath(tar)), env,
                                                        shlex.quote(lpath(os.path.join(td, 'script'))),
                                                        ' '.join(arg_files), shlex.quote(lpath(out))))
            fs[1].clear()
            fs[1].update(tar_tree(out))
            fs[2] = True
        return said.strip().endswith('rc=0'), said

    def one(self, args, out):
        redirect = None
        while '>' in args:
            i = args.index('>')
            if args[i - 1] == '2' and args[i + 1] == '/dev/null':
                del args[i - 1:i + 2]
            else:
                redirect = args[i + 1]
                del args[i:i + 2]
        cmd, rest = args[0], args[1:]
        if cmd == 'echo':
            if redirect is None:
                out.append(' '.join(rest))
            elif not redirect.startswith('/proc/'):
                self.writes.append('echo > ' + redirect)
                self.put(redirect, (' '.join(rest) + '\n').encode())
            return True
        if cmd == 'cat':
            out.append(self.read(rest[0]).decode('utf-8', 'replace'))
            return True
        if cmd == 'sha256sum':
            out.append('%s  %s' % (sha(self.read(rest[0])), rest[0]))
            return True
        if cmd == 'test':
            return False
        if cmd == 'grep':
            return re.search(rest[1].encode(), self.read(rest[2]), re.M) is not None
        if cmd == 'sync':
            return True
        if cmd == 'twrp':
            assert rest == ['format', 'data'], args
            self.writes.append('twrp format data')
            self.mounted.pop('/data', None)
            self.parts['mmcblk0p16'] = build_ext4({}, len(self.parts['mmcblk0p16']), 'userdata',
                                                  '-O encrypt' if self.encrypt_data else '')
            out.append('Done processing script file')
            return True
        self.writes.append(' '.join(args))
        if cmd == 'umount':
            points = [k for k, v in self.mounted.items() if rest[0] in (k, v[0])]
            return bool(points) and self.umount(points[0])
        if cmd == 'mount':
            self.mount(rest[-2], rest[-1])
            return True
        if cmd == 'mke2fs':
            device, label = rest[-1], rest[rest.index('-L') + 1]
            assert not any(v[0] == device for v in self.mounted.values()), 'mke2fs on a mounted partition'
            name = self.device(device)
            self.parts[name] = build_ext4({}, len(self.parts[name]), label)
            return True
        if cmd == 'mkdir':
            for path in (a for a in rest if a != '-p'):
                fs, name = self.where(path)
                if fs and name:
                    for i in range(1, len(name.split('/')) + 1):
                        fs[1].setdefault('/'.join(name.split('/')[:i]), ('d', None, 0o755))
                    fs[2] = True
            return True
        if cmd == 'rm':
            for path in (a for a in rest if not a.startswith('-')):
                fs, name = self.where(path)
                if fs:
                    for k in [k for k in fs[1] if k == name or k.startswith(name + '/')]:
                        del fs[1][k]
                        fs[2] = True
                else:
                    self.vfs.pop(path, None)
            return True
        if cmd == 'mv':
            fs, a = self.where(rest[0])
            b = self.where(rest[1])[1]
            for k in [k for k in fs[1] if k == a or k.startswith(a + '/')]:
                fs[1][b + k[len(a):]] = fs[1].pop(k)
            fs[2] = True
            return True
        if cmd == 'tar':
            archive, target = rest[1], rest[rest.index('-C') + 1]
            fs, folder = self.where(target)
            data = self.read(archive)
            assert rest[0] == ('-xzf' if data[:2] == b'\x1f\x8b' else '-xf'), args
            with tempfile.TemporaryDirectory() as td:
                path = os.path.join(td, 'a')
                with open(path, 'wb') as f:
                    f.write(data)
                for name, entry in tar_tree(path).items():
                    fs[1][folder + '/' + name] = entry
            fs[2] = True
            return True
        if cmd == 'dd':
            opts = dict(a.split('=', 1) for a in rest)
            data, bs = self.read(opts['if']), int(opts.get('bs', 512))
            if 'count' in opts:
                data = data[:int(opts['count']) * bs]
            device = self.device(opts['of'])
            assert device, args
            if device == 'mmcblk0p9' and self.damage_boot:
                self.damage_boot -= 1
                data = b'?' + data[1:]
            at = int(opts.get('seek', 0)) * bs
            old = self.parts[device]
            assert at + len(data) <= len(old), 'dd past the end of ' + device
            self.parts[device] = old[:at] + data + old[at + len(data):]
            return True
        if cmd == 'sh':
            ok, said = self.run_script(self.read(rest[0]), rest[1:])
            out.append(said)
            return ok
        raise AssertionError('the unit does not know: %r' % args)


class UI:
    def __init__(self, lang='de', ssid=SSID, confirm=True):
        self.lang, self.ssid, self.yes, self.said, self.asked = lang, ssid, confirm, [], []

    def say(self, text):
        self.said.append(text)

    def progress(self, step, steps, text):
        self.said.append(text)

    def confirm(self, question):
        self.asked.append(question)
        return self.yes

    def ask(self, question, default=''):
        return self.ssid if 'WLAN' in question or 'Wi-Fi' in question else 'Küche'

    def secret(self, question):
        return PASSWORD


class Console:
    unit = None

    def __init__(self, serial, ids):
        pass

    def run(self, command, wait=8):
        return 'slot=618- daemon=42-' if Console.unit.booted else None


# ------------------------------------------------------------------------------- the tests

class Base(unittest.TestCase):
    images = None

    @classmethod
    def originals(cls):
        """The unit's partitions as Fire OS left them; made once."""
        if Base.images is None:
            parts = {}
            for n in NAMES:
                parts['mmcblk0p%d' % n] = hashlib.sha256(b'part %d' % n).digest() * (SIZES.get(n, 65536) // 32)
            fire = boot_image(b'Linux version 4.9.0 #1 SMP\0', extra_kernel=b'\1' * 5000 + fpga_program())
            parts['mmcblk0p9'] = fire + b'\0' * (SIZES[9] - len(fire))
            parts['mmcblk0p11'] = kaeru_expdb()[1]
            parts['mmcblk0p12'] = build_ext4(system_tree(), SIZES[12], 'system')
            parts['mmcblk0boot0'] = b'\xaa' * 65536
            parts['mmcblk0boot1'] = b'\xbb' * 65536
            Base.images = parts
        return dict(Base.images)

    def setUp(self):
        self.td = tempfile.mkdtemp()
        self.addCleanup(shutil.rmtree, self.td, ignore_errors=True)
        self.seed = os.urandom(32)
        self.fpga = fpga_program()
        fw = (len(self.fpga), sha(self.fpga))
        self.patch(m.extract_fpga.KNOWN, 'i2s_to_spi_4ch_v193.bin', fw)
        kaeru = kaeru_expdb()[0]
        with open(m.show.LOGO_FILE, 'rb') as f:
            logo = f.read()
        self.entry = dict(offset=4096, length=len(kaeru), stock=sha(kaeru),
                          logo=sha(m.show.with_slot(kaeru, 4096, logo)))
        self.patch(m.show.LOGO_KAERU, 'checkers', (self.entry,))
        self.unit = Unit(self.originals(), fw)
        self.units = [(SERIAL, 'recovery', 'checkers')]
        self.fastboot, self.unlock = [], ''
        Console.unit = self.unit
        self.patch_attr(m, 'Adb', lambda serial, exe: self.unit)
        self.patch_attr(m, 'Console', Console)
        self.patch_attr(techo5lib, 'need', lambda exe, hint: None)
        self.patch_attr(techo5lib, 'adb_devices', lambda exe: self.units)
        self.patch_attr(m.show, 'fastboot_getvar', lambda fb, name: self.unlock)
        self.release = Release(os.path.join(self.td, 'packages'), self.seed)
        self.ui = UI()

    def patch(self, table, key, value):
        had, old = key in table, table.get(key)
        table[key] = value
        self.addCleanup(lambda: table.__setitem__(key, old) if had else table.pop(key))

    def patch_attr(self, obj, name, value):
        old = getattr(obj, name)
        setattr(obj, name, value)
        self.addCleanup(setattr, obj, name, old)

    def app(self, ui=None, work='work', packages=None):
        test = self

        class Under(m.Show5):
            key = base64.b64encode(keypair(test.seed)[2]).decode()
            STORE_SPARE, CHUNK_MB, BOOT_SECONDS, BOOT_EVERY, TWRP_EVERY = 0, 20, 2, 0.1, 0.01

            def _fastboot_serials(self):
                return test.fastboot

            def boot_check(self, path, table):
                # check-boot.py itself; of what it says about a made-up image, only the loader counts
                rc, out = super().boot_check(path, table)
                test.checked = out
                bad = [line for line in out.split('\n') if 'rescue loader' in line]
                return (1, '\n'.join(bad)) if bad else (0, '')

        return Under(ui or self.ui, os.path.join(self.td, work), packages=packages or self.release.folder)

    def refused(self, needle, call):
        before = dict(self.unit.parts)
        with self.assertRaises(m.Fail) as ctx:
            call()
        self.assertIn(needle, str(ctx.exception))
        self.assertEqual(self.unit.writes, [], 'something was written')
        self.assertEqual(before, self.unit.parts)

    def backups(self, work='work'):
        return os.path.join(self.td, work, 'backups', SERIAL)


class CheckTest(Base):
    def test_check_writes_nothing_and_reports(self):
        before = dict(self.unit.parts)
        result = self.app().check()
        self.assertTrue(result['ok'], self.ui.said)
        self.assertEqual(self.unit.writes, [])
        self.assertEqual(self.unit.parts, before)
        self.assertNotIn('Traceback', self.checked)
        saved = sorted(os.listdir(self.backups()))
        want = ['p%d-%s.img' % (n, v) for n, v in NAMES.items() if v not in ('cache', 'userdata')]
        self.assertEqual(saved, sorted(want + ['boot0.img', 'boot1.img', 'SHA256SUMS']))
        for name, device in (('p12-system.img', 'mmcblk0p12'), ('p9-boot.img', 'mmcblk0p9')):
            with open(os.path.join(self.backups(), name), 'rb') as f:
                self.assertEqual(f.read(), before[device])
        with open(result['report'], encoding='utf-8') as f:
            report = f.read()
        for private in (SERIAL, MAC, SSID, PASSWORD, self.td):
            self.assertNotIn(private, report)
        for needle in (PANEL, 'dvt', 'WLAN-Firmware: gefunden (system/vendor/firmware, 3)', 'kaeru sha256(20000)=',
                       'p12 system', 'Mikrofon-Programm (FPGA): gefunden (boot)', 'bekannter Stand'):
            self.assertIn(needle, report)

    def test_check_works_without_a_package(self):
        os.remove(os.path.join(self.release.folder, 'manifest.json'))
        result = self.app(UI('en')).check()
        self.assertFalse(result['ok'])
        self.assertEqual(result['missing'], ['install package'])
        self.assertEqual(self.unit.writes, [])

    def test_other_boards_are_left_alone(self):
        for product, name in (('cronos', 'Echo Show 5 (2. Gen)'), ('crown', 'Echo Show 8 (1. Gen)'), ('biscuit', 'biscuit')):
            self.unit.product = product
            app = self.app()
            for call in (app.check, app.install, app.restore):
                self.refused(name, call)
        self.assertEqual(self.unit.commands.count('grep -H . /sys/class/block/mmcblk0p*/uevent'), 0)

    def test_locked_bootloader(self):
        self.units, self.fastboot, self.unlock = [], [SERIAL], 'false'
        self.refused('gesperrt', self.app().install)
        self.unlock = 'true'
        self.refused('Fastboot-Modus', self.app().install)
        self.fastboot = []
        self.refused('Kein Echo Show', self.app().install)

    def test_missing_wifi_firmware(self):
        self.unit.mounted.clear()
        self.unit.parts['mmcblk0p12'] = build_ext4(system_tree(wifi=False), SIZES[12], 'system')
        self.refused('WLAN-Firmware', self.app().install)

    def test_missing_fpga_program(self):
        fire = boot_image(b'Linux version 4.9.0 #1 SMP\0')
        self.unit.parts['mmcblk0p9'] = fire + b'\0' * (SIZES[9] - len(fire))
        self.refused('FPGA', self.app().install)

    def test_wrong_signature(self):
        for name in ('manifest.json.sig', 'reverbox-show-rescue-checkers618.manifest.json.sig'):
            release = Release(os.path.join(self.td, 'bad-' + name), self.seed)
            release.write(name, base64.b64encode(sign(os.urandom(32), b'x')))
            if name != 'manifest.json.sig':
                release.manifest()
            self.refused('Signatur ist falsch', self.app(packages=release.folder).install)

    def test_changed_file(self):
        self.release.write(self.release.rootfs, b'something else')
        self.refused('fehlt oder ist besch', self.app().install)

    def test_boot_image_without_loader(self):
        release = Release(os.path.join(self.td, 'no-loader'), self.seed, loader=False)
        self.refused('no rescue loader', self.app(packages=release.folder).install)

    def test_too_little_room_here(self):
        app = self.app()
        app.free_bytes = lambda path: 10 * MIB
        self.refused('Zu wenig Platz', app.install)

    def test_short_dump(self):
        self.unit.truncate = 'mmcblk0p12'
        self.refused('unvollst', self.app().install)
        self.assertNotIn('p12-system.img', os.listdir(self.backups()))

    def test_old_unlock(self):
        self.unit.parts['mmcblk0p9'] = (b'\0' * 1024 + self.unit.parts['mmcblk0p9'])[:SIZES[9]]
        self.refused('Entsperr-Werkzeug', self.app().install)

    def test_said_no(self):
        self.ui.yes = False
        self.refused('Abgebrochen', self.app().install)


def accepted_by_init(test, parts):
    """sysinit-lib.sh on what system and userdata hold now: the store marker, a slot to boot, the firmware."""
    with open(os.path.join(HERE, 'linux', 'mt8163', 'kernel', 'sysinit', 'sysinit-lib.sh'), encoding='utf-8') as f:
        lib = f.read()
    for old, new in (('head -n 1 /board ', 'head -n 1 "$T"/board '), ('/store/', '$T/store/'), ('/run/fw', '$T/run/fw'),
                     ('/data/techo5-linux', '$T/data/techo5-linux'),
                     ('/sys/module/firmware_class/parameters/path', '$T/fwpath')):
        test.assertIn(old, lib)
        lib = lib.replace(old, new)
    with tempfile.TemporaryDirectory() as td:
        for name, content in (('store', parts['mmcblk0p12']), ('data', parts['mmcblk0p16']), ('lib', lib.encode())):
            with open(os.path.join(td, name), 'wb') as f:
                f.write(content)
        fpga = test.fpga
        script = '''set -u
T=$(mktemp -d); mkdir "$T/store" "$T/data"
debugfs -R "rdump / $T/store" %s >/dev/null 2>&1; debugfs -R "rdump / $T/data" %s >/dev/null 2>&1
echo checkers > "$T/board"
uname() { case "$1" in -v) echo "#%s SMP PREEMPT x";; *) echo %s;; esac; }
log() { :; }; beat() { :; }
. %s
SL_FPGA_LEN=%d; SL_FPGA_SHA=%s
[ -f "$T/store/.techo5-store" ] && echo marker
sl_choose_slot && echo "slot=$SL_SLOT_NAME" || echo "why=$SL_WHY"
sl_stage_fw "$T/store/slots/618" && echo firmware-rc=0 || echo firmware-rc=1
echo "fpga=$SL_FPGA"
ls "$T/run/fw" "$T/run/fw/mediatek"
cat "$T/run/fw/wifi.cfg"
[ "$(sha256sum < "$T/run/fw/$SL_FPGA_NAME" | cut -d' ' -f1)" = "$SL_FPGA_SHA" ] && echo fpga-bytes
rm -rf "$T"
''' % (shlex.quote(lpath(os.path.join(td, 'store'))), shlex.quote(lpath(os.path.join(td, 'data'))), BUILD, KREL,
            shlex.quote(lpath(os.path.join(td, 'lib'))), len(fpga), sha(fpga))
        with open(os.path.join(td, 'run.sh'), 'w', newline='\n') as f:
            f.write(script)
        out = linux('sh %s' % shlex.quote(lpath(os.path.join(td, 'run.sh'))))
    for needle in ('marker', 'slot=618', 'firmware-rc=0', 'fpga=ok', 'fpga-bytes', m.WIFI_RAM_CODE,
                   'RegP2pIfAtProbe 0', 'Other 1'):
        test.assertIn(needle, out)


class InstallTest(Base):
    def install(self, ui=None):
        self.ui = ui or self.ui
        app = self.app()
        self.assertEqual(app.install(), {'confirmed': True}, self.ui.said)
        return app

    def test_full_install(self):
        pr2h = b'bluetooth patch' * 50
        self.patch_attr(m, 'PR2H_SHA', sha(pr2h))
        self.release = Release(os.path.join(self.td, 'bt'), self.seed, pr2h=pr2h)
        before = self.originals()
        self.install()
        parts = self.unit.parts
        accepted_by_init(self, parts)
        self.assertEqual(label_of(parts['mmcblk0p12'][:2048]), 'techo5-store')
        store, data = read_ext4(parts['mmcblk0p12']), read_ext4(parts['mmcblk0p16'])
        self.assertEqual(store['slots/618.state'][1], b'good\n')
        self.assertEqual(store['slots/618/sbin/init'][:2], ('l', '/bin/busybox'))
        self.assertEqual(store['vendor/firmware/mediatek/' + m.PR2H][1], pr2h)
        self.assertEqual(store['vendor/etc/alias.cfg'][:2], ('l', 'audio-algorithms/EQ.cfg'))
        self.assertEqual(store['vendor/lib/libmtk_drvb.so'][1], b'lib libmtk_drvb.so')
        self.assertNotIn('slot618.tar.gz', store)
        self.assertNotIn('vendor.tar', store)
        rel = self.release.folder
        for name, source in (('rescue.tar.gz', '.tar.gz'), ('manifest.json', '.manifest.json'),
                             ('manifest.json.sig', '.manifest.json.sig')):
            with open(os.path.join(rel, 'reverbox-show-rescue-checkers618' + source), 'rb') as f:
                self.assertEqual(store['techo5-rescue/' + name][1], f.read())
        self.assertTrue(techo5lib.ed25519_verify(keypair(self.seed)[2], store['techo5-rescue/manifest.json'][1],
                                                 base64.b64decode(store['techo5-rescue/manifest.json.sig'][1])))
        self.assertEqual(data['techo5-linux/fw/i2s_to_spi_4ch_v193.bin'][1], self.fpga)
        self.assertEqual(data['misc/techo5/name'][1].decode(), 'Küche\n')
        self.assertIn('adopt-on-first-start', ' '.join(data))
        wpa = data['techo5-linux/wpa_supplicant.conf'][1].decode()
        self.assertIn('ssid=%s' % SSID.encode().hex(), wpa)
        self.assertNotIn(PASSWORD, wpa)
        derived = re.search(r'psk=([0-9a-f]{64})', wpa).group(1)
        for command in self.unit.commands:
            self.assertNotIn(derived, command)
        self.assertEqual(parts['mmcblk0p9'][:len(self.release.boot)], self.release.boot)
        # the logo went into its slot of expdb, and nothing else of expdb or any other partition changed
        with open(m.show.LOGOS['reverbox'][0], 'rb') as f:
            logo = f.read()
        self.assertEqual(parts['mmcblk0p11'], m.show.with_slot(before['mmcblk0p11'], 4096, logo))
        for name in before:
            if name not in ('mmcblk0p9', 'mmcblk0p11', 'mmcblk0p12', 'mmcblk0p16'):
                self.assertEqual(parts[name], before[name], name)
        written = [w for w in self.unit.writes if w.startswith('dd ')]
        self.assertTrue(all(re.search(r'of=/dev/block/mmcblk0p(9|11) ', w) for w in written), written)
        # boot after everything else but the logo
        order = [i for i, w in enumerate(self.unit.writes) if 'of=/dev/block/mmcblk0p9 ' in w]
        self.assertGreater(order[0], max(i for i, w in enumerate(self.unit.writes) if w.startswith(('sh /tmp', 'mke2fs'))))

    def test_unknown_kaeru_and_wifi_later(self):
        self.patch(m.show.LOGO_KAERU, 'checkers', (dict(self.entry, stock='0' * 64, logo='1' * 64),))
        before = self.unit.parts['mmcblk0p11']
        self.install(UI('en', ssid=''))
        self.assertEqual(self.unit.parts['mmcblk0p11'], before)
        self.assertIn('unknown build', ' '.join(self.ui.said))
        data = read_ext4(self.unit.parts['mmcblk0p16'])
        self.assertIn('misc/techo5/firstrun', data)
        self.assertNotIn('misc/techo5/name', data)
        accepted_by_init(self, self.unit.parts)

    def test_encrypted_userdata_is_made_again(self):
        self.unit.encrypt_data = True
        self.install()
        self.assertEqual(struct.unpack_from('<I', self.unit.parts['mmcblk0p16'], 1120)[0] & 0x30000, 0)
        accepted_by_init(self, self.unit.parts)

    def test_stopped_after_formatting_then_again_then_back(self):
        before = self.originals()
        self.unit.dead_on = 'slot618.tar.gz'
        with self.assertRaises(m.Fail):
            self.app().install()
        self.assertEqual(label_of(self.unit.parts['mmcblk0p12'][:2048]), 'techo5-store')
        self.assertEqual(self.unit.parts['mmcblk0p9'], before['mmcblk0p9'])
        with open(os.path.join(self.backups(), 'p12-system.img'), 'rb') as f:
            self.assertEqual(f.read(), before['mmcblk0p12'])
        self.unit.dead = False
        self.install()
        accepted_by_init(self, self.unit.parts)
        self.app().restore()
        self.assertEqual(self.unit.parts['mmcblk0p9'], before['mmcblk0p9'])
        self.assertEqual(self.unit.parts['mmcblk0p12'], before['mmcblk0p12'])
        self.assertIn('Alle Daten', self.ui.asked[-1])
        # expdb keeps the logo; checking again keeps the copy from before it
        self.assertTrue(self.app().check()['ok'])
        kept = [n for n in os.listdir(self.backups()) if n.startswith('p11-expdb.img.old-')]
        with open(os.path.join(self.backups(), kept[0]), 'rb') as f:
            self.assertEqual(f.read(), before['mmcblk0p11'])

    def test_backup_gone_after_a_stop(self):
        self.unit.dead_on = 'slot618.tar.gz'
        with self.assertRaises(m.Fail):
            self.app().install()
        self.unit.dead = False
        os.remove(os.path.join(self.backups(), 'p12-system.img'))
        self.unit.writes = []
        self.refused('unvollst', self.app().install)
        self.refused('Keine vollst', self.app().restore)

    def test_reverbox_without_its_backup_here(self):
        self.install()
        self.unit.writes = []
        self.refused('schon Reverbox', self.app(work='other-computer').install)

    def test_boot_that_writes_wrong(self):
        before = self.unit.parts['mmcblk0p9']
        self.unit.damage_boot = 2
        with self.assertRaises(m.Fail) as ctx:
            self.app().install()
        self.assertIn('wurde zur', str(ctx.exception))
        self.assertEqual(self.unit.parts['mmcblk0p9'], before)


class RealFilesTest(Base):
    @unittest.skipUnless(os.environ.get('T5_SHOW5_PACKAGE'), 'T5_SHOW5_PACKAGE is not set')
    def test_built_package(self):
        """The built files through every check, check-boot.py unfiltered. The release manifest, which
        the build does not make, is signed with a throwaway key; the rescue package keeps its own."""
        built = os.environ['T5_SHOW5_PACKAGE']
        folder = os.path.join(self.td, 'real')
        os.makedirs(folder)
        rescue = 'reverbox-show-rescue-checkers618'
        rootfs = [n for n in os.listdir(built) if n.startswith('reverbox-rootfs-checkers618-')][0]
        shutil.copy(os.path.join(built, rootfs), folder)
        for source, name in (('rescue.tar.gz', '.tar.gz'), ('manifest.json', '.manifest.json'),
                             ('manifest.json.sig', '.manifest.json.sig')):
            shutil.copy(os.path.join(built, 'rescue-signed', source), os.path.join(folder, rescue + name))
        release = Release.__new__(Release)
        release.folder, release.seed, release.rootfs = folder, self.seed, rootfs
        release.assets = [rescue + end for end in ('.tar.gz', '.manifest.json', '.manifest.json.sig')]
        release.manifest()
        app = m.Show5(self.ui, os.path.join(self.td, 'work'), packages=folder)
        app.key = base64.b64encode(keypair(self.seed)[2]).decode()
        signed = m.Packages.signed
        real = base64.b64decode(m.RELEASE_KEY)

        def either(packages, raw, sig):
            return signed(packages, raw, sig) or techo5lib.ed25519_verify(real, raw, base64.b64decode(sig))
        self.patch_attr(m.Packages, 'signed', either)
        app.board = m.BOARDS['checkers']
        package = app._package()
        with open(os.path.join(built, 'boot-checkers.img'), 'rb') as f:
            self.assertEqual(package['boot_sha'], sha(f.read()))
        with open(os.path.join(built, 'checkers-reverbox.bin'), 'rb') as f:
            self.assertEqual(sha(f.read()), m.show.LOGOS['reverbox'][1])
        print('\nreal package: version %s, %d MiB unpacked' % (package['version'], package['unpacked'] // MIB))

    @unittest.skipUnless(os.environ.get('T5_SHOW5_SYSTEM_IMAGE'), 'T5_SHOW5_SYSTEM_IMAGE is not set')
    def test_real_system_image(self):
        vendor = m.Vendor(os.environ['T5_SHOW5_SYSTEM_IMAGE'])
        self.addCleanup(vendor.fs.close)
        self.assertTrue(vendor.firmware and vendor.audio and vendor.root)
        self.assertEqual(len(vendor.libs), 3)
        out = os.path.join(self.td, 'vendor.tar')
        size = vendor.write_tar(out)
        with tarfile.open(out) as t:
            names = t.getnames()
        self.assertIn('firmware/' + m.WIFI_RAM_CODE, names)
        print('\nreal system image: %s, %s, %d members, %d MiB' % (vendor.firmware, vendor.audio, len(names),
                                                                  size // MIB))


if __name__ == '__main__':
    unittest.main(verbosity=2)
