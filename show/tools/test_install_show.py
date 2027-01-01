#!/usr/bin/env python3
"""Offline tests for install-show.py: no unit, no network.

    python3 tools/test_install_show.py

The unlock check before the flash (#168) and what the wait for the rescue console says about where
the unit is (#166), with adb and fastboot stood in for.
"""
import argparse
import base64
import contextlib
import errno
import hashlib
import http.client
import importlib.util
import io
import os
import socket
import ssl
import struct
import subprocess
import sys
import tempfile
import time
import types
import unittest
import urllib.error
import zlib
from unittest import mock

HERE = os.path.dirname(os.path.abspath(__file__))
spec = importlib.util.spec_from_file_location('install_show', os.path.join(HERE, 'install-show.py'))
inst = importlib.util.module_from_spec(spec)
spec.loader.exec_module(inst)
lib = sys.modules.get('techo5lib') or __import__('techo5lib')

IDS = ('1d6b', '0104')


class Getvar(unittest.TestCase):
    def test_answer(self):
        out = 'kaeru-version: 2.0.0\nFinished. Total time: 0.001s'
        self.assertEqual(inst.getvar(out, 'kaeru-version'), '2.0.0')

    def test_bootloader_prefix(self):
        self.assertEqual(inst.getvar('(bootloader) unlock_status: true\nOKAY', 'unlock_status'), 'true')

    def test_no_answer(self):
        out = "getvar:kaeru-version FAILED (remote: 'GetVar Variable Not found')\nFinished. Total time: 0.001s"
        self.assertEqual(inst.getvar(out, 'kaeru-version'), '')
        self.assertEqual(inst.getvar('kaeru-version:\nFinished.', 'kaeru-version'), '')


class ScriptFastboot:
    """A fastboot stood in for by a short Python script, run as the real one would be."""
    serial = 'SERIAL1'

    def __init__(self, script):
        self.base = [sys.executable, '-c', script]


class FastbootGetvar(unittest.TestCase):
    def test_answer(self):
        fb = ScriptFastboot('import sys; print("kaeru-version: 2.0.0"); print("Finished.")')
        self.assertEqual(inst.fastboot_getvar(fb, 'kaeru-version'), '2.0.0')

    def test_asked_of_the_unit(self):
        fb = ScriptFastboot('import sys; print("unlock_status: " + " ".join(sys.argv[1:]))')
        self.assertEqual(inst.fastboot_getvar(fb, 'unlock_status'), '-s SERIAL1 getvar unlock_status')

    def test_no_answer_in_time_is_not_reported(self):
        # A bootloader that sits on the question must not hold up the install for good.
        fb = ScriptFastboot('import time; time.sleep(30)')
        with contextlib.redirect_stdout(io.StringIO()) as out:
            self.assertEqual(inst.fastboot_getvar(fb, 'kaeru-version', seconds=1), '')
        self.assertIn('no answer', out.getvalue())


class FastbootNudge(unittest.TestCase):
    """A continue sent to a unit that left fastboot between the check and the command waits for it
    forever; the nudge gives up after its time and the install carries on (#257)."""

    def test_a_continue_nobody_answers_gives_up(self):
        fb = lib.Fastboot.__new__(lib.Fastboot)
        fb.serial, fb.base = 'SERIAL1', [sys.executable, '-c', 'import time; time.sleep(30)']
        start = time.time()
        code, out = fb.run('continue', timeout=1)
        self.assertEqual(code, -1)
        self.assertIn('no answer', out)
        self.assertLess(time.time() - start, 10)

    def test_an_answer_comes_back(self):
        fb = lib.Fastboot.__new__(lib.Fastboot)
        fb.serial, fb.base = 'SERIAL1', [sys.executable, '-c', 'print("resuming boot")']
        self.assertEqual(fb.run('continue', timeout=10), (0, 'resuming boot'))


class UnlockProblem(unittest.TestCase):
    def test_tested_unlock_passes(self):
        self.assertEqual(inst.unlock_problem('cronos', '2.0.0', 'true'), '')

    def test_no_answer_passes(self):
        # The tested unlock not naming itself is no reason to stop.
        self.assertEqual(inst.unlock_problem('cronos', '', ''), '')
        self.assertEqual(inst.unlock_problem('cronos', '', 'true'), '')

    def test_tested_unlock_with_a_build_tag_passes(self):
        # The genuine amonet-cronos v2.0.1 reports its version with a build tag (#257).
        self.assertEqual(inst.unlock_problem('cronos', '2.0.0-g7b11500', 'true'), '')
        self.assertIn('kaeru-version 2.0.01', inst.unlock_problem('cronos', '2.0.01', 'true'))

    def test_other_kaeru_stops(self):
        self.assertIn('kaeru-version 1.3', inst.unlock_problem('cronos', '1.3', 'true'))

    def test_old_unlock_stops(self):
        self.assertIn('unlock_status: false', inst.unlock_problem('cronos', '', 'false'))

    def test_help_says_what_was_written(self):
        self.assertIn('Nothing has been written', inst.unlock_help('S'))
        self.assertIn('refused the image', inst.unlock_help('S', refused=True))
        self.assertIn('fastboot -s S continue', inst.unlock_help('S'))

    def test_other_boards_not_checked(self):
        for dev in ('checkers', 'crown'):
            self.assertEqual(inst.unlock_problem(dev, '1.3', 'false'), '')


class FakeAdb:
    def __init__(self, state):
        self._state = state

    def state(self):
        return self._state


class FakeFastboot:
    serial = 'SERIAL1'

    def __init__(self, present):
        self._present = present

    def present(self):
        return self._present


def usb_tree(root, name, ids, tty=False):
    d = os.path.join(root, name)
    os.makedirs(d)
    for f, v in zip(('idVendor', 'idProduct'), ids):
        with open(os.path.join(d, f), 'w') as fh:
            fh.write(v + '\n')
    if tty:
        os.makedirs(os.path.join(d, name + '-1.0', 'tty', 'ttyACM0'))


class Whereabouts(unittest.TestCase):
    def test_twrp(self):
        self.assertIn('TWRP', inst.unit_whereabouts(FakeAdb('recovery'), FakeFastboot(False), IDS))

    def test_android(self):
        self.assertIn('LineageOS', inst.unit_whereabouts(FakeAdb('device'), FakeFastboot(False), IDS))

    def test_fastboot(self):
        h = inst.unit_whereabouts(FakeAdb(''), FakeFastboot(True), IDS)
        self.assertIn('fastboot -s SERIAL1 continue', h)

    @unittest.skipUnless(sys.platform.startswith('linux'), 'reads /sys/bus/usb on Linux')
    def test_nothing(self):
        if inst.usb_without_port(IDS):
            self.skipTest('a console without a port is plugged into this computer')
        self.assertEqual(inst.unit_whereabouts(FakeAdb(''), FakeFastboot(False), IDS), '')

    def test_usb_without_port(self):
        with tempfile.TemporaryDirectory() as root:
            self.assertFalse(inst.usb_without_port(IDS, root))
            usb_tree(root, '1-1', ('18d1', '4ee7'))
            self.assertFalse(inst.usb_without_port(IDS, root))
            usb_tree(root, '1-2', IDS, tty=True)
            self.assertFalse(inst.usb_without_port(IDS, root))
            usb_tree(root, '1-3', IDS)
            self.assertTrue(inst.usb_without_port(IDS, root))

    def test_screen_hint_covers_both_screens(self):
        self.assertIn('color bars', inst.SCREEN_HINT)
        self.assertIn('RESCUE', inst.SCREEN_HINT)


