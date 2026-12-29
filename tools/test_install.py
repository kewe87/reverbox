"""Tests for the parts of install.py that need no device. Run: python3 -m unittest tools/test_install.py"""
import contextlib
import hashlib
import importlib.util
import io
import json
import os
import tarfile
import tempfile
import unittest
from unittest import mock

HERE = os.path.dirname(os.path.abspath(__file__))
import sys
sys.path.insert(0, HERE)
spec = importlib.util.spec_from_file_location('install', os.path.join(HERE, 'install.py'))
install = importlib.util.module_from_spec(spec)
spec.loader.exec_module(install)
import image as imagelib  # noqa: E402
import reverboxlib  # noqa: E402


class NodeSlug(unittest.TestCase):
    """The installer looks a unit up by the mDNS name the daemon makes of its name (layout.Slug)."""

    def test_like_the_daemon(self):
        self.assertEqual(install.node_slug('Living Room'), 'living-room')
        self.assertEqual(install.node_slug('  Extra Dot 2 '), 'extra-dot-2')
        self.assertEqual(install.node_slug("Kid's  Room!"), 'kid-s-room')
        self.assertEqual(install.node_slug('--Den--'), 'den')
        self.assertEqual(install.node_slug('Küche'), 'k-che')
        self.assertEqual(install.node_slug('Ελλάδα'), '')
        self.assertEqual(len(install.node_slug('a' * 80)), 63)


class MdnsAnswer(unittest.TestCase):
    """The address is read from the extra records of a service answer, names compressed."""

    def answer(self):
        lab = lambda *ps: b''.join(bytes([len(p)]) + p for p in ps)
        svc = lab(b'_esphomelib', b'_tcp', b'local') + b'\0'          # at offset 12
        msg = b'\0\0\x84\0\0\0\0\x01\0\0\0\x01'
        inst = lab(b'den') + b'\xc0\x0c'                               # den._esphomelib._tcp.local
        msg += svc + b'\0\x0c\0\x01\0\0\x11\x94' + len(inst).to_bytes(2, 'big') + inst
        host = lab(b'den') + b'\xc0' + bytes([12 + 1 + 11 + 1 + 4])    # den.local, "local" from svc
        return msg + host + b'\0\x01\x80\x01\0\0\0\x78\0\x04' + bytes([10, 0, 0, 7])

    def test_reads_the_address(self):
        self.assertEqual(install.a_record(self.answer(), 'den.local'), '10.0.0.7')

    def test_other_names_and_queries_are_not_it(self):
        self.assertIsNone(install.a_record(self.answer(), 'kitchen.local'))
        q = bytearray(self.answer())
        q[2] = 0  # a question, not an answer
        self.assertIsNone(install.a_record(bytes(q), 'den.local'))
        self.assertIsNone(install.a_record(b'\0\0\x84', 'den.local'))


class RescueDetection(unittest.TestCase):
    def test_rescue_when_no_slot_and_five_tries(self):
        self.assertTrue(install.in_rescue({'slot': '', 'tries': 'TECHO5-TRIES 5 unhealthy'}))
        self.assertTrue(install.in_rescue({'tries': 'TECHO5-TRIES 7 x'}))

    def test_not_rescue_with_a_slot(self):
        self.assertFalse(install.in_rescue({'slot': 'a', 'tries': 'TECHO5-TRIES 5 x'}))

    def test_not_rescue_below_five_or_unknown(self):
        self.assertFalse(install.in_rescue({'slot': '', 'tries': 'TECHO5-TRIES 2 booting'}))
        self.assertFalse(install.in_rescue({'slot': '', 'tries': ''}))
        self.assertFalse(install.in_rescue({}))
        self.assertFalse(install.in_rescue({'slot': '', 'tries': 'TECHO5-TRIES 0 healthy'}))


class GiftInstall(unittest.TestCase):
    """--for-someone-else: nothing about Wi-Fi, name or key is asked or written; first run is marked."""

    def run_main(self, *argv):
        old = sys.argv
        sys.argv = ['install.py'] + list(argv)
        try:
            install.main()
        except sys.modules['reverboxlib'].Fail as e:
            return str(e)
        finally:
            sys.argv = old
        return None

    def test_cannot_be_combined_with_name_wifi_or_key(self):
        for extra in (['--name', 'Kitchen'], ['--wifi', 'Net'], ['--wifi-passphrase-file', 'p.txt'],
                      ['--key-file', 'k.key'], ['--ssh-key', 'k.pub']):
            err = self.run_main('--for-someone-else', *extra)
            self.assertIn('--for-someone-else', err or '', extra)
            self.assertIn(extra[0], err, extra)

    def test_a_missing_ssh_key_file_is_said_plainly(self):
        self.assertEqual(self.run_main('--adb', sys.executable, '--ssh-key', '/no/such/key.pub'),
                         'nothing at /no/such/key.pub')

    def test_marker_is_in_the_state_directory(self):
        # echod's layout.StateDir on the Dot (echod/internal/layout/device_dot.go)
        self.assertEqual(install.FIRSTRUN_MARKER, '/data/misc/echolocal/firstrun')

    def test_gift_branches_skip_wifi_name_and_key(self):
        with open(os.path.join(HERE, 'install.py'), encoding='utf-8') as f:
            src = f.read()
        self.assertRegex(src, r"if a\.for_someone_else:\n\s+note\('gift install: no Wi-Fi network")
        self.assertRegex(src, r"if a\.for_someone_else:\n\s+note\('gift install: no name or Home Assistant key")
        self.assertIn("push_text('', FIRSTRUN_MARKER)", src)
        # an earlier name, key and network are removed, and a configuration with no network is kept, so
        # techo5-net does not fall back to Fire OS's saved one
        self.assertIn("rm -f /data/misc/echolocal/name /data/misc/echolocal/psk /data/techo5-linux/wifi.conf", src)
        self.assertIn("push_text(EMPTY_WIFI_CONF, '/data/techo5-linux/wpa_supplicant.conf')", src)

    def test_empty_conf_has_no_network(self):
        self.assertNotIn('network', install.EMPTY_WIFI_CONF)
        self.assertIn('ctrl_interface', install.EMPTY_WIFI_CONF)



class TheBoard(unittest.TestCase):
    """The Echo 2nd gen is told by its build props and its idme id; no other model is taken."""

    def test_named_by_its_build_props(self):
        self.assertEqual(imagelib.board_from_product('radar_puffin\nradar_puffin'), 'radar')
        for other in ('crumpet\ncrumpet', 'biscuit_puffin', ''):
            self.assertIsNone(imagelib.board_from_product(other), other)

    def test_release_files(self):
        self.assertEqual(imagelib.BOARD_TYPE_IDS, {'A7WXQPH584YP': 'radar'})
        self.assertEqual(imagelib.ROOTFS_KEYS['radar'], 'arm-dot')  # the key the units' updater asks for
        for board in imagelib.BOARD_TYPE_IDS.values():
            self.assertIn(board, imagelib.ROOTFS_KEYS)
            self.assertIn(board, imagelib.BOARD_NAMES)


