#!/usr/bin/env python3
"""tools/install-rescue.py with made-up images: what each of its steps refuses, what it writes and in which order, and
that --dry-run writes nothing. The unit is stood in for; no unit is touched. What its commands do on a unit when the
power goes in the middle is in tools/test_rescue_writers.py.

    python3 tools/test_install_rescue.py
"""
import contextlib
import hashlib
import importlib.util
import io
import os
import shutil
import subprocess
import sys
import tarfile
import tempfile
import unittest
from unittest import mock

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import reverboxlib  # noqa: E402

_spec = importlib.util.spec_from_file_location('install_rescue', os.path.join(HERE, 'install-rescue.py'))
ir = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(ir)

SERIAL = 'G0TEST0000000001'
FULL = ir.build_rescue.MAX_SIZE
FIREOS = (b'ANDROID!' + bytes(2040) + b'the boot image of Fire OS').ljust(FULL, b'\0')
IDENT = b'\x12\x34' * 10  # the SHA-1 in the image's header
TAG = b'\x56' * 12  # what this write puts behind it
IMAGE = b'ANDROID!' + bytes(40) + ir.build_rescue.MARK.ljust(16, b'\0') + bytes(512) + IDENT + bytes(12) + b'the rescue system'
WRITTEN = IMAGE[:596] + TAG + IMAGE[608:]
HERE_ID = (IDENT + TAG).hex()
RAN = {'id': HERE_ID, 'ran': HERE_ID, 'back': '1'}
FILES = {'usr/share/techo5/firmware/' + n: (0o100644, b'firmware ' + n.encode()) for n in ir.build_rescue.FIRMWARE}
FILES['etc/techo5/rescue-password'] = (0o100600, b'made up for this test\n')


def sha(data):
    return hashlib.sha256(data).hexdigest()


class Unit:
    """Answers the probe from kv and what p11 holds, and notes every other command with what it was fed."""

    def __init__(self, holds=FIREOS, **kv):
        self.holds, self.did, self.fails = holds, [], None
        type_id = next(t for t, board in ir.BOARD_TYPE_IDS.items() if board == 'radar')
        self.kv = {'type': type_id, 'serial': SERIAL, 'slot': '_b', 'linux': '1', 'p8': 'misc', 'p11': 'boot_b', 'p12': 'recovery',
                   'sectors': '32768', 'message': 'boot-recovery', 'tries': 'TECHO5-TRIES 0 healthy', 'store': 'y', 'data': 'y',
                   'free': '200000', 'now': sha(holds), 'id': holds[576:608].hex(), 'ran': '', 'back': '0', 'fixed': '', 'end': 'yes'}
        self.kv.update({n: sha(b'firmware ' + n.encode()) for n in ir.build_rescue.FIRMWARE})
        self.kv.update(kv)

    def run(self, command, stdin=b''):
        if command == ir.PROBE:
            return 0, '\n'.join('%s=%s' % x for x in self.kv.items())
        self.did.append((command, stdin))
        return (1, 'it did not work') if self.fails == len(self.did) else (0, '')

    def save(self, path, out):
        with open(out, 'wb') as f:
            f.write(self.holds)
        return 0


