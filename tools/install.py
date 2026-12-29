#!/usr/bin/env python3
"""Take an unlocked Echo 2nd gen (radar) from Fire OS or TWRP to Reverbox, in one run.

    python3 tools/install.py
    python3 tools/install.py --serial <serial> --dry-run
    python3 tools/install.py --serial <serial> --name Kitchen
    python3 tools/install.py --serial <serial> --for-someone-else

Run with nothing, it finds the unit (asking which, when there are several) and asks for a name when
the unit has none. Every question has a switch, for running it from a script.

--for-someone-else is for an Echo you are giving away. It asks for no Wi-Fi network, name or key, writes none,
and marks the Echo to start its own setup when it is next powered on; the new owner's Home Assistant can then
add it with nothing typed; it is given its network over Bluetooth with Improv. It cannot be used with --name,
--wifi, --wifi-passphrase-file, --key-file or --ssh-key.

Windows, Linux and macOS alike; needs Python 3 and adb. Nothing is built: the signed release (root
filesystem, kernel, rescue packages) is downloaded and checked, and this unit's boot image is
built from it and the unit's own recovery backup. What it does, stopping at the first thing not right:

  1. checks the device: radar, Fire OS 6, adb as root, a saved Wi-Fi network (or asks)
  2. backs up every partition that boots the unit into backups/<serial>/, each checked by md5
  3. gets the release and builds this unit's boot image
  4. keeps the unit's Home Assistant identity if it has one (EchoLocal's name and key), or makes one
  5. writes the boot image to the recovery partition and reads it back
  6. unpacks the root filesystem into slot a of the store on the cache partition, sets Rescue Mode up, and
     writes the Linux 6.18 image on trial (the Linux 6.1 one stays as the way back)
  7. arms the Linux boot, reboots, and looks for the unit on the network (the release's kernels have no USB
     console; with a kernel of your own that has one, it waits there for a healthy boot)

Rescue Mode (docs/rescue.md) is part of every install, set up without asking: a second small system in boot_b that
repairs a unit whose first one does not start, built here for this unit and written after step 6. The unit tests it
by itself after its first good start and counts on it only when that passed. Where it cannot be set up, the installer
says why and stops before anything is written; where it fails after that, the install is finished and reported as
incomplete, with the command that finishes it. Fire OS no longer starts while it is there.

The Echo gets the release's Linux 6.18; Rescue Mode runs Linux 6.1. --linux-61 puts Linux 6.1 on the Echo too. A
release from before Linux 6.18 has 6.1 alone.

Prerequisites on the unit: unlocked (amonet), Fire OS 6 in its system slots, and in TWRP (from Fire OS with adb
as root: adb reboot recovery). Step by step from a stock Echo:
https://github.com/kewe87/reverbox/blob/main/docs/install.md
"""
import argparse
import codecs
import glob
import hashlib
import importlib.util
import json
import locale
import os
import re
import shutil
import socket
import sys
import tempfile
import time

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from reverboxlib import wifi_conf as derive_wifi_conf  # noqa: E402
from reverboxlib import (CONSOLE_DOT, Adb, Console, Fail, ask, ask_name, ask_wifi, check_gift,  # noqa: E402
                         check_serial_access, console_hint, default_dir, download_checked, fail, hash_file,
                         head_is_android, interactive, md5, need, new_api_key, note, pick_unit, repo_root, run_main, step,
                         tar_read, valid_api_key, write_private)
from image import (BOARD_TYPE_IDS, KERNEL_618_ASSETS, PARTS, ReverboxRelease, board_from_product,  # noqa: E402
                   build_boot_image, is_linux_image, kernel_board, kernel_is_61, kernel_is_618)

_spec = importlib.util.spec_from_file_location('install_rescue',
                                               os.path.join(os.path.dirname(os.path.abspath(__file__)), 'install-rescue.py'))
install_rescue = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(install_rescue)
build_rescue = install_rescue.build_rescue

# CABLE is what a backup that came over USB short or wrong usually means: the device reads the same
# every time, and the copy breaks off part way, with the unit dropping off USB (techo5#86).
CABLE = ('This is usually the USB cable or port: try another cable, plugged straight into the computer '
         '(no hub or dock), and run the installer again.')

# The bytes Windows-1252 leaves undefined. Decoded as Latin-1 (U+0081 and so on), as the daemon's
# readableName reads them, so the installer and the device agree on the name.
CP1252_UNDEFINED = (0x81, 0x8D, 0x8F, 0x90, 0x9D)


def windows_code_page():
    """The code page an installer on this computer wrote a name in before names were UTF-8: the ANSI
    code page on Windows, Windows-1252 anywhere else, or where that cannot be told."""
    if os.name != 'nt':
        return 'cp1252'
    try:
        import ctypes
        enc = 'cp%d' % ctypes.windll.kernel32.GetACP()
    except (ImportError, AttributeError, OSError):
        enc = locale.getpreferredencoding(False)
    try:
        enc = codecs.lookup(enc).name
    except (LookupError, TypeError):
        return 'cp1252'
    # UTF-8 as the code page cannot be what wrote bytes that are not UTF-8.
    return 'cp1252' if enc in ('utf-8', 'cp65001') else enc


def readable_name(raw, enc=None):
    """The name file's bytes as text: UTF-8 as it is, anything else in the code page that most likely
    wrote it (windows_code_page). Windows-1252's undefined bytes come out as Latin-1, as on the device."""
    try:
        return raw.decode('utf-8')
    except UnicodeDecodeError:
        pass
    enc = enc or windows_code_page()
    if codecs.lookup(enc).name == 'cp1252':
        return ''.join(chr(b) if b in CP1252_UNDEFINED else bytes([b]).decode('cp1252') for b in raw)
    return raw.decode(enc, 'replace')


# Where the store is: the cache partition (boot.sh binds it at /store).
STORE = '/cache/techo5'
# The console Reverbox's Linux brings up (a kernel with a USB console).
CONSOLES = (CONSOLE_DOT,)

# Wake words beyond esphome's built-in set, from the community collection at
# https://github.com/fwartner/home-assistant-wakewords-collection, which ships models with no manifest
# alongside them — the phrase is supplied here and written into one. Kept in step with TECHO5's own
# tools/fetch-inputs.py, which bundles the same set into the Show/Spot image.
# A wpa_supplicant configuration with no network, for a gift install.
EMPTY_WIFI_CONF = 'ctrl_interface=/run/wpa\nupdate_config=0\n'
# Empty file the gift install leaves in the state directory (layout.StateDir): first run is pending.
FIRSTRUN_MARKER = '/data/misc/echolocal/firstrun'

EXTRA_MODELS = {
    'computer': ('en/computer/computer_v2.tflite', 'Computer'),
    'jarvis': ('en/jarvis/jarvis_v2.tflite', 'Jarvis'),
    'hey_friday': ('en/hey_friday/hey_Friday!.tflite', 'Hey Friday'),
    'glados': ('en/glados/glados.tflite', 'GLaDOS'),
    'hal': ('en/hal/hal_v2.tflite', 'HAL'),
    'marvin': ('en/marvin/marvin_v2.tflite', 'Marvin'),
    'home_assistant': ('en/home_assistant/Home_assistant.tflite', 'Home Assistant'),
}
EXTRA_MODELS_COMMIT = '8bcd2f20bb7b76c351b2eff871fa1ce873fe9be2'  # fwartner/home-assistant-wakewords-collection, 2026-01-13
EXTRA_MODELS_REPO = ('https://raw.githubusercontent.com/fwartner/home-assistant-wakewords-collection/%s'
                     % EXTRA_MODELS_COMMIT)
MODELS_COMMIT = '05b65922cc433c9df13e98e32a7fe520758c837e'  # esphome/micro-wake-word-models, 2025-03-21
MODELS_REPO = 'https://raw.githubusercontent.com/esphome/micro-wake-word-models/%s/models/v2' % MODELS_COMMIT

# Both repositories are other people's, and a branch points at whatever its owner pushed last. These
# models are written into /data/misc/echolocal/models, which the daemon parses as root on every boot,
# so they come from a commit that was looked at and have to hash to what that commit served. The pins
# and the sums are the same ones TECHO5's tools/fetch-inputs.py carries; keep the two in step.
#
# Moving a pin: put the new commit here, delete the downloaded models under the work directory and run
# the installer with --dry-run. It stops at the first file whose sha256 is not the one listed and
# prints what the file now hashes to; check the repository's history, then paste the new sums in.
MODEL_SHA256 = {
    'okay_nabu.tflite': '0689abe1912a95a3318a0d8cb2e67bad0cbcfe3e24dd6e050c75debddfb6f891',
    'okay_nabu.json': '6dd65604f70fe5ea9d1af73a7bf239529d1fbabc363807f45d2b22ce464ddbed',
    'hey_jarvis.tflite': '21a7976add39ee24ec96c63d96b7aaa18e24d1d9824b963e451da8feb4b78b77',
    'hey_jarvis.json': 'b153867d818675d8abcc9dace474afe7f83551ae0d5a9b1d71a98681320185af',
    'hey_mycroft.tflite': 'c2a9b6ed51182db72e014781d5a4ece1929dc232a40b5b4be384f0295f0e1571',
    'hey_mycroft.json': '57b2b06fe5fdbbe834a242fabc7af31e4194a550fc382b2c88636a6d62d0d57e',
    'alexa.tflite': '9011a8155b04de858c48038529235cbc0e42e9fca05a55bf588cb80a653a723b',
    'alexa.json': '1d999798b35b1fe2606465b75ab840be51c1811d2909d5e620cefb6e96f8abd0',
    'computer.tflite': '411db364955bf7b7a13a50d732a8b59c129e2fbe130a54f9eb3c20ca183bc4d0',
    'jarvis.tflite': 'cb2102fc9a76d4e02a740760d5ba2060978d766869489000b3565c8c4f8493a5',
    'hey_friday.tflite': 'eb127d82d884a1ef4167b455ec67682bf362b9de3e232c3f8d544a5e6ab4cb8b',
    'glados.tflite': '7564b95e5deed29cecfd55fd34cac70da5307c0d86108a7f87bfc610c9724dec',
    'hal.tflite': '8ddbdc859eed8fbd648f4b5fe137f82e5e8480c1756fd12257e3ef5645275117',
    'marvin.tflite': 'ed91c4d83e28bcc0af1cdebe3ab4f2a4f2d4c9908101ad8476d2e1b9b77f4e0c',
    'home_assistant.tflite': '9f54305884abde30d484f18dbff582ed6e2f1a141b93d6fa5f7feb505a0c94aa',
}

SLOT_SCRIPT = r'''set -e
umask 022
T=$1
B=$T/busybox
S=$2
mkdir -p $S/slots
chmod 700 $S
chmod 755 $S/slots
# A slot a from an earlier install is set aside until the new one has unpacked, then removed.
rm -rf $S/slots/a.old $S/slots/b.old
if [ -d $S/slots/a ]; then mv $S/slots/a $S/slots/a.old; fi
mkdir -p $S/slots/a
chmod 755 $S/slots/a
cd $S/slots/a
$B tar xzf $T/rootfs.tar.gz
[ -x $S/slots/a/sbin/init ] || { echo "unpacked slot has no /sbin/init"; exit 1; }
# The unit's firmware moves from the old slot into the store, where both slots find it.
if [ ! -e $S/firmware/WIFI_RAM_CODE_8163 ] && [ -e $S/slots/a.old/etc/firmware/WIFI_RAM_CODE_8163 ]; then
	mkdir -p $S/firmware; cp $S/slots/a.old/etc/firmware/* $S/firmware/
fi
rm -rf $S/slots/a.old
# Installed and checked from here, so it starts good rather than on trial. A slot b is left as it is.
: > $S/.techo5-store
echo good > $S/slots/a.state
echo a > $S/active
rm -f $S/rescue
sync
echo "slot a: $(cat $S/slots/a/etc/techo5-release), $(ls $S/slots/a/bin | wc -l) commands in /bin"
'''