class ReleaseKernels(unittest.TestCase):
    """A release is asked for the unit's board's kernel: another one in it is not taken."""

    RADAR = imagelib.KERNEL_61_ASSETS['radar']

    def release(self, *kernels, rescue=False):
        """What ReverboxRelease downloads from a release whose signed manifest names these kernels, and the kernel
        it then has for the board, asked for as the tools do; with rescue, also the files of the rescue
        system."""
        names = set(kernels) | {imagelib.APKS_ASSET}
        got = []

        class Signed(reverboxlib.Release):
            def __init__(self, repo, tag, workdir):
                self.repo, self.tag, self.version, self.dir = repo, tag, 'v0.1.0', workdir
                entry = lambda name: {'url': 'https://example.invalid/' + name, 'sha256': ''}
                self.manifest = {'rootfs': {k: entry('rootfs.tar.gz') for k in imagelib.ROOTFS_KEYS.values()},
                                 'assets': {n: entry(n) for n in names}}

        download = lambda url, out, sha: got.append(url.rsplit('/', 1)[-1])
        with tempfile.TemporaryDirectory() as work, \
                mock.patch.object(imagelib, 'Release', Signed), \
                mock.patch.object(reverboxlib, 'download_checked', download), \
                mock.patch.object(imagelib, 'tar_extract_all'), \
                mock.patch.object(imagelib, 'tar_read', return_value=b'x'), \
                mock.patch.object(imagelib, 'alpine'):
            release = imagelib.ReverboxRelease(work, 'latest', 'radar')
            kernel = release.kernel_for('radar')
            if rescue:
                files = release.rescue_files('radar')
                return got, files and [os.path.basename(f) for f in files]
        return got, kernel and os.path.basename(kernel)

    def test_one_kernel_is_all_it_needs(self):
        got, kernel = self.release(self.RADAR)
        self.assertEqual(kernel, self.RADAR)
        self.assertEqual(sorted(got), sorted(['rootfs.tar.gz', imagelib.APKS_ASSET, self.RADAR]))

    def test_it_needs_its_own_kernel(self):
        _, kernel = self.release('another-kernel.zImage-dtb', 'another-kernel-radar.zImage-dtb')
        self.assertIsNone(kernel)  # which stops the tools before anything is written

    def test_the_rescue_system_is_that_kernel_and_the_program(self):
        _, files = self.release(self.RADAR, imagelib.RESCUE_PROGRAM_ASSET, rescue=True)
        self.assertEqual(files, [self.RADAR, imagelib.RESCUE_PROGRAM_ASSET])
        self.assertIsNone(self.release(self.RADAR, rescue=True)[1])


