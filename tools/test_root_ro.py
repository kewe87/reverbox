#!/usr/bin/env python3
"""The read-only root filesystem (etc/techo5/boot.sh, t5_root_ro), with real mounts: the initramfs's init,
boot.sh and slotctl start a model of the unit, each start in namespaces of its own, on a store with two slots.

    python3 tools/test_root_ro.py

Linux only, and not as root: it runs in user namespaces (Ubuntu 24.04 keeps them from programs without an
AppArmor profile: kernel.apparmor_restrict_unprivileged_userns=0). It needs a static busybox: T5_BUSYBOX,
else the busybox on PATH (the unit's own is Alpine's busybox-static). The store is a temporary folder, or one
in T5_STORE_DIR: a folder on a mounted ext4 image that this user can write, for the unit's own filesystem.
"""
import os
import shutil
import struct
import subprocess
import sys
import tarfile
import tempfile
import threading
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
LINUX = os.path.join(HERE, 'linux')
ROOTFS = os.path.join(LINUX, 'rootfs')
TIMEOUT = 180


def static_busybox():
    path = os.environ.get('T5_BUSYBOX') or shutil.which('busybox')
    if not path:
        return None
    with open(path, 'rb') as f:
        head = f.read(64)
        if head[:4] != b'\x7fELF' or head[4] != 2:
            return path
        # A program interpreter (PT_INTERP) would not be there in the model's root.
        off, = struct.unpack_from('<Q', head, 32)
        size, count = struct.unpack_from('<HH', head, 54)
        f.seek(off)
        table = f.read(size * count)
    if any(struct.unpack_from('<I', table, i * size)[0] == 3 for i in range(count)):
        return None
    return path


def namespaces():
    if not sys.platform.startswith('linux') or os.geteuid() == 0:
        return False
    try:
        return subprocess.run(['unshare', '-Urmpfnu', 'true'], capture_output=True).returncode == 0
    except OSError:
        return False


# The unit's /bin/busybox.static: the real one, but for what needs the hardware or the network. /sim is what the
# test keeps from one start to the next: the store, userdata, MISC, and what says how this start goes. The
# initramfs's applets are links to it.
SHIM = r'''#!/bin/busybox-real sh
B=/bin/busybox-real
a=${0##*/}
if [ "$a" = busybox.static ]; then
	a=$1
	[ $# -eq 0 ] || shift
fi
case "$a" in
mount)
	for dir in "$@"; do :; done
	case "$*" in
	*"remount,bind,ro /")
		[ ! -e /sim/fail-ro ] || { echo "mount: refused (test)" >&2; exit 32; }
		exec $B mount "$@" ;;
	*/dev/mmcblk0p15*) exec $B mount -o bind /sim/store $dir ;;
	*/dev/mmcblk0p16*) [ ! -e /sim/no-data ] || exit 1; exec $B mount -o bind /sim/data $dir ;;
	*/dev/mmcblk0p* | *"-t pstore"* | *"-t devpts"*) exit 0 ;;
	*"-t sysfs"*) exec $B mount -t tmpfs tmpfs $dir ;;
	*"tmpfs /dev")
		$B mount "$@" || exit 1
		for n in null zero urandom; do : > /dev/$n; $B mount -o bind /sim/$n /dev/$n; done
		$B ln -s /sim/kmsg /dev/kmsg ;;
	*) exec $B mount "$@" ;;
	esac
	;;
mknod)
	for arg in "$@"; do
		case "$arg" in /dev/*) node=$arg ;; esac
	done
	[ -e $node ] && exit 1
	case $node in /dev/mmcblk0p8) exec $B ln -s /sim/misc $node ;; esac
	;;
switch_root)
	$B mount -o rbind /sim $1/sim || exit 1
	exec $B chroot $1 /bin/busybox-real sh /sim/run
	;;
cat)
	# Amazon's device type id: the model is an Echo 2nd gen.
	case "$*" in *idme/device_type_id*) echo A7WXQPH584YP ;; *) exec $B cat "$@" ;; esac
	;;
pidof)
	# The daemon stays up in a release that works.
	[ "$1" = echod ] && [ -e /etc/sim-healthy ] && echo 321
	;;
sleep) exec $B usleep 20000 ;;
ifconfig) [ ! -e /sim/wifi-up ] || echo "          inet addr:192.0.2.10  Bcast:192.0.2.255  Mask:255.255.255.0" ;;
reboot) echo reboot >> /sim/reboots ;;
timeout) [ "$1" != -s ] || shift 2; shift; exec "$@" ;;
ntpd) case " $* " in *" -q "*) ;; *) exec $B sleep 1000 ;; esac ;;
mdev | hwclock | hostname | ip | dmesg | killall) ;;
*) exec $B "$a" "$@" ;;
esac
'''