# Installing again on an Echo 2nd gen with the rescue system in boot_b (docs/rescue.md), where an empty
# bootloader message starts that. The message is cleared before anything goes into the recovery partition, and asks for
# it again as the last thing: until then a power cut ends in the rescue system, not in half an install. The message
# is written here, not left to `adb reboot recovery`, and a boot image on trial from before is none any more. No conv=
# option, see step 7.
def rescue_clear(misc, boot_b, store):
    """Shell: on such a unit clears the message and says "rescue system"; elsewhere does and says nothing."""
    return ('case "$(dd if=%(b)s bs=1 skip=48 count=16 2>/dev/null)" in TECHO5-RESCUE-1) if [ -e %(s)s/rescue-fixed ]; then '
            'rm -f %(s)s/boot-trial; sync; dd if=/dev/zero of=%(m)s bs=32 count=1 2>/dev/null; sync; echo rescue system; fi;; esac'
            % {'m': misc, 'b': boot_b, 's': store})


def rescue_ask(misc, dd='dd'):
    """Shell: the rescue system's count of failed starts back to zero, then the message; says what it reads then."""
    return ("printf 'TECHO5-RETURN 0 installed\\n' | %(dd)s of=%(m)s bs=512 seek=15 count=1 2>/dev/null; sync; "
            "printf boot-recovery | %(dd)s of=%(m)s bs=32 count=1 2>/dev/null; sync; "
            "%(dd)s if=%(m)s bs=13 count=1 2>/dev/null" % {'m': misc, 'dd': dd})


def rescue_hold(misc, boot_b, store):
    """Shell, once the recovery partition is whole again: a rescue system the unit never counted on may not start at
    all, and an empty message starts it. So from here on a power cut goes to that partition. Elsewhere does nothing."""
    return ('case "$(dd if=%(b)s bs=1 skip=48 count=16 2>/dev/null)" in TECHO5-RESCUE-1) '
            '[ -e %(s)s/rescue-fixed ] || { %(ask)s; };; esac' % {'b': boot_b, 's': store, 'ask': rescue_ask(misc)})


def in_rescue(kv):
    """The console's answers say the unit is in rescue: no slot booted and five or more unhealthy boots
    counted. kv is the parsed slot=/tries= lines; a missing or empty tries means not known, so not rescue."""
    if kv.get('slot', '').strip():
        return False
    m = re.search(r'TECHO5-TRIES\s+(\d+)', kv.get('tries', ''))
    return bool(m) and int(m.group(1)) >= 5


def api_port_open(address):
    try:
        with socket.create_connection((address, 6053), timeout=2):
            return True
    except OSError:
        return False


def node_slug(name):
    """The unit's mDNS host name for a display name, as the daemon makes it (layout.NodeName in techo5):
    "Living Room" is living-room."""
    out, dash = [], False
    for ch in name.strip().lower():
        if 'a' <= ch <= 'z' or '0' <= ch <= '9':
            out.append(ch)
            dash = False
        elif out and not dash:
            out.append('-')
            dash = True
    return ''.join(out).rstrip('-')[:63].rstrip('-')


def find_on_network(host):
    """The unit's IPv4 address from its own mDNS name (host.local), the way Home Assistant finds it, or None.

    Asked and listened for here rather than through the system's resolver: Windows drops an mDNS answer
    from another subnet, which is what a unit on its own network behind an mDNS reflector sends."""
    return mdns_lookup(host + '.local') or system_lookup(host + '.local')


# ------------------------------------------------------------------------------- the rescue system (Echo 2nd gen)
# docs/rescue.md: a second, small system in boot_b (p11) that repairs a unit whose first one does not start.
# Its image is built here, for this unit, by the code of tools/build-rescue.py, and written in TWRP once Reverbox is
# complete in p12, by the steps of tools/install-rescue.py write. The unit then tests it by itself and only counts on
# it when that passed (rootfs/etc/techo5/boot.sh, rescue_probe). Nothing here stops the firmware install.
RESCUE_BOARD = 'radar'
P11 = '/dev/block/mmcblk0p11'  # TWRP's name for install_rescue.P11, and the same for the two below
P_MISC = '/dev/block/mmcblk0p8'
SYSTEM_DEVS = '/dev/block/mmcblk0p14 /dev/block/mmcblk0p13'  # system_b and system_a, in boot.sh's order
RESCUE_MARK = build_rescue.MARK.decode()
P11_MARK = 'dd if=%s bs=1 skip=48 count=16 2>/dev/null' % P11
P11_LAYOUT = ('for n in 8 11 12; do sed -n "s/^PARTNAME=//p" /sys/class/block/mmcblk0p$n/uevent; done; '
              'cat /sys/class/block/mmcblk0p11/size; readlink -f %s/boot_b')
# The test of Rescue Mode (watch_test). The Echo restarts for it once its first start is healthy, and boot.sh counts on
# boot_b at the next healthy start, at most 60 + 5 * 30 s after its daemon started: ARM_WAIT is that with room, for a
# unit whose console can say so. A gap on the network shorter than AWAY is Wi-Fi and not a restart; GONE is the five
# minutes the owner is told to wait.
TEST_WAIT, ARM_WAIT, AWAY, GONE = 12 * 60, 4 * 60, 40, 5 * 60
# What is asked on a USB console, where there is one (the release's Linux 6.1 has none, a kernel of one's own may),
# of the rescue system (/run/rescue-system, tools/linux/init-rescue, whose wait it ends) or of the unit: the rescue
# system's first mark in misc and the bootloader message, and the unit's own verdict in the store.
TEST_QUERY = ('echo rescue=$([ -e /run/rescue-system ] && echo y); '
              'echo mark=$(dd if=/dev/mmcblk0p8 bs=512 skip=384 count=1 2>/dev/null | tr -d \'\\000\'); '
              'echo message=$(dd if=/dev/mmcblk0p8 bs=32 count=1 2>/dev/null | tr -d \'\\000\'); '
              'echo fixed=$([ -e /store/techo5/rescue-fixed ] && echo y); '
              'echo probe=$(cat /store/techo5/rescue-probe 2>/dev/null); '
              '[ ! -e /run/rescue-system ] || : > /run/rescue-seen')

# Copies the unit's own Wi-Fi firmware into $2: the store's copy where there is one, else from a Fire OS system
# partition, looked for as rootfs/etc/techo5/boot.sh does when it adopts it. $1: busybox. Prints what it took.
FIRMWARE_SCRIPT = r'''BB=$1
OUT=$2
STORE=$3
$BB rm -rf $OUT
$BB mkdir -p $OUT /tmp/t5sys
if [ -s $STORE/firmware/WIFI_RAM_CODE_8163 ] && [ -s $STORE/firmware/WMT_SOC.cfg ]; then
	$BB cp $STORE/firmware/* $OUT/
	echo "from the store"
	exit 0
fi
shift 3
for top in /system ""; do
	for dev in "$@"; do
		m=/tmp/t5sys
		mounted=
		if $BB mount -t ext4 -o ro,noatime,noload $dev $m 2>/dev/null; then
			mounted=1
		else
			# TWRP has it mounted already.
			want=$($BB readlink -f $dev)
			m=$($BB awk '{ print $1, $2 }' /proc/mounts | while read d at; do
				[ "$($BB readlink -f $d 2>/dev/null)" != "$want" ] || { echo $at; break; }
			done)
			[ -n "$m" ] || continue
		fi
		root=$($BB readlink -f $m)
		for p in vendor/firmware etc/firmware; do
			# Only what is really on that partition: an absolute link there would lead to TWRP's own files.
			f=$($BB readlink -f $m$top/$p/WIFI_RAM_CODE_8163 2>/dev/null)
			case "$f" in "$root"/*) ;; *) continue ;; esac
			[ -s "$f" ] && [ -s "${f%/*}/WMT_SOC.cfg" ] || continue
			for g in "${f%/*}"/*; do
				r=$($BB readlink -f "$g")
				case "$r" in "$root"/*) [ ! -f "$r" ] || $BB cp "$r" "$OUT/${g##*/}" ;; esac
			done
			echo "from $dev"
			[ -z "$mounted" ] || $BB umount /tmp/t5sys
			exit 0
		done
		[ -z "$mounted" ] || $BB umount /tmp/t5sys
	done
done
echo "no Wi-Fi firmware found"
exit 1
'''

# The commands of the steps below that TWRP's own tools may not have as busybox does.
STEP_APPLETS = ('cat', 'chmod', 'cut', 'dd', 'head', 'mkdir', 'mv', 'rm', 'sha256sum', 'sync', 'tr')


def rescue_obstacle(adb, bn, type_id, twrp, slot):
    """Why this run cannot write boot_b, or None. The checks of install-rescue.py probe, as far as TWRP has them."""
    if not twrp:
        return 'the Echo is in Fire OS: run the installer from TWRP instead (adb reboot recovery)'
    if BOARD_TYPE_IDS.get(type_id) != RESCUE_BOARD:
        return 'the type of this Echo could not be read'
    if slot != '_b':
        return ("this Echo's Fire OS starts from the wrong place for it (slot %s; Rescue Mode only works with slot _b)"
                % (slot or '?'))
    layout = adb.sh(P11_LAYOUT % bn).split()
    if (layout[:4] != ['misc', 'boot_b', 'recovery', str(install_rescue.SECTORS)] or len(layout) != 5
            or not re.search(r'(^|/)mmcblk0p11$', layout[4])):
        return "this Echo's storage is not laid out as it expects (found: %s)" % ' '.join(layout)
    return None


def rescue_offer(a, adb, bn, type_id, twrp, slot):
    """Step 1 on a radar: stops where the rescue system cannot be set up, else says whether one is in boot_b
    already. Nothing is asked: Rescue Mode is part of the install."""
    present = adb.sh(P11_MARK).replace('\0', '') == RESCUE_MARK
    why = rescue_obstacle(adb, bn, type_id, twrp, slot)
    if why:
        fail('Rescue Mode is part of every install, and it cannot be set up here, because %s. Nothing was written '
             'to the Echo.' % why)
    note('Rescue Mode: already on this Echo' if present else
         'Rescue Mode: will be set up too. Fire OS then no longer starts until it is removed (docs/rescue.md)')
    return {'present': present}


def unit_firmware(a, adb, stage, store, work):
    """The unit's Wi-Fi firmware as {name: bytes}, read off it over adb."""
    script = os.path.join(work, 'firmware.sh')
    with open(script, 'w', newline='\n') as f:
        f.write(FIRMWARE_SCRIPT)
    adb.push(script, stage + '/firmware.sh')
    said = adb.sh('%s/busybox sh %s/firmware.sh %s/busybox %s/firmware %s %s 2>&1; echo "rc=$?"'
                  % (stage, stage, stage, stage, store, SYSTEM_DEVS)).splitlines()
    try:
        if not said or said[-1] != 'rc=0':
            fail("the Echo's Wi-Fi firmware could not be read (%s)" % ' '.join(said[:-1]))
        folder = os.path.join(work, 'firmware')
        os.makedirs(folder)
        for line in adb.sh('cd %s/firmware && %s/busybox md5sum *' % (stage, stage)).splitlines():
            want, name = line.split(None, 1)
            if not re.match(r'^[A-Za-z0-9._-]+$', name):
                continue
            out = os.path.join(folder, name)
            if not adb.pull('%s/firmware/%s' % (stage, name), out) or md5(out) != want:
                fail("the Echo's Wi-Fi firmware did not arrive whole (%s)" % name)
        try:
            return build_rescue.firmware_files(folder)
        except Fail:
            # Its advice is for building the image by hand.
            fail("the Wi-Fi firmware on the Echo is not a whole set (found: %s)" % ', '.join(sorted(os.listdir(folder))))
    finally:
        adb.sh('rm -rf %s/firmware %s/firmware.sh' % (stage, stage))


