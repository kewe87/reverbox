"""Tests for the root filesystem's build (linux/mkrootfs.py, linux/build-rootfs.py), what goes in it
and the release script, with no inputs fetched. Run: python3 -m unittest tools/test_rootfs.py"""
import gzip
import hashlib
import importlib.util
import io
import os
import re
import shutil
import subprocess
import tarfile
import tempfile
import time
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
REPO = os.path.dirname(HERE)


def load(name, path):
    spec = importlib.util.spec_from_file_location(name, path)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    return m


mkrootfs = load('mkrootfs', os.path.join(HERE, 'linux', 'mkrootfs.py'))
build = load('build_rootfs', os.path.join(HERE, 'linux', 'build-rootfs.py'))

BOOT_SH = os.path.join(HERE, 'linux', 'rootfs', 'etc', 'techo5', 'boot.sh')
ADOPT = os.path.join(HERE, 'linux', 'rootfs', 'usr', 'local', 'sbin', 'techo5-vendor-wake-adopt')
FIREWALL = os.path.join(HERE, 'linux', 'rootfs', 'usr', 'local', 'sbin', 'techo5-firewall')


def read(*path):
    with open(os.path.join(*path), encoding='utf-8') as f:
        return f.read()


class PackageDirs(unittest.TestCase):
    """A package folder holds each package once, exactly as its list names it: two versions of one would
    both be unpacked, the later over the earlier, into an image no list describes."""

    def setUp(self):
        self.d = tempfile.mkdtemp()
        self.addCleanup(shutil.rmtree, self.d)

    def folder(self, name, *files):
        path = os.path.join(self.d, name)
        os.makedirs(path, exist_ok=True)
        for f in files:
            open(os.path.join(path, f), 'wb').close()
        return path

    def test_names(self):
        self.assertEqual(mkrootfs.apk_name('bluez-alsa-4.3.1-r0.apk'), 'bluez-alsa')
        self.assertEqual(mkrootfs.apk_name('libcrypto1.1-1.1.1w-r0.apk'), 'libcrypto1.1')
        self.assertEqual(mkrootfs.apk_name('alsa-lib-1.2.15.3-r0.apk'), 'alsa-lib')
        self.assertIsNone(mkrootfs.apk_name('notes.txt'))
        self.assertIsNone(mkrootfs.apk_name('odd.apk'))

    def test_each_package_once(self):
        a = self.folder('a', 'dbus-1.16.2-r2.apk', 'glib-2.88.4-r0.apk')
        b = self.folder('b', 'tzdata-2026a-r0.apk')
        self.assertEqual([os.path.basename(p) for p in mkrootfs.apk_files([a, b])],
                         ['dbus-1.16.2-r2.apk', 'glib-2.88.4-r0.apk', 'tzdata-2026a-r0.apk'])

    def test_two_versions_in_one_folder_stop_the_build(self):
        a = self.folder('a', 'dbus-1.16.2-r2.apk', 'dbus-1.16.4-r0.apk')
        with self.assertRaises(SystemExit) as e:
            mkrootfs.apk_files([a])
        self.assertIn('dbus is there twice', str(e.exception.code))

    def test_one_package_in_two_folders_stops_the_build(self):
        a = self.folder('a', 'dbus-1.16.2-r2.apk')
        b = self.folder('b', 'dbus-1.16.2-r2.apk')
        with self.assertRaises(SystemExit):
            mkrootfs.apk_files([a, b])

    def test_a_file_not_named_as_a_package_stops_the_build(self):
        with self.assertRaises(SystemExit):
            mkrootfs.apk_files([self.folder('a', 'dbus.apk')])

    def test_the_folder_against_its_list(self):
        lst = os.path.join(self.d, 'packages-x.txt')
        with open(lst, 'w') as f:
            f.write('# a comment\n\ndbus-1.16.2-r2.apk\nglib-2.88.4-r0.apk\n')
        self.assertEqual(build.apkdir_problem(lst, self.folder('ok', 'dbus-1.16.2-r2.apk', 'glib-2.88.4-r0.apk')), '')
        newer = build.apkdir_problem(lst, self.folder('newer', 'dbus-1.16.4-r0.apk', 'glib-2.88.4-r0.apk'))
        self.assertIn('missing: dbus-1.16.2-r2.apk', newer)
        self.assertIn('not listed: dbus-1.16.4-r0.apk', newer)
        self.assertIn('missing: dbus-1.16.2-r2.apk glib-2.88.4-r0.apk', build.apkdir_problem(lst, os.path.join(self.d, 'none')))
        with open(lst, 'a') as f:
            f.write('dbus-1.16.4-r0.apk\n')
        self.assertIn('names dbus twice', build.apkdir_problem(lst, self.folder('both', 'dbus-1.16.2-r2.apk',
                                                                                'dbus-1.16.4-r0.apk', 'glib-2.88.4-r0.apk')))

    def test_the_lists_in_the_repository(self):
        # Each list names each package once, and no package is in two lists.
        seen = {}
        for lst, _ in build.PACKAGE_DIRS:
            for f in build.apk_list(os.path.join(HERE, 'linux', 'packages-%s.txt' % lst)):
                name = mkrootfs.apk_name(f)
                self.assertIsNotNone(name, f)
                self.assertNotIn(name, seen, '%s in packages-%s.txt and packages-%s.txt' % (name, lst, seen.get(name)))
                seen[name] = lst

    def test_the_checksum_list_covers_the_lists(self):
        # Every listed package and busybox.static has a sum, and the list holds nothing else.
        sums = build.read_checksums(os.path.join(HERE, 'linux', 'packages.sha256'))
        want = {'busybox.static'}
        for lst, _ in build.PACKAGE_DIRS:
            want.update(build.apk_list(os.path.join(HERE, 'linux', 'packages-%s.txt' % lst)))
        self.assertEqual(set(sums), want)
        for name, value in sums.items():
            self.assertRegex(value, r'^[0-9a-f]{64}$', name)

    def test_a_file_the_checksum_list_does_not_name_is_found(self):
        with tempfile.TemporaryDirectory() as d:
            a, b = os.path.join(d, 'a-1-r0.apk'), os.path.join(d, 'b-1-r0.apk')
            for p in (a, b):
                with open(p, 'wb') as f:
                    f.write(b'x')
            good = hashlib.sha256(b'x').hexdigest()
            self.assertEqual(build.checksum_problem({'a-1-r0.apk': good, 'b-1-r0.apk': good}, [a, b]), '')
            self.assertIn('b-1-r0.apk is not in the checksum list', build.checksum_problem({'a-1-r0.apk': good}, [a, b]))
            self.assertIn('a-1-r0.apk is not the file', build.checksum_problem({'a-1-r0.apk': '0' * 64}, [a]))

    def test_the_hotspots_dnsmasq(self):
        # The sign-in hotspot's dnsmasq, which drops root for techo5-dns (uid 90), in inet (echod feature/portal).
        names = [mkrootfs.apk_name(f) for f in build.apk_list(os.path.join(HERE, 'linux', 'packages-hotspot.txt'))]
        self.assertEqual(names, ['dnsmasq'])
        boot = read(BOOT_SH)
        self.assertIn("techo5-dns:x:90:90:techo5-dns:/var/empty:/sbin/nologin", boot)
        self.assertIn("s/:\\$/:techo5-dns/;t;s/\\$/,techo5-dns/", boot)


