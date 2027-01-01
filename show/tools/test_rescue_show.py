#!/usr/bin/env python3
# SPDX-License-Identifier: MIT
"""The Echo Show's rescue loader, the two inits' hooks, the package builder and the access point script.

Needs a Linux sh and setsid; the tests with a real signed package need Go too (GO names it, else "go").
mount, umount and killall are stand-ins that only note that they were asked.

    python3 -B tools/test_rescue_show.py
"""
import base64
import importlib.util
import io
import os
import shutil
import struct
import subprocess
import sys
import tarfile
import tempfile
import time
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
ECHOD = os.path.join(HERE, '..', 'echod')
LINUX = os.path.join(HERE, 'linux')
SHOW = os.path.join(LINUX, 'rescue-show')
SYSINIT = os.path.join(LINUX, 'mt8163', 'kernel', 'sysinit', 'init')
ATHENA = os.path.join(LINUX, 'athena', 'init')
GO = os.environ.get('GO') or shutil.which('go')

spec = importlib.util.spec_from_file_location('build_rescue_show', os.path.join(HERE, 'build-rescue-show.py'))
build = importlib.util.module_from_spec(spec)
spec.loader.exec_module(build)


def text(path):
    with open(path, 'rb') as f:
        return f.read().replace(b'\r\n', b'\n').decode()


def between(path, start, end):
    """The lines of a script from the one that starts with start to before the one that starts with end."""
    lines = text(path).split('\n')
    a = next(i for i, line in enumerate(lines) if line.startswith(start))
    b = next(i for i, line in enumerate(lines) if i > a and line.startswith(end))
    return '\n'.join(lines[a:b]) + '\n'


def write(path, data, mode=0o644):
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, 'wb') as f:
        f.write(data.encode() if isinstance(data, str) else data)
    os.chmod(path, mode)


@unittest.skipUnless(os.name == 'posix' and shutil.which('setsid'), 'needs a Linux sh and setsid')
class Shell(unittest.TestCase):
    def setUp(self):
        self.d = tempfile.mkdtemp(prefix='t5-rescue-show-')
        self.addCleanup(shutil.rmtree, self.d, True)
        self.calls = self.path('calls')
        for name in ('mount', 'umount', 'killall', 'rmmod', 'modprobe', 'ifconfig', 'iw'):
            write(self.path('fake', name), '#!/bin/sh\necho "%s $*" >> "%s"\n' % (name, self.calls), 0o755)
        write(self.path('lib', 'loader.sh'), text(os.path.join(SHOW, 'loader.sh')))
        os.makedirs(self.path('store'))
        write(self.path('mounts'), '')

    def path(self, *names):
        return os.path.join(self.d, *names)

    def sh(self, script, **env):
        full = dict(os.environ, PATH=self.path('fake') + ':' + os.environ['PATH'], **env)
        began = time.time()
        r = subprocess.run(['sh', '-c', script], env=full, capture_output=True, text=True, timeout=60)
        r.took = time.time() - began
        return r

    def asked_for(self):
        return text(self.calls) if os.path.exists(self.calls) else ''

    def loader(self, script, **env):
        head = ('T5R_BOARD=athena T5R_STORE=%s T5R_DIR=%s T5R_MOUNTS=%s T5R_VERIFY=%s\n. %s\n' % (
            self.path('store'), self.path('run'), self.path('mounts'), env.pop('VERIFY', self.path('verify')), self.path('lib', 'loader.sh')))
        return self.sh(head + script, **env)

    def fake_package(self, verify):
        """A package whose check is the script given: for what a real verifier never does, such as hanging."""
        for name in ('manifest.json', 'manifest.json.sig', 'rescue.tar.gz'):
            write(self.path('store', 'techo5-rescue', name), 'x')
        write(self.path('verify'), '#!/bin/sh\n' + verify, 0o755)

    def starting(self, start):
        self.fake_package('[ "$1" = held ] && exit 1\nprintf "%%s" \'%s\' > "$5/start.sh"\n' % start)