class TwrpPartition:
    """What install_rescue.save_p11 reads p11 with, on a unit in TWRP."""

    def __init__(self, adb):
        self.adb = adb

    def save(self, path, out):
        return self.adb.exec_out_to_file('cat ' + path.replace('/dev/', '/dev/block/'), out)


def rescue_prepare(a, adb, offer, rel, rootfs, unit, stage, store):
    """Step 3: the rescue image for this unit, built and compared with the one it has. Reads the unit, writes nothing to
    it but files in TWRP's RAM. Returns what rescue_install is to do."""
    note('Rescue Mode: building its image for this Echo (about half a minute)')
    probe = tar_read(rootfs, 'etc/techo5/boot.sh')
    if probe is None or b'rescue-probe' not in probe:
        fail('release %s is too old for it' % rel.version)
    kernel_path, program_path = a.rescue_kernel, a.rescue_program
    if not (kernel_path and program_path):
        files = rel.rescue_files(RESCUE_BOARD)
        if not files:
            fail('release %s has no Rescue Mode files' % rel.version)
        kernel_path, program_path = kernel_path or files[0], program_path or files[1]
    kernel = build_rescue.check_kernel(os.path.abspath(kernel_path))
    program = build_rescue.check_program(os.path.abspath(program_path))
    header = os.path.join(unit, 'recovery.img')  # the unit's own TWRP, backed up in step 2
    build_rescue.check_header_image(header)
    build_rescue.check_password_file(os.path.join(unit, 'rescue-password.txt'))
    adb.sh('umask 022; mkdir -p %s' % stage)
    adb.push(rel.busybox, stage + '/busybox')
    adb.sh('chmod 755 %s/busybox' % stage)
    bb = stage + '/busybox'
    was = adb.sh('%s sha256sum %s' % (bb, P11)).split(' ')[0]
    unreadable = "the part of the Echo's storage it goes into could not be read (boot_b)"
    if not re.fullmatch('[0-9a-f]{64}', was):
        fail(unreadable)
    with tempfile.TemporaryDirectory(dir=a.work) as work:
        firmware = unit_firmware(a, adb, stage, store, work)
        old, old_files = None, {}
        if offer['present']:
            copy = os.path.join(work, 'boot_b.img')
            if adb.exec_out_to_file('cat ' + P11, copy) != 0 or hash_file(copy) != was:
                fail(unreadable)
            try:
                old_files = build_rescue.read_image(copy)[1]
                with open(copy, 'rb') as f:
                    old = f.read()
            except Fail as e:
                note('Rescue Mode: the one on this Echo is damaged (%s); a new one is written over it' % e)
        # An owner who noted the password down keeps it when the image is renewed.
        password = (old_files[build_rescue.PASSWORD_FILE][1].decode().strip() if old
                    else build_rescue.new_password())
        name = old_files[build_rescue.NAME_FILE][1].decode().strip() if build_rescue.NAME_FILE in old_files else None
        out = os.path.join(work, 'rescue.img')
        build_rescue.build_unit_image(header, kernel, program, firmware, rel, out, password, None, name)
        with open(out, 'rb') as f:
            data = f.read()
    # Saved now, so that a copy that cannot be taken stops the run before anything is written.
    install_rescue.save_p11(TwrpPartition(adb), unit, was, False)
    armed = adb.sh('test -e %s/rescue-fixed && echo y' % store) == 'y'
    plan = {'data': data, 'was': was, 'password': password, 'name': name, 'armed': False, 'action': 'write'}
    if old:
        old_id = old[install_rescue.ID].hex()
        same = old[install_rescue.SHA1] == data[install_rescue.SHA1]
        pending = adb.sh('cat %s/rescue-probe 2>/dev/null' % store).split() == ['pending', old_id]
        plan.update(armed=armed, old_id=old_id)
        if same and (armed or pending):
            plan.update(action='keep', pending=not armed)
            note('Rescue Mode: the one on this Echo is current; keeping it')
            return plan
        if not armed:
            note('Rescue Mode: the one on this Echo has not passed its test; it is written again')
            return plan
        note('Rescue Mode: the one on this Echo is older than the release\'s; it is written again and tested')
    return plan


def room_for_rescue(adb, stage, store, image, recovery, more=()):
    """Stops when the store would not have the 40 MB rescue_install needs once the boot image and the TWRP copy are in
    it, and whatever more names (the images of a Linux 6.18 trial); what an earlier install left there is written
    over, so it counts as free."""
    free = adb.sh('df -k %s | %s/busybox awk \'END { print $(NF-2) }\'' % (os.path.dirname(store), stage))
    old = adb.sh('cd %s 2>/dev/null && %s/busybox du -k linux.img linux-prev.img linux-next.img twrp.img 2>/dev/null | %s/busybox awk '
                 '\'{ s += $1 } END { print s + 0 }\'' % (store, stage, stage))
    need = 40 * 1024 + sum(os.path.getsize(f) for f in (image, recovery) + tuple(more)) // 1024
    if not free.isdigit() or int(free) + (int(old) if old.isdigit() else 0) < need:
        fail('the Echo has %s KB free, and this needs %d KB' % (free or 'an unknown number of', need))


def rescue_steps(size, want, was, image_id, misc=P_MISC, p11=P11, store=STORE):
    """Every write of the rescue system in TWRP, once Reverbox is complete in p12 and slot a, in order: (what it does, the
    command, what it is fed: 'image', 'password' or 'probe'). A power cut anywhere leaves a unit that starts Reverbox: the
    message asks for it first, the unit stops counting on p11 before p11 is touched, and the test is asked for last,
    when the image is whole."""
    asked = ('ask the bootloader for Reverbox while boot_b is written',
             '[ "$(%s)" = boot-recovery ] || { echo "the bootloader message could not be written; nothing was written to '
             'boot_b"; exit 1; }' % rescue_ask(misc), None)
    test = ('ask the Echo to test it at its first start',
            'f=%s/%s; cat > $f.new && mv -f $f.new $f && sync' % (store, install_rescue.PROBE_FLAG), 'probe')
    return ([asked] + install_rescue.flash_steps(size, want, was, p11, store, misc)
            + [password_step(), test]), {'probe': ('pending %s\n' % image_id).encode()}


def password_step():
    f = install_rescue.UNIT_SECRET_FILE
    return ("keep the rescue network's password on the Echo, for root alone",
            'umask 077; mkdir -p %s && f=%s && cat > $f.new && mv -f $f.new $f && sync' % (os.path.dirname(f), f),
            'password')


def trial_steps(want, size, old_size, p12, misc=P_MISC, store=STORE):
    """Every write that puts Linux 6.18 into p12 on trial in TWRP, once Rescue Mode is written, in order, as
    rescue_steps gives them. p12 holds the Linux 6.1 image, which linux.img in the store is too; linux-next.img there
    is the 6.18 one (want: its sha256). 6.1 is kept as the last good image (linux-prev.img) and 6.18 named as on trial
    before p12 is touched: where it does not come up, the rescue system puts 6.1 back. A write that does not read back
    is undone here."""
    v = {'w': want, 'n': size, 'o': old_size, 'p': p12, 'm': misc, 's': store}
    back = ('keep the Linux 6.1 image as the way back',
            'S=%(s)s; cat $S/linux.img > $S/linux-prev.img.new && sync && '
            '[ "$(sha256sum < $S/linux-prev.img.new)" = "$(sha256sum < $S/linux.img)" ] && '
            'mv -f $S/linux-prev.img.new $S/linux-prev.img && sync || '
            '{ rm -f $S/linux-prev.img.new; echo "the way back could not be kept; p12 was not touched"; exit 1; }' % v,
            None)
    arrived = ('check the Linux 6.18 image on the Echo',
               '[ "$(sha256sum < %(s)s/linux-next.img | cut -d" " -f1)" = %(w)s ] || '
               '{ echo "it did not arrive whole; p12 was not touched"; exit 1; }' % v, None)
    named = ('name the new image as on trial',
             'echo %(w)s > %(s)s/boot-trial.new && mv -f %(s)s/boot-trial.new %(s)s/boot-trial && sync && '
             "printf 'TECHO5-RETURN 0 on trial\\n' | dd of=%(m)s bs=512 seek=15 count=1 2>/dev/null; sync" % v, None)
    write = ('write Linux 6.18 into the recovery partition',
             'S=%(s)s; dd if=$S/linux-next.img of=%(p)s bs=1048576 2>/dev/null; sync; '
             'echo 3 > /proc/sys/vm/drop_caches 2>/dev/null; '
             'got=$(head -c %(n)d %(p)s | sha256sum | cut -d" " -f1); [ "$got" = %(w)s ] || { '
             'dd if=$S/linux-prev.img of=%(p)s bs=1048576 2>/dev/null; sync; '
             '[ "$(head -c %(o)d %(p)s | sha256sum)" = "$(sha256sum < $S/linux-prev.img)" ] || '
             '{ echo "read back wrong, and Linux 6.1 could not be put back"; exit 1; }; '
             'rm -f $S/boot-trial; sync; echo "read back wrong; Linux 6.1 is back"; exit 1; }' % v, None)
    tidy = ('tidy the store up', 'rm -f %(s)s/linux-next.img; sync' % v, None)
    return [back, arrived, named, write, tidy]


def put_on_trial(a, adb, new, old, stage, store, p12):
    """Writes the Linux 6.18 image new where the 6.1 image old is, on trial (trial_steps). True once it is in p12;
    False when it could not be written and p12 holds 6.1 as before. Stops the run when p12 holds neither."""
    note('writing Linux 6.18 and checking it; Linux 6.1 stays on the Echo as the way back')
    with open(new, 'rb') as f:
        data = f.read()
    with open(old, 'rb') as f:
        before = f.read()
    try:
        adb.push(new, store + '/linux-next.img')
        with tempfile.TemporaryDirectory(dir=a.work) as work:
            steps = trial_steps(hashlib.sha256(data).hexdigest(), len(data), len(before), p12, store=store)
            run_in_twrp(adb, stage, work, steps, {})
    except (Fail, OSError) as e:
        why = str(e).rstrip('.')
        holds = adb.sh('%s/busybox head -c %d %s | %s/busybox sha256sum' % (stage, len(before), p12, stage))
        if holds.split(' ')[0] != hashlib.sha256(before).hexdigest():
            fail('Linux 6.18 could not be written (%s), and the recovery partition holds no whole image now. Keep the '
                 'power and the cable connected and run the installer again.' % why)
        adb.sh('rm -f %s/linux-next.img %s/boot-trial' % (store, store))
        note('Linux 6.18 was not written (%s); Reverbox starts on Linux 6.1' % why)
        return False
    return True


def run_in_twrp(adb, stage, work, steps, feed):
    """Runs steps on a unit in TWRP, with the busybox already pushed to stage. Stops at the first that fails."""
    bb = stage + '/busybox'
    applets = ''.join('%s() { %s %s "$@"; }\n' % (n, bb, n) for n in STEP_APPLETS)
    for what, command, fed in steps:
        local = os.path.join(work, 'step.sh')
        with open(local, 'w', newline='\n') as f:
            f.write(applets + command + '\n')
        adb.push(local, stage + '/step.sh')
        source = '/dev/null'
        if fed:
            source = stage + '/feed'
            local = os.path.join(work, 'feed')
            write_private(local, feed[fed])
            adb.push(local, source)
        said = adb.sh('%s sh %s/step.sh < %s 2>&1; echo "rc=$?"' % (bb, stage, source)).splitlines()
        if not said or said[-1] != 'rc=0':
            fail('step: %s; the Echo said: %s' % (what, ' '.join(said[:-1]) or 'nothing'))