class Image(unittest.TestCase):
    def test_the_notice_goes_in(self):
        args = build.notice_data()
        self.assertEqual(args, ['--data', '%s=/usr/share/licenses/reverbox/NOTICE' % os.path.join(REPO, 'NOTICE')])
        self.assertIn('cmd += notice_data()', read(HERE, 'linux', 'build-rootfs.py'))

    def test_every_license_text_in_the_notice_ends_with_a_blank_line(self):
        lines = read(REPO, 'NOTICE').split('\n')
        for i, line in enumerate(lines[:-1]):
            if line.strip() == 'SOFTWARE.':
                self.assertEqual(lines[i + 1], '', 'NOTICE line %d: no blank line after a license text' % (i + 2))

    def test_the_firewall_lets_igmp_in(self):
        # TECHO5 #779: a switch's IGMP queries, dropped, let the unit's SSDP group membership time out.
        script = read(FIREWALL)
        for rule in ('iptables-legacy -A INPUT -p 2 -j ACCEPT', 'iptables-legacy -A INPUT -p udp --dport 1900 -j ACCEPT'):
            self.assertIn(rule, script)
            self.assertLess(script.index(rule), script.index('iptables-legacy -P INPUT DROP'), rule)
        self.assertNotIn('-p igmp', script)  # by number: nothing to look up

    @unittest.skipUnless(os.name == 'posix', 'needs sh')
    def test_the_firewall_opens_spotifys_port_only_with_it(self):
        d = tempfile.mkdtemp()
        self.addCleanup(shutil.rmtree, d)
        script = read(FIREWALL)
        log = os.path.join(d, 'rules')
        for tool in ('iptables-legacy', 'ip6tables-legacy'):
            with open(os.path.join(d, tool), 'w') as f:
                f.write('#!/bin/sh\necho "$@" >> "%s"\n' % log)
            os.chmod(os.path.join(d, tool), 0o755)
        receiver = os.path.join(d, 'techo5-librespot')
        script = script.replace('PATH=/usr/local/sbin:', 'PATH=%s:/usr/local/sbin:' % d)
        script = script.replace('/usr/local/bin/techo5-librespot', receiver)
        script = script.replace('/run/techo5-', os.path.join(d, 'run-'))
        for there in (True, False):
            if there:
                with open(receiver, 'w'):
                    pass
                os.chmod(receiver, 0o755)
            else:
                os.remove(receiver)
            if os.path.exists(log):
                os.remove(log)
            r = subprocess.run(['sh', '-c', script], capture_output=True, text=True, timeout=60)
            self.assertEqual(r.returncode, 0, r.stderr)
            with open(log) as f:
                rules = f.read()
            self.assertIn('--dport 5000', rules)
            # The inbound rule: the add-ons' fence names the port either way.
            self.assertEqual('-A INPUT -i wlan0 -p tcp --dport 4070' in rules, there, rules)
            self.assertEqual('4070' in r.stderr, there, r.stderr)

    def test_mdev_conf_keeps_shared_devices_usable(self):
        # techo5-dot #74: mdev -s without /etc/mdev.conf resets /dev/null and /dev/urandom to 0660 root:root.
        with open(os.path.join(HERE, 'linux', 'rootfs', 'etc', 'mdev.conf'), encoding='utf-8') as f:
            rules = {line.split()[0]: line.split()[1:] for line in f if line.strip() and not line.startswith('#')}
        for dev in ('null', 'zero', 'full', 'random', 'urandom', 'tty', 'ptmx'):
            self.assertEqual(rules.get(dev), ['0:0', '666'], dev)
        self.assertIn('mdev.conf', read(HERE, 'image.py'))

    def test_the_store_is_not_writable_by_other_users(self):
        # techo5-dot #75: TWRP's umask leaves the store 0777/0666; boot.sh and the installer lock it to root
        # without following symlinks left by another user.
        boot = read(BOOT_SH)
        self.assertIn('$BB chmod 755 /', boot)
        self.assertIn('[ ! -L /store ] && $BB chmod go-w /store', boot)
        self.assertIn('[ ! -L $S ] && $BB chmod 700 $S', boot)
        self.assertIn('[ -e "$p" ] && [ ! -L "$p" ] && $BB chmod go-w "$p"', boot)
        self.assertIn('for p in $S/slots/*.state; do\n\t\t[ -L "$p" ] && $BB rm -f "$p"', boot)
        self.assertIn('for p in /data/techo5-linux/*.log*; do\n\t[ -L "$p" ] && $BB rm -f "$p"', boot)
        self.assertIn('[ -e "$p" ] && [ ! -L "$p" ] && $BB chmod 600 "$p"', boot)
        installer = read(HERE, 'install.py')
        self.assertIn('umask 022', installer)
        self.assertIn('chmod 700 $S', installer)
        self.assertIn('chmod go-w /cache', installer)
        self.assertIn('chmod 644 %s/linux.img', installer)

    def test_userdata_fsck_at_boot(self):
        names = [mkrootfs.apk_name(f) for f in build.apk_list(os.path.join(HERE, 'linux', 'packages-rootfs.txt'))]
        for pkg in ('e2fsprogs', 'e2fsprogs-libs', 'libcom_err'):
            self.assertIn(pkg, names)
        fsck_sh = os.path.join(HERE, 'linux', 'rootfs', 'lib', 'techo5-fsck.sh')
        self.assertTrue(os.path.isfile(fsck_sh))
        for script in (fsck_sh, BOOT_SH):
            r = subprocess.run(['sh', '-n', script], capture_output=True, text=True)
            self.assertEqual(r.returncode, 0, r.stderr)
        boot = read(BOOT_SH)
        self.assertLess(boot.index('t5_fsck_dev "$DATA"'), boot.index('$DATA /data'))
        self.assertIn('fsck-next-boot', boot)

    def test_userdata_fsck_skips_mounted_device(self):
        fsck_sh = os.path.join(HERE, 'linux', 'rootfs', 'lib', 'techo5-fsck.sh')
        with tempfile.TemporaryDirectory() as d:
            dev = os.path.join(d, 'mmcblk0p16')
            other = os.path.join(d, 'mmcblk0p1')
            for p in (dev, other):
                with open(p, 'wb') as f:
                    f.write(b'\0' * 4096)
            mounts = os.path.join(d, 'mounts')
            # Prefix neighbor (mmcblk0p1) must not match mmcblk0p16; exact match must skip before writing.
            with open(mounts, 'w', encoding='utf-8') as f:
                f.write(f'{other} /boot ext4 ro,relatime 0 0\n')
                f.write(f'{dev} / ext4 rw,noatime 0 0\n')
            bin_dir = os.path.join(d, 'bin')
            os.makedirs(bin_dir)
            fake_e2fsck = os.path.join(bin_dir, 'e2fsck')
            with open(fake_e2fsck, 'w', encoding='utf-8') as f:
                f.write('#!/bin/sh\necho ran >> "$CALLS"\nexit 8\n')
            os.chmod(fake_e2fsck, 0o755)
            run_dir = os.path.join(d, 'run')
            calls = os.path.join(d, 'calls')
            env = dict(os.environ, PATH=bin_dir + ':' + os.environ.get('PATH', ''),
                       T5_RUN=run_dir, T5_MOUNTS=mounts, T5_FSCK_ALLOW_FILE='1', CALLS=calls)
            r = subprocess.run(['sh', '-c', f'. "{fsck_sh}" && t5_fsck_dev "{dev}"'],
                               env=env, capture_output=True, text=True)
            self.assertEqual(r.returncode, 0, r.stdout + r.stderr)
            self.assertFalse(os.path.exists(calls), 'e2fsck must not run on an already-mounted device')
            self.assertFalse(os.path.exists(os.path.join(run_dir, 'fsck-capable')))
            self.assertFalse(os.path.exists(os.path.join(run_dir, 'fsck-status')))

            # Unmounted device (not in mounts; only prefix neighbor mmcblk0p1 is mounted) still runs e2fsck.
            with open(mounts, 'w', encoding='utf-8') as f:
                f.write(f'{other} /boot ext4 ro,relatime 0 0\n')
            r2 = subprocess.run(['sh', '-c', f'. "{fsck_sh}" && t5_fsck_dev "{dev}" || true'],
                                env=env, capture_output=True, text=True)
            self.assertEqual(r2.returncode, 0)
            self.assertTrue(os.path.exists(calls), 'prefix neighbor in /proc/mounts must not block fsck')

    def test_vendor_wake_adopt_script(self):
        with open(ADOPT, 'rb') as f:
            raw = f.read()
        self.assertTrue(raw.startswith(b'#!/bin/sh\n'))
        self.assertNotIn(b'\r\n', raw)
        r = subprocess.run(['sh', '-n', ADOPT], capture_output=True, text=True)
        self.assertEqual(r.returncode, 0, r.stderr)
        text = raw.decode('utf-8')
        for marker in (
            'SYSTEMS="14 13"',
            'mount -t ext4 -o ro,noatime',
            'LOCK=/run/techo5/vw-adopt.lock',
            'MNT=/run/techo5/vw-system',
            'vendor-wake.on',
            'libpryon.so',
            'no Fire OS system on this unit',
            "no Amazon wake engine in this unit's Fire OS",
            'timeout -s KILL 120 /usr/local/lib/techo5/vendorwake-exec adopt',
            'flock -n 9',
            'chmod go-w',
            "trap 'cleanup' EXIT",
        ):
            self.assertIn(marker, text)

    def test_vendor_wake_adopt_arg_and_locale_validation(self):
        bad_argvs = (
            ['--unknown'],
            ['extra'],
            ['--locales'],
            ['--locales', ''],
            ['--locales='],
            ['--locales', 'en-US', 'extra'],
            ['--locales', 'en-US', '--locales', 'en-GB'],
            ['--locales', '../etc'],
            ['--locales', 'en_US'],
            ['--locales', 'en-1'],
            ['--locales', 'en-123456789'],
            ['--locales', '12-US'],
            ['--locales', 'e'],
            ['--locales', 'engl'],
            ['--locales', 'en-US,'],
            ['--locales', ',en-US'],
            ['--locales', 'en-US,,en-GB'],
            ['--locales', 'en--US'],
            ['--locales', 'en-'],
            ['--locales', '-en'],
            ['--locales', 'en-US\nfoo'],
        )
        good_locales = ('en', 'en-US', 'en-US,en-GB', 'fil-PH,es-419,zh-Hans-CN', 'de-DE-1996')
        for argv in bad_argvs:
            r = subprocess.run(['sh', ADOPT] + argv, capture_output=True, text=True)
            self.assertEqual(r.returncode, 2, '%r -> rc=%d stderr=%r' % (argv, r.returncode, r.stderr))
        m = re.search(r'(?ms)^valid_locales\(\) \{\n.*?\n\}', read(ADOPT))
        self.assertIsNotNone(m)
        fn = m.group(0)
        for loc in good_locales:
            r = subprocess.run(['sh', '-c', 'LC_ALL=C\n' + fn + '\nvalid_locales "$1"', 'sh', loc],
                               capture_output=True, text=True)
            self.assertEqual(r.returncode, 0, 'valid locale %r failed' % loc)
        if hasattr(os, 'geteuid') and os.geteuid() != 0:
            r = subprocess.run(['sh', ADOPT, '--locales', 'en-US,en-GB'], capture_output=True, text=True)
            self.assertEqual(r.returncode, 2)
            self.assertIn('must run as root', r.stderr)

    def test_vendorwake_reader_data(self):
        """The setup page's reader goes in from beside pryon_stream when built, and is left out when not."""
        with tempfile.TemporaryDirectory() as d:
            ps = os.path.join(d, 'pryon_stream')
            open(ps, 'wb').close()
            self.assertEqual(build.vendorwake_reader_data(ps), [])
            for n in build.VENDORWAKE_READER:
                open(os.path.join(d, n), 'wb').close()
            self.assertEqual(build.vendorwake_reader_data(ps), [
                '--data', os.path.join(d, 'vendorwake.wasm.gz') + '=/usr/local/lib/techo5/vendorwake.wasm.gz',
                '--data', os.path.join(d, 'wasm_exec.js') + '=/usr/local/lib/techo5/wasm_exec.js'])

    def test_vendor_wake_helpers_go_in_image(self):
        import sys
        with tempfile.TemporaryDirectory() as d:
            ps = os.path.join(d, 'pryon_stream')
            ve = os.path.join(d, 'vendorwake-exec')
            with open(ps, 'wb') as f:
                f.write(b'\x7fELFps')
            with open(ve, 'wb') as f:
                f.write(b'\x7fELFve')
            self.assertEqual(
                build.vendorwake_adds(ps, ve),
                ['--add', ps + '=/usr/local/lib/techo5/pryon_stream',
                 '--add', ve + '=/usr/local/lib/techo5/vendorwake-exec'],
            )
            with self.assertRaises(SystemExit) as e:
                build.vendorwake_adds(os.path.join(d, 'missing'), ve)
            self.assertIn('NDK', str(e.exception.code))

            if sys.platform.startswith('linux'):
                saved_repo = build.REPO
                build.REPO = os.path.join(d, 'here')
                self.addCleanup(setattr, build, 'REPO', saved_repo)
                t5 = os.path.join(d, 'techo5')
                vw = os.path.join(t5, 'tools', 'vendorwake')
                os.makedirs(vw)
                with open(os.path.join(vw, 'build.sh'), 'w', encoding='utf-8') as f:
                    f.write('#!/usr/bin/env bash\necho "error: NDK clang not found" >&2\nexit 1\n')
                with self.assertRaises(SystemExit) as e:
                    build.resolve_vendorwake(techo5=t5)
                self.assertIn('NDK', str(e.exception.code))

        rsrc = read(HERE, 'release.ps1')
        self.assertIn('pryon_stream', rsrc)
        self.assertIn('vendorwake-exec', rsrc)
        self.assertIn('techo5-vendor-wake-adopt', rsrc)

    def test_the_built_image(self):
        """The whole build over made-up inputs: what goes in, with its mode, and the licenses."""
        import tarfile
        with tempfile.TemporaryDirectory() as d:
            out = os.path.join(d, 'rootfs.tar.gz')
            build.main(dot_argv(d) + ['--release', 'v0.0.0-test', '--out', out])
            with tarfile.open(out, 'r:gz') as tf:
                members = {m.name.rstrip('/'): m for m in tf.getmembers()}
                for rel in ('usr/local/lib/techo5/pryon_stream', 'usr/local/lib/techo5/vendorwake-exec',
                            'usr/local/sbin/techo5-vendor-wake-adopt', 'usr/local/bin/techo5-shairport-sync',
                            'usr/local/bin/techo5-nqptp', 'usr/share/licenses/reverbox/NOTICE',
                            'usr/share/techo5/models/hey_echo.tflite', 'etc/techo5/boot.sh'):
                    self.assertIn(rel, members)
                    self.assertEqual((members[rel].uid, members[rel].gid), (0, 0), rel)
                    self.assertEqual(members[rel].mode & 0o022, 0, rel)
                for lic in ('shairport-sync', 'ffmpeg', 'nqptp'):
                    self.assertTrue([n for n in members if n.startswith('usr/share/licenses/%s/' % lic)], lic)
                with open(ADOPT, 'rb') as f:
                    self.assertEqual(tf.extractfile(members['usr/local/sbin/techo5-vendor-wake-adopt']).read(), f.read())
                # Ours, not the package's.
                self.assertIn(build.wpa_fixed.__globals__['WPA_FIXED_MARK'],
                              tf.extractfile(members['sbin/wpa_supplicant']).read())
                self.assertEqual(members['sbin/wpa_supplicant'].mode, 0o755)
                for rel, data in (('sbin/wpa_cli', b'wpa_cli'), ('sbin/wpa_passphrase', b'wpa_passphrase'),
                                  ('usr/bin/shairport-sync', b'shairport-sync')):
                    self.assertEqual(tf.extractfile(members[rel]).read(), data, rel)
                    self.assertEqual(members[rel].mode, 0o755, rel)
                # The package database would name the base's versions, not what was unpacked.
                self.assertEqual([n for n, m in members.items() if n.startswith('lib/apk/db/') and not m.isdir()], [])
                release = tf.extractfile(members['etc/techo5-release']).read().decode('utf-8')
                self.assertTrue(release.startswith('reverbox v0.0.0-test ('), release)
                # The boot images of installed units look for the old name; a person types the new one.
                self.assertTrue(members['usr/local/sbin/techo5-rescue-now'].isfile())
                link = members['usr/local/sbin/reverbox-rescue-now']
                self.assertTrue(link.issym())
                self.assertEqual(link.linkname, 'techo5-rescue-now')

    def test_no_image_without_our_wpa_supplicant(self):
        for name, data, why in (('missing', None, 'missing '), ('unfixed', b"Alpine's", 'lacks upstream')):
            with self.subTest(name), tempfile.TemporaryDirectory() as d:
                argv = dot_argv(d)
                path = argv[argv.index('--wpa-supplicant') + 1]
                os.remove(path)
                if data is not None:
                    with open(path, 'wb') as f:
                        f.write(data)
                out = os.path.join(d, 'rootfs.tar.gz')
                with self.assertRaises(SystemExit) as e:
                    build.main(argv + ['--release', 'v0.0.0-test', '--out', out])
                self.assertIn(why, str(e.exception.code))
                self.assertFalse(os.path.exists(out))

    def test_userdata_is_mounted_without_set_uid_or_devices(self):
        mounts = re.findall(r'\$BB mount [^|\n]*?-o ([^ ]+)[^|\n]* /data\b', read(BOOT_SH))
        self.assertEqual(len(mounts), 6, mounts)  # the mount, the one after a forced check, the remount
        for options in mounts:
            opts = options.split(',')
            self.assertIn('nosuid', opts)
            self.assertIn('nodev', opts)
            self.assertNotIn('noexec', opts)  # the add-ons are programs on it

    def test_boot_hardens_the_kernel(self):
        boot = read(BOOT_SH)
        for line in ('\n[ -w /proc/sys/kernel/kptr_restrict ] && echo 2 > /proc/sys/kernel/kptr_restrict\n',
                     '\n[ -w /proc/sys/kernel/sysrq ] && echo 0 > /proc/sys/kernel/sysrq\n',
                     '\n\techo 2 > /proc/sys/kernel/unprivileged_bpf_disabled 2>/dev/null ||\n'
                     '\t\techo 1 > /proc/sys/kernel/unprivileged_bpf_disabled 2>/dev/null || true\n'):
            self.assertEqual(boot.count(line), 1, line)

    def test_boot_keeps_all_its_log_lines(self):
        """boot.sh lifts the kernel's /dev/kmsg limit for its own start, then puts it back."""
        boot = read(BOOT_SH)
        knob = '[ -w /proc/sys/kernel/printk_devkmsg ] && echo %s > /proc/sys/kernel/printk_devkmsg\n'
        on, off, ready = '\n' + knob % 'on', '\n' + knob % 'ratelimit', '\nsay "ready at '
        for text in (on, off, ready):
            self.assertEqual(boot.count(text), 1)
        self.assertLess(boot.index('mount -t proc proc /proc'), boot.index(on))
        self.assertLess(boot.index(on), boot.index('\nsay() {'))
        self.assertLess(boot.index(ready), boot.index(off))

    def test_boot_keeps_only_the_newest_pstore_copies(self):
        boot = read(BOOT_SH)
        start = boot.index('if [ -d /data/techo5-linux ] && { $BB mount -t pstore')
        block = boot[start:boot.index('# The 3.18 kernels have no pstore')]
        with tempfile.TemporaryDirectory() as d:
            data, pstore = os.path.join(d, 'data'), os.path.join(d, 'pstore')
            crash = os.path.join(data, 'crash')
            os.makedirs(crash)
            os.mkdir(pstore)

            def made(name, age):
                path = os.path.join(crash, name)
                with open(path, 'w') as f:
                    f.write('x')
                os.utime(path, (1.7e9 - age, 1.7e9 - age))

            for i in range(1, 8):  # 1 is the newest
                made('old%d-console-ramoops-0' % i, i * 100)
                made('old%d-last_kmsg' % i, i * 100)
            for i in range(1, 7):  # every one older than every console log
                made('old%d-dmesg-ramoops-0' % i, 10000 + i * 100)
            with open(os.path.join(pstore, 'console-ramoops-0'), 'w') as f:
                f.write('this boot\n')
            script = ('BB=; say() { :; }; mount() { return 1; }\n' + block
                      .replace('/data/techo5-linux', data.replace('\\', '/'))
                      .replace('/sys/fs/pstore', pstore.replace('\\', '/')))
            r = subprocess.run(['sh', '-c', script], capture_output=True, text=True)
            self.assertEqual(r.returncode, 0, r.stderr)
            left = os.listdir(crash)
            self.assertEqual(os.listdir(pstore), [])

            def kept(kind):
                return sorted(n.split('-')[0] for n in left if n.endswith(kind) and n.startswith('old'))

            # The new copy and the four newest old ones; the crash records, though older, keep their own five.
            self.assertEqual(len([n for n in left if n.endswith('-console-ramoops-0')]), 5)
            self.assertEqual(kept('-console-ramoops-0'), ['old1', 'old2', 'old3', 'old4'])
            self.assertEqual(kept('-dmesg-ramoops-0'), ['old1', 'old2', 'old3', 'old4', 'old5'])
            self.assertEqual(len(kept('-last_kmsg')), 7)


