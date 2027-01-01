#!/usr/bin/env python3
# SPDX-License-Identifier: MIT
"""An Echo Show's way into its rescue system from the running system (techo5-rescue-now), and slotctl's
"rescue no-wifi" that it uses; and that a root filesystem package has both and the rootfs key
(tools/rescue_rootfs.py, tools/repack_show.py).

Needs a Linux sh. slotctl, reboot and mount are stand-ins where the script calls them.

    python3 -B tools/test_rescue_now.py
"""
import io
import os
import shutil
import subprocess
import sys
import tarfile
import tempfile
import unittest

import repack_show
import rescue_rootfs

HERE = os.path.dirname(os.path.abspath(__file__))
LINUX = os.path.join(HERE, 'linux')
SCRIPTS = [os.path.join(LINUX, board, 'overlay', 'usr', 'local', 'sbin', 'techo5-rescue-now') for board in ('athena', 'cronos618', 'checkers618')]
SLOTCTL = os.path.join(LINUX, 'slotctl')


def text(path):
    with open(path, 'rb') as f:
        return f.read().replace(b'\r\n', b'\n').decode()


def write(path, data, mode=0o644):
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, 'w', newline='') as f:
        f.write(data)
    os.chmod(path, mode)


class Same(unittest.TestCase):
    def test_every_show_has_the_same(self):
        for script in SCRIPTS[1:]:
            self.assertEqual(text(SCRIPTS[0]), text(script), script)


class Package(unittest.TestCase):
    def setUp(self):
        d = tempfile.TemporaryDirectory()
        self.addCleanup(d.cleanup)
        self.src, self.out = os.path.join(d.name, 'in.tar.gz'), os.path.join(d.name, 'out.tar.gz')

    def rootfs(self, board, files):
        conf = os.path.join(LINUX, board, 'overlay', 'etc', 'techo5', 'device.conf')  # the board's own
        members = {'./etc/techo5/device.conf': (text(conf).encode(), 0o644),
                   './usr/local/bin/techo5': (b'daemon', 0o755), **files}
        with tarfile.open(self.src, 'w:gz') as t:
            for name, (data, mode) in members.items():
                m = tarfile.TarInfo(name)
                m.size, m.mode, m.mtime = len(data), mode, 7
                t.addfile(m, io.BytesIO(data))

    def test_an_older_rootfs_is_reported_and_completed(self):
        for board in ('athena', 'cronos618', 'checkers618'):
            with self.subTest(board):
                self.rootfs(board, {'./usr/local/sbin/slotctl': (b'#!/bin/sh\nold\n', 0o755)})
                self.assertEqual(rescue_rootfs.check(self.src), [
                    'not the one of this tree: /usr/local/sbin/slotctl', 'missing: /usr/local/sbin/techo5-rescue-now'])
                run = subprocess.run([sys.executable, '-B', rescue_rootfs.__file__, 'check', self.src], capture_output=True)
                self.assertEqual(run.returncode, 1)
                rescue_rootfs.add(self.src, self.out)
                self.assertEqual(rescue_rootfs.check(self.out), [])
                with tarfile.open(self.out) as t:
                    self.assertEqual(t.getnames(), ['./etc/techo5/device.conf', './usr/local/bin/techo5',
                                                    './usr/local/sbin/slotctl', './usr/local/sbin/techo5-rescue-now'])
                    self.assertEqual(t.extractfile('./usr/local/bin/techo5').read(), b'daemon')
                    self.assertEqual(t.extractfile('./usr/local/sbin/techo5-rescue-now').read().decode(), text(SCRIPTS[0]))
                    self.assertEqual(t.getmember('./usr/local/sbin/techo5-rescue-now').mode, 0o755)
                os.remove(self.out)

    def test_not_executable(self):
        self.rootfs('athena', {'./usr/local/sbin/slotctl': (text(SLOTCTL).encode(), 0o755),
                                   './usr/local/sbin/techo5-rescue-now': (text(SCRIPTS[0]).encode(), 0o644)})
        self.assertEqual(rescue_rootfs.check(self.src), ['not executable: /usr/local/sbin/techo5-rescue-now'])

    def test_another_device_is_refused(self):
        self.rootfs('crown618', {})
        with self.assertRaises(rescue_rootfs.Refused):
            rescue_rootfs.add(self.src, self.out)
        self.assertFalse(os.path.exists(self.out))

    def complete(self, board, conf):
        return {'./etc/techo5/device.conf': (conf, 0o644),
                './usr/local/sbin/slotctl': (text(SLOTCTL).encode(), 0o755),
                './usr/local/sbin/techo5-rescue-now': (text(SCRIPTS[0]).encode(), 0o755)}

    def test_a_show_8_without_its_rootfs_key_gets_it(self):
        self.rootfs('athena', self.complete('athena', b'T5_BOARD=athena\nEMMC=x\n'))
        self.assertEqual(rescue_rootfs.check(self.src),
                         ['missing in /etc/techo5/device.conf: T5_ROOTFS_KEY=arm-athena'])
        rescue_rootfs.add(self.src, self.out)
        self.assertEqual(rescue_rootfs.check(self.out), [])
        with tarfile.open(self.out) as t:
            self.assertEqual(t.extractfile('./etc/techo5/device.conf').read(),
                             b'T5_BOARD=athena\nT5_ROOTFS_KEY=arm-athena\nEMMC=x\n')
            self.assertEqual(t.getmember('./etc/techo5/device.conf').mode, 0o644)

    def test_another_rootfs_key_is_reported_and_left_alone(self):
        self.rootfs('athena', self.complete('athena', b'T5_BOARD=athena\nT5_ROOTFS_KEY=arm-cronos618\n'))
        self.assertEqual(rescue_rootfs.check(self.src),
                         ['/etc/techo5/device.conf names another rootfs key: T5_ROOTFS_KEY=arm-cronos618'])
        with self.assertRaises(rescue_rootfs.Refused):
            rescue_rootfs.add(self.src, self.out)
        self.assertFalse(os.path.exists(self.out))


