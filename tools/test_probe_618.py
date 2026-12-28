#!/usr/bin/env python3
"""Offline tests for the Linux 6.18 probe: which kernel counts as 6.1 or as the probe (image.py), what
update-boot.py --probe-618 refuses and leaves in place, when the probe's helper mounts userdata, and what
collect.py makes of what a unit sends back. No device.

    python3 tools/test_probe_618.py
"""
import contextlib
import gzip
import importlib.util
import io
import os
import shutil
import signal
import subprocess
import sys
import tarfile
import tempfile
import types
import unittest
import zlib
from unittest import mock

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
sys.path.insert(0, os.path.join(HERE, 'linux', 'kernel-618-probe'))
spec = importlib.util.spec_from_file_location('update_boot', os.path.join(HERE, 'update-boot.py'))
update_boot = importlib.util.module_from_spec(spec)
spec.loader.exec_module(update_boot)
import collect  # noqa: E402
import image as imagelib  # noqa: E402
import reverboxlib  # noqa: E402
from test_update_boot import AFTER, Unit  # noqa: E402

RUNNING_61 = '6.1.196-techo5-radar+'


def kernel(version, local='-techo5-radar', header=True):
    """A zImage-dtb as far as image.py reads it: the configuration it carries."""
    config = 'CONFIG_LOCALVERSION="%s"\nCONFIG_ARCH_MTK_PROJECT="radar"\n' % local
    if header:
        config = '#\n# Automatically generated file; DO NOT EDIT.\n# Linux/arm %s Kernel Configuration\n#\n' % version + config
    packed = gzip.compress(config.encode(), mtime=0)
    return b'\0zImage' + gzip.compress(b'Linux version ' + version.encode() + b'\0IKCFG_ST' + packed + b'IKCFG_ED', mtime=0)


class Recognition(unittest.TestCase):
    def is_61(self, data):
        return imagelib.config_is_61(imagelib.config_in(data), 'radar')

    def test_only_6_1_is_6_1(self):
        self.assertTrue(self.is_61(kernel('6.1.196')))
        self.assertTrue(self.is_61(kernel('6.1.196', header=False)))  # the fake kernels of the other tests
        self.assertFalse(self.is_61(kernel('6.18.71')))
        self.assertFalse(self.is_61(kernel('6.18.71', local='-techo5-radar-probe')))

    def test_the_probe(self):
        with tempfile.TemporaryDirectory() as d:
            for version, local, probe in (('6.18.71', '-techo5-radar-probe', True), ('6.18.71', '-techo5-radar', False),
                                          ('6.1.196', '-techo5-radar', False)):
                path = os.path.join(d, 'k')
                with open(path, 'wb') as f:
                    f.write(kernel(version, local))
                self.assertEqual(imagelib.kernel_is_probe(path), probe, (version, local))


class ProbeUnit(Unit):
    """A unit running 'running'; ready: it has the rescue system and a linux.img."""

    def __init__(self, running=RUNNING_61, ready=True, healthy=True):
        super().__init__(True, healthy)
        self.running, self.ready = running, ready

    def answer(self, command):
        if 'echo probe-ready' in command:
            self.asked.append(command)
            return 'probe-ready' if self.ready else ''
        if 'echo probe-on-trial' in command:
            self.asked.append(command)
            return 'probe-on-trial'
        out = super().answer(command)
        return out.replace('release=3.18.19-bt', 'release=' + self.running)