class Install(unittest.TestCase):
    def setUp(self):
        d = tempfile.TemporaryDirectory()
        self.addCleanup(d.cleanup)
        self.backups = d.name
        self.folder = os.path.join(d.name, SERIAL)
        os.makedirs(self.folder)
        self.put('reverbox-rescue.img', IMAGE)
        self.put('boot_b.img', FIREOS)

    def put(self, name, data):
        with open(os.path.join(self.folder, name), 'wb') as f:
            f.write(data)

    def run_tool(self, action, unit, *extra):
        argv = ['install-rescue.py', action, '--serial', SERIAL, '--address', '192.0.2.7', '--backups', self.backups]
        said = io.StringIO()
        with mock.patch.object(sys, 'argv', argv + list(extra)), mock.patch.object(ir, 'Unit', return_value=unit), \
                mock.patch.object(ir, 'need'), mock.patch.object(ir.os, 'urandom', return_value=TAG), contextlib.redirect_stdout(said), \
                mock.patch.object(ir.build_rescue, 'read_image', return_value=(b'', FILES)):
            ir.main()
        self.assertNotIn(FILES['etc/techo5/rescue-password'][1].decode().strip(), said.getvalue())
        return said.getvalue()

    def refused(self, action, why, unit, *extra):
        with self.assertRaisesRegex(reverboxlib.Fail, why):
            self.run_tool(action, unit, *extra)
        self.assertEqual(unit.did, [])

    def test_write(self):
        unit = Unit()
        said = self.run_tool('write', unit)
        steps = ir.on_unit(SERIAL, ir.flash_steps(len(WRITTEN), sha(WRITTEN), sha(FIREOS)))
        self.assertEqual(unit.did, [(c, WRITTEN if fed else b'') for _, c, fed in steps])
        self.assertEqual(len(unit.did), 5)
        # A test start asked for (install.py) was for the image that goes.
        self.assertIn('rm -f /store/techo5/rescue-fixed /store/techo5/rescue-probe && sync', unit.did[0][0])
        self.assertNotIn('> /store/techo5/rescue-fixed', ''.join(c for c, _ in unit.did))
        self.assertIn('saved already: boot_b.img', said)
        self.assertIn('does not count on it yet', said)

    def test_an_image_under_its_earlier_name_is_still_found(self):
        os.replace(os.path.join(self.folder, 'reverbox-rescue.img'), os.path.join(self.folder, 'techo5-rescue.img'))
        unit = Unit()
        self.run_tool('write', unit)
        self.assertEqual(unit.did[1][1], WRITTEN)
        # With both there, the one under the name it has now.
        self.put('reverbox-rescue.img', IMAGE[:-1] + b'2')
        unit = Unit()
        self.run_tool('write', unit)
        self.assertEqual(unit.did[1][1], WRITTEN[:-1] + b'2')

    def test_what_p11_holds_is_saved_first(self):
        other = FIREOS[:-1] + b'x'
        self.run_tool('write', Unit(other))
        with open(os.path.join(self.folder, 'boot_b-%s.img' % sha(other)[:12]), 'rb') as f:
            self.assertEqual(f.read(), other)
        unit = Unit(other[:-1] + b'y')
        unit.holds = b'cut short'
        self.refused('write', 'could not be saved whole', unit)
        self.assertEqual([n for n in os.listdir(self.folder) if n.endswith('.part')], [])

    def test_the_dry_run_writes_nothing(self):
        before = sorted(os.listdir(self.folder))
        for action, unit, writes in (('write', Unit(FIREOS[:-1] + b'x'), 5), ('arm', Unit(**RAN), 3), ('remove', Unit(FIREOS[:-1] + b'x'), 6),
                                     ('check', Unit(**RAN), 0)):
            with self.subTest(action):
                said = self.run_tool(action, unit, '--dry-run')
                self.assertEqual(unit.did, [])
                self.assertEqual(len([line for line in said.splitlines() if line.lstrip(' -').split('.')[0].isdigit()]), writes, said)
        self.assertEqual(sorted(os.listdir(self.folder)), before)

    def test_another_unit_is_refused(self):
        for why, kv in (('for the', {'type': 'A0000000000000'}), ('another serial', {'serial': 'G0TEST0000000002'}),
                        ('does not run Reverbox', {'linux': '0'}), ('partitions', {'p11': 'boot_a'}), ('partitions', {'sectors': '16384'}),
                        ('not _b', {'slot': '_a'}), ('not mounted', {'store': ''}), ('not mounted', {'data': ''}),
                        ('could not be read', {'now': ''}), ('could not read the unit', {'end': ''})):
            for action in ('write', 'check', 'arm', 'remove'):
                with self.subTest(why=why, action=action):
                    self.refused(action, why, Unit(**kv))

    def test_a_unit_that_is_not_ready_is_refused(self):
        for message, tries in (('', 'TECHO5-TRIES 0 healthy'), ('boot-fastboot', 'TECHO5-TRIES 0 healthy'), ('boot-recovery', 'TECHO5-TRIES 1')):
            for action in ('write', 'arm', 'remove'):
                with self.subTest(message=message, action=action):
                    self.refused(action, 'not reported itself healthy', Unit(message=message, tries=tries, **RAN))
        self.refused('write', '40 MB', Unit(free='1000'))
        self.refused('remove', '40 MB', Unit(free='1000'))
        self.refused('write', 'built for another unit', Unit(**{'WMT_SOC.cfg': sha(b'another')}))

    def test_arm_only_with_the_mark_of_this_image(self):
        for action in ('check', 'arm'):
            self.refused(action, 'does not hold this image', Unit(ran=HERE_ID))
            self.refused(action, 'no mark', Unit(id=HERE_ID))
            self.refused(action, 'another write or image', Unit(id=HERE_ID, ran='ab' * 32, back='1'))
            # The same image, but the mark is from before it was written again.
            self.refused(action, 'another write or image', Unit(id=HERE_ID, ran=IDENT.hex() + '78' * 12))
            self.refused(action, 'has not gone back', Unit(id=HERE_ID, ran=HERE_ID))
        unit = Unit(**RAN)
        self.assertIn('does not count on it yet', self.run_tool('check', unit))
        self.assertEqual(unit.did, [])
        self.run_tool('arm', unit)
        with open(ir.RETURN_SCRIPT, 'rb') as f:
            script = f.read().replace(b'\r\n', b'\n')
        self.assertEqual([fed for _, fed in unit.did], [FILES['etc/techo5/rescue-password'][1], script, b''])
        self.assertIn('rescue-fixed', unit.did[-1][0])
        self.assertIn('counts on it', self.run_tool('check', Unit(fixed='y', **RAN)))

    def test_remove(self):
        self.put('boot_b-%s.img' % sha(IMAGE)[:12], IMAGE.ljust(FULL, b'\0'))  # an earlier rescue system: not taken
        unit = Unit(IMAGE.ljust(FULL, b'\0'))
        self.run_tool('remove', unit)
        want = ir.on_unit(SERIAL, ir.flash_steps(FULL, sha(FIREOS), sha(IMAGE.ljust(FULL, b'\0'))) + ir.cleanup_steps())
        self.assertEqual(unit.did, [(c, FIREOS if fed else b'') for _, c, fed in want])
        # Put back already: only the rest.
        unit = Unit()
        self.run_tool('remove', unit)
        self.assertEqual([c for c, _ in unit.did], [want[0][1], want[-1][1]])

    def test_remove_with_no_clear_backup(self):
        self.put('boot_b-0123456789ab.img', FIREOS[:-1] + b'x')
        self.refused('remove', 'several different backups', Unit())
        self.run_tool('remove', Unit(), '--boot-b', os.path.join(self.folder, 'boot_b.img'))
        self.refused('remove', 'rescue system itself', Unit(), '--boot-b', self.whole(IMAGE))
        self.refused('remove', 'not a copy of boot_b', Unit(), '--boot-b', os.path.join(self.folder, 'reverbox-rescue.img'))
        for name in ('boot_b.img', 'boot_b-0123456789ab.img'):
            os.remove(os.path.join(self.folder, name))
        self.refused('remove', 'no backup', Unit())

    def whole(self, data):
        self.put('whole.img', data.ljust(FULL, b'\0'))
        return os.path.join(self.folder, 'whole.img')

    def test_a_step_that_fails_ends_it(self):
        for n in range(1, 6):
            unit = Unit()
            unit.fails = n
            with self.subTest(n), self.assertRaisesRegex(reverboxlib.Fail, 'step %d failed: it did not work' % n):
                self.run_tool('write', unit)
            # And then the image that was sent is removed again.
            self.assertEqual(len(unit.did), n + 1)
            self.assertIn('rm -f /store/techo5/boot_b-next.img && sync', unit.did[-1][0])
            self.assertNotIn('boot_b-prev.img', unit.did[-1][0])

    def test_every_write_gives_the_image_an_id_of_its_own(self):
        a, b = ir.tagged(IMAGE), ir.tagged(IMAGE)
        self.assertNotEqual(a, b)
        for data in (a, b):
            self.assertEqual((data[:596], data[608:]), (IMAGE[:596], IMAGE[608:]))