class Loader(Shell):
    def test_without_a_package_nothing_is_done(self):
        write(self.path('verify'), '#!/bin/sh\necho verify >> %s\n' % self.calls, 0o755)
        write(self.path('store', 'rescue'), '')
        r = self.loader('t5r_try x; echo $?; t5r_asked; echo $?')
        self.assertEqual((r.stdout, r.stderr), ('1\n1\n', ''))
        self.assertEqual(self.asked_for(), '')
        self.assertFalse(os.path.exists(self.path('run')))
        self.assertTrue(os.path.exists(self.path('store', 'rescue')), 'the marker was taken by nobody')

    def test_a_check_that_hangs_is_ended(self):
        self.fake_package('sleep 30\n')
        r = self.loader('t5r_try x; echo "got $?"', T5R_CHECK_LIMIT='2')
        self.assertIn('got 1', r.stdout)
        self.assertIn('did not finish', r.stdout)
        self.assertLess(r.took, 15)
        self.assertIn('umount %s' % self.path('run'), self.asked_for())

    def test_a_start_that_hangs_is_ended_and_the_beat_goes_on(self):
        self.starting('echo $$ > %s; sleep 30' % self.path('pid'))
        r = self.loader('beat() { echo b >> %s; }; T5R_BEAT=beat; t5r_try x; echo "got $?"' % self.path('beats'), T5R_UP_LIMIT='3')
        self.assertIn('got 1', r.stdout)
        self.assertIn('did not come up', r.stdout)
        self.assertLess(r.took, 20)
        self.assertGreaterEqual(len(text(self.path('beats')).split()), 3)
        time.sleep(0.3)
        self.assertFalse(os.path.exists('/proc/%s' % text(self.path('pid')).strip()), 'it still runs')

    def test_a_start_that_ends_early(self):
        self.starting('echo broken >&2; exit 1')
        r = self.loader('t5r_try x; echo "got $?"')
        self.assertIn('got 1', r.stdout)
        self.assertIn('before it was up: broken', r.stdout)

    def test_a_good_start_is_waited_for(self):
        self.starting('echo "$1 $T5R_BOARD" > %s; : > "${0%%/*}/ready"; sleep 2' % self.path('got'))
        r = self.loader('t5r_try why_asked; echo "got $?"; t5r_wait; echo after')
        self.assertIn('got 0', r.stdout)
        self.assertTrue(r.stdout.endswith('after\n'), r.stdout)
        self.assertEqual(text(self.path('got')), 'why_asked athena\n')
        self.assertGreaterEqual(r.took, 2)

    def test_asked_by_marker_and_keys(self):
        self.fake_package('[ "$1" = held ] && [ -e %s ] && exit 0\nexit 1\n' % self.path('keys'))
        ask = 't5r_asked; echo "$? $T5R_REASON"'
        self.assertEqual(self.loader(ask).stdout, '1 \n')
        write(self.path('keys'), '')
        self.assertEqual(self.loader(ask).stdout, '0 why_asked\n')
        os.remove(self.path('keys'))
        write(self.path('store', 'rescue'), '')
        self.assertEqual(self.loader(ask).stdout, '0 why_asked\n')
        write(self.path('store', 'rescue'), 'why_no_wifi\n')
        self.assertEqual(self.loader(ask + '; t5r_take_marker').stdout, '0 why_no_wifi\n')
        self.assertFalse(os.path.exists(self.path('store', 'rescue')), 'the marker stays for the next start')
        calls = self.asked_for()
        self.assertLess(calls.index('remount,rw'), calls.index('remount,ro'))