CLEAN_CONSOLE = '''[    0.000000] ramoops: error in header
[    0.000000] console [ramoops-1] enabled
[    1.902000] mtk-wdt 10007000.watchdog: Watchdog enabled (timeout=31 sec, nowayout=0)
[ 3601.120000] reboot: Restarting system

ECC: No errors detected
'''


class CrashRecords(unittest.TestCase):
    """What boot.sh keeps of pstore, and how long techo5-logs keeps the daemon's log."""

    def test_boot_drops_the_console_of_a_clean_restart(self):
        boot = read(BOOT_SH)
        start = boot.index('if [ -d /data/techo5-linux ] && { $BB mount -t pstore')
        block = boot[start:boot.index('# The 3.18 kernels have no pstore')]
        cases = {
            'console-ramoops-0': (CLEAN_CONSOLE, False),
            'console-ramoops-1': ('[ 5.0] Internal error: Oops: 17\n' + CLEAN_CONSOLE, True),
            'console-ramoops-2': ('[ 5.0] BUG: scheduling while atomic\n' + CLEAN_CONSOLE, True),
            'console-ramoops-3': ('[ 50.0] the last line before a reset\n\nECC: No errors detected\n', True),
            'dmesg-ramoops-0': (CLEAN_CONSOLE, True),
        }
        with tempfile.TemporaryDirectory() as d:
            data, pstore = os.path.join(d, 'data'), os.path.join(d, 'pstore')
            os.makedirs(data)
            os.mkdir(pstore)
            for name, (body, _) in cases.items():
                with open(os.path.join(pstore, name), 'w') as f:
                    f.write(body)
            script = ('BB=; say() { :; }; mount() { return 1; }\n' + block
                      .replace('/data/techo5-linux', data.replace('\\', '/'))
                      .replace('/sys/fs/pstore', pstore.replace('\\', '/')))
            r = subprocess.run(['sh', '-c', script], capture_output=True, text=True)
            self.assertEqual((r.returncode, r.stderr), (0, ''))
            self.assertEqual(os.listdir(pstore), [])
            left = os.listdir(os.path.join(data, 'crash'))
            # Each as <date>-<time>-<name>, all of one start under one time.
            self.assertEqual(sorted(n[16:] for n in left), sorted(n for n, (_, kept) in cases.items() if kept))
            self.assertEqual(len({n[:15] for n in left}), 1)

    def test_the_daemons_log_holds_a_week(self):
        script = read(HERE, 'linux', 'rootfs', 'usr', 'local', 'sbin', 'techo5-logs')
        day = 86400
        with tempfile.TemporaryDirectory() as d:
            ntp = os.path.join(d, 'ntp-set')
            log, other = os.path.join(d, 'echod.log'), os.path.join(d, 'net.log')

            def write(path, text):
                with open(path, 'w') as f:
                    f.write(text)

            def run(begun=None):
                """One turn of the loop, with the logs begun this long ago."""
                if begun is not None:
                    for path in (log, other):
                        write(path + '.since', '%d\n' % (int(time.time()) - begun))
                s = (script.replace('BB=/bin/busybox.static', 'BB=')
                     .replace('DIR=/data/techo5-linux', 'DIR=' + d.replace('\\', '/'))
                     .replace('NTP=/run/techo5/ntp-set', 'NTP=' + ntp.replace('\\', '/'))
                     .replace('$BB sleep 600', 'exit 0'))
                r = subprocess.run(['sh', '-c', s], capture_output=True, text=True)
                self.assertEqual((r.returncode, r.stderr), (0, ''))

            write(log, 'one\n')
            write(other, 'net\n')
            run(begun=5 * day)  # the clock is not set
            self.assertFalse(os.path.exists(log + '.1'))
            write(ntp, '')
            run(begun=3 * day)
            self.assertFalse(os.path.exists(log + '.1'))
            run(begun=4 * day)
            self.assertEqual(read(log + '.1'), 'one\n')
            self.assertIn('emptied', read(log))
            self.assertLess(time.time() - int(read(log + '.since')), 60)
            run(begun=8 * day)
            self.assertFalse(os.path.exists(log + '.1'), 'a copy older than a week is kept')
            self.assertFalse(os.path.exists(other + '.1'), 'only the daemon\'s log goes by age')
            os.remove(log + '.since')
            run()
            self.assertTrue(os.path.exists(log + '.since'))
            write(log, 'x' * 1048577)
            run()
            self.assertEqual(os.path.getsize(log + '.1'), 1048577)