class StagePins(unittest.TestCase):
    """The intermediate step is one fixed TECHO5 release, and only exactly its two files."""

    def setUp(self):
        d = tempfile.TemporaryDirectory()
        self.addCleanup(d.cleanup)
        self.dir = d.name
        self.paths = {}
        pins = {}
        for which, data in (('rootfs', b'a root filesystem'), ('boot', b'a boot image')):
            name = inst.STAGE_FILES[which][0]
            self.paths[which] = os.path.join(self.dir, name)
            with open(self.paths[which], 'wb') as f:
                f.write(data)
            pins[which] = (name, len(data), hashlib.sha256(data).hexdigest())
        p = mock.patch.dict(inst.STAGE_FILES, pins)
        p.start()
        self.addCleanup(p.stop)

    def release(self, **shas):
        outer = self

        class Fake:
            def __init__(self, repo, tag, work):
                outer.asked = (repo, tag)
                self.manifest = {'rootfs': {'arm': {'sha256': shas.get('rootfs', inst.STAGE_FILES['rootfs'][2])}}}

            def signed(self, name):
                return {'sha256': shas.get('boot', inst.STAGE_FILES['boot'][2])}

            def rootfs(self, arch):
                return outer.paths['rootfs']

            def asset(self, name):
                return outer.paths['boot']
        p = mock.patch.object(inst, 'Release', Fake)
        p.start()
        self.addCleanup(p.stop)

    def test_downloads_from_the_one_fixed_release(self):
        self.release()
        self.assertEqual(inst.stage_files(self.dir), (self.paths['boot'], self.paths['rootfs']))
        self.assertEqual(self.asked, ('HuskerMinion/techo5', 'v1.6.91'))

    def test_a_manifest_naming_other_files_is_refused(self):
        for which in ('rootfs', 'boot'):
            with self.subTest(which):
                self.release(**{which: '0' * 64})
                with self.assertRaises(lib.Fail) as c:
                    inst.stage_files(self.dir)
                self.assertIn('no longer names', str(c.exception))

    def test_a_wrong_checksum_is_refused(self):
        self.release()
        for which in ('rootfs', 'boot'):
            with self.subTest(which):
                with open(self.paths[which], 'r+b') as f:
                    good = f.read(1)
                    f.seek(0)
                    f.write(b'X')
                with self.assertRaises(lib.Fail) as c:
                    inst.stage_files(self.dir)
                self.assertIn('the only one', str(c.exception))
                with self.assertRaises(lib.Fail):                  # a copy passed on the command line, the same
                    inst.stage_files(self.dir, self.paths['boot'], self.paths['rootfs'])
                with open(self.paths[which], 'r+b') as f:
                    f.write(good)


class OtherBoards(unittest.TestCase):
    """The 1st gen Show 5 and Show 8 have no Reverbox package: refused on every path before anything is written."""

    def run_main(self, device, *extra, state='device'):
        adb = mock.MagicMock()
        adb.return_value.state.return_value = state
        adb.return_value.sh.side_effect = lambda cmd: device if cmd.startswith('getprop') else ''
        fastboot = mock.MagicMock()
        d = tempfile.TemporaryDirectory()
        self.addCleanup(d.cleanup)
        argv = ['install-show.py', '--serial', 'SIMULATED', '--backups', d.name, '--work', d.name, '--force'] + list(extra)
        fakes = dict(Adb=adb, Fastboot=fastboot, Console=mock.MagicMock(), Release=mock.MagicMock(), need=mock.Mock(),
                     pick_unit=mock.Mock(return_value='SIMULATED'), resolve_lineage_zip=lambda z: z,
                     lineage_board=lambda z: device, lineage_zip_date=lambda z: None)
        with mock.patch.multiple(inst, **fakes), mock.patch.object(sys, 'argv', argv), \
                contextlib.redirect_stdout(io.StringIO()), self.assertRaises(lib.Fail) as c:
            inst.main()
        for write in ('push', 'root', 'reboot', 'exec_out_to_file'):
            getattr(adb.return_value, write).assert_not_called()
        self.assertEqual([c_.args[0] for c_ in adb.return_value.sh.call_args_list], ['getprop ro.product.device'])
        fastboot.return_value.run.assert_not_called()
        self.assertEqual(os.listdir(d.name), [], 'something was written on this computer')
        return str(c.exception)

    def test_refused(self):
        zip_path = __file__
        for device in ('checkers', 'crown'):
            for extra, state in (((), 'device'), (('--lineage-zip', zip_path), 'recovery'),
                                 (('--logo-only',), 'recovery')):
                with self.subTest(device=device, extra=extra):
                    said = self.run_main(device, *extra, state=state)
                    self.assertIn('tools/install-show5.py' if device == 'checkers' else 'Reverbox has no package', said)
                    self.assertIn('nothing was written', said)

    def test_gift_and_let_add_are_refused(self):
        for extra in ('--for-someone-else', '--let-home-assistant-add'):
            with self.subTest(extra), mock.patch.object(sys, 'argv', ['install-show.py', extra]), \
                    mock.patch.object(inst, 'need', mock.Mock(side_effect=AssertionError('went on'))):
                with self.assertRaises(lib.Fail) as c:
                    inst.main()
                self.assertIn('not possible on this Show', str(c.exception))


class LockedBootloader(unittest.TestCase):
    def test_the_text_fastboot_prints(self):
        self.assertTrue(inst.locked_bootloader("FAILED (remote: 'the command you input is restricted on locked hw')"))
        self.assertFalse(inst.locked_bootloader('FAILED (remote: image is not a boot image)'))
        self.assertFalse(inst.locked_bootloader(None))

    def test_help_points_to_the_unlock(self):
        text = inst.locked_help('Echo Show 5 1st gen')
        self.assertIn('unlock is not done, or did not take', text)
        self.assertIn('docs/install.md#unlock-the-bootloader-first', text)
        self.assertIn('Nothing has been written', text)


class FakeConsole:
    """A console stood in for: answers is what each run gives in turn (None for no answer), gone what
    the first run leaves in console.gone."""
    waiting_hint = staticmethod(lambda: '')
    blocked = ''

    def __init__(self, answers, gone=''):
        self.answers, self.asked, self.gone = list(answers), [], gone

    def run(self, command, wait=8):
        self.asked.append(command)
        self.gone = ''
        return self.answers.pop(0) if self.answers else None


class StoreFailed(unittest.TestCase):
    def fail_text(self, console, erased, o=None, seconds=180):
        with tempfile.TemporaryDirectory() as d, contextlib.redirect_stdout(io.StringIO()):
            with self.assertRaises(lib.Fail) as c:
                inst.store_failed(console, d, 'making the slot store', o, erased, 'WAY-BACK', seconds)
            text = str(c.exception)
            saved = os.path.exists(os.path.join(d, 'slot-store-restart.txt'))
        return text, saved

    def test_a_restart_is_said_as_one_and_the_evidence_saved(self):
        console = FakeConsole(['pstore lines\n----- rescue.log\nlog'], gone='port went away')
        text, saved = self.fail_text(console, 'yes')
        self.assertIn('the unit restarted, or its USB went away, while making the slot store (port went away)', text)
        self.assertIn('is erased', text)
        self.assertIn('#if-the-install-stops-at-the-slot-store', text)
        self.assertIn('slot-store-restart.txt', text)
        self.assertNotIn('None', text)
        self.assertTrue(saved)
        self.assertIn('console-ramoops', console.asked[0])
        self.assertIn('/data/techo5-linux/rescue.log', console.asked[0])

    def test_nothing_erased_says_how_to_go_back(self):
        text, _ = self.fail_text(FakeConsole([], gone='gone'), '', seconds=0)
        self.assertIn('Nothing was erased yet', text)
        self.assertIn('WAY-BACK', text)
        self.assertNotIn('finish the install by hand', text)

    def test_the_erasing_step_may_have_erased(self):
        text, _ = self.fail_text(FakeConsole([], gone='gone'), 'maybe', seconds=0)
        self.assertIn('may already be erased', text)

    def test_a_unit_that_never_comes_back_gets_the_by_hand_commands(self):
        text, saved = self.fail_text(FakeConsole([], gone='gone'), 'yes', seconds=0)
        self.assertIn('did not come back', text)
        self.assertIn('mount -t pstore', text)
        self.assertFalse(saved)

    def test_a_failure_without_a_restart_shows_the_output(self):
        text, _ = self.fail_text(FakeConsole([]), 'yes', o='mkfs said no')
        self.assertIn('making the slot store failed:\nmkfs said no', text)
        self.assertIn('finish the install by hand', text)


class NoFastboot:
    @staticmethod
    def present():
        return False


