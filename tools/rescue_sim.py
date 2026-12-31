"""A model of how an Echo 2nd gen starts, for the tests of the rescue system in boot_b (docs/rescue.md).

The loader (kaeru) and the kernels are modelled; what they start is the real thing: tools/linux/init,
tools/linux/init-rescue and rootfs/etc/techo5/boot.sh with the real slotctl and techo5-rescue-now, run by a
real busybox in a folder made to look like the unit. Partitions are files, and the two filesystems (store,
userdata) are folders that a mount moves into place. /bin/busybox.static is a script in between: it hands
nearly everything to the busybox, plays what needs hardware (mount, reboot, sleep, the network), counts every
write to the flash, and can cut the power before, after or in the middle of any one of them.

An Echo that still runs TECHO5 Dot (a p12 whose kernel is 'OK techo5-dot...', a slot whose release begins with
techo5-dot) runs that project's own scripts instead, as they are in tools/testdata/techo5-dot.

Everything runs in namespaces of its own (unshare), so nothing it does can reach the computer, its reboot
included. Needs Linux, unprivileged user namespaces and a static busybox (the package busybox-static, or a path in
TECHO5_BUSYBOX). available() says what is missing.
"""
import hashlib
import os
import re
import shutil
import struct
import subprocess
import tempfile
import threading

HERE = os.path.dirname(os.path.abspath(__file__))
LINUX = os.path.join(HERE, 'linux')
MARK = b'TECHO5-RESCUE-1'
SERIAL = 'G0SIM00000000001'  # made up
TIMEOUT = 60  # seconds for one run of one script, which takes about one
LINUX_KERNELS = {'3.18': '3.18.19-bt', '6.1': '6.1.196-techo5-radar+'}  # and what each says in osrelease

# What the script in place of /bin/busybox.static plays instead of handing it on, by any name it is called.
PLAYED = ('mount umount reboot switch_root sleep sync mdev mknod pidof timeout ifconfig ip route killall hwclock ntpd '
          'hostname dmesg chown udhcpc dd mv cp rm ln mkdir touch').split()