# /proc/mounts of a healthy unit: the store is listed again for its bind mount into the slot.
STORE = '/dev/mmcblk0p15 /store ext4 rw,noatime,data=ordered 0 0\n'
ROOT = '/dev/mmcblk0p15 / ext4 rw,noatime,data=ordered 0 0\n'
DATA = '/dev/mmcblk0p16 /data ext4 rw,noatime,commit=60,data=ordered 0 0\n'


@unittest.skipUnless(shutil.which('sh'), 'needs a POSIX shell')
class Mounts(unittest.TestCase):
    """The probe's lines about the mounts, run by a shell against a made-up list."""

    def judge(self, mounts):
        lines = [line for line in ir.PROBE.splitlines() if line.startswith(('echo store=', 'echo data='))]
        self.assertEqual(len(lines), 2)
        script = '\n'.join(lines).replace('/proc/mounts', 'mounts').replace('/store/techo5/.techo5-store', 'marker')
        with tempfile.TemporaryDirectory() as d:
            for name, text in (('mounts', mounts), ('marker', '')):
                with open(os.path.join(d, name), 'w', newline='\n') as f:
                    f.write(text)
            out = subprocess.run([shutil.which('sh'), '-c', script], cwd=d, stdout=subprocess.PIPE, check=True).stdout
        ir.probe(Unit(**dict(line.split('=', 1) for line in out.decode().splitlines())), SERIAL)

    def test_a_healthy_unit_is_taken(self):
        for name, mounts in (('as measured', STORE + ROOT + STORE + DATA), ('one /store', STORE + DATA)):
            with self.subTest(name):
                self.judge(mounts)

    def test_a_missing_or_wrong_mount_is_refused(self):
        for name, mounts in (('no /store', ROOT + DATA), ('no /data', STORE + ROOT + STORE),
                             ('/store read-only', STORE.replace(' rw,', ' ro,') + DATA),
                             ('/data read-only', STORE + DATA.replace(' rw,', ' ro,')),
                             ('another device on /store', STORE.replace('p15', 'p14') + DATA),
                             ('another device on /data', STORE + DATA.replace('p16', 'p14'))):
            with self.subTest(name), self.assertRaisesRegex(reverboxlib.Fail, 'not mounted'):
                self.judge(mounts)