class RescueTimeout(unittest.TestCase):
    """A rescue console that never answers (#729): the install has erased nothing by then, and the
    message says so, with the cause when the console could not be opened and the two ways on."""

    def fail_text(self, console, los_boot):
        with self.assertRaises(lib.Fail) as c, contextlib.redirect_stdout(io.StringIO()):
            inst.wait_for_rescue(console, FakeAdb(''), NoFastboot, [False], los_boot, seconds=0)
        return str(c.exception)

    def test_a_console_that_cannot_be_opened_names_the_cause_and_says_nothing_was_erased(self):
        console = lib.Console('SERIAL1', IDS)
        console.blocked = '/dev/ttyACM0: Permission denied'
        with tempfile.TemporaryDirectory() as d:
            los_boot = os.path.join(d, 'boot-lineage.img')
            open(los_boot, 'wb').close()
            text = self.fail_text(console, los_boot)
        self.assertIn('timed out after 0 s waiting for the rescue console on USB', text)
        self.assertIn('/dev/ttyACM0: Permission denied', text)
        self.assertIn("'dialout'", text)
        self.assertIn('ModemManager', text)
        self.assertIn('Nothing was erased', text)
        self.assertIn('#if-the-install-stops-at-the-slot-store', text)
        self.assertIn('fastboot flash boot ' + los_boot, text)
        self.assertEqual(text.count('dialout'), 1)

    def test_without_the_backup_it_points_to_where_backups_go(self):
        text = self.fail_text(FakeConsole([]), '/nonexistent/boot-lineage.img')
        self.assertIn('Nothing was erased', text)
        self.assertIn('backups/<serial>/boot-lineage.img', text)
        self.assertNotIn('/nonexistent/', text)


class FirstBoot(unittest.TestCase):
    def watch(self, answers):
        console = FakeConsole(answers)
        with contextlib.redirect_stdout(io.StringIO()):
            return inst.first_boot(console, NoFastboot, [False], seconds=1, every=0)

    def test_daemon_seen_is_up(self):
        self.assertFalse(self.watch(['slot=- daemon=-', 'slot=a- daemon=123-']))

    def test_slot_started_then_console_gone_is_probably_up(self):
        self.assertTrue(self.watch(['slot=- daemon=-', 'slot=a- daemon=-']))

    def test_back_in_rescue_is_a_failure(self):
        with self.assertRaises(lib.Fail):
            self.watch(['slot=a- daemon=-', 'slot=- daemon=-'])

    def test_never_seen_is_a_failure(self):
        with self.assertRaises(lib.Fail):
            self.watch([])

    def test_slot_a_without_its_daemon_to_the_end_is_a_failure(self):
        # The console answers to the end, so it did not go away: the daemon never started.
        class Stuck(FakeConsole):
            def run(self, command, wait=8):
                return 'slot=a- daemon=-'
        with self.assertRaises(lib.Fail), contextlib.redirect_stdout(io.StringIO()):
            inst.first_boot(Stuck([]), NoFastboot, [False], seconds=1, every=0)


class DownloadChecked(unittest.TestCase):
    """A download that comes out wrong is tried once more, and the error says how much arrived (#393)."""

    def fetch_with(self, bodies, want):
        served = list(bodies)
        old = lib._open
        lib._open = lambda url: contextlib.closing(io.BytesIO(served.pop(0)))
        self.addCleanup(setattr, lib, '_open', old)
        out = os.path.join(tempfile.mkdtemp(), 'image.gz')
        with contextlib.redirect_stdout(io.StringIO()):
            lib.download_checked('https://example.invalid/image.gz', out, hashlib.sha256(want).hexdigest())
        return out

    def test_a_second_try_that_comes_out_right_is_kept(self):
        out = self.fetch_with([b'cut', b'whole image'], b'whole image')
        with open(out, 'rb') as f:
            self.assertEqual(f.read(), b'whole image')

    def test_two_wrong_says_how_much_arrived(self):
        with self.assertRaises(lib.Fail) as e:
            self.fetch_with([b'cut', b'cut'], b'whole image')
        self.assertIn('3 bytes arrived', str(e.exception))


class TrustedRoots(unittest.TestCase):
    """GitHub's certificate passes beside an expired copy of its root (techo5-dot#215)."""

    # SHA-256 of ISRG Root X1 and X2, from letsencrypt.org/certificates.
    ROOTS = {'96bcec06264976f37460779acf28c5a7cfe8a3c0aae11a8ffcee05c0bddf08c6',
             '69729b8e15a86efc177a57afb7171dfc64add28c2fca8cf1507e34453ccb1470'}

    def test_downloads_trust_the_good_roots_and_still_check(self):
        with mock.patch.object(lib.ssl, 'create_default_context', lambda: ssl.SSLContext(ssl.PROTOCOL_TLS_CLIENT)):
            context = lib._trust()  # a computer with no certificates of its own
        self.assertEqual({hashlib.sha256(c).hexdigest() for c in context.get_ca_certs(binary_form=True)}, self.ROOTS)
        self.assertEqual(context.verify_mode, ssl.CERT_REQUIRED)
        self.assertTrue(context.check_hostname)

    def test_a_download_uses_them(self):
        with mock.patch.object(lib.urllib.request, 'urlopen') as urlopen:
            lib._open('https://example.com/x')
        self.assertEqual(urlopen.call_args.kwargs['context'].verify_mode, ssl.CERT_REQUIRED)
        self.assertGreaterEqual(len(urlopen.call_args.kwargs['context'].get_ca_certs()), 2)


class DownloadRetries(unittest.TestCase):
    """A download that fails on the way is tried again, then ends with a plain message."""

    URL = 'https://example.invalid/model.tflite'

    def setUp(self):
        self.asked, self.waited = 0, []
        self.dir = tempfile.TemporaryDirectory()
        self.addCleanup(self.dir.cleanup)
        self.out = os.path.join(self.dir.name, 'model.tflite')

    def serve(self, answers, call):
        """call() with each answer served in turn, the last one for good: bytes, or an error to raise."""
        def answer(url):
            a = answers[min(self.asked, len(answers) - 1)]
            self.asked += 1
            if isinstance(a, Exception):
                raise a
            return contextlib.closing(a if hasattr(a, 'read') else io.BytesIO(a))
        with mock.patch.object(lib, '_open', answer), mock.patch.object(lib.time, 'sleep', self.waited.append), \
                contextlib.redirect_stdout(io.StringIO()):
            return call()

    def http(self, code):
        e = urllib.error.HTTPError(self.URL, code, 'no', {}, io.BytesIO())
        self.addCleanup(e.close)
        return e

    def checked(self):
        lib.download_checked(self.URL, self.out, hashlib.sha256(b'model').hexdigest())

    def test_a_passing_failure_is_tried_again(self):
        for e in (self.http(503), self.http(429), TimeoutError('timed out'), socket.timeout('timed out'),
                  ConnectionResetError('reset'), http.client.IncompleteRead(b'mo'),
                  urllib.error.URLError(socket.gaierror('no name')),
                  urllib.error.URLError(OSError(errno.ENETUNREACH, 'Network is unreachable')),
                  urllib.error.URLError(OSError(errno.EHOSTUNREACH, 'No route to host'))):
            with self.subTest(e=repr(e)):
                self.asked, self.waited = 0, []
                self.assertEqual(self.serve([e, b'model'], lambda: lib.fetch(self.URL)), b'model')
                self.assertEqual((self.asked, self.waited), (2, [lib.DOWNLOAD_WAITS[0]]))

    def test_a_busy_server_ends_with_a_plain_message(self):
        for call in (lambda: lib.fetch(self.URL), lambda: lib.download(self.URL, self.out), self.checked):
            self.asked, self.waited = 0, []
            with self.assertRaises(lib.Fail) as e:
                self.serve([self.http(503)], call)
            self.assertIn('run this again', str(e.exception))
            self.assertIn('503', str(e.exception))
            self.assertEqual(e.exception.code, 503)
            self.assertEqual(self.waited, list(lib.DOWNLOAD_WAITS))
            self.assertEqual(self.asked, len(lib.DOWNLOAD_WAITS) + 1)
            self.assertFalse(os.path.exists(self.out))

    def test_a_missing_file_a_refused_certificate_or_a_wrong_address_is_not(self):
        for e in (self.http(404), self.http(403), urllib.error.URLError(ssl.SSLCertVerificationError('refused')),
                  urllib.error.URLError('unknown url type: htps')):
            self.asked = 0
            with self.assertRaises(type(e)):
                self.serve([e], lambda: lib.fetch(self.URL))
            self.assertEqual((self.asked, self.waited), (1, []))

    def test_a_connection_that_drops_partway_starts_the_file_over(self):
        class Drops(io.BytesIO):
            def read(self, n=-1):
                got = super().read(n)
                if not got:
                    raise ConnectionResetError('reset')
                return got
        self.serve([Drops(b'mod'), b'model'], self.checked)
        with open(self.out, 'rb') as f:
            self.assertEqual(f.read(), b'model')
        self.assertEqual(self.asked, 2)

    def test_a_full_disk_is_not_the_servers_fault(self):
        with mock.patch.object(lib.shutil, 'copyfileobj', side_effect=OSError(28, 'No space left on device')):
            with self.assertRaises(OSError):
                self.serve([b'model'], lambda: lib.download(self.URL, self.out))
        self.assertEqual((self.asked, self.waited), (1, []))