# In the slot, after the switch: the unit's own boot.sh, then what the test asks of the unit that is up, then
# the health check's end.
RUN = r'''B=/bin/busybox-real
export PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
$B sh /etc/techo5/boot.sh < /dev/null
$B sh /sim/probe > /sim/probed 2>&1
n=0
until $B grep -qE "$($B cat /sim/until)" /sim/log; do
	n=$((n + 1))
	[ $n -lt 600 ] || { echo "no end of the health check" >> /sim/probed; break; }
	$B usleep 100000
done
# The health check says that it reboots before it does, and the model is gone once this script ends: where it
# said so, this waits until the reboot is there. One that never comes is missed by the test after the wait.
n=0
while $B grep -q 'to spend a try' /sim/log && [ ! -s /sim/reboots ] && [ $n -lt 600 ]; do
	n=$((n + 1))
	$B usleep 100000
done
'''

# The initramfs's root, then its init.
MACHINE = r'''set -e
R=$1 S=$2
mount -t tmpfs tmpfs $R
for d in bin sbin usr/local/sbin dev proc sys store newroot sim tmp run etc root data; do mkdir -p $R/$d; done
cp $S/busybox $R/bin/busybox-real
cp $S/shim $R/bin/busybox.static
cp $S/init $R/init
cp $S/slotctl $R/usr/local/sbin/slotctl
ln -s busybox-real $R/bin/sh
for a in $($R/bin/busybox-real --list); do
	case $a in sh | busybox) ;; *) ln -s busybox.static $R/bin/$a ;; esac
done
printf '#!/bin/sh\n' > $R/usr/local/sbin/techo5-net
cp $R/usr/local/sbin/techo5-net $R/usr/local/sbin/techo5-firewall
chmod 755 $R/usr/local/sbin/*
mount --rbind $S $R/sim
for n in null zero urandom; do : > $R/sim/$n; mount --bind /dev/$n $R/sim/$n; : > $R/dev/$n; mount --bind /dev/$n $R/dev/$n; done
ln -s /sim/kmsg $R/dev/kmsg
exec env -i PATH=/bin:/sbin chroot $R /bin/busybox-real sh /init
'''

# What the image gets beside the real overlay: programs that are not run here, or only stood in for.
STUBS = {
    'usr/local/bin/echod': '#!/bin/sh\n',
    'usr/local/bin/wmtup': '#!/bin/sh\n',
    'usr/bin/dbus-uuidgen': '#!/bin/sh\n[ -s /var/lib/dbus/machine-id ] || echo 0123456789abcdef > /var/lib/dbus/machine-id\n',
    'usr/bin/bluetoothd': '#!/bin/sh\n',
    'usr/bin/dbus-daemon': '#!/bin/sh\n',
    'usr/bin/dbus-send': '#!/bin/sh\necho \'"org.bluez" "org.bluealsa"\'\n',
    'usr/bin/btmgmt': '#!/bin/sh\necho "hci0:"; echo "current settings: powered"; echo succeeded\n',
    'etc/bluetooth/main.conf': '#SecureConnections = on\n',
    # The supplicant as the slot on trial asks it: joined while /sim/wifi-up is there, the saved network "home
    # net", and on the air what /sim/air holds. /sim/then, run at each scan, changes these while the unit runs.
    'sbin/wpa_cli': r'''#!/bin/sh
while [ "$1" = -p ] || [ "$1" = -i ]; do shift 2; done
case "$1" in
status) if [ -e /sim/wifi-up ]; then echo wpa_state=COMPLETED; else echo wpa_state=SCANNING; fi ;;
scan) echo OK ;;
list_networks) printf 'network id / ssid / bssid / flags\n0\thome net\tany\t\n' ;;
scan_results)
	echo x >> /sim/scans
	[ ! -e /sim/then ] || . /sim/then
	printf 'bssid / frequency / signal level / flags / ssid\n'
	[ ! -e /sim/air ] || /bin/busybox-real cat /sim/air ;;
esac
''',
}