class Booting(Unit):
    """A unit as ensure() sees it: its firmware as a tar, what is asked after the restart answered from verdict."""

    def __init__(self, holds=FIREOS, verdict='passes', **kv):
        Unit.__init__(self, holds, **kv)
        self.verdict, self.fed = verdict, {}

    def read(self, command):
        out = io.BytesIO()
        with tarfile.open(fileobj=out, mode='w') as t:
            for name in ir.build_rescue.FIRMWARE + ('ROMv2_lm_patch_1_0_hdr.bin',):
                info = tarfile.TarInfo('./' + name)
                info.size = len(b'firmware ' + name.encode())
                t.addfile(info, io.BytesIO(b'firmware ' + name.encode()))
        return 0, out.getvalue()

    def run(self, command, stdin=b''):
        if command.startswith('echo fixed='):
            if self.verdict == 'passes':
                return 0, 'fixed=%s\nprobe=' % self.fed['probe'].split()[1].decode()
            return 0, 'fixed=\nprobe=%s' % ('failed x' if self.verdict == 'fails' else 'running x')
        if 'rescue-probe; cat > $f.new' in command:
            self.fed['probe'] = stdin
        return Unit.run(self, command, stdin)


class Ensure(unittest.TestCase):
    """ensure(): what update-boot.py makes sure of before it writes Linux 6.18."""

    put = Install.put

    def setUp(self):
        Install.setUp(self)
        self.put('recovery.img', b'ANDROID!' + bytes(1000))
        self.built = IMAGE

    def ensure(self, unit, force=False):
        def build(header, kernel, program, firmware, rel, out, password, password_file, name=None):
            self.password = password
            with open(out, 'wb') as f:
                f.write(self.built)

        def read(path):
            with open(path, 'rb') as f:
                return f.read(), FILES
        rel = mock.Mock(version='v0')
        rel.rescue_files.return_value = ('kernel', 'program')
        clock = [0.0]
        stood_in = mock.Mock(time=lambda: clock[0], sleep=lambda s: clock.__setitem__(0, clock[0] + s))
        br = ir.build_rescue
        said = io.StringIO()
        with mock.patch.object(br, 'check_kernel', return_value=b'k'), mock.patch.object(br, 'check_program', return_value=b'p'), \
                mock.patch.object(br, 'check_header_image'), mock.patch.object(br, 'check_password_file'), \
                mock.patch.object(br, 'build_unit_image', build), mock.patch.object(br, 'read_image', read), \
                mock.patch.object(ir.os, 'urandom', return_value=TAG), mock.patch.object(ir, 'time', stood_in), \
                contextlib.redirect_stdout(said):
            wrote = ir.ensure(unit, SERIAL, self.folder, rel, os.path.join(self.backups, 'work'), force)
        self.assertNotIn(FILES['etc/techo5/rescue-password'][1].decode().strip(), said.getvalue())
        return wrote

    def writes(self, unit):
        return [c for c, _ in unit.did if 'of=/dev/mmcblk0p11' in c]

    def test_a_current_one_is_left_alone(self):
        unit = Booting(IMAGE.ljust(FULL, b'\0'), fixed='y')
        self.built = IMAGE.ljust(FULL, b'\0')
        self.assertFalse(self.ensure(unit))
        self.assertEqual(unit.did, [])

    def test_force_writes_a_current_one_again_and_tests_it(self):
        unit = Booting(IMAGE.ljust(FULL, b'\0'), fixed='y')
        self.built = IMAGE.ljust(FULL, b'\0')
        self.assertTrue(self.ensure(unit, force=True))
        self.assertEqual(len(self.writes(unit)), 1)
        self.assertEqual(unit.fed['probe'], ('pending %s\n' % HERE_ID).encode())
        self.assertIn('reboot', unit.did[-1][0])

    def test_a_missing_one_is_written_and_tested_before_it_is_counted_on(self):
        unit = Booting()
        self.assertTrue(self.ensure(unit))
        self.assertEqual(len(self.writes(unit)), 1)
        commands = [c for c, _ in unit.did]
        # Nothing of ours makes the unit count on it: only the test does.
        self.assertNotIn('> /store/techo5/rescue-fixed', ''.join(commands))
        self.assertEqual(unit.fed['probe'], ('pending %s\n' % HERE_ID).encode())
        self.assertIn('reboot', commands[-1])
        with open(os.path.join(self.folder, 'rescue-password.txt')) as f:
            self.assertEqual(f.read().strip(), self.password)

    def test_an_older_one_is_renewed_and_keeps_the_password(self):
        older = (IMAGE[:576] + b'\x01' * 20 + IMAGE[596:]).ljust(FULL, b'\0')
        unit = Booting(older, fixed='y')
        self.assertTrue(self.ensure(unit))
        self.assertEqual(len(self.writes(unit)), 1)
        self.assertEqual(self.password, FILES['etc/techo5/rescue-password'][1].decode().strip())

    def test_one_that_never_passed_its_test_is_written_again(self):
        unit = Booting(IMAGE.ljust(FULL, b'\0'))
        self.built = IMAGE.ljust(FULL, b'\0')
        self.assertTrue(self.ensure(unit))
        self.assertEqual(len(self.writes(unit)), 1)

    def test_a_test_that_does_not_pass_stops(self):
        for verdict, why in (('fails', 'did not pass its test'), ('silent', 'as passed within')):
            with self.subTest(verdict):
                with self.assertRaisesRegex(reverboxlib.Fail, why):
                    self.ensure(Booting(verdict=verdict))

    def test_another_slot_writes_nothing(self):
        unit = Booting(slot='_a')
        with self.assertRaisesRegex(reverboxlib.Fail, 'not _b'):
            self.ensure(unit)
        self.assertEqual(unit.did, [])


if __name__ == '__main__':
    unittest.main()