class ReleaseSource(unittest.TestCase):
    """The installers download from the project release.ps1 publishes to."""

    def test_the_installers_and_the_release_script_name_one_project(self):
        self.assertIn("\nREPO = 'kewe87/reverbox'\n", read(HERE, 'image.py'))
        self.assertIn("\n$repo = 'kewe87/reverbox'\n", read(HERE, 'release.ps1'))


class Release(unittest.TestCase):
    """release.ps1: what it publishes, what it checks first and what it calls a release."""

    def setUp(self):
        self.src = read(HERE, 'release.ps1')

    def test_its_file_list(self):
        names = self.src[self.src.index('\n$names = '):]
        names = names[:names.index('\nif ($ThirdPartySources) {')]
        self.assertEqual(re.findall(r"""['"]([^'"]+)['"]""", names), [
            'reverbox-echod-arm', 'reverbox-rootfs-$Version.tar.gz', 'manifest.json', 'manifest.json.sig',
            'reverbox-kernel-618.zImage-dtb', 'reverbox-kernel-618-source.tar.xz', 'reverbox-kernel-618.config',
            'reverbox-kernel-61.zImage-dtb', 'reverbox-kernel-61-source.tar.xz',
            'reverbox-rescue-apks.tar', 'reverbox-rescue-arm', 'Reverbox-$Version.zip'])

    def test_it_carries_rescue_mode(self):
        # The names install.py asks the signed manifest for.
        asks = read(HERE, 'image.py')
        for name in ('reverbox-kernel-61.zImage-dtb', 'reverbox-rescue-arm'):
            self.assertIn("'%s'" % name, asks)
            self.assertIn("'%s'" % name, self.src)
        # A kernel the rescue system could not run on is refused, and so is a program that would fetch releases elsewhere.
        self.assertIn("'build-rescue.py') --check-kernel $KernelRadar61", self.src)
        self.assertIn('& $Go build -tags dot -trimpath -ldflags "-s -w $product" -o $rescueProgram ./cmd/techo5-rescue',
                      self.src)
        self.assertIn('$program.Contains("https://github.com/$repo/releases")', self.src)

    def test_the_vendor_wake_reader_is_built_for_size(self):
        self.assertIn("(Join-Path $vwDir 'exec-flags.txt')", self.src)
        self.assertIn("& $Go build -trimpath -ldflags '-s -w' @execFlags -o $execBuilt ./cmd/vendorwake-exec", self.src)

    def test_its_daemon_is_built_as_reverbox(self):
        # Without the reverbox tag the daemon is TECHO5's build, not the one that was tried on a unit.
        self.assertIn("& $Go build -tags 'dot,reverbox' -trimpath -ldflags $ldflags "
                      "-o (Join-Path $out 'reverbox-echod-arm') ./cmd/echod", self.src)

    def test_its_daemon_is_told_which_techo5_it_is_made_from(self):
        self.assertEqual(re.findall(r"\$Techo5Base = '(v[\d.]+)'", self.src), ['v1.0.117'])
        flags = self.src[self.src.index('$ldflags = '):self.src.index('Write-Host "== building reverbox-echod-arm')]
        self.assertIn("$ldflags += \" -X '$pkg.TECHO5Base=$Techo5Base' $product\"", flags)
        # What a person reads names the product: the daemon and the rescue program are both told it.
        self.assertIn("$product = \"-X '$pkg.Product=Reverbox'\"", flags)
        self.assertIn("foreach ($name in 'TECHO5Base', 'Product')", flags)
        changes = read(REPO, 'CHANGELOG.md')
        self.assertIn('TECHO5 Dot v1.0.117', changes)
        # The newest version is a Reverbox one: year, month, count within the month.
        self.assertRegex(re.search(r'^## (.*)$', changes, re.M).group(1),
                         r'^20\d\d\.([1-9]|1[0-2])\.[1-9]\d*( \(Beta\))?$')

    @unittest.skipUnless(shutil.which('pwsh'), 'needs PowerShell 7')
    def test_its_versions(self):
        """Runs a copy of the script, which stops at the missing sources, and its two functions that rank versions."""
        with tempfile.TemporaryDirectory() as d:
            os.mkdir(os.path.join(d, 'tools'))
            script = shutil.copy(os.path.join(HERE, 'release.ps1'), os.path.join(d, 'tools'))
            for version, taken in (('v2026.12.1', True), ('v2026.9.12', True), ('v2026.13.1', False),
                                   ('v2026.12.1_x', False), ('v2026.12.0', False), ('v1.0.115.1', False)):
                r = subprocess.run(['pwsh', '-NoProfile', '-NonInteractive', '-File', script, '-DryRun',
                                    '-Version', version, '-Notes', 'x', '-SignKey', os.path.join(d, 'none')],
                                   capture_output=True, text=True, errors='replace')
                self.assertNotEqual(r.returncode, 0)
                said = re.sub(r'\x1b\[[0-9;]*m|[\s|]+', '', r.stdout + r.stderr)
                # A version taken gets as far as the signing key, which is not there.
                self.assertEqual('releasesigningkey' in said, taken, said)
                self.assertEqual('vYEAR.MONTH.COUNT' not in said, taken, said)
        ranks = self.src[self.src.index('function Get-VersionRank'):self.src.index('$devVersion = $null')]
        # The first releases were numbered after TECHO5 (v1.0.115.1 with a build mark, which is not ranked):
        # units on them have to see a dated version as newer.
        asked = ';'.join("Test-VersionNewer '%s' '%s'" % pair for pair in (
            ('v2026.12.1', 'v1.0.115.1_mark'), ('v2026.12.1', 'v1.0.116'), ('v2026.12.2', 'v2026.12.1'),
            ('v2027.1.1', 'v2026.12.1'), ('v1.0.116', 'v2026.12.1'), ('v2026.12.1', 'v2026.12.2'),
            ('v2026.12.1', 'v2027.1.1')))
        r = subprocess.run(['pwsh', '-NoProfile', '-NonInteractive', '-Command', ranks + asked],
                           capture_output=True, text=True, errors='replace')
        self.assertEqual(r.stdout.split(), ['True', 'True', 'True', 'True', 'False', 'False', 'False'], r.stderr)

    @unittest.skipUnless(shutil.which('pwsh'), 'needs PowerShell 7')
    def test_it_takes_the_signing_key_under_its_earlier_variable_too(self):
        """Runs a copy of the script with a stand-in key named by the environment; it stops at the missing kernel."""
        with tempfile.TemporaryDirectory() as d:
            os.mkdir(os.path.join(d, 'tools'))
            script = shutil.copy(os.path.join(HERE, 'release.ps1'), os.path.join(d, 'tools'))
            key, none = os.path.join(d, 'stand-in'), os.path.join(d, 'none')
            open(key, 'wb').close()
            for now, earlier, past_the_key in (('', key, True), (key, none, True), (none, key, False)):
                r = subprocess.run(['pwsh', '-NoProfile', '-NonInteractive', '-File', script, '-DryRun',
                                    '-Version', 'v2026.12.1', '-Notes', 'x', '-KernelRadar61', none],
                                   capture_output=True, text=True, errors='replace',
                                   env=dict(os.environ, REVERBOX_SIGN_KEY=now, TECHO5_SIGN_KEY=earlier))
                said = re.sub(r'\x1b\[[0-9;]*m|[\s|]+', '', r.stdout + r.stderr)
                self.assertNotEqual(r.returncode, 0)
                self.assertEqual('releasesigningkey' not in said, past_the_key, said)
                self.assertEqual('noLinux6.1kernel' in said, past_the_key, said)

    def test_it_checks_the_kernels_access_point(self):
        self.assertIn("foreach ($opt in 'CONFIG_SECCOMP', 'CONFIG_SECCOMP_FILTER', 'CONFIG_MTK_COMBO_WIFI_AP')", self.src)

    def test_the_dev_channel_is_looked_for_before_publishing(self):
        self.assertLess(self.src.index('& gh release view dev '), self.src.index('& gh @ghArgs'))

    @unittest.skipUnless(shutil.which('pwsh'), 'needs PowerShell 7')
    def test_it_refuses_a_placeholder_for_a_kernels_source(self):
        """Runs a copy of the script, which stops at the sources, before it builds or publishes anything."""
        with tempfile.TemporaryDirectory() as d:
            os.mkdir(os.path.join(d, 'tools'))
            script = shutil.copy(os.path.join(HERE, 'release.ps1'), os.path.join(d, 'tools'))

            def made(name, size):
                path = os.path.join(d, name)
                with open(path, 'wb') as f:
                    f.truncate(size)
                return path
            stand_in = made('stand-in', 1)
            big, small = made('big', 11 * 1024 * 1024), made('small', 43)
            none = os.path.join(d, 'none')
            for source, named in ((small, '-KernelRadar61Source'), (none, 'no Linux 6.1 kernel source')):
                r = subprocess.run(['pwsh', '-NoProfile', '-NonInteractive', '-File', script, '-DryRun',
                                    '-Version', 'v2026.12.1', '-Notes', 'x', '-SignKey', stand_in,
                                    '-KernelRadar61', stand_in, '-KernelRadar61Source', source],
                                   capture_output=True, text=True, errors='replace')
                said = re.sub(r'\x1b\[[0-9;]*m|[\s|]+', '', r.stdout + r.stderr)
                self.assertNotEqual(r.returncode, 0)
                self.assertIn(named.replace(' ', ''), said)

            # With the source in place it goes on to the next thing it needs.
            r = subprocess.run(['pwsh', '-NoProfile', '-NonInteractive', '-File', script, '-DryRun',
                                '-Version', 'v2026.12.1', '-Notes', 'x', '-SignKey', stand_in,
                                '-KernelRadar61', stand_in, '-KernelRadar61Source', big],
                               capture_output=True, text=True, errors='replace')
            said = re.sub(r'\x1b\[[0-9;]*m|[\s|]+', '', r.stdout + r.stderr)
            self.assertNotEqual(r.returncode, 0)
            self.assertNotIn('kernelsource', said)

    def test_its_manifest(self):
        manifest = self.src[self.src.index('& $Go run ./cmd/mkmanifest'):self.src.index('mkmanifest failed')]
        self.assertEqual(re.findall(r'(?<= )-(?:rootfs-)?arm[\w-]*', manifest), ['-arm-dot', '-rootfs-arm-dot'])
        self.assertEqual(re.findall(r'''-asset \(Join-Path \$out ['"]([^'"]+)['"]\)''', manifest), [
            'reverbox-kernel-618.zImage-dtb', 'reverbox-kernel-61.zImage-dtb', 'reverbox-rescue-apks.tar',
            'reverbox-rescue-arm', 'Reverbox-$Version.zip'])
        self.assertIn('-expires $ManifestExpires', manifest)
        self.assertIn('-sign-key $SignKey', manifest)

    def test_its_title(self):
        self.assertIn('$title = "Reverbox $Version"', self.src)
        self.assertIn('-Pattern "^## $([regex]::Escape($Version.Substring(1))) \\(Beta\\)" -Quiet', self.src)
        self.assertIn('-title $title', self.src)
        self.assertIn("'--title', $title", self.src)

    def test_the_daemon_has_to_follow_the_project(self):
        self.assertIn('$daemon.Contains("https://github.com/$repo/releases")', self.src)

    def test_the_6_1_kernels_source_is_the_one_that_is_built(self):
        build_sh = read(HERE, 'linux', 'build-kernel-61.sh')
        commit = re.search(r'^COMMIT=([0-9a-f]{40})', build_sh, re.M).group(1)
        newer = re.search(r'^\tCOMMIT=([0-9a-f]{40})', build_sh, re.M).group(1)  # --linux-618's
        self.assertEqual(re.findall(r'LibreEcho-Linux at commit ([0-9a-f]{40})', read(REPO, 'NOTICE')), [commit, newer])
        self.assertEqual(re.findall(r'LibreEcho-Linux, commit ([0-9a-f]+)', self.src), [commit])
        self.assertEqual(re.findall(r'its commit ([0-9a-f]+)', self.src), [newer])


