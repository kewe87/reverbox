#!/usr/bin/env python3
"""Offline tests for update-boot.py: what it makes of what the unit answers after
the new boot image has been written. What it writes on the unit is in tools/test_rescue_writers.py. No device.

    python3 tools/test_update_boot.py
"""
import contextlib
import importlib.util
import io
import os
import sys
import tempfile
import types
import unittest
from unittest import mock

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
spec = importlib.util.spec_from_file_location('update_boot', os.path.join(HERE, 'update-boot.py'))
update_boot = importlib.util.module_from_spec(spec)
spec.loader.exec_module(update_boot)
import image as imagelib  # noqa: E402
import reverboxlib  # noqa: E402

BEFORE, AFTER = '11111111-1111-1111-1111-111111111111', '22222222-2222-2222-2222-222222222222'


class Unit:
    """Answers update-boot.py's ssh. trial: it has the rescue system; healthy: a start becomes healthy; holds: which
    image p12 has then."""

    def __init__(self, trial, healthy, holds='new'):
        self.trial, self.healthy, self.holds = trial, healthy, holds
        self.md5 = {'old': '0' * 32}
        self.asked = []

    def answer(self, command):
        self.asked.append(command)
        if 'echo type=' in command:
            return 'type=A7WXQPH584YP\nrelease=3.18.19-bt'
        if command.startswith('set -e'):
            return 'flashed %s%s' % (self.md5['new'], ', on trial' if self.trial else '')
        if 'boot_id' in command and 'mmcblk0p8' in command:
            return AFTER + '\nTECHO5-TRIES 0 healthy' if self.healthy else BEFORE
        if 'boot_id' in command:
            return BEFORE
        if command.startswith('head -c'):
            return self.md5[self.holds] + '  -'
        return ''

    def run(self, command, **_):
        return types.SimpleNamespace(returncode=0, stdout=self.answer(command[-1]).encode())


class AfterTheRestart(unittest.TestCase):
    def update(self, unit):
        """Runs update-boot.py against unit: (why it stopped or None, whether linux.img was replaced)."""
        def build(donor, out, *_, **kw):
            with open(out, 'wb') as f:
                f.write(b'ANDROID!' + b'n' * 1000)
            unit.md5['new'] = reverboxlib.md5(out)
        clock = iter(range(0, 10**6, 60))
        with tempfile.TemporaryDirectory() as d:
            os.makedirs(os.path.join(d, 'backups', 'SERIAL'))
            with open(os.path.join(d, 'backups', 'SERIAL', 'recovery.img'), 'wb') as f:
                f.write(b'ANDROID!' + bytes(1000))
            argv = ['update-boot.py', '--serial', 'SERIAL', '--address', '192.0.2.7', '--no-bluetooth-kernel',
                    '--ssh', sys.executable, '--backups', os.path.join(d, 'backups'), '--work', os.path.join(d, 'work')]
            with mock.patch.object(sys, 'argv', argv), mock.patch.object(update_boot, 'ReverboxRelease', mock.MagicMock()), \
                    mock.patch.object(update_boot, 'build_boot_image', build), \
                    mock.patch.object(update_boot, 'subprocess', types.SimpleNamespace(run=unit.run, PIPE=-1, STDOUT=-2, DEVNULL=-3)), \
                    mock.patch.object(update_boot, 'time', types.SimpleNamespace(sleep=lambda _: None, time=lambda: next(clock))), \
                    contextlib.redirect_stdout(io.StringIO()):
                why = None
                try:
                    update_boot.main()
                except reverboxlib.Fail as e:
                    why = str(e)
        return why, any(c.startswith('mv -f /store/techo5/linux-next.img /store/techo5/linux.img') for c in unit.asked)

    def test_a_healthy_start_makes_it_the_units_image(self):
        for trial in (False, True):
            self.assertEqual(self.update(Unit(trial, True)), (None, True))

    def test_without_the_rescue_system_nothing_more_is_asked(self):
        unit = Unit(False, True)
        self.update(unit)
        self.assertFalse([c for c in unit.asked if c.startswith('head -c')])

    def test_healthy_with_the_previous_image_is_no_success(self):
        why, replaced = self.update(Unit(True, True, holds='old'))
        self.assertIn('put the previous one back', why or '')
        self.assertFalse(replaced)

    def test_not_healthy(self):
        for trial, says, not_says in ((True, 'rescue network', 'fastboot'), (False, 'fastboot flash recovery', 'rescue network')):
            why, replaced = self.update(Unit(trial, False))
            self.assertIn(says, why or '')
            self.assertNotIn(not_says, why)
            self.assertFalse(replaced)