class GiftInstall(unittest.TestCase):
    def run_main(self, *argv):
        old = sys.argv
        sys.argv = ['install-show.py'] + list(argv)
        try:
            inst.main()
        except lib.Fail as e:
            return str(e)
        finally:
            sys.argv = old

    def test_cannot_be_combined_with_name_wifi_or_key(self):
        for extra in (['--name', 'Kitchen'], ['--wifi', 'Net'], ['--wifi-passphrase-file', 'p.txt'],
                      ['--key-file', 'k.key']):
            err = self.run_main('--for-someone-else', *extra)
            self.assertIn('--for-someone-else', err or '', extra)
            self.assertIn(extra[0], err, extra)

    def test_gift_writes_the_marker_and_no_name_key_or_wifi(self):
        cmd = inst.provision_command(True, None, None, None, None)
        self.assertIn('/data/misc/techo5/firstrun', cmd)   # echod's layout.StateDir on the Shows
        # an earlier install's name, key and networks are removed; the configuration holds no network
        self.assertIn('rm -f /data/misc/techo5/name /data/misc/techo5/psk /data/techo5-linux/wifi.conf', cmd)
        self.assertIn('/data/techo5-linux/wpa_supplicant.conf', cmd)
        self.assertIn('ctrl_interface=/run/wpa update_config=0', cmd)
        self.assertNotIn('network={', cmd)
        self.assertNotIn('> /data/misc/techo5/name', cmd)
        self.assertNotIn('> /data/misc/techo5/psk', cmd)

    def test_usual_install_writes_name_and_key_and_no_marker(self):
        cmd = inst.provision_command(False, 'Kitchen', 'KEY', None, None)
        self.assertIn('/data/misc/techo5/name', cmd)
        self.assertIn('/data/misc/techo5/psk', cmd)
        self.assertNotIn('firstrun', cmd)

    def test_gift_still_takes_an_ssh_key(self):
        cmd = inst.provision_command(True, None, None, 'ssh-ed25519 AAAA', None)
        self.assertIn('firstrun', cmd)
        self.assertIn('authorized_keys', cmd)



class LetHomeAssistantAdd(unittest.TestCase):
    run_main = GiftInstall.run_main

    def test_cannot_be_combined_with_a_key_or_a_gift(self):
        for extra in (['--key-file', 'k.key'], ['--for-someone-else']):
            err = self.run_main('--let-home-assistant-add', *extra)
            self.assertIn('--let-home-assistant-add', err or '', extra)
            self.assertIn(extra[0], err, extra)

    def test_writes_the_name_and_the_marker_and_no_key(self):
        cmd = inst.provision_command(False, 'Kitchen', None, 'ssh-ed25519 AAAA', ('6e6574', '00'), let_add=True)
        self.assertIn('> /data/misc/techo5/name', cmd)
        self.assertIn(': > /data/misc/techo5/adopt-on-first-start', cmd)   # api/adopt_first.go's marker
        # a key from an earlier install would make echod ignore the marker
        self.assertIn('rm -f /data/misc/techo5/psk', cmd)
        self.assertNotIn('> /data/misc/techo5/psk', cmd)
        self.assertNotIn('firstrun', cmd)
        self.assertIn('authorized_keys', cmd)
        self.assertIn('wpa_supplicant.conf', cmd)

    def test_usual_install_writes_no_marker(self):
        cmd = inst.provision_command(False, 'Kitchen', 'KEY', None, None)
        self.assertNotIn('adopt-on-first-start', cmd)

    def test_needs_a_release_whose_daemon_knows_the_marker(self):
        on, off = types.SimpleNamespace(let_home_assistant_add=True), types.SimpleNamespace(let_home_assistant_add=False)
        least = 'v%d.%d.%d' % lib.LET_ADD_MIN_RELEASE
        older = 'v%d.%d.%d' % (lib.LET_ADD_MIN_RELEASE[:2] + (lib.LET_ADD_MIN_RELEASE[2] - 1,))
        for v in (older, 'v1.2.22', 'v0.0.0-dev', 'spot-v9.9.9'):
            with self.assertRaisesRegex(lib.Fail, least, msg=v):
                lib.check_let_add_release(on, v)
        lib.check_let_add_release(on, least)
        lib.check_let_add_release(on, 'v%d.%d.%d' % (lib.LET_ADD_MIN_RELEASE[0] + 1, 0, 0))
        lib.check_let_add_release(on, None)       # images of one's own: a note, not a stop
        lib.check_let_add_release(off, older)     # without the switch any release will do


class MdevConfParity(unittest.TestCase):
    def test_mdev_conf_and_shared_devices(self):
        here = os.path.dirname(os.path.abspath(__file__))
        with open(os.path.join(here, 'linux', 'rootfs', 'etc', 'mdev.conf'), encoding='utf-8') as f:
            rules = {line.split()[0]: line.split()[1:] for line in f if line.strip() and not line.startswith('#')}
        for dev in ('null', 'zero', 'full', 'random', 'urandom', 'tty', 'ptmx'):
            self.assertEqual(rules.get(dev), ['0:0', '666'], dev)
        # The kbase GPU node stays root's only, and first, as mdev applies the first rule that matches.
        self.assertEqual(rules.get('mali0'), ['0:0', '600'])
        self.assertEqual(next(iter(rules)), 'mali0')
        for script in (('linux', 'rootfs', 'etc', 'techo5', 'boot.sh'), ('linux', 'techo5-lib.sh')):
            with open(os.path.join(here, *script), encoding='utf-8') as f:
                self.assertIn('chmod 666 /dev/null /dev/zero /dev/full /dev/random /dev/urandom /dev/tty /dev/ptmx',
                              f.read())
        for builder in (('linux', 'build-image.sh'), ('linux', 'athena', 'mkstore.sh'),
                        ('linux', 'skylight', 'mkstore.sh'), ('linux', 'thinksmart', 'mkstore.sh')):
            with open(os.path.join(here, *builder), encoding='utf-8') as f:
                self.assertIn('mdev.conf', f.read(), builder)

    def test_builders_clear_dev_after_apk(self):
        here = os.path.dirname(os.path.abspath(__file__))
        for store in (('linux', 'athena', 'mkstore.sh'), ('linux', 'skylight', 'mkstore.sh'),
                      ('linux', 'thinksmart', 'mkstore.sh')):
            with open(os.path.join(here, *store), encoding='utf-8') as f:
                src = f.read()
            apk_at = src.rfind('"$APK"')
            clear_at = src.find('rm -rf "$R/dev" && install -d "$R/dev"')
            mkfs_at = src.find('\nmke2fs ')
            self.assertGreater(apk_at, 0, store)
            self.assertGreater(clear_at, apk_at, store)
            self.assertGreater(mkfs_at, clear_at, store)
        with open(os.path.join(here, 'linux', 'mkrootfs.sh'), encoding='utf-8') as f:
            src = f.read()
        apk_at = src.rfind('$APK')
        clear_at = src.find('rm -rf "$R/dev"\nmkdir -p "$R/store"')
        self.assertGreater(apk_at, 0)
        self.assertGreater(clear_at, apk_at)

    def test_fetch_inputs_prunes_stale_apks(self):
        import importlib.util
        here = os.path.dirname(os.path.abspath(__file__))
        spec = importlib.util.spec_from_file_location('fetch_inputs', os.path.join(here, 'fetch-inputs.py'))
        fi = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(fi)
        with tempfile.TemporaryDirectory() as d:
            apks = os.path.join(d, 'apks')
            apks312 = os.path.join(d, 'apks312')
            os.makedirs(apks)
            os.makedirs(apks312)
            for p in (os.path.join(apks, 'stale-1.0-r0.apk'), os.path.join(apks312, 'old-1.0-r0.apk')):
                open(p, 'wb').close()
            lst = os.path.join(d, 'packages.txt')
            with open(lst, 'w') as f:
                f.write('dropbear-2026.91-r0.apk\nwpa_supplicant-2.9-r8.apk\n')

            def fake_get_apk(filename, dest, branch='v3.24', arch='armv7'):
                os.makedirs(dest, exist_ok=True)
                out = os.path.join(dest, filename)
                open(out, 'wb').close()
                return out

            fi.get_apk = fake_get_apk
            keep = {}
            fi.get_list(lst, apks, d, keep)
            fi.keep_apk(keep, fi.get_apk('libgcc-15.2.0-r5.apk', apks))
            fi.prune_apks(keep)
            self.assertEqual(sorted(os.listdir(apks)), ['dropbear-2026.91-r0.apk', 'libgcc-15.2.0-r5.apk'])
            self.assertEqual(sorted(os.listdir(apks312)), ['wpa_supplicant-2.9-r8.apk'])