def dot_argv(d):
    """Made-up inputs under d for the root filesystem, with AirPlay 2: build-rootfs.py's arguments,
    but for --release and --out."""
    inputs = os.path.join(d, 'inputs')
    os.makedirs(os.path.join(inputs, 'models'))
    with open(os.path.join(inputs, 'models', 'hey_echo.tflite'), 'wb') as f:
        f.write(b'tflite')
    make_targz(os.path.join(inputs, 'alpine-minirootfs-3.24.2-armv7.tar.gz'), [('etc/alpine-release', b'3.24.2\n')])
    for lst, sub in build.PACKAGE_DIRS:
        apkdir = os.path.join(inputs, sub)
        os.makedirs(apkdir, exist_ok=True)
        for apk in build.apk_list(os.path.join(HERE, 'linux', 'packages-%s.txt' % lst)):
            extra = ()
            if apk.startswith('avahi-0.'):
                extra = (('etc/avahi/services/ssh.service', b'<service-group/>'),
                         ('etc/avahi/services/sftp-ssh.service', b'<service-group/>'))
            elif apk.startswith('wpa_supplicant-'):
                extra = (('sbin/wpa_supplicant', b"Alpine's"), ('sbin/wpa_cli', b"Alpine's"),
                         ('sbin/wpa_passphrase', b"Alpine's"))
            elif apk.startswith('alpine-release-'):
                extra = (('lib/apk/db/installed', b'P:musl\nV:0-r0\n'),)
            make_targz(os.path.join(apkdir, apk), extra)
    with open(os.path.join(inputs, 'busybox.static'), 'wb') as f:
        f.write(b'busybox')
    files = {}
    for name in ('echod', 'wmtup', 'bluealsa', 'pryon_stream', 'vendorwake-exec', 'techo5-shairport-sync',
                 'techo5-nqptp', 'shairport-sync', 'wpa_cli', 'wpa_passphrase'):
        files[name] = os.path.join(d, name)
        with open(files[name], 'wb') as f:
            f.write(b'echod/cmd/internal/btbridge legacy-advertising' if name == 'echod' else name.encode())
    files['wpa_supplicant'] = os.path.join(d, 'wpa_supplicant')
    with open(files['wpa_supplicant'], 'wb') as f:
        f.write(b'our wpa_supplicant: ' + build.wpa_fixed.__globals__['WPA_FIXED_MARK'])
    # The made-up files' own checksum list, as packages.sha256 is the real ones'.
    sums = os.path.join(d, 'packages.sha256')
    with open(sums, 'w') as out:
        for path in [os.path.join(inputs, 'busybox.static')] + [os.path.join(inputs, sub, n)
                     for _, sub in build.PACKAGE_DIRS for n in os.listdir(os.path.join(inputs, sub))]:
            with open(path, 'rb') as f:
                out.write('%s  %s\n' % (hashlib.sha256(f.read()).hexdigest(), os.path.basename(path)))
    return ['--daemon', files['echod'], '--inputs', inputs, '--wmtup', files['wmtup'], '--wpa-supplicant',
            files['wpa_supplicant'], '--bluealsa',
            files['bluealsa'], '--pryon-stream', files['pryon_stream'], '--vendorwake-exec', files['vendorwake-exec'],
            '--shairport', files['techo5-shairport-sync'], '--nqptp', files['techo5-nqptp'],
            '--shairport-classic', files['shairport-sync'], '--checksums', sums]