class WhichKernel(unittest.TestCase):
    """Which kernel an Echo 2nd gen (radar) is given: the release's Linux 6.18 one, or with --linux-61 its 6.1."""

    class Asked(Exception):
        pass

    def asked(self, running, *flags):
        """Which of the release's kernels main() asks for, and for which board, for a unit running that kernel."""
        unit = Unit(False, True)
        answer = unit.answer
        unit.answer = lambda c: answer(c).replace('release=3.18.19-bt', 'release=' + running) if 'echo type=' in c else answer(c)

        def stop(name):
            def asked(board):
                raise self.Asked(name, board)
            return asked
        release = mock.MagicMock()
        release.return_value.kernel_for.side_effect = stop('6.1')
        release.return_value.kernel_618_for.side_effect = stop('6.18')
        with tempfile.TemporaryDirectory() as d:
            os.makedirs(os.path.join(d, 'backups', 'SERIAL'))
            with open(os.path.join(d, 'backups', 'SERIAL', 'recovery.img'), 'wb') as f:
                f.write(b'ANDROID!' + bytes(1000))
            argv = ['update-boot.py', '--serial', 'SERIAL', '--address', '192.0.2.7', '--ssh', sys.executable,
                    '--backups', os.path.join(d, 'backups'), '--work', os.path.join(d, 'work')] + list(flags)
            with mock.patch.object(sys, 'argv', argv), mock.patch.object(update_boot, 'ReverboxRelease', release), \
                    mock.patch.object(update_boot, 'subprocess', types.SimpleNamespace(run=unit.run, PIPE=-1, STDOUT=-2, DEVNULL=-3)), \
                    contextlib.redirect_stdout(io.StringIO()):
                with self.assertRaises(self.Asked) as e:
                    update_boot.main()
        return e.exception.args

    def test_linux_618_by_default(self):
        for running in ('3.18.19-bt', '6.1.196-techo5-radar', '6.18.71-techo5-radar'):
            self.assertEqual(self.asked(running), ('6.18', 'radar'), running)

    def test_the_way_back(self):
        for running in ('3.18.19-bt', '6.1.196-techo5-radar', '6.18.71-techo5-radar'):
            self.assertEqual(self.asked(running, '--linux-61'), ('6.1', 'radar'), running)

    def test_the_other_kernel_cannot_be_asked_for(self):
        said = io.StringIO()
        with contextlib.redirect_stderr(said), self.assertRaises(SystemExit) as e:
            self.asked('3.18.19-bt', '--linux-318')
        self.assertEqual(e.exception.code, 2)
        self.assertIn('--linux-318', said.getvalue())