HOME_NET = '02:00:00:00:00:01\t2412\t-40\t[WPA2-PSK-CCMP][ESS]\thome net\n'
NEIGHBOUR = '02:00:00:00:00:02\t2437\t-70\t[WPA2-PSK-CCMP][ESS]\tneighbour\n'
# Run by the model's scan: from the third one on, that is once the slot has been left on trial.
FROM_THE_THIRD_SCAN = '[ "$(/bin/busybox-real wc -l < /sim/scans)" -lt 3 ] || '
END_OF_THE_HEALTH_CHECK = 'healthy; slot committed|to spend a try|daemon not staying up|stays on trial'

# What is asked of a unit that is up. Each line says "name=ok" or "name=failed: <why>".
PROBE = r'''t() {
	n=$1
	shift
	if out=$(sh -c "$*" 2>&1); then echo "$n=ok"; else echo "$n=failed: $out"; fi
}
slot=$(cat /run/techo5/slot)
echo "slot=$slot"
echo "root=$(awk '$2 == "/" { o = $4 } END { print o }' /proc/mounts)"
echo "store=$(awk '$2 == "/store" { o = $4 } END { print o }' /proc/mounts)"
echo "alias=$(awk -v m=/store/techo5/slots/$slot '$2 == m { o = $4 } END { print o }' /proc/mounts)"
t ready '[ -e /run/techo5/ready ]'
t etc 'touch /etc/probe'
t usr 'touch /usr/local/bin/probe'
t root_dir 'touch /probe'
t through_store "touch /store/techo5/slots/$slot/etc/probe"
t store_write 'touch /store/techo5/probe && rm /store/techo5/probe'
t data_write 'touch /data/probe && rm /data/probe'
'''

# What is written while the unit runs: the DHCP client's script, techo5-bt, SSH.
RUNTIME = r'''
t dhcp 'sed -n "/udhcpc.sh.new <<.EOF./,/^EOF/p" /usr/local/sbin/techo5-net | sed "1d;\$d" > /tmp/udhcpc.sh &&
	! { interface=lo ip=127.0.0.1 subnet=255.0.0.0 dns=192.0.2.53 sh /tmp/udhcpc.sh bound 2>&1 | grep -i read-only; } &&
	grep -q "nameserver 192.0.2.53" /etc/resolv.conf'
echo "resolv=$(readlink /etc/resolv.conf) $(stat -c %a /run/resolv.conf)"
mkdir -p /sys/class/bluetooth/hci0
t bluetooth 'TECHO5_BT_NATIVE=1 /usr/local/sbin/techo5-bt > /tmp/bt.log 2>&1; ! grep -i "read-only" /tmp/bt.log && [ -e /run/techo5/bt-settled ]'
t bluetooth_bind 'grep -q " /var/lib/bluetooth " /proc/mounts'
t ssh 'touch /root/.ssh/probe /etc/dropbear/probe && rm /root/.ssh/probe /etc/dropbear/probe'
t reopen 'mount -o remount,bind,rw / && touch /etc/probe && rm /etc/probe && mount -o remount,bind,ro /'
'''