def make_targz(path, files=()):
    import io
    import tarfile
    with tarfile.open(path, 'w:gz') as tf:
        for rel, data in files:
            ti = tarfile.TarInfo(rel)
            ti.size = len(data)
            ti.mode = 0o644
            tf.addfile(ti, io.BytesIO(data))


def tiny_elf(needed=(), soname=None, interp=None):
    """A 32-bit little-endian ELF with just what elfdeps.py reads: PT_INTERP for a program, and a dynamic
    section with DT_NEEDED, DT_SONAME and DT_STRTAB, all inside one PT_LOAD at address 0."""
    import struct
    strtab = b'\0'
    offs = {}
    for n in list(needed) + ([soname] if soname else []) + ([interp] if interp else []):
        offs[n] = len(strtab)
        strtab += n.encode() + b'\0'
    nph = 3 if interp else 2
    str_off = 52 + 32 * nph
    dyn = [(1, offs[n]) for n in needed] + ([(14, offs[soname])] if soname else []) + [(5, str_off), (0, 0)]
    dyn_off = str_off + len(strtab)
    dyn_bytes = b''.join(struct.pack('<iI', t, v) for t, v in dyn)
    total = dyn_off + len(dyn_bytes)
    ph = struct.pack('<IIIIIIII', 1, 0, 0, 0, total, total, 5, 0x1000)
    ph += struct.pack('<IIIIIIII', 2, dyn_off, dyn_off, 0, len(dyn_bytes), len(dyn_bytes), 6, 4)
    if interp:
        ph += struct.pack('<IIIIIIII', 3, str_off + offs[interp], 0, 0, len(interp) + 1, len(interp) + 1, 4, 1)
    head = b'\x7fELF' + bytes([1, 1, 1]) + bytes(9)
    head += struct.pack('<HHIIIIIHHHHHH', 3 if soname else 2, 40, 1, 0, 52, 0, 0, 52, 32, nph, 40, 0, 0)
    return head + ph + strtab + dyn_bytes