class Hooks(Shell):
    """The lines the two inits gained, run by themselves: without a package they change nothing, with a broken or
    missing loader the boot goes on."""

    def sysinit(self, choose, loader=True, board='cronos'):
        hook = between(SYSINIT, '# The rescue system (', '# The slot:')
        slot = between(SYSINIT, 'if ! sl_choose_slot; then', '[ -z "$SL_CHOICE" ]')
        script = hook.replace('/lib/rescue-loader.sh', self.path('lib', 'loader.sh') if loader else self.path('none'))
        stubs = ('BAKED_BOARD=%s SL_WHY=why\nlog() { echo "log $*"; }\nbeat() { :; }\n'
                 'fail() { echo "fail $*"; exit 3; }\nsl_choose_slot() { echo choose; %s; }\n' % (board, choose))
        env = {'T5R_PKG': self.path('store', 'techo5-rescue'), 'T5R_DIR': self.path('run'), 'T5R_VERIFY': self.path('verify'),
               'T5R_MOUNTS': self.path('mounts'), 'T5R_MARKER': self.path('store', 'rescue'), 'T5R_TRACE': self.path('trace')}
        return self.sh(stubs + script + slot + 'echo booted\n', **env)

    def test_the_show5_boot_without_a_package_is_the_one_from_before(self):
        write(self.path('verify'), '#!/bin/sh\necho verify >> %s\n' % self.calls, 0o755)
        write(self.path('store', 'rescue'), '')
        before = {True: (0, 'choose\nbooted\n'), False: (3, 'choose\nfail why\n')}
        for slot, (code, out) in before.items():
            for loader in (True, False):
                r = self.sysinit('return 0' if slot else 'return 1', loader=loader)
                self.assertEqual((r.returncode, r.stdout, r.stderr), (code, out, ''), (slot, loader))
        self.assertEqual(self.asked_for(), '')

    def test_a_broken_loader_does_not_stop_the_show5(self):
        write(self.path('lib', 'loader.sh'), 'if then fi (\n')
        r = self.sysinit('return 0')
        self.assertEqual((r.returncode, r.stdout), (0, 'choose\nbooted\n'), r.stderr)

    def test_the_show5_goes_to_rescue_without_a_slot(self):
        for board in ('cronos', 'checkers'):
            self.starting('echo "$T5R_BOARD" > %s; : > "${0%%/*}/ready"; sleep 1' % self.path('got'))
            r = self.sysinit('return 1', board=board)
            self.assertEqual(r.returncode, 3, board)
            self.assertIn('rescue system up', r.stdout)
            self.assertIn('fail why', r.stdout, 'once it ends the boot fails as before, which resets')
            self.assertEqual(text(self.path('got')), board + '\n', 'the package is asked for another board')

    def test_a_good_slot_boots_beside_a_package(self):
        self.starting('exit 9')
        r = self.sysinit('return 0')
        self.assertEqual((r.returncode, r.stdout), (0, 'choose\nbooted\n'), r.stderr)
        self.assertTrue(os.path.exists(self.path('trace')), 'the running system is not told of the loader')

    def test_a_marker_that_cannot_be_served_boots_the_slot(self):
        self.starting('exit 1')
        write(self.path('store', 'rescue'), '')
        r = self.sysinit('return 0')
        self.assertEqual(r.returncode, 0, r.stdout)
        self.assertTrue(r.stdout.endswith('choose\nbooted\n'), r.stdout)
        self.assertFalse(os.path.exists(self.path('store', 'rescue')))

    def test_other_boards_never_load_it(self):
        self.starting(': > "${0%/*}/ready"')
        for board in ('crown', 'rook'):
            r = self.sysinit('return 1', board=board)
            self.assertEqual(r.stdout, 'choose\nfail why\n', board)

    def athena(self):
        hook = between(ATHENA, '# The rescue system on the screen', '# Wi-Fi in the background')
        hook = hook.replace('/usr/local/lib/rescue-loader.sh', self.path('lib', 'loader.sh'))
        env = {'T5R_PKG': self.path('store', 'techo5-rescue'), 'T5R_DIR': self.path('run'), 'T5R_VERIFY': self.path('verify'),
               'T5R_MOUNTS': self.path('mounts')}
        return self.sh('MODE=store\n' + hook + 'echo "pid=[$T5R_PID] next"\n', **env)

    def test_the_show8_without_a_package_goes_on_as_before(self):
        r = self.athena()
        self.assertEqual((r.stdout, r.stderr), ('pid=[] next\n', ''))
        self.assertEqual(self.asked_for(), '')

    def test_the_show8_with_a_package(self):
        self.starting(': > "${0%/*}/ready"; sleep 1')
        r = self.athena()
        self.assertRegex(r.stdout, r'pid=\[\d+\] next')
        self.assertIn('killall fbprobe', self.asked_for())

    def athena_says(self, mode='store', loader='', verify=True):
        """What the Show 8's /init tells the running system, with the given loader and check in the store."""
        hook = between(ATHENA, '# For the running system (techo5-rescue-now)', 'store_rw()')
        for path, here in (('/usr/local/lib/rescue-loader.sh', self.path('lib', 'there.sh')),
                           ('/sbin/t5-sigverify', self.path('verify')), ('/run/rescue-loader', self.path('trace'))):
            self.assertIn(path, hook)
            hook = hook.replace(path, here)
        for name in ('there.sh', 'trace', 'verify'):
            path = self.path('lib', name) if name == 'there.sh' else self.path(name)
            if os.path.exists(path):
                os.remove(path)
        if loader is not None:
            write(self.path('lib', 'there.sh'), loader or text(os.path.join(SHOW, 'loader.sh')))
        if verify:
            write(self.path('verify'), '#!/bin/sh\n', 0o755)
        r = self.sh('MODE=%s\n' % mode + hook + 'echo next\n')
        self.assertEqual((r.returncode, r.stdout), (0, 'next\n'), r.stderr)
        return os.path.exists(self.path('trace'))

    def test_the_show8_tells_that_this_boot_can_start_it(self):
        self.assertTrue(self.athena_says())
        for why, change in (('no loader', {'loader': None}), ('a broken loader', {'loader': 'if then fi (\n'}),
                            ('no check', {'verify': False}), ('no store', {'mode': 'none'})):
            with self.subTest(why):
                self.assertFalse(self.athena_says(**change))

    def test_the_show8_tells_it_before_it_hands_over(self):
        lines = text(ATHENA).split('\n')
        at = next(i for i, line in enumerate(lines) if line.startswith('# For the running system (techo5-rescue-now)'))
        self.assertLess(at, lines.index('boot_slot() {'))

    def test_both_inits_parse(self):
        for path in (SYSINIT, ATHENA, os.path.join(SHOW, 'loader.sh'), os.path.join(SHOW, 'start.sh'), os.path.join(SHOW, 'rescue-ap-on')):
            r = subprocess.run(['sh', '-n'], input=text(path), capture_output=True, text=True)
            self.assertEqual(r.returncode, 0, path + r.stderr)