@unittest.skipUnless(os.name == 'posix', 'runs a stand-in daemon, a Linux sh script')
class Repack(unittest.TestCase):
    def setUp(self):
        d = tempfile.TemporaryDirectory()
        self.addCleanup(d.cleanup)
        self.d = d.name
        self.src, self.out, self.daemon = (os.path.join(d.name, n) for n in ('in.tar.gz', 'out.tar.gz', 'daemon'))
        write(self.daemon, '#!/bin/sh\necho "echod version v2 (abc, today)"\n', 0o755)
        members = {'./etc/techo5/device.conf': (b'T5_BOARD=athena\n', 0o644),
                   './etc/techo5-release': (b'old\n', 0o644),
                   './usr/local/bin/techo5': (b'old', 0o755),
                   './usr/local/sbin/slotctl': (b'#!/bin/sh\nold\n', 0o755)}
        with tarfile.open(self.src, 'w:gz', format=tarfile.GNU_FORMAT) as t:
            for name, (data, mode) in members.items():
                m = tarfile.TarInfo(name)
                m.size, m.mode, m.mtime = len(data), mode, 7
                t.addfile(m, io.BytesIO(data))

    def run_it(self, version='v2'):
        repack_show.repack(self.src, self.daemon, self.out, version, qemu='no-emulator-here')

    def test_all_steps(self):
        self.run_it()
        self.assertEqual(rescue_rootfs.check(self.out), [])
        with tarfile.open(self.out) as t:
            self.assertEqual(t.extractfile('./usr/local/bin/techo5').read(), text(self.daemon).encode())
            self.assertIn(b'techo5 rootfs v2 built ', t.extractfile('./etc/techo5-release').read())
        self.assertEqual(sorted(os.listdir(self.d)), ['daemon', 'in.tar.gz', 'out.tar.gz'])

    def test_another_version_is_refused(self):
        with self.assertRaises(repack_show.Refused):
            self.run_it('v3')
        self.assertFalse(os.path.exists(self.out))

    def test_a_package_the_check_complains_about_is_not_written(self):
        add = rescue_rootfs.add
        self.addCleanup(setattr, rescue_rootfs, 'add', add)
        rescue_rootfs.add = shutil.copyfile  # a build that left the rescue parts out
        with self.assertRaisesRegex(repack_show.Refused, 'missing: /usr/local/sbin/techo5-rescue-now'):
            self.run_it()
        self.assertEqual(sorted(os.listdir(self.d)), ['daemon', 'in.tar.gz'])