class Probe(unittest.TestCase):
    def update(self, unit, image=('6.18.71', '-techo5-radar-probe'), flags=('--probe-618',)):
        """Runs update-boot.py with that kernel: (why it stopped or None, the probe flag the image was built with)."""
        built = []

        def build(donor, out, *args, probe=False, **kw):
            built.append(probe)
            with open(out, 'wb') as f:
                f.write(b'ANDROID!' + b'p' * 1000)
            unit.md5['new'] = reverboxlib.md5(out)
        clock = iter(range(0, 10**6, 60))
        with tempfile.TemporaryDirectory() as d:
            os.makedirs(os.path.join(d, 'backups', 'SERIAL'))
            with open(os.path.join(d, 'backups', 'SERIAL', 'recovery.img'), 'wb') as f:
                f.write(b'ANDROID!' + bytes(1000))
            path = os.path.join(d, 'zImage-dtb')
            with open(path, 'wb') as f:
                f.write(kernel(*image))
            argv = ['update-boot.py', '--serial', 'SERIAL', '--address', '192.0.2.7', '--ssh', sys.executable,
                    '--kernel', path, '--backups', os.path.join(d, 'backups'), '--work', os.path.join(d, 'work'), *flags]
            with mock.patch.object(sys, 'argv', argv), \
                    mock.patch.object(update_boot, 'ReverboxRelease', mock.MagicMock()), \
                    mock.patch.object(update_boot, 'build_boot_image', build), \
                    mock.patch.object(update_boot, 'subprocess', types.SimpleNamespace(run=unit.run, PIPE=-1, STDOUT=-2, DEVNULL=-3)), \
                    mock.patch.object(update_boot, 'time', types.SimpleNamespace(sleep=lambda _: None, time=lambda: next(clock))), \
                    contextlib.redirect_stdout(io.StringIO()):
                why = None
                try:
                    update_boot.main()
                except reverboxlib.Fail as e:
                    why = str(e)
        return why, built[0] if built else None

    def flashed(self, unit):
        return any(c.startswith('set -e') for c in unit.asked)

    def moved(self, unit):
        return any('mv -f /store/techo5/linux-next.img /store/techo5/linux.img' in c for c in unit.asked)

    def test_the_probe_stays_on_trial_and_linux_img_stays(self):
        unit = ProbeUnit()
        self.assertEqual(self.update(unit), (None, True))
        self.assertTrue(self.flashed(unit))
        self.assertFalse(self.moved(unit))
        self.assertTrue(any('echo probe-on-trial' in c for c in unit.asked))

    def test_refused_without_writing(self):
        for unit, image, flags, message in (
                (ProbeUnit(), ('6.18.71', '-techo5-radar-probe'), (), 'only starts with --probe-618'),
                (ProbeUnit(), ('6.18.71', '-techo5-radar'), ('--probe-618',), 'is not the probe kernel'),
                (ProbeUnit(running='3.18.19-bt'), ('6.18.71', '-techo5-radar-probe'), ('--probe-618',), 'starts from Linux 6.1'),
                (ProbeUnit(running='6.18.71-techo5-radar-probe'), ('6.18.71', '-techo5-radar-probe'), ('--probe-618',),
                 'starts from Linux 6.1'),
                (ProbeUnit(ready=False), ('6.18.71', '-techo5-radar-probe'), ('--probe-618',), 'no rescue system')):
            with self.subTest(message=message, running=unit.running):
                why, built = self.update(unit, image, flags)
                self.assertIn(message, why or '')
                self.assertIsNone(built)
                self.assertFalse(self.flashed(unit))


def tar_of(files):
    data = io.BytesIO()
    with tarfile.open(fileobj=data, mode='w') as t:
        for name, blob in files.items():
            info = tarfile.TarInfo(name)
            info.size = len(blob)
            t.addfile(info, io.BytesIO(blob))
    return data.getvalue()


LOG = b'''probe log, Linux version 6.18.71-techo5-radar-probe
5,1,100,-;Booting Linux on physical CPU 0x0
6,2,2650000,-;Run /init as init process
12,3,2700000,-;reverbox probe: writer started
 SUBSYSTEM=platform
12,4,3000000,-;reverbox probe: log on userdata: /techo5-linux/probe-log/0001.log
12,5,4000000,-;reverbox crumb 2: init started: 6.18.71
12,6,9000000,-;reverbox boot: slot a release v2026.12.2
12,7,9500000,-;wifi: psk=hunter2secret token: abc.def
6,71,9550000,-;ramoops: using 0x200000@0x44400000, ecc: 16
3,8,9600000,-;INFO: task wmtup:99 blocked for more than 60 seconds.
'''