class ResolveLineageZip(unittest.TestCase):
    def test_expands_tilde_and_direct_path(self):
        with tempfile.TemporaryDirectory() as d:
            z = os.path.join(d, 'lineage-18.1-20260904-UNOFFICIAL-cronos.zip')
            open(z, 'wb').close()
            old_home = os.environ.get('HOME')
            os.environ['HOME'] = d
            try:
                self.assertEqual(inst.resolve_lineage_zip('~/lineage-18.1-20260904-UNOFFICIAL-cronos.zip', search_dirs=[]), z)
            finally:
                if old_home is None:
                    os.environ.pop('HOME', None)
                else:
                    os.environ['HOME'] = old_home

    def test_bare_filename_single_match_in_downloads_or_parent(self):
        with tempfile.TemporaryDirectory() as d:
            dl = os.path.join(d, 'Downloads')
            parent = os.path.join(d, 'parent')
            os.makedirs(dl)
            os.makedirs(parent)
            name = 'lineage-18.1-20260904-UNOFFICIAL-cronos.zip'
            target = os.path.join(dl, name)
            open(target, 'wb').close()
            with contextlib.redirect_stdout(io.StringIO()) as out:
                got = inst.resolve_lineage_zip(name, search_dirs=[dl, parent])
            self.assertEqual(got, target)
            self.assertIn('found ' + name, out.getvalue())

    def test_bare_filename_ambiguous_matches_stops(self):
        with tempfile.TemporaryDirectory() as d:
            dl = os.path.join(d, 'Downloads')
            parent = os.path.join(d, 'parent')
            os.makedirs(dl)
            os.makedirs(parent)
            name = 'lineage-18.1-20260904-UNOFFICIAL-cronos.zip'
            open(os.path.join(dl, name), 'wb').close()
            open(os.path.join(parent, name), 'wb').close()
            with self.assertRaises(lib.Fail) as ctx:
                inst.resolve_lineage_zip(name, search_dirs=[dl, parent])
            self.assertIn('more than one', str(ctx.exception))
            self.assertIn('--lineage-zip', str(ctx.exception))

    def test_missing_placeholder_hints_found_20260904_and_warns_20261014(self):
        with tempfile.TemporaryDirectory() as d:
            dl = os.path.join(d, 'Downloads')
            os.makedirs(dl)
            good = os.path.join(dl, 'lineage-18.1-20260904-UNOFFICIAL-cronos.zip')
            newer = os.path.join(dl, 'lineage-18.1-20261014-UNOFFICIAL-cronos.zip')
            open(good, 'wb').close()
            open(newer, 'wb').close()
            with self.assertRaises(lib.Fail) as ctx:
                inst.resolve_lineage_zip('lineage-18.1-XXXXXXXX-UNOFFICIAL-cronos.zip', search_dirs=[dl])
            msg = str(ctx.exception)
            self.assertIn('--lineage-zip', msg)
            self.assertIn(good, msg)
            self.assertIn('20261014 build (too new', msg)
            self.assertIn('lineage-18.1-cronos-v0.4', msg)


class FormatData(unittest.TestCase):
    """Whether TWRP formatted userdata is read from the partition, never from what TWRP says."""

    class Adb:
        GERMAN = 'Formatiere Data mit mke2fs...\nAbgeschlossen.\nSkript wurde verarbeitet'

        def __init__(self, says, formats=True, kind='ext4'):
            self.says, self.formats, self.kind, self.uuid, self.asked = says, formats, kind, 1, []

        def sh(self, cmd):
            self.asked.append(cmd)
            if cmd.startswith('for f in '):
                return '/sys/class/block/mmcblk0p16/uevent'
            if cmd.startswith('dd if=/dev/block/mmcblk0p16 '):
                raw = bytearray(152)
                if self.kind == 'ext4' or self.uuid > 1:
                    raw[56:58], raw[104:120] = b'\x53\xef', bytes([self.uuid]) * 16
                else:
                    raw[:] = b'\x5a' * 152     # encrypted
                return ' '.join('%02x' % b for b in raw)
            if cmd == 'twrp format data':
                self.uuid += self.formats
                return self.says
            if cmd == 'mount':
                return '/dev/block/mmcblk0p16 on /data type ext4 (rw)'
            if cmd.startswith('sha256sum /data/lineage.zip'):
                return hashlib.sha256(b'zip').hexdigest() + '  /data/lineage.zip'
            if cmd.startswith('twrp install'):
                return 'script succeeded: result was [1.0]'
            return ''

        def state(self):
            return 'recovery'

        def reboot(self, *a):
            pass

        def push(self, *a, **kw):
            pass

    def run_it(self, adb):
        out = io.StringIO()
        with tempfile.TemporaryDirectory() as d:
            path = os.path.join(d, 'lineage.zip')
            with open(path, 'wb') as f:
                f.write(b'zip')
            with mock.patch.object(inst, 'wait_for', lambda what, seconds, ready, every=1: self.assertTrue(ready())), \
                    contextlib.redirect_stdout(out), contextlib.redirect_stderr(out):
                inst.install_lineage(adb, path)
        return out.getvalue()

    def test_german_or_nothing_said_is_fine_when_the_file_system_is_new(self):
        for says in (self.Adb.GERMAN, ''):
            for kind in ('ext4', 'encrypted'):
                self.assertIn('userdata formatted', self.run_it(self.Adb(says, kind=kind)))

    def test_a_format_that_changed_nothing_ends_the_run(self):
        for kind in ('ext4', 'encrypted'):
            adb = self.Adb('Done processing script file', formats=False, kind=kind)
            with self.assertRaises(lib.Fail):
                self.run_it(adb)
            self.assertFalse([c for c in adb.asked if c.startswith('twrp install')])