SHIM = r'''#!/bin/busybox-real sh
a=${0##*/}
[ "$a" != busybox.static ] || { a=$1; shift; }
# The power goes, or the kernel does: everything stops where it is, and pid 1 ends the machine. Two commands can come
# to this at once: the first one says how it ended, and whole.
stop() {
	echo "$*" > /sim/outcome.$$
	/bin/busybox-real ln /sim/outcome.$$ /sim/outcome 2>/dev/null
	kill -KILL -1 2>/dev/null # all but this one and pid 1
	kill -USR1 1
	while :; do /bin/busybox-real sleep 1; done
}
# Every command from here on hangs, and the kernel lives on and feeds its watchdog: only what needs no command still
# runs, and whether that restarts the unit (init's start_guard, through sysrq) is the question. It has the clock to
# itself now. Once that no longer moves, nothing is left that would ever end this.
stall() {
	: > /sim/stalled
	last= same=0
	while [ $same -lt 100 ]; do
		x=; read x < /proc/sysrq-trigger
		[ "$x" != b ] || stop guard
		x=; read x < /sim/clock
		[ "$x" = "$last" ] && same=$((same + 1)) || same=0
		last=$x
		[ ${x:-0} -lt 9000 ] || stop held # the guard goes on waiting
		/bin/busybox-real usleep 20000
	done
	stop stuck
}
case "$a" in
timeout | ntpd | hwclock | date) ;; # the clock is set beside everything else, so those would make the count jump
*)
	[ ! -e /sim/stalled ] || while :; do /bin/busybox-real sleep 1; done
	# read takes it a character at a time, and another command of the same pipe can write it in between: then it is
	# empty, or 3 and not 35. So it counts only once it is a whole line and the same twice.
	while ! read c < /sim/calls || ! read again < /sim/calls || [ "$c" != "$again" ]; do :; done
	c=$((c + 1)); echo $c > /sim/calls
	die=; read die < /sim/die
	[ "$c" != "$die" ] || stop panic
	die=; read die < /sim/stall
	[ "$c" != "$die" ] || stall
	;;
esac

w=
case "$a" in
tar) case "$*" in *-xf*" /store/"*) w=1 ;; esac ;; # played only with Machine(tar=True): unpacking into the store
dd) case " $*" in *" of=/dev/mmcblk"* | *" of=/store/"* | *" of=/data/"*) w=1 ;; esac ;;
mv | cp | rm | ln | mkdir | touch) case "$*" in */store/* | */data/*) w=1 ;; esac ;;
esac
if [ -n "$w" ]; then
	n=0; read n < /sim/writes; n=$((n + 1)); echo $n > /sim/writes
	at= how=; read at how < /sim/cut
	[ "$n" = "$at" ] || how=
	[ "$how" != before ] || stop cut
	if [ "$how" = torn ]; then
		case "$*" in
		*if=/store/*of=/dev/mmcblk0p1[12]*)
			f=${*#*if=}; f=${f%% *}; t=${*#*of=}; t=${t%% *}
			/bin/busybox-real dd if=$f of=$t bs=1 count=$(($(/bin/busybox-real stat -c %s $f) / 2)) conv=notrunc 2>/dev/null
			;;
		*-xf*)
			# Half a tree: unpacked, but for the daemon and what starts it.
			/bin/busybox-real "$a" "$@"
			for to in "$@"; do :; done
			/bin/busybox-real rm -rf $to/usr/local/bin $to/etc/inittab
			;;
		*)
			# cp: half a copy.
			for to in "$@"; do f=$t t=$to; done
			/bin/busybox-real head -c $(($(/bin/busybox-real stat -c %s $f) / 2)) $f > $t
			;;
		esac
		stop cut
	fi
	if [ "$a" = dd ]; then
		# A partition does not get shorter when less than all of it is written.
		case "$*" in *of=/dev/mmcblk*) set -- "$@" conv=notrunc ;; esac
	fi
	/bin/busybox-real "$a" "$@"
	rc=$?
	t=
	case "$*" in *of=/dev/mmcblk0p8*)
		s=0; for o in "$@"; do case "$o" in seek=*) s=${o#seek=} ;; esac; done
		t=" [$(/bin/busybox-real dd if=/dev/mmcblk0p8 bs=512 skip=$s count=1 2>/dev/null | /bin/busybox-real tr -d '\000' | /bin/busybox-real head -n 1)]" ;;
	esac
	echo "$a $*$t" >> /sim/log
	if [ "$t" = " [TECHO5-TRIES 0 healthy]" ] && [ -e /sim/stall-healthy ]; then
		read n < /sim/stall-healthy; echo $((c + n)) > /sim/stall
	fi
	[ "$how" != after ] || stop cut
	exit $rc
fi

case "$a" in
sh) exec /bin/sh "$@" ;;
serving)
	# The rescue page is up. The unit's own network is what it opens by writing to the driver's node.
	m=; [ ! -e /sim/flash/modewifi ] || read m < /sim/flash/modewifi
	if [ -e /system/vendor ]; then # the chip was brought up
		case "$m" in
		"own network") [ ! -e /dev/wmtWifi ] || stop panic ;;
		network) stop panic ;;
		esac
	fi
	# It goes on running, for longer than anything waits for that (sleep 600), unless the plug is pulled before.
	if [ "$m" != hasty ]; then
		: > /sim/served
		i=0
		while [ $i -lt 500 ] && /bin/busybox-real dd if=/dev/mmcblk0p8 bs=512 skip=383 count=1 2>/dev/null |
			/bin/busybox-real tr -d '\000' | /bin/busybox-real grep -q 'wifi [1-9]'; do
			/bin/busybox-real usleep 20000
			i=$((i + 1))
		done
		# The power goes after that very write: whoever made it says so.
		n= at=; read n < /sim/writes; read at how < /sim/cut
		[ "$n" != "$at" ] || while :; do /bin/busybox-real sleep 1; done
	fi
	stop serve
	;;
panicking) stop panic ;;
sync) echo sync >> /sim/log ;;
sleep)
	if [ "$1" = 600 ] && [ -e /sim/program ]; then
		# init-rescue's wait beside everything else: it does not move the clock, but waits for it, or for serving.
		t=; while [ -z "$t" ]; do read t < /sim/clock; done
		end=$((t + 600))
		while [ ! -e /sim/served ] && [ ${t:-0} -lt $end ]; do
			/bin/busybox-real usleep 20000
			t=; read t < /sim/clock
		done
		exit 0
	fi
	t=0; read t < /sim/clock; t=$((t + ${1%%.*})); echo $t > /sim/clock; echo "$t.00 1.00" > /proc/uptime
	h=; [ ! -e /sim/hold ] || read h < /sim/hold
	[ -z "$h" ] || [ $t -lt $h ] || /bin/busybox-real rm -f /run/techo5/hold
	[ $t -lt 3000 ] || stop idle # nothing here sleeps for so long but a loop that stays
	;;
reboot) stop reboot ;;
switch_root) stop "switch $(/bin/busybox-real readlink $1)" ;;
mount)
	for dir in "$@"; do :; done
	case "$*" in
	*--bind*) for o in "$@"; do [ "$o" = "$dir" ] || src=$o; done
		/bin/busybox-real rmdir $dir && /bin/busybox-real ln -s $src $dir ;;
	*remount*) ;;
	*/dev/mmcblk0p*)
		p=${*##*/dev/mmcblk0p}; p=${p%% *}
		m=ok; [ ! -e /sim/flash/mode$p ] || read m < /sim/flash/mode$p
		case "$m" in
		broken | dirty) exit 1 ;;
		panic) stop panic ;;
		"fails 0") ;;
		fails*) echo "fails $((${m#fails } - 1))" > /sim/flash/mode$p; exit 1 ;;
		esac
		[ $p != 15 ] || [ ! -e /sim/nostore ] || exit 1
		# One that is mounted already is busy, as the kernel has it.
		[ -d /sim/flash/fs$p ] || exit 1
		/bin/busybox-real mv -T /sim/flash/fs$p $dir || exit 1
		[ "$m" != readonly ] || { /bin/busybox-real mount -o bind $dir $dir && /bin/busybox-real mount -o remount,bind,ro,nosuid,nodev none $dir; } || stop "no read-only mount"
		echo "/dev/mmcblk0p$p $dir ext4 rw,noatime,commit=60 0 0" >> /proc/mounts
		;;
	esac
	;;
umount)
	for dir in "$@"; do :; done
	p=$(/bin/busybox-real sed -n "s,^/dev/mmcblk0p\([0-9]*\) $dir .*,\1,p" /proc/mounts)
	[ -n "$p" ] || exit 1
	/bin/busybox-real mv -T $dir /sim/flash/fs$p && /bin/busybox-real mkdir $dir && /bin/busybox-real sed -i "\,^/dev/mmcblk0p$p ,d" /proc/mounts
	;;
pidof)
	# The daemon: up from the n-th time it is looked for on (LATE), and not while it is held.
	[ "$1" = echod ] && [ -e /sim/healthy ] && [ ! -e /run/techo5/hold ] || exit 1
	n=; read n < /sim/healthy; n=${n:-0}; echo $((n - 1)) > /sim/healthy
	[ $n -gt 1 ] || echo 321
	;;
timeout) [ "$1" != -s ] || shift 2; shift; exec "$@" ;;
ifconfig) echo "wlan0 inet addr:192.0.2.7" ;;
mdev | mknod | ip | route | killall | hwclock | ntpd | hostname | dmesg | chown | udhcpc | --install) ;;
*) exec /bin/busybox-real "$a" "$@" ;;
esac
'''