class WithoutConsole(unittest.TestCase):
    """The end of an install on Linux 6.1, which has no USB console: the unit is looked for on the network, and
    nothing is called confirmed that was not seen."""

    def finish(self, answers, ip='10.0.0.7', shown=('Living Room', 'KEY'), gift=False, found=None):
        """What finish_without_console prints, and the addresses it tried. answers: those whose API port is open."""
        tried, clock = [], iter(range(0, 10**6, 30))

        def port(address):
            tried.append(address)
            return address in answers
        a = mock.Mock(for_someone_else=gift)
        out = io.StringIO()
        with mock.patch.object(install, 'api_port_open', port), \
                mock.patch.object(install, 'find_on_network', return_value=found), \
                mock.patch.object(install, 'time', mock.Mock(time=lambda: next(clock), sleep=lambda _: None)), \
                mock.patch.object(install, 'Console', side_effect=AssertionError('no console on 6.1')), \
                contextlib.redirect_stdout(out):
            install.finish_without_console(a, ip, shown, 'k.key')
        return out.getvalue(), tried

    def test_an_answer_is_said_as_no_more_than_that(self):
        said, _ = self.finish({'10.0.0.9'}, found='10.0.0.9')
        self.assertIn('10.0.0.9:6053', said)
        self.assertIn('healthy was not checked', said)
        self.assertIn('say the wake word', said)

    def test_the_address_in_fire_os_is_tried_when_the_name_is_not_found(self):
        said, _ = self.finish({'10.0.0.7'})
        self.assertIn('10.0.0.7:6053', said)

    def test_no_answer_confirms_nothing(self):
        said, tried = self.finish(set())
        self.assertIn('not confirmed', said)
        self.assertNotIn('answers.', said)
        self.assertLessEqual(len(tried), install.NET_WAIT // 30 + 1)

    def test_nothing_to_look_for(self):
        for given in ({'ip': None, 'shown': None}, {'gift': True}):
            said, tried = self.finish({'10.0.0.7'}, **given)
            self.assertEqual(tried, [], given)
            self.assertIn('was not checked', said, given)


class FirstStart(unittest.TestCase):
    """main() looks at the first start over the USB console only for a kernel that has one. No device."""

    class Console(Exception):
        pass

    def end_of_install(self, own_kernel=False):
        """'network' or 'console': how main() goes about the first start of an Echo 2nd gen, with the release's
        kernel or, with own_kernel, one given with --kernel."""
        def sh(command):
            for part, out in (('getprop ro.product.device', 'radar_puffin'), ('device_type_id', 'A7WXQPH584YP'),
                              ('ro.build.version.name', 'Fire OS 6.5'), ('test -e', 'yes'),
                              ('echolocal/name', 'Kitchen'), ('test -s /data/misc/echolocal/psk', 'yes'),
                              ('cat /data/misc/echolocal/psk', 'A' * 43 + '='), ('wifi.conf &&', 'yes'),
                              ('ls /data/misc/echolocal/models', '4'), ('TECHO5-TRIES', 'TECHO5-TRIES 0 installed'),
                              ("grep -q ' /data '", 'data\ncache'),
                              ('slot.sh', 'slot a: x'), ('md5sum', 'abc  x')):
                if part in command:
                    return out
            if command == 'id':
                return 'uid=0(root)'
            return '/dev/x' if command.startswith('s=') else ''

        adb = mock.MagicMock()
        adb.return_value.state.return_value = 'recovery'
        adb.return_value.sh.side_effect = sh
        adb.return_value.reboot.return_value = None
        with tempfile.TemporaryDirectory() as d:
            unit = os.path.join(d, 'backups', 'SERIAL')
            os.makedirs(unit)

            def made(path):
                with open(path, 'wb') as f:
                    f.write(b'ANDROID!' + bytes(1000))
                return path
            for part in install.PARTS:
                made(os.path.join(unit, part + '.img'))
            release = mock.MagicMock()
            release.return_value.version = 'v0.1.0'
            release.return_value.rootfs = made(os.path.join(d, 'rootfs'))
            release.return_value.kernel_for.side_effect = \
                lambda board: made(os.path.join(d, 'kernel-61'))
            release.return_value.kernel_618_for.return_value = None
            over_network = mock.Mock()
            argv = ['install.py', '--backups', os.path.join(d, 'backups'), '--work', os.path.join(d, 'work')]
            flags = ['--kernel', made(os.path.join(d, 'own-kernel'))] if own_kernel else []
            patches = {'Adb': adb, 'need': mock.DEFAULT, 'md5': mock.Mock(return_value='abc'), 'ReverboxRelease': release,
                       'pick_unit': mock.Mock(return_value='SERIAL'), 'is_linux_image': mock.Mock(return_value=False),
                       'kernel_board': mock.Mock(return_value='radar'), 'check_serial_access': mock.DEFAULT,
                       'kernel_is_61': lambda kernel, board: kernel.endswith('-61'),
                       'build_boot_image': lambda donor, image, *_, **kw: made(image),
                       'finish_without_console': over_network, 'Console': mock.Mock(side_effect=self.Console),
                       'rescue_offer': mock.Mock(return_value={'present': False}),
                       'rescue_prepare': mock.Mock(return_value={'action': 'keep', 'state': 'armed'}),
                       'rescue_install': mock.Mock(return_value={'state': 'armed', 'name': None, 'password': 'x'})}
            with mock.patch.object(sys, 'argv', argv + flags), \
                    contextlib.redirect_stdout(io.StringIO()):
                patchers = [mock.patch.object(install, n, mock.Mock() if v is mock.DEFAULT else v)
                            for n, v in patches.items()]
                for p in patchers:
                    p.start()
                try:
                    install.main()
                except self.Console:
                    return 'console'
                finally:
                    for p in patchers:
                        p.stop()
        return 'network' if over_network.called else None

    def test_linux_61_is_looked_for_on_the_network(self):
        self.assertEqual(self.end_of_install(), 'network')

    def test_a_kernel_of_ones_own_is_asked_on_its_console(self):
        self.assertEqual(self.end_of_install(own_kernel=True), 'console')


class WhichKernel(unittest.TestCase):
    """Which kernel main() asks the release for: the Linux 6.1 one. No device: adb is answered here."""

    class Asked(Exception):
        pass

    def asked(self, product, type_id, *flags):
        """The board main() asks the release's kernel_for for, or why main() stopped before that."""
        answers = [('getprop ro.product.device', product), ('device_type_id', type_id), ('test -e', 'yes'),
                   ('ro.build.version.name', 'Fire OS 6.5'), ('s=', '/dev/x'), ('md5sum', 'abc  x'),
                   ("grep -q ' /data '", 'data\ncache'), ('ro.boot.slot_suffix', '_b'),
                   ('PARTNAME', 'misc\nboot_b\nrecovery\n32768\n/dev/block/mmcblk0p11')]

        class Adb:
            def __init__(self, *_):
                pass

            def state(self):
                return 'recovery'

            def sh(self, command):
                if command == 'id':
                    return 'uid=0(root)'
                return next((out for part, out in answers if command.startswith(part) or part in command and part != 's='), '')

        release = mock.MagicMock()
        release.return_value.kernel_for.side_effect = self._stop
        with tempfile.TemporaryDirectory() as d:
            unit = os.path.join(d, 'backups', 'SERIAL')
            os.makedirs(unit)
            for part in install.PARTS:
                with open(os.path.join(unit, part + '.img'), 'wb') as f:
                    f.write(b'ANDROID!' + bytes(1000))
            argv = ['install.py', '--for-someone-else', '--backups', os.path.join(d, 'backups'),
                    '--work', os.path.join(d, 'work')] + list(flags)
            with mock.patch.object(sys, 'argv', argv), mock.patch.object(install, 'Adb', Adb), \
                    mock.patch.object(install, 'need'), mock.patch.object(install, 'md5', return_value='abc'), \
                    mock.patch.object(install, 'pick_unit', return_value='SERIAL'), \
                    mock.patch.object(install, 'is_linux_image', return_value=False), \
                    mock.patch.object(install, 'ReverboxRelease', release), \
                    contextlib.redirect_stdout(io.StringIO()), contextlib.redirect_stderr(io.StringIO()):
                try:
                    install.main()
                except self.Asked as e:
                    return e.args[0]
                except reverboxlib.Fail as e:
                    return str(e)
                except SystemExit as e:
                    return 'exit %s' % e.code

    def _stop(self, board):
        raise self.Asked(board)

    def radar(self, *flags):
        return self.asked('radar_puffin', 'A7WXQPH584YP', *flags)

    def test_linux_61_by_default(self):
        self.assertEqual(self.radar(), 'radar')

    def test_linux_61_confirms_it_and_there_is_no_other_to_ask_for(self):
        self.assertEqual(self.radar('--linux-61'), 'radar')
        self.assertEqual(self.radar('--linux-318'), 'exit 2')

    def test_any_other_model_is_refused(self):
        self.assertIn('is not an Echo 2nd gen (radar)', self.asked('biscuit_puffin', 'A3S5BH2HU6VAYF'))
        self.assertIn('in idme; nothing was written', self.asked('radar_puffin', 'A3S5BH2HU6VAYF'))

    def test_the_line_flag_does_not_go_with_a_kernel_of_ones_own(self):
        for flags in (['--linux-61', '--no-bluetooth-kernel'], ['--linux-61', '--kernel', 'x']):
            self.assertIn('leave out --kernel', self.radar(*flags))


# ----------------------------------------------------------------------------------- Rescue Mode, a whole run
SERIAL = 'G0TEST0000000001'
MARK = b'TECHO5-RESCUE-1'
FIREOS_P11 = b'ANDROID!' + b'fire os boot_b' + bytes(2000)


def rescue_image(contents, sha=b'1' * 20):
    """As far as install.py reads an image itself: the header's mark at 48 and SHA1 field at 576."""
    head = bytearray(b'ANDROID!' + bytes(2040))
    head[48:64] = MARK.ljust(16, b'\0')
    head[576:596] = sha
    return bytes(head) + contents


def md5_of(data):
    return hashlib.md5(data).hexdigest()


class Radar:
    """An Echo 2nd gen in TWRP as far as install.py asks it over adb. It answers by what a command says and keeps
    what the installer looks at again; what the commands do on a unit is tried in test_rescue_writers.py."""

    def __init__(self, p11=FIREOS_P11, armed=False, probe='', slot='_b', broken=None, firmware=True, mode='recovery',
                 free='900000'):
        self.parts = {p: b'ANDROID!' + p.encode() + bytes(1000) for p in install.PARTS}
        self.p11, self.armed, self.probe, self.slot = p11, armed, probe, slot
        self.broken = broken  # a word of the step that fails on this unit
        self.firmware = firmware  # False: none of its own Wi-Fi firmware is found
        self.pushed, self.steps, self.commands, self.rebooted = {}, [], [], False
        self.staged = b''  # the image on its way into boot_b
        self.mode, self.free = mode, free
        self.half = False  # True: the recovery partition holds no whole image after a write that failed

    def state(self):
        return self.mode

    def reboot(self, where):
        self.rebooted = True

    def run(self, *args):
        return mock.Mock(returncode=0, stdout=b'')

    def push(self, local, remote, *args, **kw):
        with open(local, 'rb') as f:
            self.pushed[remote] = f.read()

    def pull(self, remote, local):
        with open(local, 'wb') as f:
            f.write(('firmware ' + remote.rsplit('/', 1)[1]).encode())
        return True

    def exec_out_to_file(self, command, out):
        path = command.split()[-1]
        data = self.p11 if path.endswith(('p11', 'boot_b')) else self.parts[path.rsplit('/', 1)[1]]
        with open(out, 'wb') as f:
            f.write(data)
        return 0

    def sh(self, command):
        self.commands.append(command)
        if ' head -c ' in command and command.endswith('sha256sum') and install.P11 in command:
            return hashlib.sha256(self.p11[:int(command.split(' head -c ')[1].split()[0])]).hexdigest() + '  -'
        answers = {'id': 'uid=0(root)', 'getprop ro.boot.slot_suffix': self.slot,
                   'cat /data/misc/echolocal/name 2>/dev/null': ''}
        if command in answers:
            return answers[command]
        if command.startswith('getprop ro.product.device'):
            return 'radar_puffin'
        if 'device_type_id' in command:
            return 'A7WXQPH584YP'
        if command.startswith('test -e') and 'echo yes' in command:
            return 'yes'
        if command.startswith("grep -q ' /data '"):
            return 'data\ncache'
        if 'ro.build.version.name' in command:
            return 'Fire OS 6.5.5.5'
        if 'wpa_supplicant.conf 2>/dev/null | head' in command:
            return 'HomeNet'
        if command == install.P11_MARK:
            return self.p11[48:64].decode('latin1')
        if 'PARTNAME' in command:
            return 'misc\nboot_b\nrecovery\n32768\n/dev/block/mmcblk0p11'
        if command.startswith('s='):
            return '/dev/block/by-name/' + command.split(';')[0].rsplit('/', 1)[1]
        if command.startswith('md5sum /dev'):
            part = command.rsplit('/', 1)[1]
            return md5_of(self.p11 if part == 'boot_b' else self.parts[part]) + '  x'
        if command.endswith('sha256sum %s' % install.P11):
            return hashlib.sha256(self.p11).hexdigest() + '  x'
        if 'firmware.sh' in command and command.startswith('/tmp'):
            return 'from /dev/block/mmcblk0p14\nrc=0' if self.firmware else 'no Wi-Fi firmware found\nrc=1'
        if 'busybox md5sum *' in command:
            return '\n'.join('%s  %s' % (md5_of(('firmware ' + n).encode()), n)
                             for n in ('WIFI_RAM_CODE_8163', 'WMT_SOC.cfg', 'ROMv2_lm_patch_1_0_hdr.bin'))
        if command.startswith('test -e') and 'rescue-fixed' in command:
            return 'y' if self.armed else ''
        if command.startswith('cat ') and 'rescue-probe' in command:
            return self.probe
        if '*.tflite' in command:
            return '4'
        if 'TECHO5-RESCUE-1)' in command:  # rescue_clear
            return 'rescue system' if self.p11[48:63] == MARK and self.armed else ''
        if 'busybox head -c ' in command and command.endswith('sha256sum') and '/by-name/recovery' in command:  # p12
            return hashlib.sha256(b'half' if self.half else self.pushed['/cache/techo5/linux.img']).hexdigest() + '  -'
        if 'of=/dev/block/platform/bootdevice/by-name/recovery' in command:
            return md5_of(self.pushed['/cache/techo5/linux.img']) + '  -'
        if command.startswith('sh ') and 'slot.sh' in command:
            return 'slot a: v0.1.0'
        if command.startswith('md5sum') and 'twrp.img' in command:
            return md5_of(self.pushed['/cache/techo5/twrp.img']) + '  x'
        if command.startswith('df '):
            return self.free
        if command.endswith('echo "rc=$?"') and 'step.sh' in command:
            step = self.pushed['/tmp/techo5/step.sh'].decode().split('"$@"; }\n')[-1]
            self.steps.append(step)
            if self.broken and self.broken in step:
                return 'p11 read back wrong; what was there before is back\nrc=1'
            if 'cat > /cache/techo5/boot_b-next.img' in step:
                self.staged = self.pushed['/tmp/techo5/feed']
            if 'of=/dev/block/mmcblk0p11' in step:
                self.p11 = self.staged
            return 'rc=0'
        if 'TECHO5-TRIES 0 installed' in command:
            return 'TECHO5-TRIES 0 installed'
        if 'TECHO5-RETURN 0 installed' in command:  # rescue_ask
            return 'boot-recovery'
        return ''


class Story:
    """What the installing computer sees of the unit from its restart on: phases of (seconds, on the network, what its
    USB console is), the last one for ever. Consoles: None, as with Linux 6.1; 'linux', the own one of a unit with a
    kernel of one's own, with 'ready' or 'failed' after the test; 'going', a rescue system that shows itself on its way
    back; 'stuck', one that stays."""

    def __init__(self, *phases):
        self.phases, self.started, self.unit = phases, None, None

    def now(self):
        if self.started is None:
            self.started = install.time.time()
        at = install.time.time() - self.started
        for seconds, network, console in self.phases:
            if at < seconds:
                break
            at -= seconds
        return network, console

    def port(self, _=None):
        return self.now()[0]

    def find(self, _):
        return '10.0.0.7' if self.now()[0] else None

    def say(self, command):
        console = self.now()[1]
        if console is None:
            return None
        if 'rescue-fixed' not in command:  # the question how the start went
            return 'slot=a\nrelease=v0.1.0\nip=10.0.0.7\nechod=123\ntries=TECHO5-TRIES 0 healthy\n'
        kv = {'rescue': '', 'mark': '', 'message': '', 'fixed': '', 'probe': ''}
        if console in ('going', 'stuck'):
            image = self.unit.pushed['/tmp/techo5/feed'].split()[1].decode()
            kv.update(rescue='y', mark='TECHO5-RESCUE 00 image %s started: 6.1' % image,
                      message='boot-recovery' if console == 'going' else '')
        elif console == 'ready':
            kv['fixed'] = 'y'
        elif console == 'failed':
            kv['probe'] = 'failed ab'
        return ''.join('%s=%s\n' % item for item in kv.items())


# The unit's first start, its restart through the rescue system (which has no console on Linux 6.1), and the start
# after that.
BOOT, UP, RESCUE = (40, False, None), (60, True, None), (30, False, None)
BACK, DARK = (10 ** 9, True, None), (10 ** 9, False, None)
PASSES = (BOOT, UP, RESCUE, BOOT, BACK)


class Flow(unittest.TestCase):
    """install.py from start to end on an Echo 2nd gen, with adb, the release, the network and the person at the
    keyboard stood in for: what it asks, what it says, and what it does about Rescue Mode."""

    def setUp(self):
        d = tempfile.TemporaryDirectory()
        self.addCleanup(d.cleanup)
        self.d = d.name
        # What an owner would have on the unit already, made up anew for each run.
        self.on_unit = install.build_rescue.new_password()

    def made(self, name, data):
        path = os.path.join(self.d, name)
        with open(path, 'wb') as f:
            f.write(data)
        return path

    def release(self, rescue_files=True, linux618=False):
        rootfs = os.path.join(self.d, 'rootfs.tar.gz')
        boot = b'rescue_probe() { [ -e $S/rescue-probe ]; }\n'
        with tarfile.open(rootfs, 'w:gz') as t:
            info = tarfile.TarInfo('./etc/techo5/boot.sh')
            info.size = len(boot)
            t.addfile(info, io.BytesIO(boot))
        rel = mock.MagicMock()
        r = rel.return_value
        r.version, r.rootfs, r.wpa_supplicant = 'v0.1.0', rootfs, None
        r.busybox = self.made('busybox.static', b'busybox')
        r.kernel_for.side_effect = lambda board: self.made('kernel-61', b'k')
        r.kernel_618_for.side_effect = lambda board: self.made('kernel-618', b'k') if linux618 else None
        r.rel.signed.return_value = linux618
        r.rescue_files.return_value = (self.made('rescue-kernel', b'k'), self.made('rescue-program', b'p')) \
            if rescue_files else None
        return rel

    def console(self, story):
        class Console:
            blocked = ''

            def __init__(self, *_):
                pass

            def waiting_hint(self):
                return None

            def run(self, command, timeout):
                return story.say(command)
        return Console

    ANSWERS = (('Join it?', ''), ('', 'Living Room'))

    def own_kernel(self):
        """The flags for a kernel of one's own, which the unit is asked about on its USB console."""
        return ('--kernel', self.made('own-kernel', b'k'))

    def run_install(self, unit, *flags, answers=ANSWERS, person=True, story=PASSES, rel=None, kernel_check=None,
                    folders=True, is_618=None):
        """Runs main(). Returns what it printed, the questions and their answers among it. self.built gets the header
        image and the kernel each rescue image was built from. kernel_check: in place of the stand-in for
        build_rescue.check_kernel. folders: False leaves --backups and --work to the environment."""
        said = io.StringIO()
        self.built = []
        story = Story(*story)
        story.unit = unit

        def reply(prompt=''):
            for part, answer in answers:
                if part in prompt:
                    print(prompt + answer)
                    return answer
            raise AssertionError('not expected to be asked: ' + prompt)

        def built(header, kernel, program, firmware, rel, out, password, password_file, name=None):
            self.built.append((os.path.basename(header), kernel))
            with open(out, 'wb') as f:
                f.write(rescue_image(b'the image'))
        br = install.build_rescue
        clock = [1000.0]  # sleeping moves it, so the waits end without waiting

        def now():
            clock[0] += 0.01
            return clock[0]

        def sleep(seconds):
            clock[0] += seconds
        patches = [
            mock.patch.object(install.time, 'time', now),
            mock.patch.object(sys, 'argv', ['install.py', '--serial', SERIAL]
                              + (['--backups', os.path.join(self.d, 'backups'), '--work', os.path.join(self.d, 'work')]
                                 if folders else [])
                              + list(flags)),
            mock.patch('builtins.input', reply),
            mock.patch.object(install, 'interactive', lambda: person),
            mock.patch.object(reverboxlib, 'interactive', lambda: person),  # for the questions asked there
            mock.patch.object(install, 'Adb', lambda *_: unit),
            mock.patch.object(install, 'need'),
            mock.patch.object(install, 'ReverboxRelease', rel or self.release()),
            mock.patch.object(install, 'is_linux_image', return_value=False),
            mock.patch.object(install, 'kernel_board', return_value='radar'),
            mock.patch.object(install, 'kernel_is_61',
                              lambda kernel, board: '-61' in os.path.basename(kernel)),
            mock.patch.object(install, 'kernel_is_618',
                              is_618 or (lambda kernel, board: os.path.basename(kernel) == 'kernel-618')),
            mock.patch.object(install, 'build_boot_image',
                              lambda donor, image, *_, **kw: self.made(
                                  image, b'ANDROID!linux' + (b' 6.18' if image.endswith('-618.img') else b''))),
            mock.patch.object(install, 'check_serial_access'),
            mock.patch.object(install, 'Console', self.console(story)),
            mock.patch.object(install, 'api_port_open', story.port),
            mock.patch.object(install, 'find_on_network', story.find),
            mock.patch.object(install.time, 'sleep', sleep),
            mock.patch.object(br, 'check_kernel', kernel_check or mock.Mock(return_value=b'kernel')),
            mock.patch.object(br, 'check_program', return_value=b'program'),
            mock.patch.object(br, 'check_header_image'),
            mock.patch.object(br, 'build_unit_image', built),
        ]
        for p in patches:
            p.start()
        try:
            with contextlib.redirect_stdout(said):
                try:
                    install.main()
                except SystemExit as e:
                    print('exit %s' % e.code)
                except reverboxlib.Fail as e:  # what run_main prints before it ends the run
                    print('exit %s' % e)
        finally:
            for p in reversed(patches):
                p.stop()
        return said.getvalue()

    def kept(self, name):
        path = os.path.join(self.d, 'backups', SERIAL, name)
        if not os.path.exists(path):
            return None
        with open(path, 'rb') as f:
            return f.read()

    def saved_password(self):
        return self.kept('rescue-password.txt').decode().strip()

    def writes_to_boot_b(self, unit):
        return [s for s in unit.steps if 'of=/dev/block/mmcblk0p11' in s]

    def test_the_earlier_environment_variables_still_name_the_folders(self):
        env = {'TECHO5_BACKUPS': os.path.join(self.d, 'backups'), 'TECHO5_WORK': os.path.join(self.d, 'work')}
        with mock.patch.dict(os.environ, env):
            os.environ.pop('REVERBOX_BACKUPS', None)
            os.environ.pop('REVERBOX_WORK', None)
            self.run_install(Radar(), folders=False)
        self.assertIsNotNone(self.kept('recovery.img'))
        self.assertIsNotNone(self.kept('reverbox-rescue.img'))

    def test_rescue_mode_is_set_up_without_a_question(self):
        unit = Radar()
        said = self.run_install(unit)
        self.assertNotRegex(said, r'Rescue Mode.*\[[YyNn]/[YyNn]\]')
        self.assertIn('Fire OS then no longer starts', said)
        self.assertEqual(self.built, [('recovery.img', b'kernel')])
        self.assertTrue(unit.rebooted)
        self.assertEqual(len(self.writes_to_boot_b(unit)), 1)
        # The password is in place before the test is asked for, and that comes last.
        self.assertIn('rescue-password', unit.steps[-2])
        self.assertIn('rescue-probe', unit.steps[-1])
        self.assertEqual(self.kept('reverbox-rescue.img')[48:63], MARK)
        self.assertEqual(self.kept('boot_b.img'), FIREOS_P11)
        self.assertEqual(unit.pushed['/tmp/techo5/feed'], ('pending %s\n' % self.kept('reverbox-rescue.img')[576:608].hex())
                         .encode())
        self.assertLess(said.index('leave the power and the USB cable connected'),
                        said.index('writing Rescue Mode to the Echo'))
        self.assertLess(said.index('hold Volume+'), said.index('it is restarting'))
        for words in ('computer looks for it on the network', 'whether its test passed could not be seen',
                      'install-rescue.py check', self.saved_password(), 'Rescue-Mode-xxxx',
                      'Name for this device in Home Assistant [Echo]:', 'root filesystem, kernel and rescue packages'):
            self.assertIn(words, said)
        for words in ('Rescue Mode: ready', 'Bluetooth kernel', '[Echo Dot]', 'Leave the USB cable connected'):
            self.assertNotIn(words, said)

    def assert_verdict(self, story, *words, not_words=('Rescue Mode: ready',), flags=()):
        said = self.run_install(Radar(), *flags, story=story)
        for w in words:
            self.assertIn(w, said)
        for w in not_words:
            self.assertNotIn(w, said)
        return said

    def test_an_echo_that_does_not_come_back_from_the_test(self):
        self.assert_verdict((BOOT, UP, DARK), 'INCOMPLETE: the test of Rescue Mode did not pass (the Echo did not come '
                            'back from it)', 'exit 1',
                            'hold Volume+ and plug it in again. The Echo then runs as normal',
                            not_words=('Rescue Mode: ready', 'for later', 'Installed, and', 'That alone is not a failure'))

    def test_an_echo_that_stays_in_the_rescue_system(self):
        self.assert_verdict((BOOT, UP, (10 ** 9, False, 'stuck')), 'the test of Rescue Mode did not pass (the Echo stayed in the '
                            'rescue system)', 'exit 1')

    def test_a_console_never_seen_leaves_it_open(self):
        # With the command as this run would have to be typed: this Python, the backups folder that is not the usual one.
        said = self.assert_verdict((BOOT, UP, (90, False, None), BACK), 'could not be seen from this computer',
                                   'install-rescue.py check', '--backups ', '--ssh-key <file.pub>',
                                   not_words=('Rescue Mode: ready', 'did not pass', '--address <address> --backups'))
        self.assertIn(os.path.join(self.d, 'backups'), said)
        self.assertIn('--address 10.0.0.7', said)

    def test_no_restart_seen_and_no_network_leave_it_open(self):
        for story in ((BOOT, BACK), (DARK,)):
            with self.subTest(story):
                self.assert_verdict(story, 'could not be seen from this computer', 'install-rescue.py check',
                                    not_words=('Rescue Mode: ready', 'did not pass'))

    def test_being_on_the_network_is_not_ready(self):
        # boot.sh counts on boot_b only after the daemon stayed up 30 s as one process. One that restarts more often
        # than that is on the network most of the time all the same.
        restarting = ((25, True, None), (8, False, None)) * 20
        linux = (30, True, 'linux')
        for story, flags in (((BOOT, UP, RESCUE, BOOT) + restarting + (BACK,), ()),
                             ((BOOT, linux, RESCUE, BOOT) + restarting + (BACK,), self.own_kernel())):
            with self.subTest(flags):
                self.assert_verdict(story, 'could not be seen from this computer', flags=flags,
                                    not_words=('Rescue Mode: ready', 'did not pass'))

    def test_an_address_that_never_answered_is_not_given_as_the_echos(self):
        # The address it had in Fire OS, and then nothing on the network at all, as with a wrong Wi-Fi password.
        story, clock = Story(DARK), [0.0]
        stood_in = mock.Mock(time=lambda: clock[0], sleep=lambda s: clock.__setitem__(0, clock[0] + s))
        with mock.patch.object(install, 'time', stood_in), mock.patch.object(install, 'api_port_open', story.port), \
                mock.patch.object(install, 'find_on_network', story.find), contextlib.redirect_stdout(io.StringIO()):
            self.assertEqual(install.watch_test(self.console(story)(), 'ab', '10.0.0.7', None), ('unknown', ''))

    def test_one_missed_look_at_the_deadline_is_not_gone(self):
        # It restarted, came back with its console, and then stopped answering: for one look, or for two minutes.
        linux = (10, True, 'linux'), (90, False, None)
        for phases, verdict in ((linux + ((612, True, 'linux'), DARK), 'unknown'),
                                (linux + ((500, True, 'linux'), DARK), 'gone')):
            with self.subTest(verdict):
                story, clock = Story(*phases), [0.0]
                stood_in = mock.Mock(time=lambda: clock[0], sleep=lambda s: clock.__setitem__(0, clock[0] + s))
                with mock.patch.object(install, 'time', stood_in), \
                        mock.patch.object(install, 'api_port_open', story.port), \
                        mock.patch.object(install, 'find_on_network', story.find), \
                        contextlib.redirect_stdout(io.StringIO()):
                    seen, _ = install.watch_test(self.console(story)(), 'ab', '10.0.0.7', None, heard=True)
                self.assertEqual(seen, verdict)

    def test_a_unit_with_a_console_says_itself_how_the_test_went(self):
        linux, flags = (30, True, 'linux'), self.own_kernel()
        said = self.assert_verdict((BOOT, linux, RESCUE, BOOT, (10 ** 9, True, 'ready')),
                                   'Rescue Mode: ready. Its test passed.', not_words=('did not pass',), flags=flags)
        self.assertIn(self.saved_password(), said)
        self.assertIn('Leave the USB cable connected', said)
        self.assert_verdict((BOOT, linux, RESCUE, BOOT, (10 ** 9, True, 'failed')),
                            'the test of Rescue Mode did not pass, and the Echo runs on as normal', 'exit 1', flags=flags)
        self.assert_verdict((BOOT, linux, DARK), 'the Echo did not come back', flags=flags)

    def assert_nothing_written(self, unit, said):
        """Stopped before the first write: no image in the store, no step on the unit, no restart."""
        self.assertIn('Nothing was written to the Echo', said)
        self.assertIn('exit ', said)
        self.assertNotIn('/cache/techo5/linux.img', unit.pushed)
        self.assertEqual((unit.steps, unit.rebooted), ([], False))
        self.assertFalse([c for c in unit.commands if 'dd if=' in c and ' of=' in c])
        self.assertIsNone(self.kept('rescue-password.txt'))

    def test_no_rescue_is_refused_before_anything_is_touched(self):
        for person in (True, False):
            with self.subTest(person=person):
                unit = Radar()
                said = self.run_install(unit, '--name', 'Living Room', '--no-rescue', person=person)
                self.assertIn('--no-rescue is gone', said)
                self.assertEqual((unit.commands, unit.pushed, unit.rebooted), ([], {}, False))

    def test_a_script_gets_it_with_and_without_the_older_switch(self):
        for flags in ((), ('--rescue',)):
            with self.subTest(flags):
                unit = Radar()
                said = self.run_install(unit, '--name', 'Living Room', *flags, person=False)
                self.assertEqual(len(self.writes_to_boot_b(unit)), 1, said)

    def test_a_gift_gets_it_and_its_password_is_not_shown(self):
        for flags in ((), self.own_kernel()):
            with self.subTest(flags):
                unit = Radar()
                said = self.run_install(unit, '--for-someone-else', *flags)
                self.assertEqual(len(self.writes_to_boot_b(unit)), 1, said)
                self.assertNotIn(self.saved_password(), said)
                self.assert_said_at_the_end(said, 'Rescue Mode: on the Echo, not tested yet.',
                                            'password:       in %s' % os.path.join(self.d, 'backups', SERIAL,
                                                                                  'rescue-password.txt'),
                                            'Give the new owner the password in that file')
                for words in ('after its new owner has set it up', 'Leave it powered for five minutes'):
                    self.assertIn(words, said)
                # Nothing is watched, and nothing is asked of an owner that needs the Echo on a network first.
                for words in ('computer watches the test', 'looks for it on the network', 'install-rescue.py',
                              'waiting for the Echo to start and to test', 'update-boot.py'):
                    self.assertNotIn(words, said)

    def assert_said_at_the_end(self, said, *words):
        # A gift is told about its own setup first, in place of what Home Assistant is to do.
        first = 'Home Assistant will discover' if 'Home Assistant will discover' in said else '== arming the Linux boot'
        end = said[said.index(first):]
        for w in words:
            self.assertIn(w, end)

    def test_where_it_cannot_be_set_up_nothing_is_written(self):
        for why, unit, kwargs in (
                ('only works with slot _b', Radar(slot='_a'), {}),
                ('the Echo is in Fire OS', Radar(mode='device'), {}),
                ('has no Rescue Mode files', Radar(), {'rel': self.release(rescue_files=False)}),
                ("the Echo's Wi-Fi firmware could not be read", Radar(firmware=False), {}),
                ('it is not the kernel', Radar(),
                 {'kernel_check': mock.Mock(side_effect=reverboxlib.Fail('it is not the kernel'))}),
                ('KB free, and this needs', Radar(free='30000'), {})):
            with self.subTest(why):
                said = self.run_install(unit, '--name', 'Living Room', person=False, **kwargs)
                self.assertIn(why, said)
                self.assert_nothing_written(unit, said)

    def step_at(self, unit, part):
        return next(i for i, s in enumerate(unit.steps) if part in s)

    def test_linux_6_18_goes_on_in_the_same_run(self):
        for flags in ((), ('--for-someone-else',)):
            with self.subTest(flags):
                unit = Radar()
                said = self.run_install(unit, *flags, rel=self.release(linux618=True))
                self.assertNotIn('exit ', said)
                self.assertEqual(unit.pushed['/cache/techo5/linux.img'], b'ANDROID!linux')
                self.assertEqual(unit.pushed['/cache/techo5/linux-next.img'], b'ANDROID!linux 6.18')
                # Rescue Mode first; then the way back is kept, the trial named, and only then the partition written.
                order = [self.step_at(unit, part) for part in (
                    'of=/dev/block/mmcblk0p11', 'cat $S/linux.img > $S/linux-prev.img.new', 'boot-trial.new',
                    'dd if=$S/linux-next.img of=/dev/block/platform/bootdevice/by-name/recovery')]
                self.assertEqual(order, sorted(order))
                self.assertIn('echo %s > ' % hashlib.sha256(b'ANDROID!linux 6.18').hexdigest(),
                              unit.steps[order[2]])
                self.assertIn('Linux 6.18, on trial', said)
                self.assertNotIn('The Echo runs Linux 6.1 now', said)
                self.assertTrue(unit.rebooted)

    def test_linux_61_stays_6_1(self):
        unit = Radar()
        said = self.run_install(unit, '--linux-61', rel=self.release(linux618=True))
        self.assertNotIn('/cache/techo5/linux-next.img', unit.pushed)
        self.assertFalse([s for s in unit.steps if 'boot-trial' in s])
        self.assertIn('The Echo runs Linux 6.1 now. For Linux 6.18', said)

    def test_no_6_18_without_rescue_mode(self):
        unit = Radar(broken='of=/dev/block/mmcblk0p11')
        said = self.run_install(unit, rel=self.release(linux618=True))
        self.assertNotIn('/cache/techo5/linux-next.img', unit.pushed)
        self.assertIn('is installed and runs on Linux 6.1', said)
        self.assertNotIn('on trial', said)

    def test_a_6_18_write_that_fails_leaves_6_1(self):
        unit = Radar(broken='of=/dev/block/platform/bootdevice/by-name/recovery')
        said = self.run_install(unit, rel=self.release(linux618=True))
        self.assertIn('Linux 6.18 was not written', said)
        self.assertIn('The Echo runs Linux 6.1 now', said)
        self.assertTrue(unit.rebooted)
        self.assertTrue([c for c in unit.commands if c.startswith('rm -f ') and 'boot-trial' in c
                         and 'linux-next.img' in c])

    def test_and_one_that_leaves_no_whole_image_stops_before_the_restart(self):
        unit = Radar(broken='of=/dev/block/platform/bootdevice/by-name/recovery')
        unit.half = True
        said = self.run_install(unit, rel=self.release(linux618=True))
        self.assertIn('holds no whole image', said)
        self.assertIn('exit ', said)
        self.assertFalse(unit.rebooted)

    def test_a_6_18_kernel_that_is_none_writes_nothing(self):
        unit = Radar()
        said = self.run_install(unit, rel=self.release(linux618=True), is_618=lambda kernel, board: False)
        self.assertIn('is not a Linux 6.18 kernel', said)
        self.assertEqual((unit.steps, unit.rebooted), ([], False))
        self.assertNotIn('/cache/techo5/linux.img', unit.pushed)

    def test_dry_run_names_6_18_and_writes_nothing(self):
        unit = Radar()
        said = self.run_install(unit, '--dry-run', rel=self.release(linux618=True))
        self.assertIn('6.18 would be written on trial', said)
        self.assertEqual((unit.steps, unit.rebooted), ([], False))
        self.assertNotIn('/cache/techo5/linux-next.img', unit.pushed)

    def test_linux_6_18_of_ones_own_is_not_installed_here(self):
        unit = Radar()
        said = self.run_install(unit, *self.own_kernel(), is_618=lambda kernel, board: True)
        self.assertIn('tools/update-boot.py', said)
        self.assertIn('exit ', said)
        self.assertEqual((unit.steps, unit.rebooted), ([], False))
        self.assertNotIn('/cache/techo5/linux.img', unit.pushed)

    def test_the_command_that_finishes_it_is_this_runs(self):
        said = self.run_install(Radar(broken='of=/dev/block/mmcblk0p11'), '--for-someone-else', '--release', 'v0.1.0')
        self.assertIn('--serial %s --release v0.1.0 --for-someone-else --backups ' % SERIAL, said)

    def test_the_end_says_how_to_get_linux_6_18(self):
        said = self.run_install(Radar(), '--linux-61', rel=self.release(linux618=True))
        self.assertIn('The Echo runs Linux 6.1 now. For Linux 6.18', said)
        self.assertRegex(said, r'update-boot\.py"? --serial %s --address 10\.0\.0\.7|update-boot\.py"? --serial %s --address'
                         % (SERIAL, SERIAL))
        self.assertNotIn('exit ', said)

    def probe_flag_removed(self, unit):
        return [c for c in unit.commands if c.startswith('rm -f ') and 'rescue-probe' in c]

    def test_a_test_asked_for_earlier_is_not_left_behind(self):
        # One that is kept and still to be tested keeps the flag, and the run says that the test comes.
        image = rescue_image(b'an image')
        unit, said = self.keeping(b'1' * 20, (('Join it?', ''), ('', 'Living Room')), armed=False,
                                  probe='pending %s' % image[576:608].hex(), story=(BOOT, BACK))
        self.assertEqual(self.probe_flag_removed(unit), [])
        self.assertIn('once more by itself to test Rescue Mode', said)

    def test_a_write_that_fails_leaves_reverbox_installed_and_says_it_is_incomplete(self):
        unit = Radar(broken='of=/dev/block/mmcblk0p11')
        said = self.run_install(unit)
        self.assertTrue(unit.rebooted)
        # What it means first, the technical detail after it.
        self.assertIn('Rescue Mode: not set up, writing it to the Echo did not work (step: ', said)
        self.assertIn('p11 read back wrong; what was there before is back', said)
        self.assertIn('what the Echo had there before is unchanged (boot_b)', said)
        self.assertIn('INCOMPLETE: Rescue Mode is part of the install and is not set up: writing it to the Echo did not '
                      'work.', said)
        self.assertIn('is installed and runs on Linux 6.1', said)
        self.assertRegex(said, r'install\.py"? --serial %s' % SERIAL)
        self.assertRegex(said, r'update-boot\.py"? --serial %s --address' % SERIAL)
        self.assertNotIn('The Echo runs Linux 6.1 now. For Linux 6.18', said)
        self.assertIn('exit 1', said)
        self.assertIsNone(self.kept('reverbox-rescue.img'))
        self.assertNotIn('for later', said)
        self.assertFalse([s for s in unit.steps if 'rescue-probe' in s and 'cat > $f.new' in s])

    def test_a_step_after_the_write_that_fails_says_what_is_there(self):
        unit = Radar(broken='f=/data/misc/echolocal/rescue-password')
        said = self.run_install(unit)
        self.assertIn('the new image is written whole', said)
        self.assertIn('a step after writing it did not work', said)
        self.assertNotIn('could not be put back', said.replace('what was there before is back', ''))

    # A release as Reverbox publishes it for the Echo 2nd gen: one kernel, the Linux 6.1 one, and the program of
    # Rescue Mode. Nothing of Linux 3.18.
    TAG, VERSION = 'v2026.12.1', 'v2026.12.1'
    ASSETS = (imagelib.APKS_ASSET, imagelib.KERNEL_61_ASSETS['radar'], imagelib.RESCUE_PROGRAM_ASSET)

    def install_from(self, unit, assets=ASSETS):
        """A whole run on a release whose signed manifest names assets; only the files themselves and their signature
        are stood in for, and the 6.1 kernel is one the rescue system's checks read. Returns (what it printed, the
        URLs asked for, the files downloaded)."""
        import test_rescue_image
        entry = lambda name: {'url': 'https://example.invalid/' + name, 'sha256': ''}
        manifest = {'version': self.VERSION, 'rootfs': {imagelib.ROOTFS_KEYS['radar']: entry('rootfs.tar.gz')},
                    'assets': {n: entry(n) for n in assets}}
        asked, got = [], []
        self.kernel_61 = test_rescue_image.zimage61()

        def fetch(url):
            asked.append(url)
            return json.dumps(manifest).encode()

        def download(url, out, sha256):
            got.append(url.rsplit('/', 1)[-1])
            if not url.endswith('rootfs.tar.gz'):
                with open(out, 'wb') as f:
                    f.write(self.kernel_61 if url.endswith(imagelib.KERNEL_61_ASSETS['radar']) else b'x')
                return
            with tarfile.open(out, 'w:gz') as t:
                for name, data in (('etc/techo5/boot.sh', b'rescue-probe'), ('bin/busybox.static', b'busybox'),
                                   ('usr/local/bin/wmtup', b'wmtup')):
                    info = tarfile.TarInfo('./' + name)
                    info.size = len(data)
                    t.addfile(info, io.BytesIO(data))

        with mock.patch.object(reverboxlib, 'fetch', fetch), mock.patch.object(reverboxlib, 'verify_manifest'), \
                mock.patch.object(reverboxlib, 'download_checked', download), \
                mock.patch.object(imagelib, 'tar_extract_all'), mock.patch.object(imagelib, 'alpine'):
            said = self.run_install(unit, '--release', self.TAG, rel=imagelib.ReverboxRelease,
                                    kernel_check=install.build_rescue.check_kernel)
        return said, asked, got

    def test_a_release_numbered_by_date(self):
        # Reverbox's numbers: year, month and a count. The tag, the download from it and the install take them as
        # they come.
        unit = Radar()
        said, asked, got = self.install_from(unit)
        self.assertEqual(asked, ['https://github.com/kewe87/reverbox/releases/download/%s/%s' % (self.TAG, name)
                                 for name in ('manifest.json', 'manifest.json.sig')])
        self.assertIn('Reverbox %s: root filesystem, kernel and rescue packages checked' % self.VERSION, said)
        self.assertTrue(os.path.isdir(os.path.join(self.d, 'work', 'release-reverbox-' + self.VERSION)))
        self.assertEqual(sorted(set(got)), sorted(('rootfs.tar.gz',) + self.ASSETS))
        # Rescue Mode is built from that one kernel, behind the header of the unit's own recovery image.
        self.assertEqual(self.built, [('recovery.img', self.kernel_61)])
        self.assertEqual(len(self.writes_to_boot_b(unit)), 1)
        self.assertTrue(unit.rebooted)

    def test_a_release_without_the_6_1_kernel_stops_before_anything_is_written(self):
        unit = Radar()
        said = self.install_from(unit, (imagelib.APKS_ASSET, 'another-kernel-radar.zImage-dtb',
                                        imagelib.RESCUE_PROGRAM_ASSET))[0]
        self.assertIn('has no Linux 6.1 kernel for radar; nothing was written', said)
        self.assertEqual((unit.pushed, unit.steps, unit.rebooted), ({}, [], False))
        self.assertFalse([c for c in unit.commands if 'dd if=' in c and ' of=' in c])

    def keeping(self, sha, answers, armed=True, probe='', story=PASSES, flags=(), person=True):
        """A unit that has Rescue Mode already, its image's SHA1 field sha and the new build's b'1' * 20."""
        unit = Radar(p11=rescue_image(b'an image', sha=sha), armed=armed, probe=probe)
        os.makedirs(os.path.join(self.d, 'backups', SERIAL), exist_ok=True)
        self.made(os.path.join(self.d, 'backups', SERIAL, 'boot_b.img'), FIREOS_P11)  # from its first install
        br = install.build_rescue
        files = {br.PASSWORD_FILE: (0o100600, (self.on_unit + '\n').encode())}
        with mock.patch.object(br, 'read_image', return_value=(b'k', files)):
            return unit, self.run_install(unit, *flags, answers=answers, story=story, person=person)

    def test_the_one_on_the_unit_is_kept_when_current(self):
        unit, said = self.keeping(b'1' * 20, (('Join it?', ''), ('', 'Living Room')))
        self.assertIn('is current; keeping it', said)
        self.assertIn('Rescue Mode: ready (the one set up before).', said)
        self.assertIn(self.on_unit, said)
        self.assertEqual(self.writes_to_boot_b(unit), [])

    def test_an_older_one_is_renewed_without_a_question_and_keeps_the_password(self):
        for flags, person in (((), True), (('--name', 'Living Room'), False),
                              (('--name', 'Living Room', '--rescue'), False)):
            with self.subTest(flags):
                unit, said = self.keeping(b'0' * 20, (('Join it?', ''), ('', 'Living Room')), flags=flags, person=person)
                self.assertNotIn('Renew it?', said)
                self.assertIn('older than the release', said)
                self.assertEqual(len(self.writes_to_boot_b(unit)), 1)
                self.assertEqual(self.saved_password(), self.on_unit)
                self.assertIn(self.on_unit, said)
                self.assertIn('the Echo has no Rescue Mode now: the one it had before was replaced', said)

    def test_one_that_has_not_passed_its_test_is_replaced_without_a_question(self):
        unit, said = self.keeping(b'0' * 20, (('Join it?', ''), ('', 'Living Room')), armed=False)
        self.assertEqual(len(self.writes_to_boot_b(unit)), 1)
        self.assertIn('has not passed its test; it is written again', said)
        self.assertNotIn('Renew it?', said)
        self.assertEqual(self.saved_password(), self.on_unit)

    def test_a_test_that_fails_after_renewing_says_that_the_old_one_is_gone(self):
        answers = (('Join it?', ''), ('', 'Living Room'))
        _, said = self.keeping(b'0' * 20, answers, story=(BOOT, UP, DARK))
        self.assertIn('the test of Rescue Mode did not pass', said)
        self.assertIn('The Rescue Mode this Echo had before was replaced and is gone. Fire OS still does not start', said)


if __name__ == '__main__':
    unittest.main()