def rescue_install(a, adb, plan, unit, stage, store):
    """After step 6: writes the rescue system, or for one that is kept only its password. Returns the plan with 'state':
    'armed' (kept), 'test' (the unit tests it at its first start) or 'failed' with 'why'; Reverbox is not affected."""
    note('writing Rescue Mode to the Echo and checking it (boot_b)' if plan['action'] == 'write'
         else 'keeping the Rescue Mode on the Echo')
    feed = {'password': (plan['password'] + '\n').encode()}
    plan['state'] = 'test' if plan['action'] == 'write' or plan.get('pending') else 'armed'
    plan['id'] = plan.get('old_id')  # of the image in boot_b, which its marks name
    new = None  # the image on its way into boot_b
    with tempfile.TemporaryDirectory(dir=a.work) as work:
        try:
            if plan['action'] == 'write':
                data = install_rescue.tagged(plan['data'])
                plan['id'] = data[install_rescue.ID].hex()
                free = adb.sh('df -k %s | %s/busybox awk \'END { print $(NF-2) }\'' % (store, stage))
                if not free.isdigit() or int(free) < 40 * 1024:
                    fail('the Echo has %s KB free, and this needs 40 MB for a while' % (free or 'an unknown number of'))
                steps, more = rescue_steps(len(data), hashlib.sha256(data).hexdigest(), plan['was'],
                                           data[install_rescue.ID].hex(), store=store)
                feed.update(more, image=data)
                new = data
            else:
                data, steps = plan['data'], [password_step()]
            run_in_twrp(adb, stage, work, steps, feed)
        except (Fail, OSError) as e:
            if plan['action'] == 'keep':
                # Nothing in boot_b changed; the rescue system puts its password there itself when it runs.
                note('Rescue Mode: its password could not be saved on the Echo (%s); it is otherwise unchanged' % e)
            else:
                found = rescue_left(adb, plan['was'], new, stage)
                plan.update(state='failed', replaced='old_id' in plan and found != 'unchanged',
                            why='a step after writing it did not work' if found == 'written'
                            else 'writing it to the Echo did not work')
                note('Rescue Mode: not set up, %s (%s)' % (plan['why'], e))
                rescue_undo(adb, plan, found, store)
                return plan
    plan['replaced'] = plan['action'] == 'write' and 'old_id' in plan
    write_private(os.path.join(unit, 'reverbox-rescue.img'), data)
    write_private(os.path.join(unit, 'rescue-password.txt'), feed['password'])
    return plan


def rescue_left(adb, was, new, stage):
    """What boot_b holds after a step failed: 'unchanged' (what it held before, was), 'written' (the new image, whole:
    the step came after it) or 'damaged'."""
    bb = stage + '/busybox'
    if adb.sh('%s sha256sum %s' % (bb, P11)).split(' ')[0] == was:
        return 'unchanged'
    if new and (adb.sh('%s head -c %d %s | %s sha256sum' % (bb, len(new), P11, bb)).split(' ')[0]
                == hashlib.sha256(new).hexdigest()):
        return 'written'
    return 'damaged'


def rescue_undo(adb, plan, found, store):
    """After a failed write: the image is not left in the store, what became of boot_b (rescue_left) is said, and a unit
    that counted on the rescue system it had counts on it again, when boot_b still holds it."""
    adb.sh('rm -f %s/boot_b-next.img' % store)
    note({'unchanged': 'what the Echo had there before is unchanged (boot_b)',
          'written': 'the new image is written whole, but the Echo does not count on it and does not test it (boot_b)',
          'damaged': 'what the Echo had there before could not be put back; the Echo does not use it and starts without '
                     'it (boot_b)'}[found])
    if plan['armed'] and found == 'unchanged':
        adb.sh('echo %s > %s/rescue-fixed.new && mv -f %s/rescue-fixed.new %s/rescue-fixed; sync'
               % (plan['old_id'], store, store, store))
        note('the Rescue Mode this Echo had is still there, and still in use')


def watch_test(console, image_id, ip, shown, heard=False):
    """Follows the Echo from its first start through the test of Rescue Mode, over the network and, where there is one,
    over a USB console (the release's Linux 6.1 has none). Returns (verdict, address): 'ready', 'failed' (the Echo runs
    on as before), 'stuck' (it stays in the rescue system), 'gone' (it did not come back) or 'unknown'. 'ready' is said
    only on the unit's own note that it counts on boot_b: being on the network, however long, does not show the health
    check boot.sh writes that note after, since a daemon that keeps restarting is there most of the time too. heard: the
    unit has just answered on its own console, so that silence from here on is a restart, and the note can still come
    there."""
    host = node_slug(shown[0]) if shown else ''
    own_console = heard  # the unit's own system has one: it can still say
    note('waiting for the Echo to start and to test Rescue Mode: about 8 minutes. Leave %s.' % (
        'the USB cable connected' if heard else 'it powered'))
    address, started, deadline = ip, time.time(), time.time() + TEST_WAIT
    went_away, rescue_seen, down_since, since, told = False, False, None, None, ''
    answered = False  # whether an address has answered at all: ip alone, the one in Fire OS, confirms nothing
    while time.time() < deadline:
        out = console.run(TEST_QUERY, 8)
        kv = dict(re.findall(r'^(\w+)=(.*)$', out or '', re.M))
        in_rescue_system = kv.get('rescue', '').strip() == 'y'
        if not out and console.blocked and console.blocked != told:
            told = console.blocked
            note(console.waiting_hint())
        if not in_rescue_system:
            if kv.get('fixed', '').strip() == 'y':
                return 'ready', address
            if kv.get('probe', '').startswith('failed'):
                return 'failed', address
        elif image_id in kv.get('mark', ''):
            if kv.get('message', '').strip() != 'boot-recovery':
                return 'stuck', address
            if not rescue_seen:
                note('Rescue Mode has started on this Echo, and goes back by itself')
            rescue_seen, since = True, None
        on_console = bool(out) and not in_rescue_system
        own_console = own_console or on_console
        up = False
        if not in_rescue_system and (host or address):
            up = bool(address) and api_port_open(address)
            if not up and host:
                found = find_on_network(host)
                if found and api_port_open(found):
                    address, up = found, True
        answered = answered or up
        if up or on_console:
            if up and not heard:
                note('the Echo is on the network at %s; it restarts once more by itself' % address)
            heard, down_since = True, None
        elif heard:
            down_since = down_since or time.time()
            if time.time() - down_since >= AWAY:
                since = None  # what it was on the network before this restart does not count
                if not went_away:
                    went_away = True
                    note('it is restarting')
        if up and not on_console and (went_away or rescue_seen):
            # Back from the test. Only a console of the unit's own can add to that, and it gets ARM_WAIT to do it.
            since = since or time.time()
            if not (own_console and rescue_seen) or time.time() - since >= ARM_WAIT:
                return 'unknown', address
        if went_away and down_since and time.time() - down_since >= GONE:
            return 'gone', address
        if not heard and not rescue_seen and time.time() - started >= NET_WAIT + NET_SETTLE:
            break  # neither on the network nor on the cable: nothing to go by
        time.sleep(5)
    # One missed look at the deadline is not an Echo that is gone.
    gone = went_away and down_since and time.time() - down_since >= AWAY
    return ('gone' if gone else 'unknown'), (address if answered else '')


def typed(word):
    """word as it goes into a command line."""
    return '"%s"' % word if re.search(r'[\s#&()\';]', word) else word


def tool_command(a, tool, args):
    """A tool of this folder with args as it can be typed where this run was started: with the same Python, and the same
    backups folder where that is not the usual one."""
    python = sys.executable
    for name in ('python3', 'python', 'py'):
        found = shutil.which(name)
        if found and os.path.exists(found) and os.path.samefile(found, python):
            python = name
            break
    script = os.path.join(os.path.dirname(os.path.abspath(__file__)), tool)
    try:
        script = os.path.relpath(script)
    except ValueError:  # on another drive
        pass
    words = [typed(python), typed(script)] + args
    if os.path.abspath(a.backups) != os.path.join(repo_root(), 'backups'):
        words += ['--backups', typed(os.path.abspath(a.backups))]
    # PowerShell runs a quoted program only after "&".
    return ('& ' if os.name == 'nt' and words[0].startswith('"') else '') + ' '.join(words)


def check_command(a, address):
    return tool_command(a, 'install-rescue.py', ['check', '--serial', a.serial, '--address', address])


def try_again(a):
    """What to do about a Rescue Mode that is not set up: the installer once more, from TWRP."""
    args = ['--serial', a.serial]
    if a.release != 'latest':
        args += ['--release', typed(a.release)]
    if a.for_someone_else:
        args.append('--for-someone-else')
    if a.linux_61:
        args.append('--linux-61')
    return ('To try again, get back to TWRP (docs/details.md, "Going back") and run the installer again:\n    %s'
            % tool_command(a, 'install.py', args))


def update_command(a, address):
    return tool_command(a, 'update-boot.py', ['--serial', a.serial, '--address', address or '<address>'])


def incomplete(rescue, seen):
    """Whether the install ends without the rescue system it is to have: it was not written, or its test did not pass."""
    return bool(rescue) and (rescue['state'] == 'failed' or seen in ('failed', 'gone', 'stuck'))


def how_to_finish(a, address):
    return ('To finish it, run the installer again from TWRP:\n    %s\nor, with the Echo running and its SSH switch on:\n'
            '    %s\n(the second sets Rescue Mode up, tests it, and then moves the Echo to Linux 6.18).'
            % (tool_command(a, 'install.py', ['--serial', a.serial] + (
                ['--release', typed(a.release)] if a.release != 'latest' else []) + (
                ['--for-someone-else'] if a.for_someone_else else []) + (['--linux-61'] if a.linux_61 else [])),
               update_command(a, address)))


def rescue_report(a, rescue, unit, address, seen=None, host=''):
    """What the end of the install says about the rescue system: incomplete, ready, or not to be told from here. seen:
    watch_test's verdict. host: the Echo's name on the network, for when no address is known."""
    if not rescue:
        return
    print()
    address = address or (host + '.local' if host else '')
    replaced = 'The Rescue Mode this Echo had before was replaced and is gone. Fire OS still does not start on it.'
    if rescue['state'] == 'failed':
        print('INCOMPLETE: Rescue Mode is part of the install and is not set up: %s.' % rescue['why'])
        print('Reverbox is installed and runs on Linux 6.1. %s' % how_to_finish(a, address))
        if rescue.get('replaced'):
            print(replaced)
        return
    if rescue['state'] == 'armed':
        print('Rescue Mode: ready (the one set up before).')
    elif rescue['state'] == 'test' and a.for_someone_else:
        print('Rescue Mode: on the Echo, not tested yet.')
        print('The Echo tests it by itself, at the first start after its new owner has set it up, and restarts once more')
        print('for that. It does not use it before the test has passed. Leave it powered for five minutes before you')
        print('unplug it.')
        if rescue.get('replaced'):
            print(replaced)
    elif seen == 'ready':
        print('Rescue Mode: ready. Its test passed.')
    elif seen in ('failed', 'gone', 'stuck'):
        if seen == 'failed':
            print('INCOMPLETE: the test of Rescue Mode did not pass, and the Echo runs on as normal, without Rescue Mode.')
        else:
            print('INCOMPLETE: the test of Rescue Mode did not pass (%s).' % (
                'the Echo did not come back from it' if seen == 'gone' else 'the Echo stayed in the rescue system'))
            print('Pull the power plug, hold Volume+ and plug it in again. The Echo then runs as normal, without Rescue '
                  'Mode.')
        print(how_to_finish(a, address))
        if rescue.get('replaced'):
            print(replaced)
        return
    else:
        print('Rescue Mode: whether its test passed could not be seen from this computer.')
        print('The Echo tests it by itself after a good start; leave it powered for ten minutes. To check then, switch')
        print('SSH on in Home Assistant and run:')
        print('    %s' % check_command(a, address or (host + '.local' if host else '<address>')))
        print('"counts on it" means it is ready. SSH logs in with your key, which has to be on the Echo: %s.' % (
            'the one given with --ssh-key is' if a.ssh_key else
            'none was given this time, so if it has none, install again from TWRP with --ssh-key <file.pub>'))
        if rescue.get('replaced'):
            print('If the test did not pass, the Echo has no Rescue Mode now: the one it had before was replaced. Fire '
                  'OS does not start either way.')
    name = (rescue['name'] or 'Rescue Mode').replace(' ', '-')
    print('\nRescue Mode, for later:')
    print('    Wi-Fi network:  %s-xxxx (xxxx: four characters of this Echo)' % name)
    print('    or, on your own network:  http://rescue-mode.local')
    saved = os.path.join(unit, 'rescue-password.txt')
    if a.for_someone_else:
        # A gift's password is not shown: the screen may be the new owner's to see or not, the file goes with the Echo.
        print('    password:       in %s' % saved)
        print('Give the new owner the password in that file along with the Echo: they need it to use Rescue Mode.')
    else:
        print('    password:       %s' % rescue['password'])
        print('    (also saved in %s)' % saved)
    print('If the Echo ever stays dark: pull the power plug, hold Volume+ and plug it in again.')