class ARelease(unittest.TestCase):
    """update-boot.py on a release as Reverbox publishes it. The release's files and their signature are stood in
    for, and so is the check of the rescue system (install-rescue.py's ensure, tested in test_install_rescue.py)."""

    KERNEL = imagelib.KERNEL_61_ASSETS['radar']
    NEWER = imagelib.KERNEL_618_ASSETS['radar']

    def update(self, *assets, flags=(), rescue=None):
        """An Echo still on Linux 3.18, updated from a release that names assets: (why it stopped or None, what was
        downloaded, the kernel the boot image was built with, the commands the Echo was given)."""
        unit = Unit(False, True)
        got, built = [], []
        entry = lambda name: {'url': 'https://example.invalid/' + name, 'sha256': ''}

        class Signed(reverboxlib.Release):
            def __init__(self, repo, tag, workdir):
                self.repo, self.tag, self.version, self.dir = repo, tag, 'v0.1.0', workdir
                self.manifest = {'rootfs': {imagelib.ROOTFS_KEYS['radar']: entry('rootfs.tar.gz')},
                                 'assets': {n: entry(n) for n in (imagelib.APKS_ASSET,) + assets}}

        def build(donor, out, alpine, busybox, wmtup, apks, kernel, *_, **kw):
            built.append(os.path.basename(kernel))
            with open(out, 'wb') as f:
                f.write(b'ANDROID!' + b'n' * 1000)
            unit.md5['new'] = reverboxlib.md5(out)

        def download(url, out, sha256):
            got.append(url.rsplit('/', 1)[-1])
            with open(out, 'wb') as f:
                f.write(b'x')
        clock = iter(range(0, 10**6, 60))
        with tempfile.TemporaryDirectory() as d:
            os.makedirs(os.path.join(d, 'backups', 'SERIAL'))
            with open(os.path.join(d, 'backups', 'SERIAL', 'recovery.img'), 'wb') as f:
                f.write(b'ANDROID!' + bytes(1000))
            argv = ['update-boot.py', '--serial', 'SERIAL', '--address', '192.0.2.7', '--ssh', sys.executable,
                    '--backups', os.path.join(d, 'backups'), '--work', os.path.join(d, 'work')] + list(flags)

            def ensure(*_):
                unit.asked.append('the rescue system is made sure of')
                if rescue:
                    raise reverboxlib.Fail(rescue)
            with mock.patch.object(sys, 'argv', argv), mock.patch.object(imagelib,'Release', Signed), \
                    mock.patch.object(update_boot.install_rescue, 'ensure', ensure), \
                    mock.patch.object(update_boot, 'kernel_is_618', lambda path, board: path.endswith(self.NEWER)), \
                    mock.patch.object(reverboxlib, 'download_checked', download), \
                    mock.patch.object(imagelib,'tar_extract_all'), \
                    mock.patch.object(imagelib,'tar_read', return_value=b'x'), mock.patch.object(imagelib,'alpine'), \
                    mock.patch.object(update_boot, 'build_boot_image', build), \
                    mock.patch.object(update_boot, 'kernel_board', return_value='radar'), \
                    mock.patch.object(update_boot, 'kernel_is_61', lambda path, board: path.endswith(self.KERNEL)), \
                    mock.patch.object(update_boot, 'subprocess', types.SimpleNamespace(run=unit.run, PIPE=-1, STDOUT=-2, DEVNULL=-3)), \
                    mock.patch.object(update_boot, 'time', types.SimpleNamespace(sleep=lambda _: None, time=lambda: next(clock))), \
                    contextlib.redirect_stdout(io.StringIO()):
                why = None
                try:
                    update_boot.main()
                except reverboxlib.Fail as e:
                    why = str(e)
        return why, got, built, unit.asked

    def test_one_without_the_3_18_files_is_taken(self):
        why, got, built, asked = self.update(self.KERNEL)
        self.assertIsNone(why)
        self.assertEqual(built, [self.KERNEL])
        self.assertEqual(sorted(got), sorted(['rootfs.tar.gz', imagelib.APKS_ASSET, self.KERNEL]))
        self.assertTrue(any(c.startswith('mv -f /store/techo5/linux-next.img') for c in asked))

    def test_one_without_the_6_1_kernel_writes_nothing(self):
        why, _, built, asked = self.update('another-kernel.zImage-dtb')
        self.assertIn('has no Linux 6.1 kernel', why or '')
        self.assertIn('nothing was flashed', why)
        self.assertEqual(built, [])
        self.assertEqual([c.split()[0] for c in asked], ['echo'])  # the board was read, and nothing else done

    def writes(self, asked):
        return [c for c in asked if c.startswith(('set -e', 'cat > /store/techo5/linux-next.img'))]

    def test_linux_618_only_after_the_rescue_system_was_made_sure_of(self):
        why, _, built, asked = self.update(self.KERNEL, self.NEWER)
        self.assertIsNone(why)
        self.assertEqual(built, [self.NEWER])
        sure = asked.index('the rescue system is made sure of')
        self.assertTrue(self.writes(asked))
        self.assertEqual(self.writes(asked[:sure]), [])

    def test_without_the_rescue_system_linux_618_is_not_written(self):
        why, _, _, asked = self.update(self.KERNEL, self.NEWER, rescue='the rescue system did not pass its test')
        self.assertIn('did not pass its test', why or '')
        self.assertIn('Linux 6.18 was not written', why)
        self.assertEqual(self.writes(asked), [])
        self.assertFalse(any(c.startswith('mv -f /store/techo5/linux-next.img') for c in asked))

    def test_the_way_back_asks_nothing_of_the_rescue_system(self):
        why, _, built, asked = self.update(self.KERNEL, self.NEWER, flags=('--linux-61',), rescue='there is none')
        self.assertIsNone(why)
        self.assertEqual(built, [self.KERNEL])
        self.assertNotIn('the rescue system is made sure of', asked)
        self.assertTrue(any(c.startswith('mv -f /store/techo5/linux-next.img') for c in asked))


if __name__ == '__main__':
    unittest.main()
