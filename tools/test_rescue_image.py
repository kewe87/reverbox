#!/usr/bin/env python3
"""tools/build-rescue.py with made-up inputs: the image's header, mark, size and contents, that the same inputs give
the same image but for the password, and everything it refuses. No unit, no download.

    python3 tools/test_rescue_image.py
"""
import argparse
import contextlib
import gzip
import importlib.util
import io
import os
import re
import struct
import sys
import tarfile
import tempfile
import unittest
from unittest import mock

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import reverboxlib  # noqa: E402

_spec = importlib.util.spec_from_file_location('build_rescue', os.path.join(HERE, 'build-rescue.py'))
br = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(br)

SERIAL = 'G0TEST0000000001'


def zimage(board='radar', line=br.KERNEL_LINE):
    config = gzip.compress(b'CONFIG_ARM=y\nCONFIG_ARCH_MTK_PROJECT="%s"\n' % board.encode(), mtime=0)
    return b'\0zImage code' + gzip.compress(b'Linux version 3.18.19' + line + b'\0IKCFG_ST' + config + b'IKCFG_ED', mtime=0) + b'\xd0\x0d\xfe\xed'


def zimage61(board='radar', access_point=br.ACCESS_POINT + b'start_ap', check=br.AP_CHECK, line=b'', tree=True):
    """A Linux 6.1 kernel as far as the builder reads it: a zImage, and its device tree in a 64 KiB slot."""
    config = gzip.compress(b'CONFIG_LOCALVERSION="-techo5-radar"\nCONFIG_ARCH_MTK_PROJECT="%s"\n' % board.encode(), mtime=0)
    words = b'\0'.join((b'Linux version 6.1.196', access_point, check, line))
    code = bytes(0x24) + br.ZIMAGE_MAGIC + gzip.compress(words + b'\0IKCFG_ST' + config + b'IKCFG_ED', mtime=0)
    return code + (br.TREE_MAGIC if tree else b'none').ljust(br.TREE_SLOT, b'\0')


def boot_image(kernel, name=b'', cmdline=None, ramdisk=0x44000000):
    cmdline = cmdline or (b'bootopt=64S3,32N2,32N2 lowmemorykiller.adj=0,100 rootwait ro init=/init buildvariant=user '
                          b'dm="system none ro,0 1 android-verity" root=/dev/dm-0 veritykeyid=id:00')
    head = bytearray(2048)
    head[:44] = b'ANDROID!' + struct.pack('<9I', len(kernel), 0x40008000, 4, ramdisk, 0, 0x40f00000, 0x48000000, 2048, 0)
    head[48:64] = name.ljust(16, b'\0')
    head[64:64 + len(cmdline)] = cmdline
    return bytes(head) + kernel + bytes(-len(kernel) % 2048) + b'disk' + bytes(2044)


def program(extra=b'', machine=40, interp=False):
    """The head of an ELF program for 32-bit ARM with one program header."""
    e = b'\x7fELF\x01\x01\x01' + bytes(9) + struct.pack('<HHIIIIIHHHHHH', 2, machine, 1, 0x10000, 52, 0, 0, 52, 32, 1, 0, 0, 0)
    return e + struct.pack('<8I', 3 if interp else 1, 0, 0, 0, 0, 0, 5, 4) + extra


def tar(path, files):
    with tarfile.open(path, 'w:gz') as t:
        for name, data in files.items():
            ti = tarfile.TarInfo(name)
            if data is None:
                ti.type = tarfile.DIRTYPE
                ti.mode = 0o755
                t.addfile(ti)
            elif isinstance(data, str):
                ti.type, ti.linkname = tarfile.SYMTYPE, data
                t.addfile(ti)
            else:
                ti.size = len(data)
                ti.mode = 0o755
                t.addfile(ti, io.BytesIO(data))