KERNEL = os.path.join(LINUX, 'mt8163', 'kernel')


def load(name, path):
    spec = importlib.util.spec_from_file_location(name, path)
    mod = importlib.util.module_from_spec(spec)
    sys.path.insert(0, os.path.dirname(path))
    try:
        spec.loader.exec_module(mod)
    finally:
        sys.path.remove(os.path.dirname(path))
    return mod


@unittest.skipUnless(os.name == 'posix' and shutil.which('bash'), 'runs build.sh\'s own functions')
class Ramdisk(unittest.TestCase):
    """The ramdisk as build.sh fills it, against check-boot.py's rules for a release image, which build.sh runs
    on what it packed. The kernel is a made-up one, so only what is said about the ramdisk counts."""

    @classmethod
    def setUpClass(cls):
        cls.check = load('t5_check_boot', os.path.join(KERNEL, 'check-boot.py'))
        cls.recipe = load('t5_test_recipe', os.path.join(KERNEL, 'test_recipe.py'))

    def complaints(self, board='cronos', loader=True, change=lambda root: None, checked_as=None, **rules):
        d = tempfile.TemporaryDirectory()
        self.addCleanup(d.cleanup)
        root = os.path.join(d.name, 'root')
        program = os.path.join(d.name, 'program')
        write(program, elf(), 0o755)
        functions = '\n'.join(between(os.path.join(KERNEL, 'build.sh'), name + '() {', after) for name, after in (
            ('busybox_in', '# system_release_ramdisk DIR'), ('system_release_ramdisk', '# 1. Kernel source')))
        env = dict(os.environ, HERE=KERNEL, BOARD=board, BUSYBOX=program, T5R_SIGVERIFY=program if loader else '')
        subprocess.run(['bash', '-c', 'set -euo pipefail\n' + functions + 'system_release_ramdisk "$1"\n', '_', root],
                       env=env, check=True)
        change(root)
        entries = [('.', 0o040755, b'')]
        for folder, folders, files in os.walk(root):
            for name in sorted(folders + files):
                path = os.path.join(folder, name)
                data = b''
                if os.path.isfile(path):
                    with open(path, 'rb') as f:
                        data = f.read()
                entries.append(('./' + os.path.relpath(path, root), os.stat(path).st_mode, data))
        pack = self.check.pack
        image = pack.pack(self.recipe.build_synthetic_image_gz(config_bytes=b''), self.recipe.build_synthetic_fdt({}, {}),
                          self.recipe.build_cpio_gz(sorted(entries)), cmdline=pack.CMDLINE, board=board)
        return [e for e in self.check.check(image, board=checked_as or board, system=True, **rules)
                if 'ramdisk' in e or 'may not contain' in e or 'release /board' in e]

    def test_with_and_without_the_loader(self):
        for board in ('cronos', 'checkers'):
            self.assertEqual(self.complaints(board=board), [], board)
            self.assertEqual(self.complaints(board=board, loader=False), [], board)

    def test_a_release_image_without_the_loader_is_refused(self):
        for board in ('cronos', 'checkers'):
            with self.subTest(board):
                self.assertEqual(self.complaints(board=board, require_loader=True), [])
                out = self.complaints(board=board, loader=False, require_loader=True)
                self.assertEqual(len(out), 1, out)
                self.assertTrue(out[0].startswith('release system ramdisk has no rescue loader'), out)

    def test_an_image_of_the_other_board_is_refused(self):
        for board, other in (('cronos', 'checkers'), ('checkers', 'cronos')):
            with self.subTest(board=board, checked_as=other):
                out = self.complaints(board=board, checked_as=other, require_loader=True)
                self.assertIn('release /board is not %s' % other, out)

    def test_the_command_line_takes_the_switch_for_both_boards_only(self):
        with tempfile.TemporaryDirectory() as d:
            image = os.path.join(d, 'boot.img')
            write(image, b'')
            for board, taken in (('cronos', True), ('checkers', True), ('crown', False), ('rook', False)):
                with self.subTest(board):
                    p = subprocess.run([sys.executable, '-B', os.path.join(KERNEL, 'check-boot.py'), '--board', board,
                                        '--system', '--require-loader', image], capture_output=True, text=True)
                    self.assertEqual('--require-loader needs' not in p.stderr, taken, p.stderr + p.stdout)

    def test_half_of_it_and_the_wrong_board_are_refused(self):
        for gone in ('lib/rescue-loader.sh', 'sbin/t5-sigverify'):
            out = self.complaints(change=lambda root: os.remove(os.path.join(root, gone)))
            self.assertIn('release system ramdisk has half a rescue loader: missing /%s' % gone, out)
        out = self.complaints(board='crown', loader=False, change=lambda root: write(os.path.join(root, 'lib', 'rescue-loader.sh'), ''))
        self.assertIn('release system ramdisk has unexpected entries: lib/rescue-loader.sh', out)

    def test_the_loader_may_not_open_a_way_in(self):
        def spoil(root):
            with open(os.path.join(root, 'lib', 'rescue-loader.sh'), 'a') as f:
                f.write('dropbear -s\n')
        self.assertTrue(any('lib/rescue-loader.sh' in e and 'may not contain' in e for e in self.complaints(change=spoil)))

    def test_the_check_has_to_be_a_program(self):
        out = self.complaints(change=lambda root: write(os.path.join(root, 'sbin', 't5-sigverify'), '#!/bin/sh\n', 0o755))
        self.assertIn('release system ramdisk: /sbin/t5-sigverify is not an executable ELF program', out)