# Stands in for the busybox the probe's helper runs: the helper's sleeps count seconds in a file instead of waiting,
# userdata is mounted by "the slot" (/sys/fs/ext4 has it) in the seconds the test says, and the helper is ended by
# its own mount of userdata.
BUSYBOX = r'''#!/bin/sh
applet=$1
shift
case $applet in
mknod) : > "$3" ;;
mount)
	case "$*" in
	*"proc proc")
		echo " 179 16 100 mmcblk0p16" > proc/partitions
		echo "130 watchdog" > proc/misc
		;;
	*"dev/data data")
		cat tick >> mounts
		[ "$(wc -l < mounts)" -gt "${FAILS:-0}" ] || exit 32
		kill $PPID
		;;
	esac
	;;
sleep)
	[ "$1" != 10 ] || exec sleep 30
	t=$(($(cat tick) + $1))
	echo $t > tick
	held=
	for span in $HELD; do
		[ $t -lt ${span%-*} ] || [ $t -ge ${span#*-} ] || held=1
	done
	if [ -n "$held" ]; then mkdir -p sys/fs/ext4/mmcblk0p16; else rm -rf sys/fs/ext4/mmcblk0p16; fi
	;;
*) exec "$applet" "$@" ;;
esac
'''


@unittest.skipUnless(os.name == 'posix', 'runs the helper with sh')
class Helper(unittest.TestCase):
    """The slot checks userdata before it mounts it, so the helper has to stay off it until then."""

    def mounts(self, held='', fails=0):
        """Runs the helper with userdata held by the slot in the spans "from-until" (seconds): the seconds at which
        the helper tried to mount it."""
        with tempfile.TemporaryDirectory() as d:
            shutil.copy(os.path.join(HERE, 'linux', 'kernel-618-probe', 'log'), os.path.join(d, 'log'))
            with open(os.path.join(d, 'busybox'), 'w') as f:
                f.write(BUSYBOX)
            os.chmod(os.path.join(d, 'busybox'), 0o755)
            with open(os.path.join(d, 'tick'), 'w') as f:
                f.write('0\n')
            helper = subprocess.Popen(['sh', 'log'], cwd=d, env={**os.environ, 'HELD': held, 'FAILS': str(fails)},
                                      stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, start_new_session=True)
            try:
                helper.wait(timeout=60)
            finally:
                os.killpg(helper.pid, signal.SIGKILL)  # the helper's watchdog feeder
                helper.wait()
            with open(os.path.join(d, 'mounts')) as f:
                return [int(line) for line in f]

    def test_waits_for_the_slot(self):
        self.assertEqual(self.mounts(held='7-999'), [9])

    def test_a_scheduled_check_unmounts_again(self):
        self.assertEqual(self.mounts(held='5-6 20-999'), [22])

    def test_a_start_that_never_mounts_is_written_down(self):
        self.assertEqual(self.mounts(), [30])

    def test_tries_again_while_a_check_has_the_partition(self):
        self.assertEqual(self.mounts(fails=3), [30, 35, 40, 45])


class Collect(unittest.TestCase):
    def test_what_is_stored_and_said(self):
        deflate = zlib.compressobj(6, zlib.DEFLATED, -15)
        data = tar_of({'./probe-log/0001.log': LOG, './unit.txt': b'kernel: 6.1\n',
                       './pstore/dmesg-ramoops-0.enc.z': deflate.compress(b'Kernel panic - not syncing: x\n') + deflate.flush(),
                       '../outside': b'no', 'pstore/../../outside2': b'no'})
        with tempfile.TemporaryDirectory() as d:
            out = os.path.join(d, 'out')
            names = collect.store(data, out)
            self.assertEqual(names, ['probe-log/0001.log', 'pstore/dmesg-ramoops-0', 'unit.txt'])
            self.assertEqual(sorted(os.listdir(d)), ['out'])
            with open(os.path.join(out, 'probe-log', '0001.log'), encoding='utf-8') as f:
                log = f.read()
            self.assertIn('[    2.700000] reverbox probe: writer started', log)
            self.assertNotIn('hunter2secret', log)
            self.assertNotIn('abc.def', log)
            said = collect.report(out, names)
        self.assertIn('probe-log/0001.log: last stage reached: boot.sh runs', said)
        self.assertIn('blocked for more than', said)
        self.assertNotIn('ramoops: using', said)  # "oops" within a word is no trouble
        self.assertIn('pstore/dmesg-ramoops-0: no stage mark in it', said)
        self.assertIn('Kernel panic - not syncing', said)

    def test_nothing_came_back(self):
        with tempfile.TemporaryDirectory() as d:
            self.assertIn('No kernel log came back', collect.report(d, ['unit.txt']))


if __name__ == '__main__':
    unittest.main()