class Kernel618Release(unittest.TestCase):
    """The Linux 6.18 kernel goes out only with the configuration it was built with and its own source."""

    CONFIG = b'# Linux/arm 6.18.71 Kernel Configuration\nCONFIG_LOCALVERSION="-techo5-radar"\n'
    STAMP = b'Mon Dec 28 10:00:00 UTC 2026'

    def problems(self, config=None, stamp=None, change=None, extra=None, drop=None):
        image = load('image', os.path.join(HERE, 'image.py'))
        with tempfile.TemporaryDirectory() as d:
            linux = os.path.join(HERE, 'linux')
            members = {}
            for name in ['build-kernel-61.sh', 'kernel-61-radar.fragment', 'kernel-618-radar.fragment',
                         'kernel-618-probe.fragment', 'kernel-618-stable/merge.sh'] + [
                             'kernel-618-patches/' + n for n in os.listdir(os.path.join(linux, 'kernel-618-patches'))]:
                with open(os.path.join(linux, *name.split('/')), 'rb') as f:
                    members['merge.sh' if name.endswith('stable/merge.sh') else name] = f.read()
            members['README'] = b'how to build it'
            members['KBUILD_BUILD_TIMESTAMP'] = self.STAMP + b'\n'
            if change:
                members[change] += b'another line\n'
            if extra:
                members[extra] = b'x'
            if drop:
                del members[drop]
            source = os.path.join(d, 'source.tar.xz')
            with tarfile.open(source, 'w:xz', preset=0) as t:
                for name, data in members.items():
                    info = tarfile.TarInfo('reverbox-kernel-618-source/reverbox/' + name)
                    info.size = len(data)
                    t.addfile(info, io.BytesIO(data))
            unpacked = b'Linux version 6.18.71 #1 SMP ' + (stamp or self.STAMP) + b' IKCFG_ST' + gzip.compress(self.CONFIG)
            kernel = os.path.join(d, 'kernel')
            with open(kernel, 'wb') as f:
                f.write(b'start' + gzip.compress(unpacked) + b'device tree')
            beside = os.path.join(d, 'config')
            with open(beside, 'wb') as f:
                f.write(config or self.CONFIG)
            return image.release_618_problems(kernel, beside, source, os.path.dirname(HERE))

    def test_the_three_of_one_build(self):
        self.assertEqual(self.problems(), [])

    def test_what_does_not_belong_together(self):
        for why, kw in (('is not the configuration', {'config': self.CONFIG + b'CONFIG_X=y\n'}),
                        ('build time differs', {'stamp': b'Sun Dec 27 10:00:00 UTC 2026'}),
                        ('reverbox/merge.sh is not', {'change': 'merge.sh'}),
                        ('reverbox/kernel-618-patches/apply.sh is not', {'drop': 'kernel-618-patches/apply.sh'}),
                        ('has reverbox/kernel-618-patches/0099-more.patch', {'extra': 'kernel-618-patches/0099-more.patch'})):
            with self.subTest(why):
                found = self.problems(**kw)
                self.assertEqual(len(found), 1, found)
                self.assertIn(why, found[0])

    def test_the_release_script_asks_for_it(self):
        script = read(os.path.join(HERE, 'release.ps1'))
        for words in ("release-618 $KernelRadar618 $KernelRadar618Config $KernelRadar618Source",
                      "-asset (Join-Path $out 'reverbox-kernel-618.zImage-dtb')", "'reverbox-kernel-618-source.tar.xz'",
                      "-ne 'radar 6.18'", "'CONFIG_NETFILTER_XT_MATCH_OWNER'", '--wpa-supplicant $WpaSupplicant'):
            self.assertIn(words, script)