class Start(Shell):
    """The package's own start script, with chroot standing in for the program."""

    def setUp(self):
        super().setUp()
        for name in ('blockdev', 'insmod'):
            write(self.path('fake', name), '#!/bin/sh\necho "%s $*" >> "%s"\n' % (name, self.calls), 0o755)
        write(self.path('root', 'start.sh'), text(os.path.join(SHOW, 'start.sh')))

    def chroot(self, serve):
        write(self.path('fake', 'chroot'), '#!/bin/sh\necho "chroot $*" >> "%s"\ncase "$*" in *serve*) %s ;; esac\n' % (self.calls, serve), 0o755)

    def start(self, board):
        return self.sh('sh %s why_asked' % self.path('root', 'start.sh'), T5R_BOARD=board, T5R_STORE=self.path('store'))

    def test_the_program_gets_board_and_reason(self):
        self.chroot('exit 0')
        for board in ('athena', 'cronos', 'checkers'):
            r = self.start(board)
            self.assertEqual(r.returncode, 0, r.stdout + r.stderr)
            self.assertIn('chroot %s /usr/local/bin/techo5-rescue serve --board %s --reason why_asked --ready /ready' % (
                self.path('root'), board), self.asked_for())
        self.assertIn('mount --bind %s %s' % (self.path('store'), self.path('root', 'store')), self.asked_for())
        self.assertIn('busybox modprobe mt76x8_wlan', self.asked_for(), 'the Show 5 loads its Wi-Fi driver')

    @unittest.skipIf(os.path.ismount('/data'), 'this machine has a /data of its own')
    def test_data_is_techo5s_folder_on_userdata(self):
        self.chroot('exit 0')
        write(self.path('blocks', 'mmcblk0p23', 'uevent'), 'DEVNAME=mmcblk0p23\nPARTNAME=userdata\n')
        r = self.sh('sh %s why_asked' % self.path('root', 'start.sh'), T5R_BOARD='cronos', T5R_STORE=self.path('store'),
                    T5R_BLOCKS=self.path('blocks'))
        self.assertEqual(r.returncode, 0, r.stdout + r.stderr)
        calls = self.asked_for()
        self.assertIn('/dev/mmcblk0p23 %s' % self.path('root', 'userdata'), calls)
        self.assertIn('mount --bind %s %s' % (self.path('root', 'userdata', 'techo5'), self.path('root', 'data')), calls)

    def test_a_program_that_dies_is_tried_three_times(self):
        self.chroot('exit 2')
        r = self.start('athena')
        self.assertEqual(r.returncode, 1)
        self.assertEqual(self.asked_for().count('techo5-rescue serve'), 3)

    def test_another_board_does_nothing(self):
        self.chroot('exit 0')
        r = self.start('crown')
        self.assertEqual(r.returncode, 1)
        self.assertEqual(self.asked_for(), '')