# /bin/sh. Some busybox builds run their own applets for a bare mv or reboot without looking at PATH, a function
# they do not: so whichever build it is, every command played goes through the script above.
# read -t, which waits without a command, waits here until the start has stalled (stall above), and then for no longer
# than the model's clock takes to be set. In a start that got through without stalling nobody waits for it.
READ = r'''read() {
	[ "$1" = -t ] || { command read "$@"; return; }
	_c= _n=0
	while [ ! -e /sim/stalled ]; do
		/bin/busybox-real usleep 50000
		command read _l < /sim/calls
		[ "$_l" = "$_c" ] && _n=$((_n + 1)) || _n=0
		_c=$_l
		[ $_n -lt 200 ] || exit
	done
	if command read -t 0; then command read "$3"; return; fi
	command read _t < /sim/clock
	_t=$((_t + $2)); echo $_t > /sim/clock; echo "$_t.00 1.00" > /proc/uptime
	return 1
}
'''

SHELL = r'''#!/bin/busybox-real sh
case "$1" in -* | "") exec /bin/busybox-real sh "$@" ;; esac
. /sim/functions
[ "$1" != /script ] || [ ! -e /sim/guard ] || . /sim/guard
_script=$1
shift
. "$_script"
'''

RUN = r'''trap 'exit 0' USR1
/bin/sh "$1" < /dev/null &
wait $!
while kill -0 -1 2>/dev/null; do /bin/busybox-real usleep 20000; done
[ -e /sim/outcome ] || echo ended > /sim/outcome
'''

# techo5-rescue decide as docs/rescue.md has it, with the same writes and exit codes, until the real one is
# given (TECHO5_RESCUE_PROGRAM: a build of it for this computer; its writes are then not cut, only the scripts').
PROGRAM = r'''#!/bin/sh
case "$1" in
decide)
	case "$(cat /sim/program)" in
	dies) kill -SEGV $$ ;;
	lies) exit 0 ;; # says "back to p12" and has written nothing
	esac
	misc=$3 store=$5 p12=$7
	put() { printf '%s\n' "$1" | dd of=$misc bs=512 seek=15 count=1 conv=notrunc,sync 2>/dev/null; sync; }
	android() { [ "$(head -c 8 $1 2>/dev/null | tr -d '\000')" = 'ANDROID!' ]; }
	n=$(dd if=$misc bs=512 skip=15 count=1 2>/dev/null | tr -d '\000' | sed -n 's/^TECHO5-RETURN \([0-9]*\).*/\1/p')
	n=${n:-0}
	[ $n -ne 99 ] || exit 10
	if [ $n -eq 98 ]; then
		if [ -e $store/boot-trial ] && android $store/linux-prev.img; then
			n=2
			put "TECHO5-RETURN 2"
		else
			# The next time it is turned on is a normal start again.
			printf 'TECHO5-TRIES 0 no system in p12\n' | dd of=$misc bs=512 seek=14 count=1 conv=notrunc,sync 2>/dev/null
			put "TECHO5-RETURN 0"
			exit 10
		fi
	fi
	if [ -e $store/boot-trial ] && [ $n -ge 2 ] && android $store/linux-prev.img; then
		dd if=$store/linux-prev.img of=$p12 bs=1048576 2>/dev/null
		sync
		len=$(stat -c %s $store/linux-prev.img)
		[ "$(head -c $len $p12 | sha256sum)" = "$(sha256sum < $store/linux-prev.img)" ] || exit 20
		cp $store/boot-trial $store/boot-trial.failed.new && mv -f $store/boot-trial.failed.new $store/boot-trial.failed
		sync
		rm -f $store/boot-trial
		sync
		if [ ! -e $store/boot-trial ]; then
			printf 'TECHO5-TRIES 0 previous boot image back\n' | dd of=$misc bs=512 seek=14 count=1 conv=notrunc,sync 2>/dev/null
			put "TECHO5-RETURN 0 previous boot image back"
		else
			put "TECHO5-RETURN $((n + 1))"
		fi
	else
		[ $n -lt 4 ] && android $p12 || exit 10
		put "TECHO5-RETURN $((n + 1))"
	fi
	printf boot-recovery | dd of=$misc bs=32 count=1 conv=notrunc,sync 2>/dev/null
	sync
	exit 0
	;;
serve)
	case "$(cat /sim/program)" in dies | "serve dies") kill -SEGV $$ ;; esac
	/bin/busybox.static serving
	;;
esac
'''


def busybox():
    """A busybox that runs with nothing else beside it, or None."""
    path = os.environ.get('TECHO5_BUSYBOX') or shutil.which('busybox')
    if not path:
        return None
    with open(path, 'rb') as f:
        head = f.read(4096)
    # A program that needs a dynamic loader names it near its start (PT_INTERP).
    return None if head[:4] != b'\x7fELF' or b'/ld-' in head else os.path.realpath(path)


def available():
    """None, or why the model cannot run here."""
    if os.name != 'posix' or not os.path.isdir('/proc/self/ns'):
        return 'needs Linux'
    if not busybox():
        return 'needs a static busybox (busybox-static, or its path in TECHO5_BUSYBOX)'
    if not shutil.which('unshare') or subprocess.run(['unshare', '-Urpmf', 'true'], capture_output=True).returncode != 0:
        return 'needs unprivileged user namespaces (unshare -Urpmf)'
    return None