class SmallerImage(unittest.TestCase):
    """What keeps the root filesystem small (#1073, techo5-dot#113): btbridge as a hard link to echod, one
    busybox, and what nothing on the unit uses left out, with the image read back to make sure nothing
    needed went with it."""

    def setUp(self):
        self.d = tempfile.mkdtemp()
        self.addCleanup(shutil.rmtree, self.d)

    def path(self, name, data=b''):
        p = os.path.join(self.d, name)
        with open(p, 'wb') as f:
            f.write(data)
        return p

    def members(self, tarball):
        import tarfile
        with tarfile.open(tarball, 'r:gz') as tf:
            return [(m.name, m) for m in tf]

    def test_a_hard_link_follows_its_file_and_takes_its_mode(self):
        import tarfile
        r = mkrootfs.Root()
        r.hardlink('/usr/local/bin/btbridge', '/usr/local/bin/echod')  # before the file: still written after it
        r.file('/usr/local/bin/echod', b'echod', 0o755)
        r.file('/etc/x', b'x')
        out = os.path.join(self.d, 'a.tar.gz')
        r.finish(out)
        got = self.members(out)
        names = [n for n, _ in got]
        self.assertLess(names.index('usr/local/bin/echod'), names.index('usr/local/bin/btbridge'))
        link = dict(got)['usr/local/bin/btbridge']
        self.assertEqual(link.type, tarfile.LNKTYPE)
        self.assertEqual(link.linkname, 'usr/local/bin/echod')
        self.assertEqual(link.mode & 0o7777, 0o755)
        self.assertEqual((link.uid, link.gid), (0, 0))

    def test_a_hard_link_to_nothing_stops_the_build(self):
        r = mkrootfs.Root()
        r.hardlink('/usr/local/bin/btbridge', '/usr/local/bin/echod')
        with self.assertRaises(SystemExit) as e:
            r.finish(os.path.join(self.d, 'b.tar.gz'))
        self.assertIn('no such file in the image', str(e.exception.code))
        r = mkrootfs.Root()
        r.symlink('/usr/local/bin/echod', 'echod.real')
        r.hardlink('/usr/local/bin/btbridge', '/usr/local/bin/echod')
        with self.assertRaises(SystemExit):
            r.finish(os.path.join(self.d, 'c.tar.gz'))

    def test_the_daemon_must_carry_the_programs_it_is_linked_as(self):
        with_it = self.path('echod', b'x echod/cmd/internal/btbridge y -legacy-advertising')
        self.assertEqual(build.multicall_links(with_it, ['btbridge']),
                         ['--link', '/usr/local/bin/btbridge=/usr/local/bin/echod'])
        old = self.path('echod-old', b'an echod from before the programs were folded in')
        with self.assertRaises(SystemExit) as e:
            build.multicall_links(old, ['btbridge'])
        self.assertIn('does not carry btbridge', str(e.exception.code))
        no_legacy = self.path('echod-nl', b'echod/cmd/internal/btbridge')
        with self.assertRaises(SystemExit):
            build.multicall_links(no_legacy, ['btbridge'])

    def test_btbridge_is_only_the_link(self):
        src = read(HERE, 'linux', 'build-rootfs.py')
        self.assertIn("programs = ['btbridge']", src)
        self.assertNotIn("'=/usr/local/bin/btbridge'", src)

    def image(self, extra_args=()):
        """A small image through mkrootfs.py's command line as build-rootfs.py runs it: a base with
        Alpine's busybox, its applet symlinks, a program needing libraries, and files DROP_UNUSED leaves out."""
        import io
        import sys
        import tarfile
        base = os.path.join(self.d, 'base.tar.gz')
        files = {
            'lib/ld-musl-armhf.so.1': tiny_elf(soname='libc.musl-armv7.so.1'),
            'bin/busybox': b'alpine busybox',
            'usr/sbin/avahi-daemon': tiny_elf(['libavahi-core.so.7', 'libc.musl-armv7.so.1'], interp='/lib/ld-musl-armhf.so.1'),
            'usr/lib/libavahi-core.so.7.1.0': tiny_elf(['libc.so'], soname='libavahi-core.so.7'),
            'usr/lib/libevent-2.1.so.7.0.2': tiny_elf(['libc.so'], soname='libevent-2.1.so.7'),
            'usr/lib/libavahi-libevent.so.1.0.0': tiny_elf(['libevent-2.1.so.7'], soname='libavahi-libevent.so.1'),
            'usr/lib/libz.so.1.4': tiny_elf(['libc.so'], soname='libz.so.1'),
            'usr/lib/libz.so.1.3.2': tiny_elf(['libc.so'], soname='libz.so.1'),
            'usr/lib/girepository-1.0/GLib-2.0.typelib': b'typelib',
            'usr/bin/gi-inspect-typelib': tiny_elf(['libgirepository-2.0.so.0'], interp='/lib/ld-musl-armhf.so.1'),
            'usr/lib/libgirepository-2.0.so.0.8800.4': tiny_elf(['libc.so'], soname='libgirepository-2.0.so.0'),
            'sbin/eapol_test': tiny_elf(['libc.musl-armv7.so.1'], interp='/lib/ld-musl-armhf.so.1'),
            'usr/bin/btmon': tiny_elf(['libc.musl-armv7.so.1'], interp='/lib/ld-musl-armhf.so.1'),
        }
        links = {'lib/libc.musl-armv7.so.1': 'ld-musl-armhf.so.1', 'bin/sh': '/bin/busybox', 'bin/ls': '/bin/busybox',
                 'usr/lib/libavahi-core.so.7': 'libavahi-core.so.7.1.0', 'usr/lib/libz.so.1': 'libz.so.1.4',
                 'usr/lib/libevent-2.1.so.7': 'libevent-2.1.so.7.0.2',
                 'usr/lib/libavahi-libevent.so.1': 'libavahi-libevent.so.1.0.0',
                 'usr/lib/libgirepository-2.0.so.0': 'libgirepository-2.0.so.0.8800.4'}
        with tarfile.open(base, 'w:gz') as t:
            for n, data in files.items():
                ti = tarfile.TarInfo('./' + n)
                ti.size, ti.mode = len(data), 0o755
                t.addfile(ti, io.BytesIO(data))
            for n, target in links.items():
                ti = tarfile.TarInfo('./' + n)
                ti.type, ti.linkname = tarfile.SYMTYPE, target
                t.addfile(ti)
        echod = self.path('echod', b'echod/cmd/internal/btbridge -legacy-advertising')
        bbs = self.path('busybox.static', b'static busybox')
        out = os.path.join(self.d, 'rootfs.tar.gz')
        cmd = [sys.executable, os.path.join(HERE, 'linux', 'mkrootfs.py'), '--rootfs', base,
               '--add', bbs + '=/bin/busybox.static', '--add', echod + '=/usr/local/bin/echod',
               '--link', '/bin/busybox=/bin/busybox.static'] + build.multicall_links(echod, ['btbridge']) + \
            build.drop_unused_args() + list(extra_args) + ['--release', 'test', '-o', out]
        r = subprocess.run(cmd, capture_output=True, text=True)
        self.assertEqual(r.returncode, 0, r.stderr)
        return out

    def test_the_tree(self):
        import tarfile
        out = self.image()
        got = dict(self.members(out))
        for gone in ('sbin/eapol_test', 'usr/bin/btmon', 'usr/bin/gi-inspect-typelib',
                     'usr/lib/girepository-1.0/GLib-2.0.typelib', 'usr/lib/libgirepository-2.0.so.0.8800.4',
                     'usr/lib/libgirepository-2.0.so.0', 'usr/lib/libevent-2.1.so.7.0.2', 'usr/lib/libevent-2.1.so.7',
                     'usr/lib/libavahi-libevent.so.1.0.0', 'usr/lib/libz.so.1.3.2'):
            self.assertNotIn(gone, got)
        for kept in ('usr/sbin/avahi-daemon', 'usr/lib/libavahi-core.so.7.1.0', 'usr/lib/libz.so.1.4', 'bin/sh'):
            self.assertIn(kept, got)
        for name, target in (('usr/local/bin/btbridge', 'usr/local/bin/echod'), ('bin/busybox', 'bin/busybox.static')):
            self.assertEqual(got[name].type, tarfile.LNKTYPE, name)
            self.assertEqual(got[name].linkname, target, name)
        self.assertEqual(got['bin/ls'].linkname, '/bin/busybox')  # the applets reach the static busybox
        build.check_image(out, {'usr/local/bin/btbridge': 'usr/local/bin/echod', 'bin/busybox': 'bin/busybox.static'})

    def test_the_check_stops_an_image_missing_what_a_program_needs(self):
        # A program still needing a library DROP_UNUSED leaves out: its DT_NEEDED is unmet, and it names it.
        prog = self.path('needs-libevent', tiny_elf(['libevent-2.1.so.7'], interp='/lib/ld-musl-armhf.so.1'))
        out = self.image(['--add', prog + '=/usr/bin/needs-libevent'])
        with self.assertRaises(SystemExit) as e:
            build.check_image(out, {})
        self.assertIn('usr/bin/needs-libevent needs libevent-2.1.so.7, which is not in the image', str(e.exception.code))
        self.assertIn('names libevent-2.1.so', str(e.exception.code))

    def test_the_check_stops_an_image_that_would_dlopen_what_is_left_out(self):
        conf = self.path('plugins.conf', b'load libnl-route-3.so.200\n')
        out = self.image(['--data', conf + '=/etc/plugins.conf'])
        with self.assertRaises(SystemExit) as e:
            build.check_image(out, {})
        self.assertIn('etc/plugins.conf names libnl-route-3.so', str(e.exception.code))

    def test_the_check_stops_an_image_whose_links_are_copies(self):
        copy = self.path('copy', b'echod')
        out = self.image(['--add', copy + '=/usr/local/bin/copy'])
        with self.assertRaises(SystemExit) as e:
            build.check_image(out, {'usr/local/bin/copy': 'usr/local/bin/echod'})
        self.assertIn('usr/local/bin/copy is not a hard link to usr/local/bin/echod', str(e.exception.code))

    def test_the_check_stops_an_image_without_a_name_it_promises(self):
        script = self.path('old-name', b'#!/bin/sh\n')
        promise = {'usr/local/sbin/new-name': 'old-name'}
        out = self.image(['--add', script + '=/usr/local/sbin/old-name', '--symlink', '/usr/local/sbin/new-name=old-name'])
        build.check_image(out, {}, promise)
        # No link, and a link to a file that is not there.
        for more in (['--add', script + '=/usr/local/sbin/old-name'], ['--symlink', '/usr/local/sbin/new-name=old-name']):
            with self.subTest(more=more[0]), self.assertRaises(SystemExit) as e:
                build.check_image(self.image(more), {}, promise)
            self.assertIn('usr/local/sbin/new-name is not a link to the file old-name beside it', str(e.exception.code))

    def test_every_drop_says_why(self):
        src = read(HERE, 'linux', 'build-rootfs.py')
        table = src[src.index('DROP_UNUSED = ('):src.index('def drop_unused_args')]
        for pattern, sonames in build.DROP_UNUSED:
            self.assertNotIn('..', pattern)
            self.assertFalse(pattern.startswith('/'), pattern)
            for so in sonames:
                self.assertTrue(so.endswith('.so'), so)
        # A comment above every group.
        self.assertGreaterEqual(table.count('    # '), 7)


if __name__ == '__main__':
    unittest.main()