def how_to_add(a, shown, key_file):
    """What to do in Home Assistant once the install is through."""
    if a.for_someone_else:
        print("This unit will start its own setup when it is next powered on. Its owner's Home Assistant can add it with nothing typed.\n")
    if shown:
        print("Home Assistant will discover '%s' as an ESPHome device. When it asks for the encryption key, paste:\n\n    %s\n\n(also saved in %s)\n" % (shown + (key_file,)))


# How long an install on a kernel without USB console looks for the unit on the network, after giving it time to go
# down.
NET_SETTLE, NET_WAIT = 20, 4 * 60


def wait_on_network(ip, shown):
    """The address at which the unit's Home Assistant API port answers, '' when nothing did within NET_WAIT, or None
    when there is nothing to look for. Its own name is asked before ip, the address it had in Fire OS."""
    host = node_slug(shown[0]) if shown else ''
    if not host and not ip:
        return None
    note('looking for %s on the network, for up to %d minutes' % (host + '.local' if host else ip, NET_WAIT // 60))
    time.sleep(NET_SETTLE)
    deadline = time.time() + NET_WAIT
    while True:
        for address in (host and find_on_network(host), ip):
            if address and api_port_open(address):
                return address
        if time.time() >= deadline:
            return ''
        time.sleep(5)


def finish_without_console(a, ip, shown, key_file, rescue=None, unit=None):
    """The end of an install on a release kernel, which has no USB console to ask how the start went: all that
    can be seen from here is whether the unit answers on the network, and, with Rescue Mode to be tested, the rescue
    system on USB while it runs (watch_test)."""
    note('this kernel has no USB console, so the start cannot be watched over USB: the unit now comes up on Wi-Fi')
    seen = None
    if rescue and rescue['state'] == 'test' and not a.for_someone_else:
        seen, address = watch_test(Console(a.serial, CONSOLE_DOT), rescue['id'], ip, shown)
        if seen in ('gone', 'stuck'):
            address = ''
    else:
        address = None if a.for_someone_else else wait_on_network(ip, shown)
    print()
    how_to_add(a, shown, key_file)
    host = node_slug(shown[0]) if shown else ''
    if seen in ('gone', 'stuck'):
        print('Installed. Then came the test of Rescue Mode.')
        rescue_report(a, rescue, unit, address, seen, host)
        return seen
    if address:
        print("Installed, and %s:6053 (Home Assistant's API port) answers. %s" % (
            address, 'The Echo started well.' if seen == 'ready' else 'Whether the start counts as healthy was not checked.'))
    elif address is None:
        print('Installed and rebooted. Whether it started was not checked from here.')
    else:
        print('Installed and rebooted, but nothing answered on the network in time, so the start is not confirmed. '
              'That alone is not a failure: give it a few more minutes.')
    if a.for_someone_else:
        rescue_report(a, rescue, unit, address)
        return seen
    print('To see that it runs: in Home Assistant, Settings, Devices & services, it shows up (or comes back online);')
    print('then say the wake word. With its SSH switch on, "ssh root@<address> slotctl status" shows what it started.')
    print('If it never shows up, docs/details.md says how to get back to TWRP.')
    rescue_report(a, rescue, unit, address, seen, host)
    return seen


def system_lookup(name):
    try:
        for _, _, _, _, sa in socket.getaddrinfo(name, 6053, socket.AF_INET, socket.SOCK_STREAM):
            return sa[0]
    except OSError:
        pass
    return None


def mdns_lookup(name, wait=3.0):
    """name's A record from whoever answers an mDNS question for it, or None."""
    try:
        s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM, socket.IPPROTO_UDP)
    except OSError:
        return None
    try:
        s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
        if hasattr(socket, 'SO_REUSEPORT'):
            try:
                s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEPORT, 1)
            except OSError:
                pass
        s.bind(('', 5353))
        # On the network card the default route uses: left to the system, Windows can send it out of a
        # virtual adapter (WSL, Hyper-V) that no unit is on.
        lan = lan_address()
        s.setsockopt(socket.IPPROTO_IP, socket.IP_ADD_MEMBERSHIP,
                     socket.inet_aton('224.0.0.251') + socket.inet_aton(lan or '0.0.0.0'))
        if lan:
            s.setsockopt(socket.IPPROTO_IP, socket.IP_MULTICAST_IF, socket.inet_aton(lan))
        s.settimeout(0.3)
    except OSError:
        s.close()
        return None
    want = name.lower().rstrip('.')

    def question(n, typ):
        return b''.join(bytes([len(p)]) + p.encode('ascii') for p in n.split('.')) + b'\0' + typ + b'\0\x01'
    # The name's A record, and the ESPHome service's PTR: the daemon's mDNS answers only for its service,
    # with its address among the extra records, and not a question for the name alone.
    query = b'\0\0\0\0\0\x02\0\0\0\0\0\0' + question(want, b'\0\x01') + question('_esphomelib._tcp.local', b'\0\x0c')
    try:
        end, asked = time.time() + wait, 0
        while time.time() < end:
            if time.time() >= asked + 1:
                try:
                    s.sendto(query, ('224.0.0.251', 5353))
                except OSError:
                    return None  # no way out for multicast (offline, or only a virtual adapter)
                asked = time.time()
            try:
                data, _ = s.recvfrom(9000)
            except socket.timeout:
                continue
            except OSError:
                continue
            ip = a_record(data, want)
            if ip:
                return ip
    finally:
        s.close()
    return None


def lan_address():
    """This computer's IPv4 address on the default route, or None. A UDP connect sends nothing."""
    try:
        with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as u:
            u.connect(('192.0.2.1', 9))  # TEST-NET-1: only the route is looked up
            return u.getsockname()[0]
    except OSError:
        return None