@unittest.skipUnless(namespaces() and static_busybox(), 'needs Linux user namespaces (not root) and a static busybox')
class RootReadOnly(unittest.TestCase):
    def setUp(self):
        t = tempfile.TemporaryDirectory(prefix='t5-root-ro-', dir=os.environ.get('T5_STORE_DIR'))
        self.addCleanup(t.cleanup)
        self.d = t.name
        self.sim = os.path.join(self.d, 'sim')
        self.store = os.path.join(self.sim, 'store')
        self.data = os.path.join(self.sim, 'data')
        self.ramfs = os.path.join(self.d, 'ramfs')
        for p in (self.ramfs, self.data, os.path.join(self.data, 'techo5-linux'), os.path.join(self.store, 'techo5', 'slots')):
            os.makedirs(p)
        shutil.copy(static_busybox(), os.path.join(self.sim, 'busybox'))
        self.put('shim', SHIM, 0o755)
        self.put('run', RUN)
        self.put('machine', MACHINE)
        for name, path in (('init', os.path.join(LINUX, 'init')),
                           ('slotctl', os.path.join(ROOTFS, 'usr', 'local', 'sbin', 'slotctl'))):
            with open(path, 'rb') as f:
                self.put(name, f.read().replace(b'\r\n', b'\n'), 0o755)
        os.mkfifo(os.path.join(self.sim, 'kmsg'))
        self.put('misc', bytes(1 << 20))
        # The store as a unit has it: slot a good and active, its adopted files beside the slots.
        for f in ('firmware/WIFI_RAM_CODE_8163', 'firmware/WMT_SOC.cfg', 'audio-algorithms/MBCL.cfg',
                  'audio_device.xml', 'VolumeCurves.xml', '.techo5-store'):
            self.put('store/techo5/' + f, 'x')
        self.put('store/techo5/active', 'a\n')
        self.put('store/techo5/slots/a.state', 'good\n')
        self.put('data/rootfs.tar.gz', self.image(healthy=True))
        self.put('data/broken.tar.gz', self.image(healthy=False))
        self.unpack(os.path.join(self.data, 'rootfs.tar.gz'), os.path.join(self.store, 'techo5', 'slots', 'a'))

    def put(self, name, data, mode=0o644):
        path = os.path.join(self.sim, name)
        os.makedirs(os.path.dirname(path), exist_ok=True)
        with open(path, 'wb') as f:
            f.write(data.encode() if isinstance(data, str) else data)
        os.chmod(path, mode)

    def get(self, name):
        try:
            with open(os.path.join(self.sim, name), 'rb') as f:
                return f.read().decode('utf-8', 'replace')
        except FileNotFoundError:
            return ''

    def state(self, slot):
        return self.get('store/techo5/slots/%s.state' % slot).strip()

    def tries(self):
        with open(os.path.join(self.sim, 'misc'), 'rb') as f:
            f.seek(14 * 512)
            return f.read(512).split(b'\0')[0].decode().strip()

    def image(self, healthy):
        """A rootfs tarball as tools/linux/mkrootfs.py builds it, from the real overlay."""
        with tempfile.TemporaryDirectory(dir=self.d) as d:
            base, out = os.path.join(d, 'base.tar.gz'), os.path.join(d, 'rootfs.tar.gz')
            with tarfile.open(base, 'w:gz') as tf:
                for name in ('bin', 'etc', 'usr', 'usr/sbin', 'var', 'var/log', 'var/tmp', 'sim', 'root', 'lib', 'sys'):
                    ti = tarfile.TarInfo(name)
                    ti.type, ti.mode = tarfile.DIRTYPE, 0o755
                    tf.addfile(ti)
                for name, target in (('bin/sh', 'busybox-real'), ('var/run', '../run')):
                    ti = tarfile.TarInfo(name)
                    ti.type, ti.linkname = tarfile.SYMTYPE, target
                    tf.addfile(ti)
            args = [sys.executable, '-B', os.path.join(LINUX, 'mkrootfs.py'), '--rootfs', base, '--overlay', ROOTFS,
                    '-o', out, '--add', os.path.join(self.sim, 'shim') + '=/bin/busybox.static',
                    '--add', os.path.join(self.sim, 'busybox') + '=/bin/busybox-real']
            files = dict(STUBS)
            if healthy:
                files['etc/sim-healthy'] = 'yes\n'
            for i, (dest, text) in enumerate(sorted(files.items())):
                src = os.path.join(d, 'f%d' % i)
                with open(src, 'w', newline='\n') as f:
                    f.write(text)
                args += ['--add' if text.startswith('#!') else '--data', '%s=/%s' % (src, dest)]
            subprocess.run(args, check=True, capture_output=True)
            with open(out, 'rb') as f:
                return f.read()

    def unpack(self, tarball, to):
        with tarfile.open(tarball) as tf:
            tf.extractall(to, **({'filter': 'fully_trusted'} if hasattr(tarfile, 'fully_trusted_filter') else {}))

    def start(self, probe='', runtime=False, until=END_OF_THE_HEALTH_CHECK):
        """One start of the unit, as after a restart: what it kept is in the store, userdata and MISC. It ends
        once the log has a line that matches until."""
        self.put('probe', PROBE + (RUNTIME if runtime else '') + probe)
        self.put('until', until)
        for name in ('log', 'probed', 'reboots', 'scans'):
            self.put(name, '')
        fifo = os.open(os.path.join(self.sim, 'kmsg'), os.O_RDWR)

        def listen():
            with open(os.path.join(self.sim, 'log'), 'ab', buffering=0) as log:
                while True:
                    data = os.read(fifo, 65536)
                    log.write(data.replace(b'\0end\0', b''))
                    if data.endswith(b'\0end\0'):
                        return
        t = threading.Thread(target=listen, daemon=True)
        t.start()
        try:
            r = subprocess.run(['unshare', '-Urmpfnu', '--kill-child', 'sh', os.path.join(self.sim, 'machine'),
                                self.ramfs, self.sim], capture_output=True, timeout=TIMEOUT)
        except subprocess.TimeoutExpired:
            self.fail('the start never ended:\n%s\n%s' % (self.get('log')[-4000:], self.get('probed')))
        finally:
            os.write(fifo, b'\0end\0')
            t.join(10)
            os.close(fifo)
        self.log = self.get('log')
        got = dict(line.split('=', 1) for line in self.get('probed').splitlines() if '=' in line)
        self.assertIn('slot', got, 'the start did not come up:\n%s\n%s\n%s' % (
            self.log[-4000:], self.get('probed'), r.stderr.decode('utf-8', 'replace')[-2000:]))
        return got

    def assert_read_only(self, got):
        self.assertIn('ro', got['root'].split(','), self.log)
        self.assertIn('ro', got['alias'].split(','), self.log)
        self.assertIn('rw', got['store'].split(','))
        for name in ('etc', 'usr', 'root_dir', 'through_store'):
            self.assertIn('Read-only file system', got[name], name)
        for name in ('ready', 'store_write', 'data_write'):
            self.assertEqual(got[name], 'ok', name)

    def assert_writable(self, got):
        self.assertIn('rw', got['root'].split(','), self.log)
        for name in ('ready', 'etc', 'usr', 'store_write'):
            self.assertEqual(got[name], 'ok', name)

    def test_the_root_is_read_only_after_a_start_and_what_runs_can_still_write(self):
        got = self.start(runtime=True)
        self.assertEqual(got['slot'], 'a')
        self.assertIn('board radar', self.log)
        self.assert_read_only(got)
        for name in ('dhcp', 'bluetooth', 'bluetooth_bind', 'ssh', 'reopen'):
            self.assertEqual(got[name], 'ok', name)
        self.assertEqual(got['resolv'], '/run/resolv.conf 644')
        self.assertEqual(self.tries(), 'TECHO5-TRIES 0 healthy')
        self.assertNotIn('Read-only file system', self.log)
        # A second start of the same slot, which has all of it already.
        self.assert_read_only(self.start())
        self.assertNotIn('Read-only file system', self.log)

    def test_a_slot_from_before_the_link_gets_it_at_its_start(self):
        path = os.path.join(self.store, 'techo5', 'slots', 'a', 'etc', 'resolv.conf')
        os.remove(path)
        with open(path, 'w') as f:
            f.write('nameserver 192.0.2.1\n')
        got = self.start(runtime=True)
        self.assert_read_only(got)
        self.assertEqual(got['dhcp'], 'ok')
        self.assertEqual(os.readlink(path), '/run/resolv.conf')

    def test_update_into_the_other_slot_commit_and_start_count(self):
        got = self.start('t install "slotctl install /data/rootfs.tar.gz"\n')
        self.assertEqual(got['install'], 'ok')
        self.assertEqual(self.state('b'), 'trial 2')
        self.put('misc', bytes(14 * 512) + b'TECHO5-TRIES 3\n' + bytes(1 << 19))
        got = self.start()
        self.assertEqual(got['slot'], 'b')
        self.assert_read_only(got)
        self.assertEqual(self.state('b'), 'good', self.log)
        self.assertEqual(self.tries(), 'TECHO5-TRIES 0 healthy')
        # And back again into slot a, from a read-only b.
        got = self.start('t install "slotctl install /data/rootfs.tar.gz"\n')
        self.assertEqual(got['install'], 'ok')
        self.assertEqual(self.start()['slot'], 'a')
        self.assertEqual(self.state('a'), 'good')

    def test_an_in_place_update_can_still_be_staged_from_the_running_slot(self):
        # The read-only mount on the running slot must not pass for a volume of its own. Staging is all that
        # happens here: this initramfs does not apply it.
        got = self.start('t stage "mkdir -p /store/techo5/incoming && cp /data/rootfs.tar.gz /store/techo5/incoming/ && '
                         'slotctl inplace /store/techo5/incoming/rootfs.tar.gz"\n')
        self.assert_read_only(got)
        self.assertEqual(got['stage'], 'ok')

    def test_a_release_that_never_becomes_healthy_falls_back(self):
        self.start('t install "slotctl install /data/broken.tar.gz"\n')
        for left in (1, 0):
            got = self.start()
            self.assertEqual(got['slot'], 'b')
            self.assert_read_only(got)
            self.assertEqual(self.state('b'), 'trial %d' % left)
            self.assertIn('rebooting to spend a try', self.log)
            self.assertEqual(self.get('reboots'), 'reboot\n')
        self.assertEqual(self.tries(), 'TECHO5-TRIES 2')
        got = self.start()
        self.assertEqual(got['slot'], 'a')
        self.assertEqual(self.state('b'), 'bad')
        self.assertEqual(self.tries(), 'TECHO5-TRIES 0 healthy')

    def installed_with_a_saved_network(self):
        """A network saved on the unit, and a new release in slot b, not started yet."""
        self.put('data/techo5-linux/wpa_supplicant.conf', 'ctrl_interface=/run/wpa\nnetwork={\n\tssid="home net"\n}\n')
        self.assertEqual(self.start('t install "slotctl install /data/rootfs.tar.gz"\n')['install'], 'ok')
        self.assertEqual(self.state('b'), 'trial 2')

    def test_a_slot_on_trial_that_gets_onto_the_network_is_committed(self):
        self.installed_with_a_saved_network()
        self.put('wifi-up', '')
        self.assertEqual(self.start()['slot'], 'b')
        self.assertEqual(self.state('b'), 'good', self.log)
        self.assertEqual(self.get('reboots'), '')

    def test_a_slot_on_trial_that_gets_no_network_falls_back_and_stays_there(self):
        self.installed_with_a_saved_network()
        self.put('air', HOME_NET + NEIGHBOUR)
        for left in (1, 0):
            self.assertEqual(self.start()['slot'], 'b')
            self.assertEqual(self.state('b'), 'trial %d' % left, self.log)
            self.assertIn('slot b on trial got no network', self.log)
            self.assertEqual(self.get('reboots'), 'reboot\n')
        # The slot before has no network either now; it is good, and does not restart for that.
        for _ in range(2):
            self.assertEqual(self.start()['slot'], 'a')
            self.assertEqual(self.state('b'), 'bad')
            self.assertEqual(self.get('reboots'), '')
            self.assertEqual(self.tries(), 'TECHO5-TRIES 0 healthy')

    def test_with_the_router_off_the_slot_stays_on_trial_without_a_restart(self):
        self.installed_with_a_saved_network()
        self.put('air', NEIGHBOUR)
        self.assertEqual(self.start()['slot'], 'b')
        self.assertIn('slot b stays on trial', self.log)
        self.assertEqual(self.state('b'), 'trial 1')
        self.assertEqual(self.get('reboots'), '')
        self.assertEqual(self.tries(), 'TECHO5-TRIES 0 healthy')

    def test_the_slot_is_committed_once_the_router_is_back(self):
        self.installed_with_a_saved_network()
        self.put('air', NEIGHBOUR)
        self.put('then', FROM_THE_THIRD_SCAN + ': > /sim/wifi-up\n')
        self.start(until='slot b committed|to spend a try')
        self.assertEqual(self.state('b'), 'good', self.log)
        self.assertEqual(self.get('reboots'), '')

    def test_a_router_back_that_the_slot_cannot_join_costs_a_try(self):
        self.installed_with_a_saved_network()
        self.put('air', NEIGHBOUR)
        self.put('home', NEIGHBOUR + HOME_NET)
        self.put('then', FROM_THE_THIRD_SCAN + '/bin/busybox-real cp /sim/home /sim/air\n')
        self.start(until='slot b committed|to spend a try')
        self.assertIn('slot b on trial does not get onto the network', self.log)
        self.assertEqual(self.state('b'), 'trial 1')
        self.assertEqual(self.get('reboots'), 'reboot\n')

    def test_a_radio_that_hears_nothing_counts_against_the_slot(self):
        self.installed_with_a_saved_network()
        self.start()
        self.assertIn('slot b on trial got no network', self.log)
        self.assertEqual(self.get('reboots'), 'reboot\n')

    def test_without_a_saved_network_the_slot_is_committed(self):
        self.start('t install "slotctl install /data/rootfs.tar.gz"\n')
        self.assertEqual(self.start()['slot'], 'b')
        self.assertEqual(self.state('b'), 'good', self.log)
        self.assertEqual(self.get('reboots'), '')

    def test_rollback_by_hand(self):
        self.start('t install "slotctl install /data/rootfs.tar.gz"\n')
        got = self.start()
        self.assertEqual(got['slot'], 'b')
        got = self.start('t rollback "slotctl rollback"\n')
        self.assertEqual(got['rollback'], 'ok')
        self.assertEqual(self.state('b'), 'bad')
        self.assertEqual(self.start()['slot'], 'a')

    def test_a_refused_read_only_mount_does_not_cost_the_start(self):
        self.put('fail-ro', '')
        got = self.start('t install "slotctl install /data/rootfs.tar.gz"\n')
        self.assert_writable(got)
        self.assertIn('could not be made read-only', self.log)
        self.assertEqual(got['install'], 'ok')
        self.assertEqual(self.tries(), 'TECHO5-TRIES 0 healthy')
        self.assertEqual(self.start()['slot'], 'b')
        self.assertEqual(self.state('b'), 'good')

    def test_without_userdata_the_root_stays_writable(self):
        self.put('no-data', '')
        # /data is then the slot's own folder.
        got = self.start()
        self.assertIn('rw', got['root'].split(','), self.log)
        self.assertEqual(got['ready'], 'ok')
        self.assertIn('userdata is not mounted', self.log)


if __name__ == '__main__':
    unittest.main()