class AccessPoint(Shell):
    def run_it(self, modules):
        write(self.path('modules'), modules)
        write(self.path('cfg'), 'A 1\nRegP2pIfAtProbe 0\n')
        os.makedirs(self.path('sys', 'class', 'net', 'wlan0', 'phy80211'), exist_ok=True)
        write(self.path('sys', 'class', 'net', 'wlan0', 'phy80211', 'name'), 'phy1\n')
        return self.sh('sh %s ap0' % os.path.join(SHOW, 'rescue-ap-on'), SYS=self.path('sys'), CFG=self.path('cfg'),
                       PROC_MODULES=self.path('modules'), AP_WAIT='1')

    def test_mt76x8_is_loaded_again_and_never_given_an_interface_by_iw(self):
        self.run_it('mt76x8_wlan 1 0\n')
        calls = self.asked_for()
        self.assertLess(calls.index('rmmod mt76x8_wlan'), calls.index('modprobe mt76x8_wlan'))
        self.assertNotIn('iw ', calls)
        self.assertEqual(text(self.path('cfg')), 'A 1\nRegP2pIfAtProbe 1\n')

    def test_others_get_it_with_iw(self):
        self.run_it('mt7615e 1 0\n')
        self.assertIn('iw phy phy1 interface add ap0 type __ap', self.asked_for())
        self.assertNotIn('rmmod', self.asked_for())