def a_record(msg, want):
    """The IPv4 address an mDNS message gives for name want, among its answers and extra records, or None."""
    def name_at(i, depth=0):
        labels = []
        while i < len(msg) and depth < 20:
            n = msg[i]
            if n == 0:
                return '.'.join(labels), i + 1
            if n & 0xC0 == 0xC0:
                if i + 1 >= len(msg):
                    break
                rest, _ = name_at(((n & 0x3F) << 8) | msg[i + 1], depth + 1)
                return '.'.join(labels + ([rest] if rest else [])), i + 2
            labels.append(msg[i + 1:i + 1 + n].decode('ascii', 'replace'))
            i += 1 + n
        return None, len(msg)
    try:
        if len(msg) < 12 or not msg[2] & 0x80:  # a response
            return None
        qd, an, ns, ar = (int.from_bytes(msg[k:k + 2], 'big') for k in (4, 6, 8, 10))
        i = 12
        for _ in range(qd):
            _, i = name_at(i)
            i += 4
        for _ in range(an + ns + ar):
            nm, i = name_at(i)
            if nm is None or i + 10 > len(msg):
                return None
            typ = int.from_bytes(msg[i:i + 2], 'big')
            ln = int.from_bytes(msg[i + 8:i + 10], 'big')
            i += 10
            if i + ln > len(msg):
                return None
            if typ == 1 and ln == 4 and nm.lower().rstrip('.') == want:
                return socket.inet_ntoa(msg[i:i + 4])
            i += ln
    except (IndexError, ValueError, OSError):
        return None
    return None


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument('--serial', help="the unit's adb serial (adb devices); found, or asked for, when missing")
    ap.add_argument('--name', help='the name Home Assistant shows, for a unit with no identity yet (asked for when missing)')
    ap.add_argument('--key-file', help='where a new Home Assistant key is kept (default backups/<serial>/home-assistant.key)')
    ap.add_argument('--release', default='latest', help="a release tag (vX.Y.Z), or latest")
    ap.add_argument('--kernel', help="a kernel you built (tools/linux/build-kernel-61.sh) instead of the release's")
    ap.add_argument('--no-bluetooth-kernel', action='store_true', help="keep the unit's own kernel, which has no Bluetooth")
    ap.add_argument('--linux-61', action='store_true', help="stay on the release's Linux 6.1 kernel instead of "
                    "Linux 6.18")
    ap.add_argument('--rootfs', help="a root filesystem you built (tools/linux/build-rootfs.py) instead of the release's")
    ap.add_argument('--wake-words', default='okay_nabu,hey_jarvis,hey_mycroft,alexa,' + ','.join(EXTRA_MODELS), help='models for a unit that has none')
    ap.add_argument('--ssh-key', help='an SSH public key allowed to log in as root once SSH is switched on')
    ap.add_argument('--wifi', '--wifi-ssid', dest='wifi_ssid', help="a Wi-Fi network to join instead of the one Fire OS saved (asks for the passphrase)")
    ap.add_argument('--wifi-passphrase-file', help='a file holding the --wifi passphrase, for running from a script')
    ap.add_argument('--for-someone-else', action='store_true',
                    help='a gift install: no Wi-Fi, name or key is asked for or written; the Echo starts its own setup when next powered on')
    ap.add_argument('--rescue', action='store_true', help='kept for older command lines; Rescue Mode is part of '
                    'every install')
    ap.add_argument('--no-rescue', action='store_true', help=argparse.SUPPRESS)
    ap.add_argument('--rescue-kernel', help="a Linux 6.1 kernel you built (build-kernel-61.sh) for Rescue Mode, "
                    "instead of the release's")
    ap.add_argument('--rescue-program', help="a rescue program you built (echod/cmd/techo5-rescue) instead of the release's")
    ap.add_argument('--dry-run', action='store_true', help='checks, backups, download and boot image; write nothing')
    ap.add_argument('--backups', default=default_dir('BACKUPS', 'backups'))
    ap.add_argument('--work', default=default_dir('WORK', 'build'))
    ap.add_argument('--adb', default='adb')
    a = ap.parse_args()
    if sys.version_info < (3, 8):
        fail('this needs Python 3.8 or newer, and this is %d.%d: install a newer one from python.org and run it again; '
             'nothing was touched' % sys.version_info[:2])
    if a.no_rescue:
        fail('--no-rescue is gone: Rescue Mode is part of every install (docs/rescue.md). Run again without it; '
             'nothing was touched')
    check_gift(a, **{'--name': a.name, '--wifi': a.wifi_ssid, '--wifi-passphrase-file': a.wifi_passphrase_file,
                     '--key-file': a.key_file, '--ssh-key': a.ssh_key})
    need(a.adb, 'install the Android platform tools (adb)')
    ssh_key = None
    if a.ssh_key:
        # Read and checked before anything touches the unit: a wrong file would otherwise surface only
        # at the end of the install.
        if not os.path.isfile(os.path.expanduser(a.ssh_key)):
            fail('nothing at %s' % a.ssh_key)
        with open(os.path.expanduser(a.ssh_key)) as f:
            ssh_key = f.read().strip()
        if not ssh_key.startswith(('ssh-', 'ecdsa-', 'sk-')) or len(ssh_key.split()) < 2:
            fail('%s does not look like an SSH public key' % a.ssh_key)
    a.serial = pick_unit(a.serial, a.adb, ('device', 'recovery'), 'Echo', consoles=CONSOLES)
    if a.name is not None:
        a.name = ask_name(a.name, '')
    adb = Adb(a.serial, a.adb)

    # ---------------------------------------------------------------------------------------- 1
    step('device %s' % a.serial)
    state = adb.state()
    if state not in ('device', 'recovery'):
        fail("adb does not see %s (state: '%s'). Boot it into Fire OS (root adb) or TWRP with USB connected.%s"
             % (a.serial, state, console_hint(CONSOLES)))
    twrp = state == 'recovery'
    product = adb.sh('getprop ro.product.device; getprop ro.build.product')
    board = board_from_product(product)
    if not board:
        fail('%s is not an Echo 2nd gen (radar)' % a.serial)
    if a.linux_61 and (a.kernel or a.no_bluetooth_kernel):
        fail("--linux-61 chooses the release's kernel; leave out --kernel and --no-bluetooth-kernel")
    # The release's 6.1 kernel unless something else is asked for.
    linux61 = not (a.kernel or a.no_bluetooth_kernel)
    # The partition the Linux image goes into, and the store.
    target = 'recovery'
    store = STORE
    ident = adb.sh('id')
    if not ident.startswith('uid=0'):
        fail("adb is not root on %s (%s). EchoLocal's install or boot-root.zip gives root adb; or boot TWRP." % (a.serial, ident))
    # The board's device type id (idme) is what the installed system and update-boot.py go by, so when it
    # can be read (TWRP and root adb in Fire OS both have /proc/idme) it has to agree with the build props.
    type_id = adb.sh('cat /proc/idme/device_type_id 2>/dev/null').replace('\0', '').strip()
    if type_id:
        if BOARD_TYPE_IDS.get(type_id) != board:
            fail("%s says %s in its build props but device type id '%s' in idme; nothing was written"
                 % (a.serial, board, type_id))
    else:
        note('could not read the device type id (/proc/idme); going by the build props: %s' % board)
    slot = adb.sh('getprop ro.boot.slot_suffix')
    bn = '/dev/block/platform/bootdevice/by-name'
    if adb.sh('test -e %s/%s && echo yes' % (bn, target)) != 'yes':
        bn = adb.sh('for d in /dev/block/platform/*/by-name /dev/block/platform/*/*/by-name /dev/block/by-name; '
                    'do [ -e $d/%s ] && { echo $d; break; }; done' % target)
        if not bn:
            fail('no by-name partition links on %s' % a.serial)
    if twrp:
        # TWRP runs from RAM, so writing the recovery partition under it is safe. userdata and cache are
        # mounted here if TWRP has not already, and the Fire OS release is read off the slot's system.
        stage = '/tmp/techo5'
        mounts = adb.sh("grep -q ' /data ' /proc/mounts || mount -t ext4 %s/userdata /data; "
                        "grep -q ' /cache ' /proc/mounts || mount -t ext4 %s/cache /cache; "
                        "grep -q ' /data ' /proc/mounts && echo data; grep -q ' /cache ' /proc/mounts && echo cache" % (bn, bn))
        if 'data' not in mounts or 'cache' not in mounts:
            fail('TWRP could not mount userdata and cache on %s (%s)' % (a.serial, mounts))
        fireos = adb.sh("mkdir -p /tmp/t5sys; mount -t ext4 -o ro %s/system%s /tmp/t5sys 2>/dev/null; "
                        "sed -n 's/^ro.build.version.name=//p' /tmp/t5sys/system/build.prop /tmp/t5sys/build.prop 2>/dev/null | head -n 1; "
                        "umount /tmp/t5sys 2>/dev/null" % (bn, slot))
        if not fireos:
            # This TWRP (amonet's radar build) already has the slot's system mounted, at /system_root.
            fireos = adb.sh("sed -n 's/^ro.build.version.name=//p' /system_root/system/build.prop 2>/dev/null")
    else:
        stage = '/data/local/tmp/techo5'
        fireos = adb.sh('getprop ro.build.version.name')
    # Fire OS 6 keeps build.prop under system/ (system-as-root); Fire OS 5 at the top, read above too.
    if 'Fire OS 5' in fireos:
        fail("%s has %s in slot %s, and Reverbox needs Fire OS 6 there first: install a Fire OS 6 update "
             "from TWRP into both slots, then run this again (docs/install.md, \"Coming from Fire OS 5\")"
             % (a.serial, fireos, slot))
    if not fireos:
        fail("could not read the Fire OS version in slot %s of %s; nothing was written. Please open an "
             "issue with this line" % (slot, a.serial))
    if 'Fire OS 6' not in fireos:
        fail("%s has '%s' in slot %s; this installer is for Fire OS 6" % (a.serial, fireos, slot))
    note('%s, %s, slot %s, %s' % (board, fireos, slot, 'in TWRP' if twrp else 'root adb in Fire OS'))

    # Wi-Fi: the network Fire OS saved, one set on the unit before (wifi-set), or one given here. Only the
    # derived key goes to the unit (reverboxlib.wifi_conf).
    wifi = adb.sh('sed -n "s/^[ \\t]*ssid=//p" /data/misc/wifi/wpa_supplicant.conf 2>/dev/null | head -1')
    own_wifi = adb.sh('test -s /data/techo5-linux/wifi.conf && echo yes') == 'yes'
    wifi_conf = None
    if wifi and not own_wifi and not a.wifi_ssid and not a.for_someone_else and interactive():
        # A unit bought used still has its last owner's network saved in Fire OS, and joining it by
        # itself would leave the unit on a network that is not here. So it is named and asked about.
        if input("   Fire OS has the Wi-Fi network %s saved. Join it? [Y/n]: " % wifi).strip().lower() in ('n', 'no'):
            wifi = ''
    if a.for_someone_else:
        note('gift install: no Wi-Fi network is asked for or written; the new owner sets it up')
    elif a.wifi_ssid or (not wifi and not own_wifi):
        ssid = a.wifi_ssid
        if not ssid:
            note('%s has no saved Wi-Fi network to use' % a.serial)
            if not interactive():
                fail('%s has no saved Wi-Fi network: pass --wifi (the passphrase is asked for, or read from --wifi-passphrase-file)' % a.serial)
            ssid = ask('Wi-Fi network name')
        if a.wifi_passphrase_file:
            # UTF-8, whatever this computer's code page, with a BOM (Notepad's) dropped. Only the line's
            # end goes: a passphrase may begin or end with spaces.
            with open(a.wifi_passphrase_file, encoding='utf-8-sig') as f:
                wifi_conf = derive_wifi_conf(ssid, f.read().rstrip('\r\n'))
        else:
            wifi_conf = ask_wifi(ssid)
        note("will join '%s'" % ssid)
    elif own_wifi:
        note('Wi-Fi network set on the unit before (wifi-set); keeping it')
    else:
        note('saved Wi-Fi network %s (the one Fire OS saved; --wifi joins another)' % wifi)
    ip = None
    if not twrp:
        ip = adb.sh('ifconfig wlan0 2>/dev/null | sed -n "s/.*inet addr:\\([0-9.]*\\).*/\\1/p" | head -1') or adb.sh('getprop dhcp.wlan0.ipaddress') or None
        if ip:
            note('address in Fire OS: %s' % ip)
    offer = rescue_offer(a, adb, bn, type_id, twrp, slot)

    # ---------------------------------------------------------------------------------------- 2
    unit = os.path.join(a.backups, a.serial)
    os.makedirs(unit, exist_ok=True)
    step('backups to %s' % unit)
    for p in PARTS:
        out = os.path.join(unit, p + '.img')
        # amonet's TWRP points preloader, lk and tee at decoy files in /tmp/ota-decoy, so an OTA flashed
        # from it cannot overwrite the unlock. The real partitions are the *_real links, and the preloader
        # is the eMMC boot area. A copy of a decoy would restore nothing.
        src = adb.sh('s=%s/%s; [ -e ${s}_real ] && s=${s}_real; case $(readlink $s) in /tmp/*) if [ %s = preloader ]; '
                     'then s=/dev/block/mmcblk0boot0; else s=; fi;; esac; echo $s' % (bn, p, p))
        if not src:
            fail('%s on %s points at a decoy with no real partition beside it' % (p, a.serial))
        dev = adb.sh('md5sum %s' % src).split(' ')[0]
        if os.path.exists(out) and md5(out) == dev:
            note('%s already backed up' % p)
            continue
        same = [f for f in glob.glob(os.path.join(unit, p + '-*.img')) if md5(f) == dev]
        if same:
            note('%s already backed up as %s' % (p, os.path.basename(same[0])))
            continue
        if os.path.exists(out) and p == target and head_is_android(out):
            # A recovery backup that no longer matches is TWRP from before a Linux image went in: the way back.
            note("%s: keeping the earlier backup (the device's %s has changed since)" % (p, p))
            continue
        dest = out if not os.path.exists(out) else os.path.join(unit, '%s-%s.img' % (p, time.strftime('%Y%m%d-%H%M%S')))
        tmp = dest + '.partial'
        # cat through exec-out, byte for byte; kept only once its md5 matches the device.
        if adb.exec_out_to_file('cat ' + src, tmp) != 0:
            fail('reading %s failed. %s' % (p, CABLE))
        got = md5(tmp)
        if got != dev:
            os.remove(tmp)
            fail('%s copy does not match the device (%s vs %s). %s' % (p, got, dev, CABLE))
        os.replace(tmp, dest)
        note('%s %d bytes, md5 ok%s' % (p, os.path.getsize(dest), '' if dest == out else ' (changed since %s.img; saved as %s)' % (p, os.path.basename(dest))))
    # recovery is the unit's TWRP: the way back, and the image whose header (and kernel, without another) the
    # Linux image is built on.
    recovery = os.path.join(unit, target + '.img')
    if not head_is_android(recovery):
        fail('%s backup is not an Android boot image' % target)
    if is_linux_image(recovery):
        # The recovery partition already held the Linux image when this backup was first taken. It is not a
        # way back to TWRP, and as the donor for the new image it would hand over a header already edited
        # for Linux (and perhaps another kernel) instead of the unit's own.
        fail("%s is a Reverbox boot image, not the unit's TWRP. Put this unit's TWRP image there "
             "(or boot TWRP, flash it to %s and move this file aside), then run this again." % (recovery, target))

    # ---------------------------------------------------------------------------------------- 3
    step("the release, and this unit's boot image")
    os.makedirs(a.work, exist_ok=True)
    rel = ReverboxRelease(a.work, a.release, board)
    note('Reverbox %s: root filesystem, kernel and rescue packages checked' % rel.version)
    rootfs = os.path.abspath(a.rootfs) if a.rootfs else rel.rootfs
    kernel = None if a.no_bluetooth_kernel else (os.path.abspath(a.kernel) if a.kernel else rel.kernel_for(board))
    if kernel is None and linux61:
        fail('release %s has no Linux 6.1 kernel for %s; nothing was written' % (rel.version, board))
    if kernel:
        # A kernel built for another board would not boot this one, and on the Echo 2nd gen getting back
        # means opening the case: the board is read from the kernel's own configuration first.
        if not os.path.exists(kernel):
            fail('no kernel at %s' % kernel)
        kb = kernel_board(kernel)
        if kb != board:
            fail('%s is %s, not a kernel for this %s; nothing was written' % (
                kernel, 'built for %s' % kb if kb else 'a kernel whose board cannot be read', board))
    for f in (rootfs, kernel):
        if f and not os.path.exists(f):
            fail('no file at %s' % f)
    if kernel and kernel_is_618(kernel, board):
        fail('Linux 6.18 is installed from the release only; one of your own goes on afterwards with '
             'tools/update-boot.py, once the Echo counts on its Rescue Mode. Nothing was written')
    # Linux 6.18 goes on in the same run, on trial. 6.1 is built all the same: Rescue Mode runs it, and it is the
    # way back should 6.18 not come up. A release from before Linux 6.18 has 6.1 alone.
    kernel618 = None
    if not (a.linux_61 or a.kernel or a.no_bluetooth_kernel):
        kernel618 = rel.kernel_618_for(board)
        if kernel618 and not (kernel_board(kernel618) == board and kernel_is_618(kernel618, board)):
            fail('%s is not a Linux 6.18 kernel for this %s; nothing was written' % (kernel618, board))
    # The release's 6.1 kernel or one of one's own: it decides how the first start is looked at (step 7).
    on_61 = bool(kernel) and kernel_is_61(kernel, board)
    note('kernel: %s' % ('%s (%s)' % (os.path.basename(kernel), 'Linux 6.1' if on_61 else 'not 6.1')
                         if kernel else "the unit's own (no Bluetooth)"))
    image = os.path.join(unit, 'reverbox-linux.img')
    build_boot_image(recovery, image, rel.alpine, rel.busybox, rel.wmtup, rel.apks, kernel,
                     wpa_supplicant=rel.wpa_supplicant)
    image618 = None
    if kernel618:
        image618 = os.path.join(unit, 'reverbox-linux-618.img')
        build_boot_image(recovery, image618, rel.alpine, rel.busybox, rel.wmtup, rel.apks, kernel618,
                         wpa_supplicant=rel.wpa_supplicant)
        note('with Linux 6.18: %d bytes' % os.path.getsize(image618))
    note('boot image %d bytes, root filesystem %d bytes' % (os.path.getsize(image), os.path.getsize(rootfs)))
    # Everything Rescue Mode needs is made and checked here, before the first write: without it nothing is installed.
    try:
        rescue = rescue_prepare(a, adb, offer, rel, rootfs, unit, stage, store)
        if rescue['action'] == 'write':
            room_for_rescue(adb, stage, store, image, recovery, (image, image618) if image618 else ())
    except (Fail, OSError) as e:
        fail('Rescue Mode is part of every install, and it cannot be set up: %s. Nothing was written to the Echo.'
             % str(e).rstrip('.'))

    # ---------------------------------------------------------------------------------------- 4
    step('Home Assistant identity')
    have_name = adb.sh('cat /data/misc/echolocal/name 2>/dev/null')
    have_key = adb.sh('test -s /data/misc/echolocal/psk && echo yes') == 'yes'
    name, psk, key_file = None, None, None
    shown = None  # the name and key printed at the end, for adding the unit to Home Assistant
    if a.for_someone_else:
        note('gift install: no name or Home Assistant key is asked for or written')
    elif have_name and have_key:
        # Written by an early installer on Windows, in the Windows code page rather than
        # UTF-8: Home Assistant could not add the device. Read in that code page, and written again as
        # UTF-8 below, once the key is known to be good.
        rewrite = None
        if '�' in have_name:
            raw = adb.run('shell', 'cat /data/misc/echolocal/name').stdout.strip()
            try:
                raw.decode('utf-8')
            except UnicodeDecodeError:
                rewrite = readable_name(raw)
                have_name = rewrite
        note("keeping '%s' and its key: Home Assistant sees the same device" % have_name)
        key = adb.sh('cat /data/misc/echolocal/psk')
        if valid_api_key(key):
            key_file = a.key_file or os.path.join(unit, 'home-assistant.key')
            if not os.path.exists(key_file):
                write_private(key_file, key)
            shown = (have_name, key)
            if rewrite is not None:
                name, psk = rewrite, key
                note("the name was not saved as UTF-8; it is written again as '%s'" % name)
    else:
        note('%s has no Home Assistant identity yet' % a.serial)
        name = ask_name(a.name, 'Echo')
        key_file = a.key_file or os.path.join(unit, 'home-assistant.key')
        if os.path.exists(key_file):
            with open(key_file) as f:
                psk = f.read().strip()
            if not valid_api_key(psk):
                fail('the key in %s is not 32 bytes of base64' % key_file)
        else:
            psk = new_api_key()
            write_private(key_file, psk)
            note('new key written to %s; Home Assistant asks for it when the device is added' % key_file)
        note("will provision '%s'" % name)
        shown = (name, psk)
    models = None
    have_models = adb.sh('ls /data/misc/echolocal/models/*.tflite 2>/dev/null | wc -l') or '0'
    if int(have_models or 0) == 0:
        models = os.path.join(a.work, 'models')
        os.makedirs(models, exist_ok=True)
        words = [w.strip() for w in a.wake_words.split(',') if w.strip()]
        for w in words:
            tf = os.path.join(models, '%s.tflite' % w)
            js = os.path.join(models, '%s.json' % w)
            # A name with no checksum recorded for it would be a download nothing could vouch for.
            if '%s.tflite' % w not in MODEL_SHA256:
                fail("no wake word model '%s' is pinned here; --wake-words takes any of: %s"
                     % (w, ', '.join(sorted(n[:-7] for n in MODEL_SHA256 if n.endswith('.tflite')))))
            if w in EXTRA_MODELS:
                path, phrase = EXTRA_MODELS[w]
                download_checked('%s/%s' % (EXTRA_MODELS_REPO, path), tf, MODEL_SHA256['%s.tflite' % w])
                if not os.path.exists(js):
                    with open(js, 'w') as f:
                        json.dump({'wake_word': phrase, 'model': '%s.tflite' % w, 'trained_languages': ['en']}, f, indent=2)
            else:
                for ext, out in (('json', js), ('tflite', tf)):
                    download_checked('%s/%s.%s' % (MODELS_REPO, w, ext), out, MODEL_SHA256['%s.%s' % (w, ext)])
        keep_models = {'%s.%s' % (w, ext) for w in words for ext in ('tflite', 'json')}
        for stale in os.listdir(models):
            if stale not in keep_models and stale.endswith(('.tflite', '.json')):
                os.remove(os.path.join(models, stale))
        note('wake word models: %s' % ', '.join(words))
    else:
        note('%s wake word models already on the unit' % have_models)

    if a.dry_run:
        print('\nDry run: checks, backups and builds done; nothing written to %s.\n  boot image:      %s\n  root filesystem: %s' % (a.serial, image, rootfs))
        print('  Rescue Mode:     %s' % {'write': 'would be written to boot_b', 'keep': 'would be kept'}[rescue['action']])
        print('  Linux:           %s' % ('6.18 would be written on trial, with 6.1 as the way back' if image618
                                         else '6.1' if on_61 else "your own kernel"))
        return
    if not on_61:
        check_serial_access(must=False)

    # ---------------------------------------------------------------------------------------- 5
    step('boot image into the %s partition' % target)
    note('from here until the installer is done, leave the power and the USB cable connected')
    # The image goes into the store first and stays there: to-twrp and back-to-linux.sh use that copy.
    # TWRP's umask is 0 and adb push preserves world-writable modes unless tightened (#75).
    adb.sh('umask 022; mkdir -p %s %s; chmod 700 %s; chmod go-w /cache' % (stage, store, store))
    adb.push(image, store + '/linux.img')
    adb.sh('rm -f %s/boot-trial' % store)  # one of an earlier run would name another image
    adb.push(rel.busybox, stage + '/busybox')
    rescue_system = 'rescue system' in adb.sh(rescue_clear(bn + '/misc', bn + '/boot_b', store))
    if rescue_system:
        note('this unit has the rescue system in boot_b: it starts that until the install is complete')
    if not (rescue and rescue.get('pending')):
        # A test an earlier run asked for is not made now, unannounced: only a run that writes boot_b, or keeps an
        # image that is still to be tested, has one made.
        adb.sh('rm -f %s/%s' % (store, install_rescue.PROBE_FLAG))
    want = md5(image)
    got = adb.sh('chmod 755 %s/busybox; chmod 644 %s/linux.img; dd if=%s/linux.img of=%s/%s bs=1048576 2>/dev/null; sync; %s/busybox head -c %d %s/%s | md5sum'
                 % (stage, store, store, bn, target, stage, os.path.getsize(image), bn, target)).split(' ')[0]
    if got != want:
        fail('%s partition reads back %s, wanted %s. The TWRP backup is at %s.' % (target, got, want, recovery))
    note('written and read back, md5 %s' % got)
    adb.sh(rescue_hold(bn + '/misc', bn + '/boot_b', store))

    # ---------------------------------------------------------------------------------------- 6
    step('root filesystem into slot a')
    note('pushing the root filesystem (about 49 MB): roughly 1 to 3 minutes over USB, with no output until done')
    adb.push(rootfs, stage + '/rootfs.tar.gz')
    script = os.path.join(a.work, 'reverbox-slot.sh')
    with open(script, 'w', newline='\n') as f:
        f.write(SLOT_SCRIPT)
    adb.push(script, stage + '/slot.sh')
    os.remove(script)
    note('unpacking it into slot a: roughly 1 to 2 minutes, with no output until done')
    result = adb.sh('sh %s/slot.sh %s %s 2>&1' % (stage, stage, store))
    if 'slot a: ' not in result:
        fail('installing the slot failed: %s\nNothing else has changed yet; run the installer again to retry this step.' % result)
    note(result)
    # The way back to TWRP without a PC: the unit's own TWRP (its recovery backup, checked in step 2 not to
    # be a Linux image) and the script that undoes it.
    adb.push(recovery, store + '/twrp.img')
    if adb.sh('md5sum %s/twrp.img' % store).split(' ')[0] != md5(recovery):
        fail('the TWRP copy on the unit does not match %s' % recovery)
    adb.push(os.path.join(repo_root(), 'tools', 'linux', 'back-to-linux.sh'), store + '/back-to-linux.sh')
    adb.sh('chmod 644 %s/twrp.img; chmod 755 %s/back-to-linux.sh' % (store, store))
    note('TWRP copy kept on the unit (to-twrp puts it back; %s/back-to-linux.sh returns)' % store)

    # SSH keys and Wi-Fi go to userdata, where they outlast slots and updates.
    tmp = os.path.join(a.work, 'provision-' + a.serial)
    os.makedirs(tmp, exist_ok=True)

    def push_text(text, remote, mode='600'):
        local = os.path.join(tmp, os.path.basename(remote))
        with open(local, 'w', encoding='utf-8', newline='\n') as f:
            f.write(text)
        adb.push(local, remote)
        os.remove(local)
        adb.sh('chmod %s %s' % (mode, remote))

    adb.sh('mkdir -p /data/misc/echolocal/ssh; chmod 700 /data/misc/echolocal/ssh')
    if ssh_key:
        have = adb.sh('cat /data/misc/echolocal/ssh/authorized_keys /data/techo5-linux/ssh/authorized_keys 2>/dev/null')
        if ssh_key.split()[1] not in have:
            push_text('\n'.join(x for x in (have, ssh_key) if x) + '\n', '/data/misc/echolocal/ssh/authorized_keys')
        note('SSH key %s set; turn on the SSH switch in Home Assistant to use it' % os.path.basename(a.ssh_key))
    if wifi_conf:
        adb.sh('mkdir -p /data/techo5-linux')
        push_text(wifi_conf, '/data/techo5-linux/wifi.conf')
        note('Wi-Fi network written to the unit')
    if name:
        step("provisioning '%s'" % name)
        adb.sh('mkdir -p /data/misc/echolocal/models; chmod 700 /data/misc/echolocal')
        push_text(name, '/data/misc/echolocal/name')
        push_text(psk, '/data/misc/echolocal/psk')
    if a.for_someone_else:
        # An empty file in the state directory (layout.StateDir): the unit starts its own setup (first run).
        adb.sh('mkdir -p /data/misc/echolocal; chmod 700 /data/misc/echolocal')
        push_text('', FIRSTRUN_MARKER)
        # Nothing of the giver's stays. techo5-net uses a kept wpa_supplicant.conf as it is, and falls back to
        # Fire OS's saved network only when there is none, so a configuration with no network goes in.
        adb.sh('rm -f /data/misc/echolocal/name /data/misc/echolocal/psk /data/techo5-linux/wifi.conf')
        adb.sh('mkdir -p /data/techo5-linux')
        push_text(EMPTY_WIFI_CONF, '/data/techo5-linux/wpa_supplicant.conf')
        note('first-run marker written; the name, key and any saved network are cleared')
    if models:
        adb.sh('mkdir -p /data/misc/echolocal/models')
        for m in sorted(os.listdir(models)):
            adb.push(os.path.join(models, m), '/data/misc/echolocal/models/' + m)
        adb.sh('chmod 644 /data/misc/echolocal/models/*')
    os.rmdir(tmp)

    step('Rescue Mode')
    rescue = rescue_install(a, adb, rescue, unit, stage, store)

    # Only with Rescue Mode there: it is what brings 6.1 back.
    on_618 = False
    if image618 and rescue and rescue['state'] != 'failed':
        step('Linux 6.18')
        on_618 = put_on_trial(a, adb, image618, image, stage, store, bn + '/' + target)

    # ---------------------------------------------------------------------------------------- 7
    step('arming the Linux boot and rebooting')
    # No conv=notrunc: some Fire OS builds' dd refuse every conv option ("conv option disabled"), and a
    # block device is never truncated anyway. That refusal once left a count of 5 from earlier tries in
    # place, so the first boot went straight to rescue (techo5-dot#19). Read back, so it can't again.
    # The busybox pushed in step 5 does both the write and the read-back: Fire OS's own toolbox has a head
    # without -c and a dd that refuses conv= (techo5-dot#19).
    bb = stage + '/busybox'
    tries = adb.sh("printf 'TECHO5-TRIES 0 installed\\n' | %s dd of=%s/misc bs=512 seek=14 count=1 2>/dev/null; sync; "
                   "%s dd if=%s/misc bs=512 skip=14 count=1 2>/dev/null | %s tr -d '\\000' | %s head -n 1" % (bb, bn, bb, bn, bb, bb))
    if not tries.startswith('TECHO5-TRIES 0'):
        fail('the boot count in misc could not be reset (it reads %r). Everything else is installed, but the unit '
             'would stay in rescue on its next boot. It is still in recovery: run the installer again.' % tries)
    if rescue_system:
        asked = adb.sh(rescue_ask(bn + '/misc', bb + ' dd'))
        if asked != 'boot-recovery':
            fail('the bootloader message could not be written (it reads %r). Everything else is installed, but the '
                 'unit would start its rescue system. It is still in recovery: run the installer again.' % asked)
    adb.sh('rm -f %s/rootfs.tar.gz %s/busybox %s/slot.sh %s/step.sh %s/feed; sync' % ((stage,) * 5))
    if rescue and rescue['state'] == 'test' and a.for_someone_else:
        print('\n   The Echo restarts now. Leave it powered for five minutes before you unplug it. Rescue Mode is not tested')
        print('   yet: the test waits until the Echo has been set up.\n')
    elif rescue and rescue['state'] == 'test':
        print('\n   The Echo restarts now, and once more by itself to test Rescue Mode. %s' % (
            'Leave it powered: this' if on_61 else 'Leave the USB cable connected: this'))
        print('   computer %s. If the Echo stays dark for more than five minutes: pull the power plug,' % (
            'looks for it on the network' if on_61 else 'watches the test over it'))
        print('   hold Volume+ and plug it in again.\n')
    r = adb.reboot('recovery')
    if r is not None and r.returncode != 0:
        fail('adb reboot recovery failed (%s). The install is done; reboot the unit by hand (unplug the power and '
             'plug it back in), or run the installer again.' % (r.stderr or b'').decode('utf-8', 'replace').strip())

    # Linux 6.18 is offered once, after everything else; not for a gift, whose owner has nothing set up yet.
    later = not on_618 and not a.for_someone_else and bool(rel.rel.signed(KERNEL_618_ASSETS[board]))

    if on_61:
        seen_test = finish_without_console(a, ip, shown, key_file, rescue, unit)
        if on_618:
            print('\nThe Echo got Linux 6.18, on trial: it keeps it once it has started well. Should it not come up,')
            print('Rescue Mode puts Linux 6.1 back (unplug it and plug it in again if it stays dark).')
        if incomplete(rescue, seen_test):
            sys.exit(1)
        if later:
            print_later(a, ip, shown)
        return

    # The unit is found on its USB serial console by its own serial number and asked how the boot went:
    # that works whatever address DHCP hands Linux, and from TWRP, where no address was known at all.
    note("waiting for the unit's Linux console on USB")
    console = Console(a.serial, CONSOLE_DOT)
    query = ("echo slot=$(cat /run/techo5/slot 2>/dev/null); echo release=$(cat /etc/techo5-release 2>/dev/null); "
             "echo ip=$(ifconfig wlan0 2>/dev/null | sed -n 's/.*inet addr:\\([0-9.]*\\).*/\\1/p'); echo echod=$(pidof echod); "
             "echo tries=$(dd if=/dev/mmcblk0p8 bs=512 skip=14 count=1 2>/dev/null | tr -d '\\000')")
    healthy, stuck, said, told = False, False, '', ''
    start = time.time()
    deadline, ticked = start + 8 * 60, start
    seen = False  # whether the console answered at all
    while time.time() < deadline:
        out = console.run(query, 8)
        seen = seen or bool(out)
        if not out and time.time() - start >= 30:
            # Nothing from the console yet: say so now and then, and why, so the wait never reads as a hang.
            if time.time() - ticked >= 30:
                note('still waiting for the console (%d s of %d)' % (time.time() - start, 8 * 60))
                ticked = time.time()
            h = console.waiting_hint()
            if h and h != told:
                note(h)
                told = h
        if out:
            kv = dict(re.findall(r'^(\w+)=(.*)$', out, re.M))
            now = 'slot %s, %s, address %s, echod %s' % (kv.get('slot'), kv.get('release'), kv.get('ip') or 'none yet',
                                                         'running' if kv.get('echod') else 'not running')
            if now != said:
                note(now)
                said = now
            if kv.get('ip'):
                ip = kv['ip'].strip()
            if in_rescue(kv):
                stuck = True
                break
            # Healthy is the boot's own verdict: echod up for 90 s, and the try count back to 0.
            if 'healthy' in kv.get('tries', ''):
                healthy = True
                break
        time.sleep(5)
    if stuck:
        print()
        print('%s is in rescue: no slot booted, and the boot count has reached five (%s).' % (a.serial, kv.get('tries', '').strip()))
        print('Waiting longer would not help, so the wait stopped here. On the unit USB console, run reverbox-retry')
        print('to clear the count and try the slots again. To see what went wrong, read the boot crumbs with')
        print('tools/linux/readmisc.sh, which runs ON the Echo, through adb:')
        print('  adb push tools/linux/readmisc.sh /data/local/tmp/')
        print('  adb shell sh /data/local/tmp/readmisc.sh')
        sys.exit(1)
    seen_test = None
    if healthy and rescue and rescue['state'] == 'test' and not a.for_someone_else:
        seen_test, found = watch_test(console, rescue['id'], ip, shown, heard=True)
        ip = found or ip
    # No address from Fire OS or the console (a PC that never sees the console, a unit that had no Wi-Fi
    # address in Fire OS): look for it by its own name, as Home Assistant would.
    if not ip and shown and node_slug(shown[0]):
        host = node_slug(shown[0])
        note('looking for %s.local on the network' % host)
        deadline = time.time() + 90
        while time.time() < deadline:
            ip = find_on_network(host)
            if ip:
                note('found at %s' % ip)
                break
            time.sleep(5)
    up = False
    if ip:
        deadline = time.time() + 60
        up = api_port_open(ip)
        while not up and time.time() < deadline:
            time.sleep(5)
            up = api_port_open(ip)

    print()
    how_to_add(a, shown, key_file)
    if seen_test in ('gone', 'stuck'):
        print('Installed, and the first start was healthy. Then came the test of Rescue Mode.')
        rescue_report(a, rescue, unit, ip, seen_test)
        sys.exit(1)
    elif healthy and up:
        print("Done: %s is running Reverbox, healthy, and Home Assistant's API port answers at %s:6053."
              % (a.serial, ip))
        print('      SSH: switch it on in Home Assistant, then ssh root@%s (wifi-set, slotctl status, to-twrp)' % ip)
    elif up:
        print('%s answers at %s:6053, but the boot was not confirmed healthy (no console, or not within the wait).' % (a.serial, ip))
    elif healthy and not ip:
        print("Done: %s is running Reverbox and healthy; it isn't on Wi-Fi yet%s." % (
            a.serial, ', which is right for a gift: its owner gives it a network' if a.for_someone_else else
            ': hold its mute button for five seconds to give it a network over Bluetooth (Improv)'))
    elif not seen:
        # Nothing to go on is not a failure: the console never showed up on this PC, and the unit could not
        # be found on the network either.
        print("Rebooted. This PC never saw the unit's USB console%s, so the boot couldn't be checked from here." % (
            '' if a.for_someone_else else ' and could not find it on the network'))
        if a.for_someone_else:
            print("That's expected for a gift with no Wi-Fi. When its owner powers it on, it starts its own setup.")
        else:
            print('That alone is not a failure. Give it a few minutes and look for it in Home Assistant (Settings,')
            print('Devices & services, discovered). If it never shows up, the USB console or readmisc.sh shows why:')
            print('  adb push tools/linux/readmisc.sh /data/local/tmp/')
            print('  adb shell sh /data/local/tmp/readmisc.sh')
    else:
        print('Rebooted, but the unit was not confirmed up%s.' % (' (%s:6053 did not answer)' % ip if ip else ''))
        print('After five boots that never become healthy it stays in rescue (reverbox-retry tries again). The USB console')
        print('shows the boot and the crumbs. readmisc.sh runs ON the Echo, through adb (unit in TWRP or Fire OS):')
        print('  adb push tools/linux/readmisc.sh /data/local/tmp/')
        print('  adb shell sh /data/local/tmp/readmisc.sh')
        rescue_report(a, rescue, unit, ip, seen_test)
        sys.exit(1)
    rescue_report(a, rescue, unit, ip, seen_test, node_slug(shown[0]) if shown else '')
    if incomplete(rescue, seen_test):
        sys.exit(1)
    if later:
        print_later(a, ip, shown)


def print_later(a, ip, shown):
    """How a unit just installed gets the release's Linux 6.18 kernel."""
    host = node_slug(shown[0]) if shown else ''
    print('\nThe Echo runs Linux 6.1 now. For Linux 6.18, once Rescue Mode is ready and with the SSH switch on:\n    %s'
          % update_command(a, ip or (host + '.local' if host else '')))


if __name__ == '__main__':
    run_main(main)