class BootLogoWarning(unittest.TestCase):
    """An install that writes the boot logo says so, with the danger, before its one question."""

    class Stop(Exception):
        pass

    def install(self, path, *extra, device='cronos'):
        """main up to the logo write (or, without one, past the question) against made-up everything.
        path is 'twrp', 'rooted' or 'console'. Returns (output, output at the question)."""
        out = io.StringIO()
        asked = []

        class Adb:
            def __init__(self, *a):
                pass

            def state(self):
                return 'recovery' if path == 'twrp' else 'device'

            def sh(self, cmd):
                if cmd.startswith('getprop'):
                    return device
                if cmd == 'uname -r':
                    return inst.KERNEL_RELEASE
                if cmd == 'id':
                    return 'uid=0(root)' if path == 'rooted' else 'uid=2000(shell)'
                if cmd.startswith('md5sum'):
                    return 'x'
                return '1'

            def root(self):
                pass

            def reboot(self, *a):
                pass

            def push(self, *a, **kw):
                pass

        class Console:
            port = 'COM0'

            def __init__(self, *a):
                pass

            def run(self, cmd, timeout=10):
                if 'HAVE-STORE' in cmd:
                    return ''
                return 'VENDOR-SAVED MKSTORE-OK VENDOR-OK INSTALL-OK SLOT-VENDOR-OK'

        def stop(*a):
            raise self.Stop

        def question(force, lines, word='ERASE'):
            asked.append(out.getvalue())

        d = tempfile.TemporaryDirectory()
        self.addCleanup(d.cleanup)
        image = os.path.join(d.name, 'image')
        os.makedirs(os.path.join(d.name, 'SIMULATED'))
        for p in (image, os.path.join(d.name, 'SIMULATED', 'boot-lineage.img')):
            with open(p, 'wb') as f:
                f.write(b'x')
        argv = ['install-show.py', '--serial', 'SIMULATED', '--backups', d.name, '--work', d.name, '--name', 'Kitchen',
                '--any-unlock'] + list(extra)
        if path == 'twrp':
            argv += ['--lineage-zip', image]
        fakes = dict(Adb=Adb, Console=Console, Fastboot=mock.MagicMock(), Release=mock.MagicMock(), need=mock.Mock(),
                     pick_unit=mock.Mock(return_value='SIMULATED'), resolve_lineage_zip=lambda z: z,
                     lineage_board=lambda z: device, lineage_zip_date=lambda z: None, check_serial_access=mock.Mock(),
                     save_partitions=mock.Mock(return_value=1), save_expdb=mock.Mock(), confirm=question,
                     install_lineage=mock.Mock(), check_lineage_driver=mock.Mock(), wait_for=mock.Mock(),
                     wait_for_rescue=mock.Mock(), fastboot_getvar=mock.Mock(return_value=''), md5=lambda p: 'x',
                     put_logo=stop, put_logo_console=stop, provision_command=stop,
                     load_cronos618=mock.MagicMock(), stage_files=mock.Mock(return_value=(image, image)),
                     install_key=mock.Mock(return_value=(image, 'ssh-ed25519 AAAA')))
        fakes['Fastboot'].return_value.run.return_value = (0, '')
        with mock.patch.multiple(inst, **fakes), mock.patch.object(sys, 'argv', argv), \
                contextlib.redirect_stdout(out), self.assertRaises(self.Stop):
            inst.main()
        return out.getvalue(), asked[0]

    def test_warned_before_the_question_and_again_before_the_write(self):
        for path in ('twrp', 'rooted', 'console'):
            with self.subTest(path):
                out, at_question = self.install(path)
                for line in lib.LOGO_WARNING:
                    self.assertIn(line, at_question)
                self.assertNotIn(lib.LOGO_NOW, at_question)
                self.assertTrue(out.rstrip().endswith(lib.LOGO_NOW), out[-300:])

    def test_no_warning_without_a_logo_to_write(self):
        for path in ('twrp', 'rooted', 'console'):
            with self.subTest(path=path):
                out, _ = self.install(path, '--amazon-logo')
                self.assertNotIn('WARNING: this install also writes', out)
                self.assertNotIn(lib.LOGO_NOW, out)


class BootLogoMultiEntryAndRestore(unittest.TestCase):
    def _make_kaeru(self, length=8192, offset=1024, fill=b'\x11'):
        with open(inst.LOGO_FILE, 'rb') as f:
            logo = f.read()
        stock = bytearray(fill * length)
        stock[offset:offset + len(logo)] = b'\x22' * len(logo)
        patched = bytearray(stock)
        patched[offset:offset + len(logo)] = logo
        entry = dict(offset=offset, length=length,
                     stock=hashlib.sha256(bytes(stock)).hexdigest(),
                     logo=hashlib.sha256(bytes(patched)).hexdigest())
        return bytes(stock), bytes(patched), entry

    def test_put_logo_matches_second_entry_and_verifies_flash(self):
        stock1, _, e1 = self._make_kaeru(fill=b'\x33')
        stock2, patched2, e2 = self._make_kaeru(fill=b'\x44')
        expdb = bytearray(stock2 + b'\x00' * 4096)

        class MemAdb:
            def __init__(self):
                self.flash = bytearray(expdb)
                self.files = {}

            def sh(self, cmd):
                if 'PARTNAME=expdb' in cmd:
                    return '/sys/class/block/mmcblk0p7/uevent'
                if cmd.startswith('test -d /data/local/tmp'):
                    return 'yes'
                if cmd.startswith('sha256sum /dev/block/mmcblk0p7'):
                    return hashlib.sha256(bytes(self.flash)).hexdigest() + '  /dev/block/mmcblk0p7'
                if cmd.startswith('sha256sum /data/local/tmp/techo5-logo.bin'):
                    return hashlib.sha256(self.files['/data/local/tmp/techo5-logo.bin']).hexdigest() + '  logo'
                if cmd.startswith('dd if=') and ' seek=' in cmd:
                    assert 'conv=' not in cmd, 'TWRP dd refuses conv=: %r' % cmd
                    logo = self.files.pop('/data/local/tmp/techo5-logo.bin')
                    self.flash[e2['offset']:e2['offset'] + len(logo)] = logo
                    return ''
                return ''

            def push(self, src, dst):
                with open(src, 'rb') as f:
                    self.files[dst] = f.read()

            def exec_out_to_file(self, cmd, out):
                assert 'drop_caches' not in cmd
                with open(out, 'wb') as f:
                    f.write(bytes(self.flash[:8192]))

        with tempfile.TemporaryDirectory() as d:
            with open(os.path.join(d, 'p7-expdb.img'), 'wb') as f:
                f.write(bytes(expdb))
            old = inst.LOGO_KAERU.get('cronos')
            inst.LOGO_KAERU['cronos'] = (e1, e2)
            try:
                adb = MemAdb()
                res = inst.put_logo(adb, d, 'cronos')
                self.assertIn('written into expdb (p7) and read back', res)
                self.assertEqual(bytes(adb.flash[:e2['length']]), patched2)
            finally:
                inst.LOGO_KAERU['cronos'] = old

    def test_put_logo_restores_saved_expdb_on_bad_readback(self):
        stock, _, e = self._make_kaeru(fill=b'\x55')
        expdb = bytearray(stock + b'\x00' * 4096)

        class BadWriteAdb:
            def __init__(self):
                self.flash = bytearray(expdb)
                self.files = {}
                self.restored = False

            def sh(self, cmd):
                if 'PARTNAME=expdb' in cmd:
                    return '/sys/class/block/mmcblk0p7/uevent'
                if cmd.startswith('test -d /data/local/tmp'):
                    return ''
                if cmd.startswith('sha256sum /dev/block/mmcblk0p7'):
                    return hashlib.sha256(bytes(self.flash)).hexdigest() + '  /dev/block/mmcblk0p7'
                if cmd.startswith('sha256sum /tmp/techo5-logo.bin'):
                    return hashlib.sha256(self.files['/tmp/techo5-logo.bin']).hexdigest() + '  logo'
                if cmd.startswith('sha256sum /tmp/expdb.img'):
                    return hashlib.sha256(self.files['/tmp/expdb.img']).hexdigest() + '  expdb'
                if cmd.startswith('dd if=') and ' seek=' in cmd:
                    assert 'conv=' not in cmd, 'TWRP dd refuses conv=: %r' % cmd
                    self.flash[e['offset']] ^= 0xff  # corrupt flash write
                    return ''
                if 'if=/tmp/expdb.img' in cmd:
                    self.flash[:] = self.files.pop('/tmp/expdb.img')
                    self.restored = True
                    return ''
                return ''

            def push(self, src, dst):
                with open(src, 'rb') as f:
                    self.files[dst] = f.read()

            def exec_out_to_file(self, cmd, out):
                with open(out, 'wb') as f:
                    f.write(bytes(self.flash[:8192]))

        with tempfile.TemporaryDirectory() as d:
            with open(os.path.join(d, 'p7-expdb.img'), 'wb') as f:
                f.write(bytes(expdb))
            old = inst.LOGO_KAERU.get('cronos')
            inst.LOGO_KAERU['cronos'] = (e,)
            try:
                adb = BadWriteAdb()
                res = inst.put_logo(adb, d, 'cronos')
                self.assertIn('saved expdb was put back', res)
                self.assertTrue(adb.restored)
                self.assertEqual(bytes(adb.flash), bytes(expdb))
            finally:
                inst.LOGO_KAERU['cronos'] = old

    def test_put_logo_console_writes_and_restores_safely(self):
        stock, patched, e = self._make_kaeru(fill=b'\x66')

        class MemConsole:
            def __init__(self, corrupt=False):
                self.flash = bytearray(stock + b'\x00' * 4096)
                self.backup = None
                self.b64 = ''
                self.logo = b''
                self.corrupt = corrupt

            def run(self, cmd, timeout=10):
                if 'PARTNAME=expdb' in cmd:
                    return '/sys/class/block/mmcblk0p7/uevent'
                if cmd.startswith('dd if=/dev/mmcblk0p7') and 'head -c' in cmd:
                    return hashlib.sha256(bytes(self.flash[:e['length']])).hexdigest() + '  -'
                if 'EXPDB-SAVED' in cmd:
                    self.backup = bytearray(self.flash)
                    return 'EXPDB-SAVED'
                if cmd.startswith('rm -f /tmp/techo5-logo.b64'):
                    self.b64 = ''
                    return ''
                if cmd.startswith("printf '%s' '"):
                    chunk = cmd.split("'")[3]
                    self.b64 += chunk
                    return ''
                if cmd.startswith('base64 -d /tmp/techo5-logo.b64'):
                    import base64
                    self.logo = base64.b64decode(self.b64)
                    return hashlib.sha256(self.logo).hexdigest() + '  /tmp/techo5-logo.bin'
                if 'conv=notrunc' in cmd:
                    assert 'drop_caches' in cmd
                    if self.corrupt:
                        self.flash[e['offset']] ^= 0xff
                    else:
                        self.flash[e['offset']:e['offset'] + len(self.logo)] = self.logo
                    return hashlib.sha256(bytes(self.flash[:e['length']])).hexdigest() + '  -'
                if 'of=/dev/mmcblk0p7 bs=4096' in cmd:
                    self.flash[:] = self.backup
                    return hashlib.sha256(bytes(self.flash[:e['length']])).hexdigest() + '  -'
                return ''

        old = inst.LOGO_KAERU.get('cronos')
        inst.LOGO_KAERU['cronos'] = (e,)
        try:
            ok_con = MemConsole(corrupt=False)
            self.assertIn('written into expdb (p7) and read back', inst.put_logo_console(ok_con, 'cronos'))
            self.assertEqual(bytes(ok_con.flash[:e['length']]), patched)

            bad_con = MemConsole(corrupt=True)
            self.assertIn('saved expdb was put back', inst.put_logo_console(bad_con, 'cronos'))
            self.assertEqual(bytes(bad_con.flash[:e['length']]), stock)
        finally:
            inst.LOGO_KAERU['cronos'] = old