@unittest.skipUnless(GO and os.name == 'posix' and shutil.which('setsid'), 'needs Go (set GO) and a Linux sh')
class Signed(Shell):
    """A package signed with a key made up here, checked by the real t5-sigverify."""

    @classmethod
    def setUpClass(cls):
        cls.bin = tempfile.mkdtemp(prefix='t5-rescue-show-bin-')
        cls.addClassCleanup(shutil.rmtree, cls.bin, True)
        write(os.path.join(cls.bin, 'key.go'), KEYGEN)
        keys = subprocess.run([GO, 'run', os.path.join(cls.bin, 'key.go')], check=True, capture_output=True, text=True).stdout.split()
        cls.seed, cls.public = os.path.join(cls.bin, 'seed'), keys[1]
        write(cls.seed, keys[0] + '\n', 0o600)
        cls.verify, cls.mk = os.path.join(cls.bin, 't5-sigverify'), os.path.join(cls.bin, 'mkrescue')
        for out, pkg, flags in ((cls.verify, './cmd/t5-sigverify', '-X main.rescueKey=' + cls.public), (cls.mk, './cmd/mkrescue', '')):
            subprocess.run([GO, 'build', '-tags', 'reverbox', '-ldflags', flags, '-o', out, pkg], cwd=ECHOD, check=True)

    def package(self, board='athena', start=': > "${0%/*}/ready"; sleep 1'):
        source = self.path('tree.tar.gz')
        with tarfile.open(source, 'w:gz') as t:
            write(self.path('start.sh'), start, 0o755)
            t.add(self.path('start.sh'), 'start.sh')
        subprocess.run([self.mk, '-package', source, '-version', 'v1', '-boards', board, '-key', self.seed,
                        '-out', self.path('store', 'techo5-rescue')], check=True)

    def tried(self):
        r = self.loader('t5r_try why_asked; echo "got $?"', VERIFY=self.verify)
        return r.stdout

    def test_the_built_package_starts(self):
        """The builder's package, signed, checked, unpacked, and its own start script up to the program."""
        source = self.path('rescue.tar.gz')
        rootfs = synthetic_rootfs(self.d)
        write(source, build.package(rootfs, elf())[0])
        subprocess.run([self.mk, '-package', source, '-version', 'v1', '-boards', 'athena', '-key', self.seed,
                        '-out', self.path('store', 'techo5-rescue')], check=True)
        for name in ('blockdev', 'insmod'):
            write(self.path('fake', name), '#!/bin/sh\n', 0o755)
        write(self.path('fake', 'chroot'), '#!/bin/sh\ncase "$*" in *serve*) : > "$1/ready"; sleep 1 ;; esac\n', 0o755)
        out = self.tried()
        self.assertIn('got 0', out)
        self.assertTrue(os.access(self.path('run', 'root', 'usr', 'local', 'bin', 'rescue-ap-on'), os.X_OK))
        self.assertTrue(os.path.islink(self.path('run', 'root', 'bin', 'mount')))

    def test_signed_and_for_this_board(self):
        self.package()
        self.assertIn('got 0', self.tried())

    def test_the_show5_generations_are_named_apart(self):
        """mkrescue's own list of boards holds both; a package signed for one is refused by the other."""
        def check(board, signed_for=()):
            source = self.path('tree.tar.gz')
            with tarfile.open(source, 'w:gz') as t:
                write(self.path('start.sh'), ':', 0o755)
                t.add(self.path('start.sh'), 'start.sh')
            subprocess.run([self.mk, '-package', source, '-version', 'v1', *signed_for, '-key', self.seed,
                            '-out', self.path('store', 'techo5-rescue')], check=True)
            return subprocess.run([self.verify, 'rescue', 'check', board, self.path('store', 'techo5-rescue')],
                                  capture_output=True).returncode

        self.assertEqual(check('checkers'), 0)
        self.assertEqual(check('checkers', ('-boards', 'checkers')), 0)
        self.assertEqual(check('checkers', ('-boards', 'cronos')), 1)
        self.assertEqual(check('cronos', ('-boards', 'checkers')), 1)

    def test_refused(self):
        def spoil(name):
            def change():
                with open(self.path('store', 'techo5-rescue', name), 'r+b') as f:
                    data = bytearray(f.read())
                    data[len(data) // 2] ^= 1
                    f.seek(0)
                    f.write(data)
            return change

        for why, board, change in (('another board', 'cronos', lambda: None),
                                   ('a damaged package', 'athena', spoil('rescue.tar.gz')),
                                   ('a damaged signature', 'athena', spoil('manifest.json.sig')),
                                   ('a damaged manifest', 'athena', spoil('manifest.json'))):
            with self.subTest(why):
                self.package(board)
                change()
                out = self.tried()
                self.assertIn('got 1', out)
                self.assertIn('refused', out)
                self.assertFalse(os.path.exists(self.path('run', 'root', 'start.sh')), 'something of it was unpacked')

    def test_another_key(self):
        self.package()
        other = subprocess.run([GO, 'run', os.path.join(self.bin, 'key.go')], check=True, capture_output=True, text=True).stdout.split()
        write(self.path('seed'), other[0] + '\n')
        source = self.path('tree.tar.gz')
        subprocess.run([self.mk, '-package', source, '-version', 'v1', '-key', self.path('seed'),
                        '-out', self.path('store', 'techo5-rescue')], check=True)
        out = self.tried()
        self.assertIn('not signed by the release key', out)
        self.assertIn('got 1', out)


KEYGEN = '''package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"fmt"
)

func main() {
	pub, priv, _ := ed25519.GenerateKey(nil)
	fmt.Println(base64.StdEncoding.EncodeToString(priv.Seed()), base64.StdEncoding.EncodeToString(pub))
}
'''


def elf(needs=(), loader=None):
    """A 32-bit ARM ELF file that asks for these libraries and this loader, and is nothing else."""
    strings = b'\0' + b''.join(n.encode() + b'\0' for n in needs)
    base, phnum = 52, 3
    at_strings = base + phnum * 32
    at_dynamic = at_strings + len(strings)
    dynamic, offset = b'', 1
    for n in needs:
        dynamic += struct.pack('<iI', 1, offset)
        offset += len(n) + 1
    dynamic += struct.pack('<iI', 5, at_strings) + struct.pack('<iI', 0, 0)
    interp = (loader.encode() + b'\0') if loader else b''
    at_interp = at_dynamic + len(dynamic)
    total = at_interp + len(interp)
    head = bytearray(b'\x7fELF\x01\x01\x01' + bytes(45))
    struct.pack_into('<H', head, 18, 40)
    struct.pack_into('<I', head, 28, base)
    struct.pack_into('<HH', head, 42, 32, phnum)
    ph = lambda kind, at, size: struct.pack('<IIIIIIII', kind, at, at, 0, size, size, 4, 1)
    return bytes(head) + ph(1, 0, total) + ph(2, at_dynamic, len(dynamic)) + \
        (ph(3, at_interp, len(interp)) if loader else ph(0, 0, 0)) + strings + dynamic + interp


def synthetic_rootfs(folder, leave_out=()):
    """A root filesystem tarball with just enough in it, and one program the rescue system has no use for."""
    program = elf(['libc.so'], '/lib/ld.so')
    files = {'bin/busybox': program, 'sbin/wpa_supplicant': elf(['libssl.so'], '/lib/ld.so'), 'sbin/wpa_cli': program,
             'lib/ld.so': elf(), 'usr/lib/libssl.so.1': elf(), 'etc/ssl/certs/ca-certificates.crt': b'ca',
             'usr/lib/xtables/libxt_tcp.so': elf(), 'usr/bin/something-else': b'no'}
    links = {'lib/libc.so': 'ld.so', 'usr/lib/libssl.so': 'libssl.so.1'}
    path = os.path.join(folder, 'rootfs.tar')
    with tarfile.open(path, 'w') as t:
        for name, data in files.items():
            if name in leave_out:
                continue
            h = tarfile.TarInfo('./' + name)
            h.size = len(data)
            t.addfile(h, io.BytesIO(data))
        for name, to in links.items():
            h = tarfile.TarInfo('./' + name)
            h.type, h.linkname = tarfile.SYMTYPE, to
            t.addfile(h)
    return path


class Builder(unittest.TestCase):
    def setUp(self):
        self.d = tempfile.mkdtemp(prefix='t5-rescue-build-')
        self.addCleanup(shutil.rmtree, self.d, True)

    def rootfs(self, leave_out=()):
        return synthetic_rootfs(self.d, leave_out)

    def test_takes_what_the_programs_ask_for_and_no_more(self):
        rootfs, program = self.rootfs(), elf()
        packed, _ = build.package(rootfs, program)
        self.assertEqual(build.package(rootfs, program)[0], packed, 'two builds of the same differ')
        with tarfile.open(fileobj=io.BytesIO(packed)) as t:
            members = {m.name: m for m in t.getmembers()}
        for name in ('start.sh', 'usr/local/bin/techo5-rescue', 'usr/local/bin/rescue-ap-on', 'bin/busybox', 'bin/mount',
                     'sbin/wpa_supplicant', 'lib/ld.so', 'lib/libc.so', 'usr/lib/libssl.so', 'usr/lib/libssl.so.1',
                     'usr/lib/xtables/libxt_tcp.so', 'usr/share/licenses/techo5-rescue/NOTICE',
                     'usr/share/licenses/techo5-rescue/OFL-Oxanium.txt', 'usr/share/licenses/techo5-rescue/OFL-Inter.txt',
                     'usr/share/licenses/techo5-rescue/OFL-JetBrainsMono.txt'):
            self.assertIn(name, members)
        self.assertNotIn('usr/bin/something-else', members)
        for name in members:
            parent = os.path.dirname(name)
            self.assertTrue(not parent or members[parent].isdir(), 'no folder for ' + name)

    def test_the_boot_package(self):
        packed, _ = build.boot_package(elf())
        with tarfile.open(fileobj=io.BytesIO(packed)) as t:
            modes = {m.name: m.mode for m in t.getmembers()}
            init = t.extractfile('init').read()
        self.assertEqual(modes, {'init': 0o755, 'rescue-loader.sh': 0o644, 't5-sigverify': 0o755})
        self.assertIn(b'\n# init-trial-guard', init)
        self.assertNotIn(b'\r', init)

    def test_refuses(self):
        for name in ('bin/busybox', 'sbin/wpa_supplicant', 'usr/lib/libssl.so.1'):
            with self.assertRaises(build.Refused, msg=name):
                build.package(self.rootfs([name]), elf())
        for bad in (b'not a program', elf(loader='/lib/ld.so')):
            with self.assertRaises(build.Refused):
                build.package(self.rootfs(), bad)


if __name__ == '__main__':
    unittest.main()