def image(kernel, name=b''):
    """An Android boot image, as far as anything here reads it: the header, and what its kernel does:
    OK; NOWIFI (runs, but the daemon never stays up); HANG; PANIC; DIE <n> (dies at the n-th command its userspace
    runs); STALL <n> (from the n-th command on none returns, and the kernel lives on); STALL healthy+<n> (the same, from
    the n-th one after the start has reported itself healthy); NOSTORE (cannot mount the store); LATE <n> (the daemon is up from the n-th time on that the start looks for it); FIREOS; TWRP. The same is
    at its end once more: one that is only half another image does not start (power_on). The header has the SHA-1 of
    what follows, as mkimage.py puts it there."""
    head = bytearray(2048)
    head[:44] = b'ANDROID!' + struct.pack('<9I', len(kernel), 0x40008000, 2048, 0x46000000, 0, 0x40f00000, 0x48000000, 2048, 0)
    head[48:64] = name.ljust(16, b'\0')
    body = kernel.ljust(2048, b'\0') * 2
    parts = (kernel, body[2048:], b'', b'')
    head[576:596] = hashlib.sha1(b''.join(p + struct.pack('<I', len(p)) for p in parts)).digest()
    return bytes(head) + body


def write(path, data, mode=0o644):
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, 'wb') as f:
        f.write(data if isinstance(data, bytes) else data.encode())
    os.chmod(path, mode)


def read(path, default=''):
    try:
        with open(path, 'rb') as f:
            return f.read().decode('utf-8', 'replace')
    except FileNotFoundError:
        return default


def open_p12(flash):
    with open(os.path.join(flash.path, 'p12'), 'rb') as f:
        return f.read(4096)


class Flash:
    """What a unit keeps while it is off: misc, the loader's partition and both boot images as files, the store and
    userdata as folders (fs15, fs16), and what is wrong with it (mode15, mode16: broken, panic; readonly; fails <n>, the
    next n times it is mounted; dirty, until e2fsck has been over it). modewifi is what the Wi-Fi does to the rescue
    system: panic, as the chip is started; own network, a panic as the unit's own network opens; network, one on any
    network; hasty, nothing, but the plug is pulled within ten minutes."""

    def __init__(self, path):
        self.path = path

    @classmethod
    def new(cls, path, p11=None, p12=None, slots=(('a', 'good', True),), active='a', message=b'', returns=None,
            tries=None, fixed=True, rescue_now=True, expdb=b'kaeru\x002.0.0-g7f498d0\x00', store=(), modes=()):
        j = os.path.join
        misc = bytearray(1025 * 512)
        misc[0x360:0x368] = bytes.fromhex('00414242018e8f00')  # the A/B records, which nothing here may touch
        misc[:len(message)] = message
        for block, text in ((14, tries), (15, returns)):
            if text is not None:
                misc[block * 512:block * 512 + len(text) + 1] = text.encode() + b'\n'
        write(j(path, 'p8'), bytes(misc))
        write(j(path, 'p7'), b'\0LK\0' + expdb)
        write(j(path, 'p11'), image(b'RESCUE', MARK) if p11 is None else p11)
        write(j(path, 'p12'), image(b'OK') if p12 is None else p12)
        s = j(path, 'fs15', 'techo5')
        os.makedirs(j(s, 'slots'))
        write(j(s, '.techo5-store'), '')
        write(j(s, 'active'), active + '\n')
        for name, state, healthy in slots:
            write(j(s, 'slots', name + '.state'), state + '\n')
            write(j(s, 'slots', name, 'sbin', 'init'), '#!/bin/sh\n', 0o755)
            write(j(s, 'slots', name, 'etc', 'techo5-release'), 'reverbox %s\n' % name)
            if healthy:
                write(j(s, 'slots', name, 'HEALTHY'), '')
            if rescue_now:
                write(j(s, 'slots', name, 'usr', 'local', 'sbin', 'techo5-rescue-now'), '', 0o755)
        # What a unit has adopted from Fire OS, so that boot.sh does not go looking for it.
        write(j(s, 'firmware', 'WIFI_RAM_CODE_8163'), 'x')
        write(j(s, 'audio-algorithms', 'MBCL.cfg'), 'x')
        write(j(s, 'audio_device.xml'), 'x')
        write(j(s, 'VolumeCurves.xml'), 'x')
        if fixed:
            write(j(s, 'rescue-fixed'), 'x')
        for name, data in dict(store).items():
            write(j(s, name), data)
        os.makedirs(j(path, 'fs16', 'misc', 'echolocal'))
        write(j(path, 'fs16', 'techo5-linux', 'wpa_supplicant.conf'), 'network={\n}\n')
        for part, mode in dict(modes).items():
            write(j(path, 'mode%s' % part), mode + '\n')
        return cls(path)

    def copy(self, path):
        shutil.copytree(self.path, path, symlinks=True)
        return Flash(path)

    def block(self, n):
        with open(os.path.join(self.path, 'p8'), 'rb') as f:
            f.seek(n * 512)
            return f.read(512).rstrip(b'\0').decode('latin-1').strip()

    def put_block(self, n, text):
        with open(os.path.join(self.path, 'p8'), 'r+b') as f:
            f.seek(n * 512)
            f.write((text.encode() + b'\n').ljust(512, b'\0'))

    def message(self):
        with open(os.path.join(self.path, 'p8'), 'rb') as f:
            return f.read(32).rstrip(b'\0').decode('latin-1')

    def take_message(self):
        """What the loader does with the message: reads it and clears it."""
        msg = self.message()
        with open(os.path.join(self.path, 'p8'), 'r+b') as f:
            f.write(bytes(32))
        return msg

    def store(self, *names):
        return read(os.path.join(self.path, 'fs15', 'techo5', *names), None)

    def digest(self):
        """The parts of it that decide how the unit starts: everything but breadcrumbs, logs and userdata."""
        h = hashlib.sha256()
        for n in (0, 14, 15, 383):
            h.update(repr(self.block(n)).encode())
        for name in ('p7', 'p11', 'p12', 'mode15', 'mode16', 'modewifi'):
            h.update(read(os.path.join(self.path, name)).encode())
        top = os.path.join(self.path, 'fs15')
        for d, dirs, files in os.walk(top):
            dirs.sort()
            for f in sorted(files):
                p = os.path.join(d, f)
                h.update(('%s\0%s\0' % (os.path.relpath(p, top), read(p))).encode())
        return h.hexdigest()


