"""Tests for tools/backup.py and update-boot.py's backup checks. Run: python3 -m unittest tools/test_backup.py"""
import hashlib
import importlib.util
import os
import shutil
import sys
import tempfile
import unittest
from unittest import mock

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)


def load_tool(mod_name, filename):
    spec = importlib.util.spec_from_file_location(mod_name, os.path.join(HERE, filename))
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


backup = load_tool('backup', 'backup.py')
update_boot = load_tool('update_boot', 'update-boot.py')
import image as imagelib  # noqa: E402
import reverboxlib  # noqa: E402


def android_img(cmdline=b'buildvariant=eng', body=b'twrp-kernel-and-ramdisk'):
    head = bytearray(2048)
    head[:8] = b'ANDROID!'
    head[64:64 + len(cmdline)] = cmdline
    return bytes(head) + body


def md5_bytes(b):
    return hashlib.md5(b).hexdigest()


class FakeSSHUnit:
    def __init__(self, type_id='A7WXQPH584YP', serial='G090LF0000000001', twrp=None, extra_files=None):
        self.type_id = type_id
        self.serial = serial
        self.files = {
            '/dev/mmcblk0boot0': b'preloader-bytes',
        }
        self.part_devs = {}
        for idx, name in enumerate(imagelib.PARTS, start=1):
            if name == 'preloader':
                continue
            dev = '/dev/mmcblk0p%d' % idx
            self.part_devs[name] = dev
            if name in ('boot_a', 'boot_b'):
                self.files[dev] = android_img(b'bootopt=64S3 slot=' + name.encode(), b'stock-' + name.encode())
            elif name == 'recovery':
                # On a running unit the live partition holds the Linux image, never TWRP.
                self.files[dev] = android_img(b'techo5.stay_minutes=15', b'techo5-linux')
            else:
                self.files[dev] = ('part-' + name).encode()
        if twrp is None:
            twrp = android_img(b'twrp=1', b'twrp-image-bytes')
        if twrp is not False:
            self.files['/store/techo5/twrp.img'] = twrp
        if extra_files:
            self.files.update(extra_files)

    def probe_output(self):
        lines = [
            'type=' + self.type_id,
            'serial=' + self.serial,
        ]
        if '/store/techo5/twrp.img' in self.files:
            lines.append('twrp=/store/techo5/twrp.img')
        if '/dev/mmcblk0boot0' in self.files:
            lines.append('PART:preloader=/dev/mmcblk0boot0')
        for name, dev in self.part_devs.items():
            lines.append('PART:%s=%s' % (name, dev))
        return '\n'.join(lines) + '\n'

    def run(self, args, stdout=None, stderr=None, **kwargs):
        cmd = args[-1]
        if 'echo type=' in cmd and 'PART:preloader=' in cmd:
            return subprocess.CompletedProcess(args, 0, stdout=self.probe_output().encode())
        if cmd.startswith('md5sum '):
            out = []
            for raw in cmd[len('md5sum '):].split():
                path = raw.strip("'")
                if path not in self.files:
                    return subprocess.CompletedProcess(args, 1, stdout=('missing ' + path).encode())
                out.append('%s  %s' % (md5_bytes(self.files[path]), path))
            return subprocess.CompletedProcess(args, 0, stdout=('\n'.join(out) + '\n').encode())
        if cmd.startswith('cat '):
            path = cmd[4:].strip("'")
            if path not in self.files:
                return subprocess.CompletedProcess(args, 1, stderr=b'missing')
            stdout.write(self.files[path])
            return subprocess.CompletedProcess(args, 0, stderr=b'')
        raise AssertionError('unexpected ssh command: %r' % (args,))


import subprocess  # noqa: E402


class BackupTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.mkdtemp(prefix='t5-bkp-')

    def tearDown(self):
        shutil.rmtree(self.tmp, ignore_errors=True)

    def invoke(self, unit, *argv):
        old = sys.argv
        sys.argv = ['backup.py', '--backups', self.tmp, '--ssh', sys.executable] + list(argv)
        try:
            with mock.patch.object(backup.subprocess, 'run', side_effect=unit.run):
                backup.main()
        finally:
            sys.argv = old

    def invoke_fail(self, unit, *argv):
        with self.assertRaises(reverboxlib.Fail) as ctx:
            self.invoke(unit, *argv)
        return str(ctx.exception)

    def test_full_backup_reads_twrp_from_store_not_live_recovery(self):
        unit = FakeSSHUnit()
        self.invoke(unit, '--serial', unit.serial, '--address', '192.0.2.10')
        dest = os.path.join(self.tmp, unit.serial)
        for p in imagelib.PARTS:
            self.assertTrue(os.path.isfile(os.path.join(dest, p + '.img')), p)
        with open(os.path.join(dest, 'recovery.img'), 'rb') as f:
            got = f.read()
        self.assertEqual(got, unit.files['/store/techo5/twrp.img'])
        self.assertFalse(imagelib.is_linux_image(os.path.join(dest, 'recovery.img')))

    def test_boot_only_reads_the_twrp_copy_alone(self):
        unit = FakeSSHUnit()
        self.invoke(unit, '--address', '192.0.2.11', '--boot-only')
        dest = os.path.join(self.tmp, unit.serial)
        self.assertEqual(os.listdir(dest), ['recovery.img'])
        with open(os.path.join(dest, 'recovery.img'), 'rb') as f:
            self.assertEqual(f.read(), unit.files['/store/techo5/twrp.img'])

    def test_refuses_mismatched_or_unsafe_serial(self):
        unit = FakeSSHUnit(serial='G090LF0000000001')
        err = self.invoke_fail(unit, '--serial', 'G090LF0000000999', '--address', '192.0.2.10')
        self.assertIn("reports serial 'G090LF0000000001'", err)
        err2 = self.invoke_fail(unit, '--serial', '../escape', '--address', '192.0.2.10')
        self.assertIn('invalid serial', err2)

    def test_refuses_missing_or_techo5_twrp_in_store(self):
        missing = FakeSSHUnit(twrp=False)
        err = self.invoke_fail(missing, '--serial', missing.serial, '--address', '192.0.2.10')
        self.assertIn('/store/techo5/twrp.img is missing', err)

        wrong = FakeSSHUnit(twrp=android_img(b'console=ttyMT0 techo5.stay_minutes=15', b'linux'))
        err2 = self.invoke_fail(wrong, '--serial', wrong.serial, '--address', '192.0.2.10')
        self.assertIn('Reverbox boot image, not TWRP', err2)
        self.assertFalse(os.path.exists(os.path.join(self.tmp, wrong.serial, 'recovery.img')))

    def test_refuses_any_other_model(self):
        unit = FakeSSHUnit(type_id='A3S5BH2HU6VAYF', serial='G0922H0000000003')
        err = self.invoke_fail(unit, '--address', '192.0.2.12')
        self.assertIn('not an Echo 2nd gen (radar)', err)
        self.assertFalse(os.path.exists(os.path.join(self.tmp, unit.serial)))

    def test_keeps_existing_twrp_backup_and_versions_changed_partition(self):
        unit = FakeSSHUnit()
        self.invoke(unit, '--serial', unit.serial, '--address', '192.0.2.10')
        dest = os.path.join(self.tmp, unit.serial)
        first_twrp = unit.files['/store/techo5/twrp.img']
        unit.files['/store/techo5/twrp.img'] = android_img(b'twrp=2', b'different-twrp')
        unit.files[unit.part_devs['misc']] = b'new-misc-bytes'
        self.invoke(unit, '--serial', unit.serial, '--address', '192.0.2.10')
        with open(os.path.join(dest, 'recovery.img'), 'rb') as f:
            self.assertEqual(f.read(), first_twrp)
        stamped = [n for n in os.listdir(dest) if n.startswith('misc-') and n.endswith('.img')]
        self.assertEqual(len(stamped), 1)

    def test_backups_folder_from_the_environment(self):
        """REVERBOX_BACKUPS names the folder; TECHO5_BACKUPS, its earlier name, still does when only it is set."""
        unit = FakeSSHUnit()
        for env, used in (({'TECHO5_BACKUPS': 'earlier'}, 'earlier'),
                          ({'TECHO5_BACKUPS': 'earlier', 'REVERBOX_BACKUPS': 'new'}, 'new')):
            env = {k: os.path.join(self.tmp, v) for k, v in env.items()}
            with self.subTest(sorted(env)), mock.patch.dict(os.environ, env), \
                    mock.patch.object(sys, 'argv', ['backup.py', '--address', '192.0.2.10', '--boot-only',
                                                    '--ssh', sys.executable]), \
                    mock.patch.object(backup.subprocess, 'run', side_effect=unit.run):
                backup.main()
                self.assertTrue(os.path.isfile(os.path.join(self.tmp, used, unit.serial, 'recovery.img')))
                shutil.rmtree(os.path.join(self.tmp, used))

    def test_update_boot_points_to_backup_when_missing_or_a_linux_image(self):
        def fake_ssh(args, **kwargs):
            return subprocess.CompletedProcess(args, 0, stdout=b'type=A7WXQPH584YP\nrelease=3.18.19\n')

        old = sys.argv
        try:
            sys.argv = ['update-boot.py', '--serial', 'G090LF0000000001', '--address', '192.0.2.10',
                        '--backups', self.tmp, '--work', os.path.join(self.tmp, 'work'), '--ssh', sys.executable]
            with mock.patch.object(update_boot.subprocess, 'run', side_effect=fake_ssh):
                with self.assertRaises(reverboxlib.Fail) as ctx:
                    update_boot.main()
            self.assertIn('tools/backup.py --serial G090LF0000000001 --address 192.0.2.10', str(ctx.exception))

            unit_dir = os.path.join(self.tmp, 'G090LF0000000001')
            os.makedirs(unit_dir, exist_ok=True)
            with open(os.path.join(unit_dir, 'recovery.img'), 'wb') as f:
                f.write(android_img(b'techo5.stay_minutes=15', b'linux'))
            with mock.patch.object(update_boot.subprocess, 'run', side_effect=fake_ssh):
                with self.assertRaises(reverboxlib.Fail) as ctx2:
                    update_boot.main()
            self.assertIn("not the unit's TWRP Android boot image", str(ctx2.exception))
        finally:
            sys.argv = old


if __name__ == '__main__':
    unittest.main()