class BootLogoReverbox(unittest.TestCase):
    """--logo reverbox: over the stock kaeru or the one with TECHO5's logo, and over no other."""

    OFFSET, LENGTH = 1024, 8192

    def setUp(self):
        with open(inst.LOGO_FILE, 'rb') as f:
            self.techo5 = f.read()
        with open(inst.LOGOS['reverbox'][0], 'rb') as f:
            self.reverbox = f.read()
        rnd = bytes((i * 11 + 7) & 0xFF for i in range(self.LENGTH))
        self.stock = rnd
        self.with_techo5 = inst.with_slot(rnd, self.OFFSET, self.techo5)
        self.with_reverbox = inst.with_slot(rnd, self.OFFSET, self.reverbox)
        entry = dict(offset=self.OFFSET, length=self.LENGTH, stock=inst.sha256(self.stock),
                     logo=inst.sha256(self.with_techo5))
        old = inst.LOGO_KAERU['cronos']
        self.addCleanup(inst.LOGO_KAERU.__setitem__, 'cronos', old)
        inst.LOGO_KAERU['cronos'] = (entry,)

    def test_shipped_slot(self):
        path, sha, name = inst.LOGOS['reverbox']
        self.assertEqual((os.path.basename(path), name), ('cronos-reverbox.bin', 'Reverbox'))
        self.assertEqual(len(self.reverbox), inst.LOGO_SIZE)
        self.assertEqual(inst.sha256(self.reverbox), sha)
        total = struct.unpack_from('<I', self.reverbox, 4)[0]
        self.assertEqual(len(zlib.decompress(self.reverbox[12:total])), 315 * 170 * 4)

    def adb(self, flash, corrupt=False):
        offset = self.OFFSET

        class Adb:
            def __init__(self):
                self.flash = bytearray(flash)
                self.files = {}
                self.writes = 0

            def sh(self, cmd):
                if 'PARTNAME=expdb' in cmd:
                    return '/sys/class/block/mmcblk0p7/uevent'
                if cmd.startswith('test -d'):
                    return 'yes'
                if cmd.startswith('sha256sum /dev/block/'):
                    return inst.sha256(bytes(self.flash)) + '  p'
                if cmd.startswith('sha256sum '):
                    return inst.sha256(self.files[cmd.split()[1]]) + '  f'
                if cmd.startswith('dd if=') and ' seek=' in cmd:
                    logo = self.files[cmd.split()[1][3:]]
                    self.flash[offset:offset + len(logo)] = logo
                    if corrupt:
                        self.flash[offset] ^= 0xff
                    self.writes += 1
                elif cmd.startswith('dd if='):
                    self.flash[:] = self.files[cmd.split()[1][3:]]
                return ''

            def push(self, src, dst):
                with open(src, 'rb') as f:
                    self.files[dst] = f.read()

            def exec_out_to_file(self, cmd, out):
                with open(out, 'wb') as f:
                    f.write(bytes(self.flash))

        return Adb()

    def put(self, saved, flash=None, choice='reverbox', corrupt=False):
        adb = self.adb(saved if flash is None else flash, corrupt)
        with tempfile.TemporaryDirectory() as d:
            with open(os.path.join(d, 'p7-expdb.img'), 'wb') as f:
                f.write(saved)
            return inst.put_logo(adb, d, 'cronos', choice), adb

    def test_over_stock_and_over_techo5(self):
        for saved in (self.stock, self.with_techo5):
            said, adb = self.put(saved)
            self.assertIn('the Reverbox boot logo written', said)
            self.assertEqual(bytes(adb.flash), self.with_reverbox)

    def test_already_there_writes_nothing(self):
        for saved, flash in ((self.with_reverbox, None), (self.stock, self.with_reverbox)):
            said, adb = self.put(saved, flash)
            self.assertEqual(said, 'the Reverbox boot logo is already there')
            self.assertEqual(adb.writes, 0)

    def test_unknown_kaeru_is_left_alone(self):
        other = bytearray(self.stock)
        other[3] ^= 1
        for saved in (bytes(other), inst.with_slot(bytes(other), self.OFFSET, self.reverbox)):
            said, adb = self.put(saved)
            self.assertIn("kept Amazon's", said)
            self.assertEqual(adb.writes, 0)

    def test_bad_readback_puts_back_what_was_there(self):
        said, adb = self.put(self.with_techo5, corrupt=True)
        self.assertIn('saved expdb was put back', said)
        self.assertEqual(bytes(adb.flash), self.with_techo5)

    def test_without_the_choice_nothing_is_reverbox(self):
        said, adb = self.put(self.stock, choice='techo5')
        self.assertIn('the TECHO5 boot logo written', said)
        self.assertEqual(bytes(adb.flash), self.with_techo5)

    def test_later_runs_go_from_techo5_to_reverbox_and_back(self):
        # The backup stays the first one while the flash holds what the run before wrote.
        for saved, flash, choice, after in (
                (self.stock, self.with_techo5, 'reverbox', self.with_reverbox),
                (self.stock, self.with_reverbox, 'techo5', self.with_techo5),
                (self.with_reverbox, None, 'techo5', self.with_techo5),
                (self.with_reverbox, self.with_techo5, 'reverbox', self.with_reverbox)):
            said, adb = self.put(saved, flash, choice)
            self.assertIn('boot logo written', said)
            self.assertEqual(bytes(adb.flash), after)

    def test_bad_readback_on_a_later_run_puts_the_saved_copy_back(self):
        said, adb = self.put(self.stock, self.with_techo5, corrupt=True)
        self.assertIn('saved expdb was put back', said)
        self.assertEqual(bytes(adb.flash), self.stock)

    def test_expdb_that_differs_beyond_the_slot_is_left_alone(self):
        flash = bytearray(self.with_techo5)
        flash[self.LENGTH - 1] ^= 1
        said, adb = self.put(self.stock, bytes(flash))
        self.assertIn('is not the copy saved', said)
        self.assertEqual(adb.writes, 0)

    def test_an_altered_reverbox_file_keeps_amazons(self):
        logo = bytearray(self.reverbox)
        logo[100] ^= 1
        _, sha, name = inst.LOGOS['reverbox']
        with tempfile.TemporaryDirectory() as d:
            altered = os.path.join(d, 'altered.bin')
            with open(altered, 'wb') as f:
                f.write(logo)
            with mock.patch.dict(inst.LOGOS, reverbox=(altered, sha, name)):
                said, adb = self.put(self.stock)
        self.assertIn('is not the one this installer knows', said)
        self.assertEqual((adb.writes, bytes(adb.flash)), (0, self.stock))

    def test_the_default_is_reverbox(self):
        seen = []

        def grab(ap, args=None, namespace=None):
            seen.append(ap.get_default('logo'))
            raise SystemExit(0)

        with mock.patch.object(argparse.ArgumentParser, 'parse_args', grab), self.assertRaises(SystemExit):
            inst.main()
        self.assertEqual(seen, ['reverbox'])

    def console(self, flash):
        test = self

        class Console:
            def __init__(self):
                self.flash = bytearray(flash)
                self.b64, self.logo = '', b''
                self.writes = 0

            def run(self, cmd, timeout=10):
                if 'PARTNAME=expdb' in cmd:
                    return '/sys/class/block/mmcblk0p7/uevent'
                if 'EXPDB-SAVED' in cmd:
                    return 'EXPDB-SAVED'
                if cmd.startswith('rm -f /tmp/techo5-logo.b64'):
                    self.b64 = ''
                elif cmd.startswith("printf '%s' '"):
                    self.b64 += cmd.split("'")[3]
                elif cmd.startswith('base64 -d '):
                    self.logo = base64.b64decode(self.b64)
                    return inst.sha256(self.logo) + '  f'
                elif cmd.startswith('(') or (cmd.startswith('dd if=/dev/mmcblk0p7') and 'seek=' not in cmd):
                    with tempfile.TemporaryDirectory() as d:
                        part, pic = os.path.join(d, 'part'), os.path.join(d, 'logo')
                        for path, data in ((part, self.flash), (pic, self.logo)):
                            with open(path, 'wb') as f:
                                f.write(data)
                        line = cmd.replace('/dev/mmcblk0p7', part).replace('/tmp/techo5-logo.bin', pic)
                        return subprocess.run(['sh', '-c', line], capture_output=True, text=True, check=True).stdout
                elif 'conv=notrunc' in cmd:
                    self.flash[test.OFFSET:test.OFFSET + len(self.logo)] = self.logo
                    self.writes += 1
                    return inst.sha256(bytes(self.flash)) + '  -'
                return ''

        return Console()

    def logo_only(self, flash, *args, device='cronos'):
        """main --logo-only against a unit in TWRP whose expdb is flash: (error, output, unit, saved copy)."""
        adb = self.adb(flash)
        sh = adb.sh

        def twrp(cmd):
            if cmd == 'getprop ro.product.device':
                return device
            if cmd == 'cat /sys/class/block/mmcblk0p7/size':
                return str(len(adb.flash) // 512)
            return sh(cmd)

        adb.sh, adb.state = twrp, lambda: 'recovery'
        d = tempfile.TemporaryDirectory()
        self.addCleanup(d.cleanup)
        argv = ['install-show.py', '--logo-only', '--serial', 'SIMULATED', '--backups', d.name, '--force'] + list(args)
        out, err = io.StringIO(), None
        with mock.patch.object(inst, 'Adb', lambda serial, exe='adb': adb), mock.patch.object(inst, 'need', lambda *a: None), \
                mock.patch.object(sys, 'argv', argv), contextlib.redirect_stdout(out):
            try:
                inst.main()
            except lib.Fail as e:
                err = str(e)
        kept = os.path.join(d.name, 'SIMULATED', 'logo', 'p7-expdb.img')
        saved = None
        if os.path.exists(kept):
            with open(kept, 'rb') as f:
                saved = f.read()
        return err, out.getvalue(), adb, saved

    def test_logo_only_writes_the_slot_after_a_copy_here(self):
        err, out, adb, saved = self.logo_only(self.stock)
        self.assertIsNone(err, out)
        self.assertIn('the Reverbox boot logo written', out)
        self.assertEqual((bytes(adb.flash), adb.writes, saved), (self.with_reverbox, 1, self.stock))

    def test_logo_only_dry_run_and_an_unknown_kaeru_write_nothing(self):
        err, out, adb, saved = self.logo_only(self.stock, '--dry-run')
        self.assertIsNone(err, out)
        self.assertIn('would be written', out)
        self.assertEqual((adb.writes, saved), (0, self.stock))
        other = bytearray(self.stock)
        other[3] ^= 1
        for args in ((), ('--dry-run',)):
            err, out, adb, saved = self.logo_only(bytes(other), *args)
            self.assertIn('not the one the logo was made for', err, out)
            self.assertEqual(adb.writes, 0)

    def test_logo_only_refuses_another_device_and_other_options(self):
        err, out, adb, saved = self.logo_only(self.stock, device='biscuit')
        self.assertIn('biscuit', err)
        self.assertEqual((adb.writes, saved), (0, None))
        err, out, adb, saved = self.logo_only(self.stock, '--amazon-logo')
        self.assertIn('--logo-only', err)
        self.assertEqual(adb.writes, 0)

    @unittest.skipUnless(os.name == 'posix', 'runs the rescue console\'s shell line')
    def test_console_works_out_the_patched_kaeru_on_the_unit(self):
        console = self.console(self.stock)
        self.assertIn('the Reverbox boot logo written', inst.put_logo_console(console, 'cronos', 'reverbox'))
        self.assertEqual(bytes(console.flash), self.with_reverbox)

    @unittest.skipUnless(os.name == 'posix', 'runs the rescue console\'s shell line')
    def test_console_knows_a_kaeru_that_holds_reverbox(self):
        console = self.console(self.with_reverbox)
        self.assertEqual(inst.put_logo_console(console, 'cronos', 'reverbox'), 'the Reverbox boot logo is already there')
        self.assertEqual(console.writes, 0)
        self.assertIn('the TECHO5 boot logo written', inst.put_logo_console(console, 'cronos', 'techo5'))
        self.assertEqual(bytes(console.flash), self.with_techo5)

    @unittest.skipUnless(os.name == 'posix', 'runs the rescue console\'s shell line')
    def test_console_leaves_an_unknown_kaeru_with_reverbox_alone(self):
        other = bytearray(self.stock)
        other[3] ^= 1
        other = inst.with_slot(bytes(other), self.OFFSET, self.reverbox)
        console = self.console(other)
        self.assertIn('is not the one', inst.put_logo_console(console, 'cronos', 'techo5'))
        self.assertEqual((console.writes, bytes(console.flash)), (0, other))


if __name__ == '__main__':
    unittest.main(verbosity=2)