class Boot:
    """One run of one of the scripts: how it ended, the writes it made, what it said, and how many seconds all of its
    sleeps took together."""

    def __init__(self, outcome, writes, calls, log, said, clock):
        self.outcome, self.writes, self.calls, self.log, self.said, self.clock = outcome, writes, calls, log, said, clock


class Machine:
    """Runs a Flash. tmp is a folder for its scratch files; scripts replaces files of tools/linux by name (init,
    init-rescue, rootfs/etc/techo5/boot.sh) with other text, for the tests' counter-checks. program is how
    techo5-rescue behaves: ok, missing, dies (both of its commands crash), serve dies, or lies (decide says it has
    written the message and has not). falls_back: a boot_b that does not start (its kernel is HANG) has the loader start
    slot A, Fire OS, and not just stop there. hold: somebody holds the daemon off for maintenance until then, in
    seconds (/run/techo5/hold). linux is the kernel the unit's starts see: 6.1, which has Amazon's values in the
    device tree, or 3.18, Amazon's, which has them in /proc/idme and which a unit may still be on (default:
    TECHO5_SIM_LINUX, or 6.1). For the rescue system, 6.1 also gets wlan0 only once the Wi-Fi firmware is where that
    kernel looks for it (/lib/firmware). usb: the rescue
    system finds a USB gadget ('gadget'), and with 'looked' somebody on the computer has looked at its console at once
    (/run/rescue-seen); None for neither. dot is the TECHO5 Dot release whose scripts a unit that runs it has; tar makes
    unpacking into the store a write like the others, which the power can cut."""

    def __init__(self, tmp, board='radar', scripts=None, program='ok', falls_back=False, hold=0, linux=None, usb=None,
                 dot='v1.0.119', tar=False):
        self.tmp, self.board, self.scripts, self.program = tmp, board, dict(scripts or {}), program
        self.dot, self.played = os.path.join(HERE, 'testdata', 'techo5-dot', dot), PLAYED + (['tar'] if tar else [])
        self.falls_back, self.hold, self.usb = falls_back, hold, usb
        self.linux = linux or os.environ.get('TECHO5_SIM_LINUX') or '6.1'
        if self.linux not in LINUX_KERNELS:
            raise ValueError('no kernel %s here, only %s' % (self.linux, ' and '.join(LINUX_KERNELS)))
        self.known = {}
        self.busybox = os.path.join(tmp, 'busybox-real')
        if not os.path.exists(self.busybox):
            shutil.copy(busybox(), self.busybox)
            os.chmod(self.busybox, 0o755)
        self.applets = subprocess.run([self.busybox, '--list'], capture_output=True, text=True, check=True).stdout.split()

    def script(self, name, dot=False):
        """One of tools/linux, or with dot TECHO5 Dot's of the same name."""
        if dot:
            with open(os.path.join(self.dot, name.split('/')[-1]), encoding='utf-8') as f:
                return f.read()
        if name in self.scripts:
            return self.scripts[name]
        with open(os.path.join(LINUX, *name.split('/')), encoding='utf-8') as f:
            return f.read()

    def root(self, root, flash, stage, slot, kernel):
        """Fills root with what stage (init, init-rescue or boot.sh) finds."""
        j = os.path.join
        idme = ('proc', 'idme') if self.linux == '3.18' else ('proc', 'device-tree', 'idme')
        for d in ('bin', 'sbin', 'dev', '/'.join(idme), 'proc/sys/kernel', 'sys/class/net/wlan0', 'sim', 'run', 'tmp', 'data',
                  'store', 'etc/techo5', 'etc/firmware', 'usr/sbin', 'usr/bin', 'usr/local/bin', 'root', 'lib'):
            os.makedirs(j(root, d))
        os.link(self.busybox, j(root, 'bin', 'busybox-real'))
        for a in self.applets:
            if a not in self.played and a not in ('sh', 'busybox'):
                os.symlink('busybox-real', j(root, 'bin', a))
        for a in self.played:
            os.symlink('busybox.static', j(root, 'bin', a))
        # Not every busybox build has it, the unit's does; here one start runs at a time, so every lock is free.
        if 'flock' not in self.applets:
            write(j(root, 'bin', 'flock'), '#!/bin/busybox-real sh\nexit 0\n', 0o755)
        write(j(root, 'bin', 'busybox.static'), SHIM, 0o755)
        write(j(root, 'bin', 'sh'), SHELL, 0o755)
        write(j(root, 'sim', 'functions'), ''.join('%s() { /bin/%s "$@"; }\n' % (a, a) for a in self.played) + READ)
        write(j(root, 'sim', 'run'), RUN)
        write(j(root, 'proc', 'sysrq-trigger'), '')
        stall = kernel.split()[1] if kernel.startswith('STALL') and stage != 'init-rescue' else ''
        if stall.startswith('healthy+'):
            write(j(root, 'sim', 'stall-healthy'), stall[8:] + '\n')
        write(j(root, 'sim', 'stall'), '%s\n' % (stall if stall.lstrip('-').isdigit() else ''))
        # init's guard over the start outlives the switch into the slot. Only a start that stalls has a use for it.
        guard = re.search(r'^start_guard\(\) \{.*?^\}$', self.script('init'), re.S | re.M)
        if stall and guard and stage == 'rootfs/etc/techo5/boot.sh':
            minutes = re.search(r'^START_MINUTES=.*$', self.script('init'), re.M).group(0)
            write(j(root, 'sim', 'guard'), 'BB=/bin/busybox-real\n%s\n%s\n$BB mkfifo /run/start-guard\n'
                  'start_guard 4< /dev/mmcblk0p8 5<> /run/start-guard\necho counted 1<> /run/start-guard\n' % (minutes, guard.group(0)))
        os.makedirs(j(root, 'proc', '1'))
        os.symlink('/', j(root, 'proc', '1', 'root'))
        if kernel == 'NOSTORE' and stage != 'init-rescue':
            write(j(root, 'sim', 'nostore'), '')
        wifi_panics = read(j(flash.path, 'modewifi')).strip() == 'panic' and stage == 'init-rescue'
        wlan0 = j(root, 'sys', 'class', 'net', 'wlan0')
        if wifi_panics:
            os.rmdir(wlan0)
        elif self.linux == '6.1' and stage == 'init-rescue':
            # It is there once the driver can read its firmware, as far as anything here can tell.
            os.rmdir(wlan0)
            os.symlink('/lib/firmware/WMT_SOC.cfg', wlan0)
        os.mkfifo(j(root, 'dev', 'kmsg'))
        write(j(root, 'dev', 'null'), '')
        write(j(root, 'dev', 'zero'), bytes(4096))
        for n in (7, 8, 11, 12):
            os.symlink('/sim/flash/p%d' % n, j(root, 'dev', 'mmcblk0p%d' % n))
        ids = {'radar': 'A7WXQPH584YP'}
        for field, value in (('device_type_id', ids[self.board]), ('serial', SERIAL)):
            write(j(root, *idme, field, *(() if self.linux == '3.18' else ('value',))), value + '\0')
        write(j(root, 'proc', 'cmdline'), 'androidboot.slot_suffix=_b\n')
        write(j(root, 'proc', 'meminfo'), 'MemTotal: 500000 kB\n')
        write(j(root, 'proc', 'mounts'), 'tmpfs /run tmpfs rw 0 0\n')
        write(j(root, 'proc', 'uptime'), '0.00 0.00\n')
        write(j(root, 'proc', 'sys', 'kernel', 'osrelease'), LINUX_KERNELS[self.linux] + '\n')
        for name in ('calls', 'writes', 'clock'):
            write(j(root, 'sim', name), '0\n')
        write(j(root, 'sim', 'cut'), '\n')
        die = kernel.split()[1] if kernel.startswith('DIE') and stage != 'init-rescue' else ''
        write(j(root, 'sim', 'die'), die + '\n')
        for f in ('passwd', 'group'):
            write(j(root, 'etc', f), 'root:x:0:\n')
        # TECHO5 Dot's start of a unit is its boot image's, and the system's is the slot's.
        if stage == 'init':
            dot = kernel.startswith('OK techo5-dot')
        else:
            dot = stage != 'init-rescue' and read(j(flash.path, 'fs15', 'techo5', 'slots', slot, 'etc',
                                                    'techo5-release')).startswith('techo5-dot')
        for d, _, files in os.walk(j(LINUX, 'rootfs', 'usr', 'local', 'sbin')):
            for f in files:
                write(j(root, 'usr', 'local', 'sbin', f),
                      self.script('rootfs/usr/local/sbin/' + f, dot and f == 'slotctl'), 0o755)
        # What needs the hardware or the network itself.
        write(j(root, 'usr', 'local', 'sbin', 'techo5-net'), '#!/bin/sh\necho 192.0.2.7\n', 0o755)
        # A slot on trial is kept once the Wi-Fi is up (boot.sh, TRIAL_NEEDS_NETWORK); the models here have it.
        write(j(root, 'sbin', 'wpa_cli'), '#!/bin/sh\necho wpa_state=COMPLETED\n', 0o755)
        for f in ('techo5-firewall', 'techo5-bt'):
            write(j(root, 'usr', 'local', 'sbin', f), '#!/bin/sh\n', 0o755)
        for f in ('usr/local/bin/wmtup', 'usr/sbin/iptables-legacy', 'usr/sbin/dropbear'):
            write(j(root, *f.split('/')), '#!/bin/sh\n' + ('/bin/busybox.static panicking\n' if wifi_panics and 'wmtup' in f else ''), 0o755)
        write(j(root, 'usr', 'bin', 'dropbearkey'), '#!/bin/sh\necho key > $4\n', 0o755)
        write(j(root, 'etc', 'techo5', 'ntp.sh'), 't5_ntp_peers() { :; }\nt5_ntp_keep() { :; }\n')
        if stage == 'init-rescue':
            if self.usb:
                os.makedirs(j(root, 'sys', 'class', 'android_usb', 'android0'))
                write(j(root, 'dev', 'ttyGS0'), '')
            if self.usb == 'looked':
                write(j(root, 'run', 'rescue-seen'), '')
            for f in ('WIFI_RAM_CODE_8163', 'WMT_SOC.cfg'):
                write(j(root, 'usr', 'share', 'techo5', 'firmware', f), 'x')
            write(j(root, 'dev', 'wmtWifi'), '')
            write(j(root, 'etc', 'techo5', 'rescue-password'), 'not-a-real-one\n', 0o600)
            # e2fsck, which mends a store that is dirty; T5_FSCK_ALLOW_FILE because the partition is no block device here.
            write(j(root, 'dev', 'mmcblk0p15'), bytes(4096))
            write(j(root, 'lib', 'techo5-fsck.sh'), 'T5_FSCK_ALLOW_FILE=1\n' + self.script('rootfs/lib/techo5-fsck.sh'))
            write(j(root, 'sbin', 'e2fsck'), '#!/bin/sh\nread m < /sim/flash/mode15\n[ "$m" != dirty ] || '
                  '{ echo "fails 0" > /sim/flash/mode15; exit 1; }\n', 0o755)
            real = os.environ.get('TECHO5_RESCUE_PROGRAM')
            if self.program != 'missing':
                to = j(root, 'usr', 'local', 'bin', 'techo5-rescue')
                if real and self.program == 'ok':
                    shutil.copy(real, to + '.real')
                    os.chmod(to + '.real', 0o755)
                    write(to, '#!/bin/sh\n[ "$1" != serve ] || /bin/busybox.static serving\nexec /usr/local/bin/techo5-rescue.real "$@"\n', 0o755)
                else:
                    write(to, PROGRAM, 0o755)
            write(j(root, 'sim', 'program'), self.program)
        if stage == 'rootfs/etc/techo5/boot.sh':
            write(j(root, 'run', 'techo5', 'slot'), slot + '\n')
            write(j(root, 'etc', 'techo5-release'), 'reverbox %s\n' % slot)
            top = j(flash.path, 'fs15', 'techo5', 'slots', slot)
            if os.path.exists(j(top, 'HEALTHY')) and kernel != 'NOWIFI':
                write(j(root, 'sim', 'healthy'), kernel[5:] + '\n' if kernel.startswith('LATE') else '')
            if self.hold:
                write(j(root, 'run', 'techo5', 'hold'), '')
                write(j(root, 'sim', 'hold'), '%d\n' % self.hold)
            if not os.path.exists(j(top, 'usr', 'local', 'sbin', 'techo5-rescue-now')):
                os.remove(j(root, 'usr', 'local', 'sbin', 'techo5-rescue-now'))  # a release from before it
        write(j(root, 'script'), self.script(stage, dot), 0o755)

    def run(self, flash, stage, slot=None, kernel='OK', cut=None, command=None):
        """Runs one stage on flash until it ends the machine or itself. cut: (number of a write, before/torn/after)."""
        with tempfile.TemporaryDirectory(dir=self.tmp) as d:
            root = os.path.join(d, 'root')
            self.root(root, flash, stage, slot, kernel)
            sim = os.path.join(root, 'sim')
            if cut:
                write(os.path.join(sim, 'cut'), '%d %s\n' % cut)
            if command:
                # In a unit that is up: the store and userdata are mounted.
                write(os.path.join(root, 'script'), '#!/bin/sh\nmount /dev/mmcblk0p15 /store\nmount /dev/mmcblk0p16 /data\n%s\n' % command)
            os.rename(flash.path, os.path.join(sim, 'flash'))
            fifo = os.open(os.path.join(root, 'dev', 'kmsg'), os.O_RDWR)
            said = []

            def listen():
                while True:
                    data = os.read(fifo, 65536)
                    said.append(data)
                    if data.endswith(b'\0end\0'):
                        return
            t = threading.Thread(target=listen, daemon=True)
            t.start()
            try:
                r = subprocess.run(
                    ['unshare', '-Urpmf', '--kill-child', 'sh', '-c', 'mount --bind /dev/null "$1/dev/null" && '
                     'exec chroot "$1" /bin/busybox-real sh /sim/run /script', 'sh', root],
                    capture_output=True, timeout=TIMEOUT, env={'PATH': os.environ.get('PATH', '/usr/bin:/bin:/usr/sbin:/sbin')})
            except subprocess.TimeoutExpired:
                raise AssertionError('%s never ended (%s commands); its last writes:\n%s\nand what it said:\n%s' % (
                    stage, read(os.path.join(sim, 'calls')).strip(), read(os.path.join(sim, 'log'))[-1000:],
                    b''.join(said).decode('utf-8', 'replace')[-2000:]))
            finally:
                os.write(fifo, b'\0end\0')
                t.join(10)
                os.close(fifo)
                mounts = read(os.path.join(root, 'proc', 'mounts'))
                for part, where in ((15, 'store'), (16, 'data')):
                    if '/dev/mmcblk0p%d ' % part in mounts and not os.path.isdir(os.path.join(sim, 'flash', 'fs%d' % part)):
                        os.rename(os.path.join(root, where), os.path.join(sim, 'flash', 'fs%d' % part))
                os.rename(os.path.join(sim, 'flash'), flash.path)
            outcome = read(os.path.join(sim, 'outcome')).strip()
            text = b''.join(said).replace(b'\0end\0', b'').decode('utf-8', 'replace') + (r.stdout + r.stderr).decode('utf-8', 'replace')
            if not outcome:
                raise AssertionError('the model itself failed: %s' % text)

            def count(name):
                # Two commands of one pipe can write it at once, and then it has a line of each.
                return max([int(n) for n in read(os.path.join(sim, name)).split()], default=0)
            return Boot(outcome, count('writes'), count('calls'), read(os.path.join(sim, 'log')).splitlines(), text, count('clock'))

    def power_on(self, flash, cut=None, vol_up=False):
        """One start, from the loader until the unit is up, off or restarting. Returns (how it ended, the runs it
        took). cut counts the writes of all of its runs. vol_up: somebody holds that button, which starts p12 with
        whatever message."""
        msg = flash.message()
        # The one kaeru build that keeps boot-fastboot, and starts p12 for it too (tools/linux/init, KAERU_KEEPS).
        if msg == 'boot-fastboot' and b'2.0.0-g7673aa2' in read(os.path.join(flash.path, 'p7')).encode():
            msg = 'boot-recovery'
        else:
            msg = flash.take_message()
        if msg == 'boot-fastboot':
            return 'fastboot', []
        part = 'p12' if msg == 'boot-recovery' or vol_up else 'p11'
        with open(os.path.join(flash.path, part), 'rb') as f:
            img = f.read(6144)
        if img[:8] != b'ANDROID!':
            return 'dead', []  # nothing to start: off and on again is all that is left
        if img[2048:4096] != img[4096:]:
            return 'hang', []  # half of one image and half of another
        kernel = img[2048:4096].rstrip(b'\0').decode('latin-1')
        if kernel == 'HANG' and part == 'p11' and self.falls_back:
            return 'fireos', []
        if kernel in ('FIREOS', 'TWRP', 'HANG', 'PANIC'):
            return kernel.lower(), []
        runs, slot = [], None
        stage = 'init' if part == 'p12' else 'init-rescue'
        while True:
            r = self.run(flash, stage, slot, kernel, cut)
            runs.append(r)
            if not r.outcome.startswith('switch '):
                break
            if cut:
                cut = (cut[0] - r.writes, cut[1])
            if kernel.startswith(('DIE', 'STALL')) and 'healthy' not in kernel:
                kernel = '%s %d' % (kernel.split()[0], int(kernel.split()[1]) - r.calls)
            stage, slot = 'rootfs/etc/techo5/boot.sh', r.outcome.rsplit('/', 1)[1]
        end = r.outcome
        if stage == 'init-rescue':
            end = {'serve': 'rescue', 'idle': 'rescue shell'}.get(end, end)
        elif stage == 'init':
            end = {'idle': 'p12 rescue'}.get(end, end)
        elif end == 'ended':
            end = 'up' if 'healthy; slot committed' in r.said else 'not healthy'
        elif end == 'idle':
            end = 'guard'  # it was still waiting to become healthy long after init's guard would have ended it
        elif end == 'panic' and 'healthy; slot committed' in r.said:
            end = 'panic, healthy'  # after its health report
        return end, runs

    # How a start can end for good. Everything else is followed by another start: by the unit itself (a restart, a
    # panic, the watchdog, 'guard': init's start_guard) or by its owner, who pulls the plug ('hang', 'stuck').
    REST = ('up', 'rescue', 'rescue shell', 'p12 rescue', 'fireos', 'twrp', 'fastboot')

    def settle(self, flash, limit=20):
        """Starts flash, again and again, until it stays somewhere: (where, how each start ended). A state it has
        been in before is a loop: ('loop', ...). What follows a state this Machine has settled before is not run
        again, so only a new Machine leaves flash as the last start left it."""
        seen, path, tail = [], [], None
        while tail is None:
            d = flash.digest()
            if d in self.known:
                tail = self.known[d]
            elif d in seen or len(path) >= limit:
                tail = ('loop', [])
            else:
                seen.append(d)
                end, _ = self.power_on(flash)
                path.append(end)
                if end in self.REST:
                    tail = (end, [])
        for i, d in enumerate(seen):
            self.known[d] = (tail[0], path[i:] + tail[1])
        return tail[0], path + tail[1]

    def command_cuts(self, flash, command, pool, kernel='OK'):
        """Runs command on a unit that is up, with the power cut around every write it makes, and in the middle of each
        to p11 or p12, of each copy in the store and of unpacking into it. kernel: what the unit runs. Yields (which cut, what that left as a Flash, which is gone after the
        last one); the last is the command's whole run: (its Boot, what it left)."""
        with tempfile.TemporaryDirectory(dir=self.tmp) as d:
            whole = flash.copy(os.path.join(d, 'whole'))
            done = self.run(whole, 'init', command=command, kernel=kernel)
            jobs = []
            for n, line in enumerate((x for x in done.log if x != 'sync'), 1):
                torn = re.search('of=/dev/mmcblk0p1[12]', line) or line.startswith(('cp ', 'tar '))
                jobs += [(n, how, line) for how in ('before', 'after') + (('torn',) if torn else ())]

            def one(job):
                n, how, line = job
                left = flash.copy(os.path.join(d, '%d%s' % (n, how)))
                end = self.run(left, 'init', command=command, cut=(n, how), kernel=kernel).outcome
                assert end == 'cut', (job, end)
                return '%s write %d: %s' % (how, n, line), left
            yield from pool.map(one, jobs)
            yield done, whole

    def cuts(self, flash, pool, keep=None, step=1):
        """Cuts the power around every write of every start flash takes until it settles: before it, after it, and
        in the middle of one to p12. With step, only at every step-th of these, and at all in the middle. Yields (which cut, where the unit settled after it, how those starts ended,
        what the cut had left as a Flash: kept only in the folder keep, else None)."""
        jobs = []
        with tempfile.TemporaryDirectory(dir=self.tmp) as d:
            flash = flash.copy(os.path.join(d, 'f'))
            for start in range(20):
                before = flash.copy(os.path.join(d, 'start%d' % start))
                end, runs = self.power_on(flash)
                n = 0
                for r in runs:
                    for line in r.log:
                        if line == 'sync':
                            continue
                        n += 1
                        for how in ('before', 'after') + (('torn',) if 'of=/dev/mmcblk0p12' in line else ()):
                            jobs.append((before, start + 1, n, how, line))
                if end in self.REST:
                    break

            def one(job):
                before, start, n, how, line = job
                left = before.copy(tempfile.mkdtemp(dir=d) + '/f')
                end, _ = self.power_on(left, (n, how))
                # A kernel that dies at its n-th command can do so just before the write: what runs beside each other
                # does not count in the same order every time.
                assert end == 'cut' or end.startswith('panic') and b'DIE' in open_p12(before), (job, end)
                kept = left.copy(tempfile.mkdtemp(dir=keep) + '/f') if keep else None
                end, path = self.settle(left)
                return 'start %d, %s write %d: %s' % (start, how, n, line), end, path, kept
            yield from pool.map(one, [job for i, job in enumerate(jobs) if i % step == 0 or job[3] == 'torn'])