@unittest.skipUnless(os.name == 'posix', 'needs a Linux sh')
class Now(unittest.TestCase):
    def setUp(self):
        self.d = tempfile.mkdtemp(prefix='t5-rescue-now-')
        self.addCleanup(shutil.rmtree, self.d, True)
        self.calls = self.path('calls')
        for name in ('slotctl', 'reboot'):
            write(self.path('fake', name), '#!/bin/sh\necho "%s $*" >> %s\n' % (name, self.calls), 0o755)
        for name in ('manifest.json', 'manifest.json.sig', 'rescue.tar.gz'):
            write(self.path('store', 'techo5-rescue', name), 'x')
        write(self.path('trace'), 'yes\n')
        write(self.path('data', 'misc', 'echolocal', 'rescue-wifi-seen'), 'yes\n')
        write(self.path('data', 'techo5-linux', 'wpa_supplicant.conf'), 'network={\n ssid="x"\n}\n')

    def path(self, *names):
        return os.path.join(self.d, *names)

    def run_it(self, arg):
        env = dict(os.environ, PATH=self.path('fake') + ':' + os.environ['PATH'], T5R_STORE=self.path('store'),
                   T5R_DATA=self.path('data'), T5R_TRACE=self.path('trace'))
        return subprocess.run(['sh', '-c', text(SCRIPTS[0]), 'techo5-rescue-now', arg], env=env, capture_output=True, text=True)

    def called(self):
        return text(self.calls) if os.path.exists(self.calls) else ''

    def test_goes_and_counts(self):
        r = self.run_it('--check-nowifi')
        self.assertEqual((r.returncode, self.called()), (0, ''), r.stderr)
        r = self.run_it('--no-wifi')
        self.assertEqual(r.returncode, 0, r.stderr)
        self.assertEqual(self.called(), 'slotctl rescue no-wifi\nreboot \n')
        self.assertEqual(text(self.path('data', 'misc', 'echolocal', 'rescue-returns')), '1\n')

    def test_files_in_the_store_are_not_a_boot_with_the_loader(self):
        # A Show 8 whose new /init fell back to /init.prev: the loader and the check are still in the store,
        # but this start cannot use them.
        os.remove(self.path('trace'))
        write(self.path('store', 'usr', 'local', 'lib', 'rescue-loader.sh'), '')
        write(self.path('store', 'sbin', 't5-sigverify'), '', 0o755)
        for arg in ('--check-nowifi', '--no-wifi'):
            r = self.run_it(arg)
            self.assertEqual(r.returncode, 1, arg)
            self.assertIn('this boot cannot start the rescue system', r.stderr)
        self.assertEqual(self.called(), '')

    def test_stays(self):
        cases = {
            'no package': lambda: os.remove(self.path('store', 'techo5-rescue', 'rescue.tar.gz')),
            'no loader': lambda: os.remove(self.path('trace')),
            'Wi-Fi never worked': lambda: os.remove(self.path('data', 'misc', 'echolocal', 'rescue-wifi-seen')),
            'no saved network': lambda: write(self.path('data', 'techo5-linux', 'wpa_supplicant.conf'), 'ctrl_interface=x\n'),
            'gone there often enough': lambda: write(self.path('data', 'misc', 'echolocal', 'rescue-returns'), '8\n'),
        }
        for why, change in cases.items():
            with self.subTest(why):
                self.setUp()
                change()
                for arg in ('--check-nowifi', '--no-wifi'):
                    self.assertEqual(self.run_it(arg).returncode, 1, arg)
                self.assertEqual(self.called(), '')

    def test_a_start_that_cannot_be_set_is_no_restart(self):
        write(self.path('fake', 'slotctl'), '#!/bin/sh\nexit 1\n', 0o755)
        self.assertEqual(self.run_it('--no-wifi').returncode, 1)
        self.assertEqual(self.called(), '')

    def test_slotctl_writes_the_reason(self):
        lines = text(SLOTCTL).split('\n')
        a = lines.index('cmd_rescue() {')
        function = '\n'.join(lines[a:lines.index('}', a) + 1])
        os.makedirs(self.path('slot'))
        for arg, want in (('no-wifi', 'why_no_wifi\n'), ('', ''), ('off', None)):
            script = 'writable() { :; }\ndone_writing() { :; }\nSTORE=%s\n%s\ncmd_rescue %s\n' % (self.path('slot'), function, arg)
            subprocess.run(['sh', '-c', script], check=True, capture_output=True)
            marker = self.path('slot', 'rescue')
            self.assertEqual(text(marker) if os.path.exists(marker) else None, want, arg)


if __name__ == '__main__':
    unittest.main()