class Image(unittest.TestCase):
    def setUp(self):
        d = tempfile.TemporaryDirectory()
        self.addCleanup(d.cleanup)
        self.d = d.name
        self.unit = os.path.join(self.d, 'backups', SERIAL)
        os.makedirs(self.unit)
        os.makedirs(self.path('apks'))
        self.recovery()
        self.kernel = self.put('zImage-dtb-61', zimage61())
        self.program = self.put('techo5-rescue', program(b'the rescue program'))
        self.put('busybox.static', b'static busybox')
        self.put('wmtup', b'wmtup')
        self.wpa = b'our wpa_supplicant: ' + br.wpa_fixed.__globals__['WPA_FIXED_MARK']
        self.put('wpa_supplicant', self.wpa)
        self.fw = self.path('fw')
        os.makedirs(self.fw)
        for name in ('WIFI_RAM_CODE_8163', 'WMT_SOC.cfg', 'ROMv2_lm_patch_1_0_hdr.bin'):
            self.put(os.path.join(self.fw, name), b'firmware ' + name.encode())
        tar(self.path('alpine.tar.gz'), {'./bin': None, './bin/busybox': b'busybox', './bin/sh': '/bin/busybox', './etc': None,
                                         './etc/passwd': b'root:x:0:0::/root:/bin/sh\n'})
        tar(self.path('apks', 'dropbear-1.apk'), {'.PKGINFO': b'x', 'usr/sbin/dropbear': b'dropbear'})
        self.rootfs = {'./' + n + ('' if n.startswith('sbin') else '.9'): b'the file ' + n.encode() for n in br.FSCK}
        self.rootfs.update({'./' + n: os.path.basename(n) + '.9' for n in br.FSCK if not n.startswith('sbin')})
        tar(self.path('rootfs.tar.gz'), self.rootfs)
        self.words = os.path.join(self.unit, 'rescue-password.txt')
        self.out = self.path('out.img')

    def path(self, *names):
        return os.path.join(self.d, *names)

    def recovery(self, **image):
        """The unit's backup of its recovery image (TWRP), whose header the rescue system gets."""
        image = dict({'kernel': zimage(line=b''), 'cmdline': b'bootopt=64S3,32N2,32N2 buildvariant=eng',
                      'ramdisk': br.RAMDISK_ADDR}, **image)
        self.put(os.path.join(self.unit, 'recovery.img'), boot_image(**image))

    def put(self, name, data):
        path = os.path.join(self.d, name)
        with open(path, 'wb') as f:
            f.write(data)
        return path

    def run_tool(self, *extra, firmware=True):
        """build-rescue.py as from the command line, with the release's files stood in for."""
        rel = mock.Mock(version='v0', alpine=self.path('alpine.tar.gz'), busybox=self.path('busybox.static'),
                        wmtup=self.path('wmtup'), apks=self.path('apks'), rootfs=self.path('rootfs.tar.gz'), wpa_supplicant=self.path('wpa_supplicant'))
        argv = ['build-rescue.py', '--serial', SERIAL, '--backups', self.path('backups'), '--rescue', self.program,
                '--kernel', self.kernel, '--work', self.path('work'), '-o', self.out]
        argv += ['--firmware', self.fw] if firmware else []
        said = io.StringIO()
        with mock.patch.object(sys, 'argv', argv + list(extra)), mock.patch.object(br, 'ReverboxRelease', return_value=rel) as r, \
                contextlib.redirect_stdout(said):
            self.release = r
            br.main()
        return said.getvalue()

    def test_the_installer_builds_the_same_image(self):
        """install.py reads the firmware off the unit and then builds as this tool does: with the same password
        both write the same bytes. What tells two writes of one image apart is added only as it is written."""
        import test_install
        installer = test_install.install
        words = br.new_password()
        with mock.patch.object(br, 'new_password', return_value=words):
            self.run_tool()
        with open(self.out, 'rb') as f:
            by_hand = f.read()
        os.remove(self.words)
        boot = b'rescue_probe() { [ -e $S/rescue-probe ]; }\n'
        tar(self.path('slot.tar.gz'), {'./etc/techo5/boot.sh': boot})
        rel = mock.Mock(version='v0', alpine=self.path('alpine.tar.gz'), busybox=self.path('busybox.static'),
                        wmtup=self.path('wmtup'), apks=self.path('apks'), rootfs=self.path('rootfs.tar.gz'), wpa_supplicant=self.path('wpa_supplicant'))
        rel.rescue_files.return_value = self.kernel, self.program
        os.makedirs(self.path('work'), exist_ok=True)
        a = argparse.Namespace(rescue=None, rescue_kernel=None, rescue_program=None, work=self.path('work'))
        with mock.patch.object(installer.build_rescue, 'new_password', return_value=words), \
                contextlib.redirect_stdout(io.StringIO()):
            plan = installer.rescue_prepare(a, test_install.Radar(), {'present': False}, rel, self.path('slot.tar.gz'),
                                            self.unit, '/tmp/techo5', '/cache/techo5')
        self.assertEqual((plan['action'], plan['password']), ('write', words))
        self.assertEqual(plan['data'], by_hand)
        self.assertEqual(br.read_image(self.out)[0], zimage61())  # the release's one kernel, not another for this

    def refused(self, why, **kw):
        with self.assertRaisesRegex(reverboxlib.Fail, why):
            self.run_tool(**kw)
        self.assertFalse(os.path.exists(self.out))
        self.assertFalse(os.path.exists(self.words))
        self.assertEqual([n for n in os.listdir(self.d) + os.listdir(self.unit) if n.endswith('.new')], [])

    def test_the_image(self):
        said = self.run_tool()
        with open(self.out, 'rb') as f:
            data = f.read()
        self.assertLessEqual(len(data), 16 * 1024 * 1024)
        self.assertEqual(data[:8], b'ANDROID!')
        self.assertEqual(data[48:64], b'TECHO5-RESCUE-1\0')
        ks, ka, rs, ra, ss, _, tags, page, version = struct.unpack('<9I', data[8:44])
        self.assertEqual((ka, ra, ss, tags, page, version), (0x40008000, 0x46000000, 0, 0x48000000, 2048, 0))
        self.assertEqual(data[2048:2048 + ks], zimage61())
        words = br.mkimage.cmdline_words(data[64:576].rstrip(b'\0'))
        self.assertEqual(words, [b'bootopt=64S3,32N2,32N2', b'androidboot.selinux=permissive', b'buildvariant=eng',
                                 b'techo5.rescue=1'])
        kernel, files = br.read_image(self.out)
        with open(os.path.join(HERE, 'linux', 'init-rescue'), 'rb') as f:
            self.assertEqual(files['init'], (0o100755, f.read().replace(b'\r\n', b'\n')))
        self.assertEqual(files['usr/local/bin/techo5-rescue'], (0o100755, program(b'the rescue program')))
        self.assertEqual(files['usr/share/techo5/firmware/WMT_SOC.cfg'][1], b'firmware WMT_SOC.cfg')
        self.assertEqual(files['usr/sbin/dropbear'][1], b'dropbear')
        self.assertIn('usr/local/sbin/techo5-net', files)
        # The password: there, for root alone, easily read, and in nothing the tool says.
        mode, word = files['etc/techo5/rescue-password']
        self.assertEqual(mode, 0o100600)
        self.assertRegex(word.decode(), r'^[a-z2-9]{12,}\n$')
        self.assertNotRegex(word.decode(), '[01ilo]')
        self.assertNotIn(word.decode().strip(), said)
        self.assertNotIn(SERIAL, data.decode('latin-1'))
        # And in a file on this computer, whose place it does say.
        with open(self.words, 'rb') as f:
            self.assertEqual(f.read(), word)
        self.assertIn(self.words, said)
        if os.name == 'posix':
            for path in (self.out, self.words):
                self.assertEqual(os.stat(path).st_mode & 0o777, 0o600)

    def test_the_older_switch_changes_nothing(self):
        words = br.new_password()
        made = []
        for flags in ((), ('--linux-61',)):
            with mock.patch.object(br, 'new_password', return_value=words):
                self.run_tool(*flags)
            with open(self.out, 'rb') as f:
                made.append(f.read())
        self.assertEqual(made[0], made[1])

    def test_which_kernels_are_refused(self):
        mediatek = b'\x88\x16\x88\x58' + bytes(508) + zimage61()
        # zimage() is the rescue kernel of earlier builds, Linux 3.18.
        for kernel, why in ((zimage(), 'Linux 6.1 kernel'), (b'not a kernel', 'Linux 6.1 kernel'),
                            (zimage61('otherboard'), 'built for otherboard'),
                            (zimage61(access_point=b''), 'no Wi-Fi access point'), (zimage61(check=b''), 'no Wi-Fi access point'),
                            (zimage61(line=b'skip_initramfs'), 'knows skip_initramfs'),
                            (zimage61(tree=False), 'no device tree'), (mediatek, 'does not start as a zImage')):
            with self.subTest(why):
                self.put('zImage-dtb-61', kernel)
                self.refused(why)
        self.release.assert_not_called()

    def test_the_release_checks_its_kernel_without_a_unit(self):
        for kernel, why in ((zimage61(), None), (zimage(), 'Linux 6.1 kernel'), (zimage61(access_point=b''), 'access point')):
            with self.subTest(why):
                self.put('zImage-dtb-61', kernel)
                said = io.StringIO()
                with mock.patch.object(sys, 'argv', ['build-rescue.py', '--check-kernel', self.kernel]), \
                        contextlib.redirect_stdout(said):
                    if why:
                        with self.assertRaisesRegex(reverboxlib.Fail, why):
                            br.main()
                    else:
                        br.main()
                        self.assertIn('can be the kernel', said.getvalue())

    def test_an_image_of_an_earlier_build_is_still_read(self):
        """One a unit already has, with the Linux 3.18 rescue kernel: the installer keeps its password."""
        br.build(os.path.join(self.unit, 'recovery.img'), zimage(), program(), br.firmware_files(self.fw),
                 self.path('alpine.tar.gz'), self.path('busybox.static'), self.path('wmtup'), self.path('apks'),
                 'made-up-words', self.out)
        kernel, files = br.read_image(self.out)
        self.assertEqual((kernel, files[br.PASSWORD_FILE][1]), (zimage(), b'made-up-words\n'))

    def test_the_password_file(self):
        other = self.path('elsewhere.txt')
        self.run_tool('--password-file', other)
        self.assertTrue(os.path.exists(other))
        self.assertFalse(os.path.exists(self.words))
        os.remove(self.out)
        with self.assertRaisesRegex(reverboxlib.Fail, 'in the repository'):
            self.run_tool('--password-file', os.path.join(HERE, 'elsewhere.txt'))
        self.assertFalse(os.path.exists(self.out))
        self.assertFalse(os.path.exists(os.path.join(HERE, 'elsewhere.txt')))

    def test_its_wpa_supplicant_is_ours_never_alpines(self):
        tar(self.path('apks', 'wpa_supplicant-2.apk'), {'.PKGINFO': b'x', 'sbin/wpa_supplicant': b"Alpine's"})
        self.run_tool()
        self.assertEqual(br.read_image(self.out)[1]['sbin/wpa_supplicant'], (0o100755, self.wpa))
        os.remove(self.out)
        os.remove(self.words)
        self.put('wpa_supplicant', b"Alpine's")
        self.refused('security fixes')

    def test_the_file_system_check(self):
        self.run_tool()
        files = br.read_image(self.out)[1]
        self.assertIn('lib/techo5-fsck.sh', files)
        for n in br.FSCK:
            self.assertEqual(files[n], (0o100755, b'the file ' + n.encode()))
        # A release that has not got all of it: none of it, and it says so.
        del self.rootfs['./usr/lib/libuuid.so.1.9']
        tar(self.path('rootfs.tar.gz'), self.rootfs)
        self.assertIn('no usr/lib/libuuid.so.1', self.run_tool())
        self.assertFalse(set(br.FSCK) & set(br.read_image(self.out)[1]))

    def test_its_name(self):
        self.run_tool()
        self.assertNotIn('etc/techo5/rescue-name', list(br.read_image(self.out)[1]))
        self.run_tool('--name', 'Kitchen rescue-2')  # 16
        self.assertEqual(br.read_image(self.out)[1]['etc/techo5/rescue-name'], (0o100644, b'Kitchen rescue-2\n'))
        os.remove(self.out)
        for name in ('Kitchen rescue-22', '', '   ', 'K\u00fcche', 'a/b', 'a\nb', '$(id)'):
            with self.subTest(name), self.assertRaisesRegex(reverboxlib.Fail, 'at most 16'):
                self.run_tool('--name', name)
        self.assertFalse(os.path.exists(self.out))

    def test_the_same_inputs_give_the_same_image_but_for_the_password(self):
        self.run_tool()
        k1, one = br.read_image(self.out)
        with open(self.out, 'rb') as f:
            first = f.read()
        self.run_tool()
        k2, two = br.read_image(self.out)
        self.assertEqual((k1, sorted(one)), (k2, sorted(two)))
        self.assertEqual({n for n in one if one[n] != two[n]}, {'etc/techo5/rescue-password'})
        # And with the same password, byte for byte.
        word = one['etc/techo5/rescue-password'][1].decode().strip()
        with mock.patch.object(br, 'new_password', return_value=word):
            self.run_tool()
        with open(self.out, 'rb') as f:
            self.assertEqual(f.read(), first)

    def test_one_too_large_is_refused(self):
        self.put('techo5-rescue', program(os.urandom(17 * 1024 * 1024)))
        with mock.patch.object(br, 'compress', side_effect=lambda raw: br.lzma.compress(raw, check=br.lzma.CHECK_CRC32, preset=0)):
            self.refused('too large for boot_b')

    def test_a_backup_that_does_not_name_its_board_is_taken(self):
        self.recovery(kernel=gzip.compress(b'a kernel without its config'))
        self.assertIn('does not say which board', self.run_tool())

    def test_the_backup_has_to_be_this_boards_own_recovery(self):
        for image, why in (({'kernel': zimage('otherboard', b'')}, 'built for otherboard'),
                           ({'name': br.MARK}, 'a Linux boot image these tools built'),
                           ({'cmdline': b'techo5.stay_minutes=15'}, 'a Linux boot image these tools built'),
                           ({'ramdisk': 0x44000000}, 'different address')):
            with self.subTest(why):
                self.recovery(**image)
                self.refused(why)
        self.put(os.path.join(self.unit, 'recovery.img'), b'x' * 4096)
        self.refused('not an Android boot image')
        os.remove(os.path.join(self.unit, 'recovery.img'))
        self.refused("no backup of the unit's recovery")

    def test_a_program_the_unit_could_not_run_is_refused(self):
        for data, why in ((program(machine=62), '32-bit ARM'), (b'#!/bin/sh\n' + bytes(64), '32-bit ARM'),
                          (program(interp=True), 'dynamic loader')):
            with self.subTest(why):
                self.put('techo5-rescue', data)
                self.refused(why)

    def test_without_the_firmware_it_says_how_to_read_it(self):
        how = r'ssh root@<address> tar -C /store/techo5/firmware -cf - \.'
        self.refused(how, firmware=False)
        os.remove(os.path.join(self.fw, 'WMT_SOC.cfg'))
        self.refused(r'has no WMT_SOC\.cfg(.|\n)*' + how)
        self.release.assert_not_called()

    def test_an_image_that_was_changed_is_not_taken(self):
        self.run_tool()
        with open(self.out, 'rb') as f:
            good = f.read()
        for at, why in ((2060, 'damaged'), (0, 'not an Android'), (50, 'mark of the rescue system')):
            with self.subTest(why):
                bad = bytearray(good)
                bad[at] ^= 0xff
                self.put('out.img', bytes(bad))
                with self.assertRaisesRegex(reverboxlib.Fail, why):
                    br.read_image(self.out)


if __name__ == '__main__':
    unittest.main(warnings='ignore')  # mkimage.py leaves closing its files to Python
