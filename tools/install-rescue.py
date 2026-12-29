#!/usr/bin/env python3
"""Put the rescue system built by tools/build-rescue.py into boot_b (p11) of an Echo 2nd gen (radar) that runs
Reverbox, over SSH, or take it out again. What it is for: docs/rescue.md. tools/install.py sets it up in
the same run as the rest; this is for adding it later, and for taking it out.

    python3 tools/install-rescue.py write  --serial <serial> --address <address> [--dry-run]
    python3 tools/install-rescue.py check  --serial <serial> --address <address>
    python3 tools/install-rescue.py arm    --serial <serial> --address <address> [--dry-run]
    python3 tools/install-rescue.py remove --serial <serial> --address <address> [--dry-run]
    python3 tools/install-rescue.py ensure --serial <serial> --address <address> [--force]

ensure  brings the unit's rescue system up to the release's: built here, written, tested on the unit (about 8
        minutes) and only then counted on. A current one is left alone; --force writes and tests it again.
write   saves p11 to backups/<serial>/, writes the image to p11 and reads it back; if that is not the image, what was
        there before goes back. The unit does not count on it yet: it starts as it always did.
check   whether that image has run on this unit since, and gone back to Reverbox. It leaves a mark for each, which only a
        real start can make, and every write gives the image an id of its own. How to start it once is in docs/rescue.md.
arm     makes the unit count on it, only with both marks: /store/techo5/rescue-fixed, last of all.
remove  the unit no longer counts on it, and what p11 held before (Fire OS's boot image) is put back from the backup.

--dry-run reads and checks everything and then names each write, in order, without making one, on the unit or here.

p11 is the only partition this writes: never p12, the loader's (expdb, lk, tee, preloader), or misc. While p11 is
written the unit does not count on it and the bootloader message asks for p12, so a power cut then starts Reverbox. The
unit is not restarted. With the rescue system in boot_b the unit no longer starts Fire OS.

Needs SSH to the unit: turn on its SSH switch in Home Assistant, with a key set.
"""
import argparse
import hashlib
import importlib.util
import io
import os
import re
import shlex
import subprocess
import sys
import tarfile
import tempfile
import time

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
from image import BOARD_NAMES, BOARD_TYPE_IDS  # noqa: E402
from reverboxlib import (Fail, default_dir, fail, hash_file, kept_file, need, note, run_main, ssh_command,  # noqa: E402
                         step, write_private)

_spec = importlib.util.spec_from_file_location('build_rescue', os.path.join(HERE, 'build-rescue.py'))
build_rescue = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(build_rescue)

P11 = '/dev/mmcblk0p11'
MISC = '/dev/mmcblk0p8'
SECTORS = build_rescue.MAX_SIZE // 512
S = '/store/techo5'
UNIT_SECRET_FILE = '/data/misc/echolocal/rescue-password'
RETURN_SCRIPT = os.path.join(HERE, 'linux', 'back-to-linux.sh')
# Where tools/install.py asks the unit to start a new image once by itself (rootfs/etc/techo5/boot.sh). It is for
# the image that was in p11 then, so every write of p11 takes it away.
PROBE_FLAG = 'rescue-probe'  # in the store
# How long ensure() waits for the unit to have tested the rescue system it wrote: a restart into it, its wait there
# and two healthy starts.
TEST_WAIT = 12 * 60

# The id field in an image's header: the SHA-1 of its contents, and 12 bytes behind it that nothing reads. write puts
# random ones there (tagged), so that the marks of an earlier write of the same image do not count for this one. The
# rescue system's breadcrumbs in misc name the whole field, as it starts and as it goes back to p12
# (tools/linux/init-rescue). Later starts leave the higher ones of an earlier start in place, so each is looked for by id.
ID = slice(576, 608)
SHA1 = slice(576, 596)
IDS = r'''
id=$(dd if=/dev/mmcblk0p11 bs=1 skip=576 count=32 2>/dev/null | od -An -v -tx1 | tr -d ' \n')
crumbs() { dd if=/dev/mmcblk0p8 bs=512 skip=384 count=32 2>/dev/null | tr -d '\000'; }
ran=$(crumbs | sed -n 's/^TECHO5-RESCUE 00 image \([0-9a-f]*\) started.*/\1/p')
back=$(crumbs | grep -c "^TECHO5-RESCUE [0-9][0-9] back to p12 from image $id ")
'''

# Amazon's idme values are in /proc/idme on Amazon's own kernel, and in the device tree on Linux 6.1.
SERIAL = r'''{ cat /proc/idme/serial || cat /proc/device-tree/idme/serial/value || sed -n 's/.*androidboot.serialno=\([^ ]*\).*/\1/p' /proc/cmdline; } 2>/dev/null | tr -d '\000\r\n' '''

PROBE = IDS + r'''
val() { tr -d '\000\r\n'; }
echo type=$({ cat /proc/idme/device_type_id || cat /proc/device-tree/idme/device_type_id/value; } 2>/dev/null | val)
echo serial=$(''' + SERIAL + r''')
echo slot=$(sed -n 's/.*androidboot.slot_suffix=\([^ ]*\).*/\1/p' /proc/cmdline)
echo linux=$(grep -c 'techo5\.' /proc/cmdline)
for n in 8 11 12; do echo p$n=$(sed -n 's/^PARTNAME=//p' /sys/class/block/mmcblk0p$n/uevent); done
echo sectors=$(cat /sys/class/block/mmcblk0p11/size)
echo message=$(dd if=/dev/mmcblk0p8 bs=32 count=1 2>/dev/null | tr -cd 'a-z-')
echo tries=$(dd if=/dev/mmcblk0p8 bs=512 skip=14 count=1 2>/dev/null | tr -d '\000')
echo store=$(grep -q '^/dev/mmcblk0p15 /store [^ ]* rw[ ,]' /proc/mounts && [ -e /store/techo5/.techo5-store ] && echo y)
echo data=$(grep -q '^/dev/mmcblk0p16 /data [^ ]* rw[ ,]' /proc/mounts && echo y)
echo free=$(df -k /store | awk 'END { print $(NF-2) }')
echo now=$(sha256sum < /dev/mmcblk0p11 | cut -d' ' -f1)
echo id=$id
echo ran=$ran
echo back=$back
echo fixed=$([ -e /store/techo5/rescue-fixed ] && echo y)
for f in WIFI_RAM_CODE_8163 WMT_SOC.cfg; do echo $f=$(sha256sum < /store/techo5/firmware/$f | cut -d' ' -f1); done
echo end=yes
'''

# Checks p11, the message and that the unit does not count on p11 once more in the same breath as it writes.
FLASH = r'''
sum() { head -c "$2" "$1" | sha256sum | cut -d' ' -f1; }
fresh() { sync; echo 3 > /proc/sys/vm/drop_caches 2>/dev/null; }
[ ! -e %(s)s/rescue-fixed ] || { echo "the unit still counts on p11; nothing was written to it"; exit 1; }
[ "$(sum %(p11)s %(full)d)" = %(was)s ] || { echo "p11 changed since it was read; nothing was written to it"; exit 1; }
[ "$(sum %(s)s/boot_b-prev.img %(full)d)" = %(was)s ] || { echo "the copy of p11 on the unit is not right; nothing was written to p11"; exit 1; }
[ "$(sum %(s)s/boot_b-next.img %(size)d)" = %(want)s ] || { echo "the image did not arrive whole; nothing was written to p11"; exit 1; }
[ "$(dd if=%(misc)s bs=32 count=1 2>/dev/null | tr -cd 'a-z-')" = boot-recovery ] || {
	echo "the bootloader message does not ask for p12; nothing was written to p11"; exit 1; }
dd if=%(s)s/boot_b-next.img of=%(p11)s bs=1048576 conv=notrunc 2>/dev/null
fresh
got=$(sum %(p11)s %(size)d)
if [ "$got" != %(want)s ]; then
	dd if=%(s)s/boot_b-prev.img of=%(p11)s bs=1048576 conv=notrunc 2>/dev/null
	fresh
	if [ "$(sum %(p11)s %(full)d)" = %(was)s ]; then echo "p11 read back wrong; what was there before is back"
	else echo "p11 read back wrong, and what was there before could not be put back; it is kept as %(s)s/boot_b-prev.img"; fi
	exit 1
fi
echo "p11 holds $got"
'''

ARM = IDS + r'''
[ -n "$id" ] && [ "$ran" = "$id" ] && [ "$back" -gt 0 ] || { echo "the image in p11 has not left its marks"; exit 1; }
echo $id > %(s)s/rescue-fixed.new && sync && mv -f %(s)s/rescue-fixed.new %(s)s/rescue-fixed && sync
'''


def _names(size=0, want='', was='', p11=P11, store=S, misc=MISC):
    return dict(p11=p11, misc=misc, s=store, full=build_rescue.MAX_SIZE, size=size, want=want, was=was,
                unit_file=UNIT_SECRET_FILE, flag=PROBE_FLAG)


def on_unit(serial, steps):
    """The steps, each of which first makes sure once more that it runs on that unit: the address may be another's by now."""
    same = '[ "$(%s)" = %s ] || { echo "another unit answers at this address now; nothing was written to it"; exit 1; }\n' % (
        SERIAL, shlex.quote(serial))
    return [(what, same + command, fed) for what, command, fed in steps]


def drop_step():
    """After a step that failed: the image is not left in the store. The copy of p11 is, which may be needed."""
    return ('remove %s/boot_b-next.img' % S, 'rm -f %s/boot_b-next.img && sync' % S, None)


def flash_steps(size, want, was, p11=P11, store=S, misc=MISC):
    """Every write to the unit that puts an image into p11, in order: (what it does, the command, what it is fed). The
    paths are the unit's as it runs Reverbox; tools/install.py gives TWRP's."""
    n = _names(size, want, was, p11, store, misc)
    return [
        ('remove %(s)s/rescue-fixed, if it is there: the unit no longer counts on p11' % n,
         'rm -f %(s)s/rescue-fixed %(s)s/%(flag)s && sync && [ ! -e %(s)s/rescue-fixed ]' % n, None),
        ('store the image as %(s)s/boot_b-next.img (%(size)d bytes)' % n,
         'umask 077; cat > %(s)s/boot_b-next.img && sync' % n, 'image'),
        ('copy p11 as it is to %(s)s/boot_b-prev.img (%(full)d bytes)' % n,
         'umask 077; cat %(p11)s > %(s)s/boot_b-prev.img && sync' % n, None),
        ('write the image to %(p11)s (boot_b) and read it back; if it is not right, put the copy back' % n, FLASH % n, None),
        ('remove %(s)s/boot_b-next.img and %(s)s/boot_b-prev.img' % n,
         'rm -f %(s)s/boot_b-next.img %(s)s/boot_b-prev.img && sync' % n, None),
    ]


def arm_steps():
    n = _names()
    return [
        ("store the rescue network's password as %(unit_file)s, for root alone" % n,
         'umask 077; mkdir -p /data/misc/echolocal; f=%(unit_file)s; cat > $f.new && mv -f $f.new $f && sync' % n,
         'password'),
        ('put the current back-to-linux.sh in place of %(s)s/back-to-linux.sh: an older one does not know the rescue system' % n,
         'f=%(s)s/back-to-linux.sh; cat > $f.new && chmod 755 $f.new && mv -f $f.new $f && sync' % n, 'script'),
        ('create %(s)s/rescue-fixed: from the next healthy start on, the unit counts on p11' % n, ARM % n, None),
    ]


def cleanup_steps():
    n = _names()
    return [
        ('remove %(unit_file)s and %(s)s/rescue-wifi.conf, the copies made for the rescue system' % n,
         'rm -f %(unit_file)s %(s)s/rescue-wifi.conf && sync' % n, None),
    ]


class Unit:
    """The unit, over SSH."""

    def __init__(self, ssh, address, options=()):
        self.ssh = ssh_command(ssh, options) + ['-o', 'ConnectTimeout=10', 'root@' + address]

    def run(self, command, stdin=b''):
        r = subprocess.run(self.ssh + [command], input=stdin, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
        return r.returncode, r.stdout.decode('utf-8', 'replace').strip()

    def read(self, command):
        """(exit code, standard output as bytes)."""
        r = subprocess.run(self.ssh + [command], stdout=subprocess.PIPE, stderr=subprocess.DEVNULL)
        return r.returncode, r.stdout

    def save(self, path, out):
        fd = os.open(out, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)  # it may be an image with a password in it
        with os.fdopen(fd, 'wb') as f:
            return subprocess.run(self.ssh + ['cat ' + path], stdout=f, stderr=subprocess.DEVNULL).returncode


def probe(unit, serial):
    """Reads the unit, and stops unless it is this unit of this board with the partitions this is about."""
    rc, out = unit.run(PROBE)
    kv = dict(line.split('=', 1) for line in out.splitlines() if '=' in line)
    if rc != 0 or kv.get('end') != 'yes':
        fail('could not read the unit over SSH (%s)' % (out.splitlines()[-1] if out else 'no output'))
    board = BOARD_TYPE_IDS.get(kv['type'])
    if board != build_rescue.BOARD:
        fail('this is %s, and the rescue system is for the %s only' % (
            BOARD_NAMES.get(board, "a device of type '%s'" % kv['type']), BOARD_NAMES[build_rescue.BOARD]))
    if kv['serial'].upper() != serial.upper():
        fail('this unit has another serial number than --serial; check --address')
    if kv['linux'] == '0':
        fail('the unit does not run Reverbox from its recovery partition')
    if (kv['p8'], kv['p11'], kv['p12']) != ('misc', 'boot_b', 'recovery') or kv['sectors'] != str(SECTORS):
        fail("the unit's partitions are not the ones this board has (p8 %s, p11 %s of %s sectors, p12 %s)" % (
            kv['p8'], kv['p11'], kv['sectors'], kv['p12']))
    if kv['slot'] != '_b':
        fail("the loader's current slot is '%s', not _b: with nothing to ask for recovery the unit would start boot_a, "
             'not the rescue system' % kv['slot'])
    # A mount point can be listed more than once (the store is bind-mounted into the slot too), so these are not counted.
    if kv['store'] != 'y' or kv['data'] != 'y':
        fail("the unit's store or userdata is not mounted")
    if not re.fullmatch('[0-9a-f]{64}', kv['now']) or not re.fullmatch('[0-9a-f]{64}', kv['id']):
        fail('p11 could not be read')
    return kv


def check_healthy(kv):
    """A power cut while p11 is written has to start p12, which is what the message says once a start was healthy."""
    if kv['message'] != 'boot-recovery' or 'healthy' not in kv['tries']:
        fail('the unit has not reported itself healthy since it was started; wait two minutes and try again')


def check_room(kv):
    if int(kv['free']) < 40 * 1024:
        fail('the store has %s KB free, and this needs 40 MB for a while' % kv['free'])


def save_p11(unit, folder, was, dry_run):
    """p11 as it is, in the unit's backup folder under its contents' name, unless a backup there is the same."""
    for name in backups_of_p11(folder):
        if hash_file(os.path.join(folder, name)) == was:
            note("the Echo's second boot image is saved already: %s" % name)
            return
    out = os.path.join(folder, 'boot_b-%s.img' % was[:12])
    if dry_run:
        note('here: save p11 as %s and compare it' % os.path.basename(out))
        return
    os.makedirs(folder, exist_ok=True)
    try:
        if unit.save(P11, out + '.part') != 0 or hash_file(out + '.part') != was:
            fail("the Echo's second boot image could not be saved whole (boot_b); nothing was written to the unit")
        os.replace(out + '.part', out)
    finally:
        if os.path.exists(out + '.part'):
            os.remove(out + '.part')
    note("saved the Echo's second boot image: %s" % os.path.basename(out))


def backups_of_p11(folder):
    names = sorted(os.listdir(folder)) if os.path.isdir(folder) else []
    return [n for n in names if re.fullmatch(r'boot_b(-[0-9a-f]{12})?\.img', n)]


def read_backup(path):
    """What p11 held before: the whole partition, with a boot image in it that is not a rescue system."""
    with open(path, 'rb') as f:
        data = f.read(build_rescue.MAX_SIZE + 1)
    if len(data) != build_rescue.MAX_SIZE or not data.startswith(b'ANDROID!'):
        fail('%s is not a copy of boot_b with a boot image in it' % path)
    if data[48:64].rstrip(b'\0') == build_rescue.MARK:
        fail('%s is a rescue system itself, not what was there before' % path)
    return data


def find_backup(folder):
    good = {}
    for name in backups_of_p11(folder):
        with open(os.path.join(folder, name), 'rb') as f:
            if f.read(64)[48:].rstrip(b'\0') != build_rescue.MARK:
                good.setdefault(hash_file(os.path.join(folder, name)), name)
    if len(good) != 1:
        fail('%s in %s; say which with --boot-b' % ('there are several different backups of boot_b' if good else
                                                    'there is no backup of boot_b', folder))
    return os.path.join(folder, *good.values())


def perform(unit, serial, steps, feed, dry_run):
    step('what would be written' if dry_run else 'writing')
    for i, (what, command, fed) in enumerate(on_unit(serial, steps), 1):
        note('%d. %s' % (i, what))
        if dry_run:
            continue
        rc, out = unit.run(command, feed[fed] if fed else b'')
        if rc != 0:
            if 'image' in feed and unit.run(on_unit(serial, [drop_step()])[0][1])[0] != 0:
                note('%s/boot_b-next.img may still be on the unit; the next write or remove replaces it' % S)
            fail('step %d failed: %s' % (i, out or 'no output'))
    if dry_run:
        print('Dry run: nothing was written.')
    return not dry_run


def read_rescue(path):
    """(its bytes, its files), once it has been found whole."""
    if not os.path.exists(path):
        fail('no rescue image at %s (tools/build-rescue.py builds it)' % path)
    kernel, files = build_rescue.read_image(path)
    with open(path, 'rb') as f:
        data = f.read()
    linux = '3.18' if build_rescue.KERNEL_LINE in build_rescue.unpacked_kernel(kernel) else '6.1'
    note('%s, Linux %s, sha256 %s' % (os.path.basename(path), linux, hashlib.sha256(data).hexdigest()))
    return data, files


def tagged(data):
    """The image with an id of its own."""
    return data[:SHA1.stop] + os.urandom(ID.stop - SHA1.stop) + data[ID.stop:]


def write(unit, a):
    step('image')
    data, files = read_rescue(a.image)
    data = tagged(data)
    step('checking the unit')
    kv = probe(unit, a.serial)
    check_healthy(kv)
    check_room(kv)
    for name in build_rescue.FIRMWARE:
        if kv[name] != hashlib.sha256(files['usr/share/techo5/firmware/' + name][1]).hexdigest():
            fail('the image carries another %s than the unit uses: it was built for another unit' % name)
    note('p11 holds %s now' % kv['now'])
    save_p11(unit, a.folder, kv['now'], a.dry_run)
    if perform(unit, kv['serial'], flash_steps(len(data), hashlib.sha256(data).hexdigest(), kv['now']), {'image': data}, a.dry_run):
        print('Done: the rescue system is in boot_b, and the unit does not count on it yet. Start it once\n'
              '(docs/rescue.md, "Installing it"), then run check and arm.')


def check_mark(unit, a):
    """That p11 holds the image, and that it has started on this unit since it was written and gone back to p12. Returns
    (the probe, the image's files)."""
    step('image')
    data, files = read_rescue(a.image)
    step('checking the unit')
    kv = probe(unit, a.serial)
    if kv['id'][:40] != data[SHA1].hex():
        fail('p11 does not hold this image; run write first')
    if kv['ran'] != kv['id']:
        fail('%s: it has not started on this unit since it was written' % (
            'the mark in misc is from another write or image' if kv['ran'] else 'there is no mark of a rescue system in misc'))
    if kv['back'] == '0':
        fail('the image in p11 has started, but has not gone back to Reverbox by itself; start it once more')
    note('the image in p11 has started on this unit and gone back to Reverbox')
    return kv, files


def check(unit, a):
    kv, _ = check_mark(unit, a)
    print('The rescue system works, and the unit %s.' % (
        'counts on it' if kv['fixed'] else 'does not count on it yet: run arm'))


def arm(unit, a):
    kv, files = check_mark(unit, a)
    check_healthy(kv)
    with open(RETURN_SCRIPT, 'rb') as f:
        script = f.read().replace(b'\r\n', b'\n')
    if perform(unit, kv['serial'], arm_steps(), {'password': files[build_rescue.PASSWORD_FILE][1], 'script': script}, a.dry_run):
        print('Done: the unit counts on the rescue system. The password of its Wi-Fi network is on the unit, in\n'
              '%s, and in the file tools/build-rescue.py wrote on the computer that built it.' % UNIT_SECRET_FILE)


def remove(unit, a):
    step('backup')
    path = a.boot_b or find_backup(a.folder)
    data = read_backup(path)
    want = hashlib.sha256(data).hexdigest()
    note('%s, sha256 %s' % (os.path.basename(path), want))
    step('checking the unit')
    kv = probe(unit, a.serial)
    check_healthy(kv)
    check_room(kv)
    steps = flash_steps(len(data), want, kv['now'])
    if kv['now'] == want:
        note('p11 holds that already')
        steps = steps[:1]
    if perform(unit, kv['serial'], steps + cleanup_steps(), {'image': data}, a.dry_run):
        print('Done: the rescue system is gone, and boot_b holds what it held before.')


def read_firmware(unit, folder):
    """The unit's own Wi-Fi firmware, from its store into folder, as {name: bytes} (build_rescue.firmware_files)."""
    rc, data = unit.read('tar -C %s/firmware -cf - .' % S)
    if rc != 0:
        fail("the unit's Wi-Fi firmware could not be read from %s/firmware" % S)
    os.makedirs(folder, exist_ok=True)
    with tarfile.open(fileobj=io.BytesIO(data)) as t:
        for m in t:
            name = os.path.basename(m.name)
            if m.isfile() and re.match(r'^[A-Za-z0-9._-]+$', name):
                with open(os.path.join(folder, name), 'wb') as f:
                    f.write(t.extractfile(m).read())
    return build_rescue.firmware_files(folder)


def wait_for_test(unit, image_id):
    """Restarts the unit, which tests the image in p11 after its next healthy start, and waits for its verdict."""
    unit.run('sync; (sleep 2; reboot) >/dev/null 2>&1 &')
    note('the unit restarts, tests the rescue system and comes back by itself: about 8 minutes. Leave it powered.')
    deadline = time.time() + TEST_WAIT
    while time.time() < deadline:
        time.sleep(15)
        rc, out = unit.run('echo fixed=$(cat %s/rescue-fixed 2>/dev/null); echo probe=$(cat %s/%s 2>/dev/null)'
                           % (S, S, PROBE_FLAG))
        if rc != 0:
            continue
        if 'fixed=' + image_id in out.split():
            return
        if 'probe=failed' in out:
            fail('the rescue system did not pass its test on this unit')
    fail('the unit did not report the test of the rescue system as passed within %d minutes' % (TEST_WAIT // 60))


def ensure(unit, serial, folder, rel, work, force=False):
    """Makes sure the unit counts on the release's rescue system (rel: image.ReverboxRelease) before anything is
    written that relies on it. One that is current is left alone, unless force says to write it again; a missing or
    older one is written, tested on the unit and only then counted on. folder: the unit's backup folder. Returns
    whether it wrote one."""
    kv = probe(unit, serial)
    check_healthy(kv)
    files = rel.rescue_files(build_rescue.BOARD)
    if not files:
        fail('release %s has no Rescue Mode files' % rel.version)
    kernel = build_rescue.check_kernel(files[0])
    program = build_rescue.check_program(files[1])
    header = os.path.join(folder, 'recovery.img')
    build_rescue.check_header_image(header)
    build_rescue.check_password_file(os.path.join(folder, 'rescue-password.txt'))
    os.makedirs(work, exist_ok=True)
    with tempfile.TemporaryDirectory(dir=work) as tmp:  # the images in it carry the password
        firmware = read_firmware(unit, os.path.join(tmp, 'firmware'))
        old, old_files = os.path.join(tmp, 'boot_b.img'), None
        if unit.save(P11, old) != 0 or hash_file(old) != kv['now']:
            fail("the unit's second boot image could not be read (boot_b)")
        with open(old, 'rb') as f:
            marked = f.read(64)[48:].rstrip(b'\0') == build_rescue.MARK
        if marked:
            try:
                old_files = build_rescue.read_image(old)[1]
            except Fail as e:
                note('the rescue system on this unit is damaged (%s)' % e)
        # An owner who noted the password down keeps it when the image is renewed.
        password = (old_files[build_rescue.PASSWORD_FILE][1].decode().strip() if old_files
                    else build_rescue.new_password())
        name = (old_files[build_rescue.NAME_FILE][1].decode().strip()
                if old_files and build_rescue.NAME_FILE in old_files else None)
        new = os.path.join(tmp, 'rescue.img')
        build_rescue.build_unit_image(header, kernel, program, firmware, rel, new, password, None, name)
        current = bool(old_files and kv['fixed'] and build_rescue.same_system(old, new))
        if current and not force:
            note('Rescue Mode: the one on this unit is current')
            return False
        note('Rescue Mode: %s; it is written and tested before anything else' % (
            'the one on this unit is current, and is written again as asked' if current
            else 'the one on this unit is older than the release\'s' if old_files else 'not on this unit yet'))
        rc, _ = unit.run('grep -q rescue-probe /etc/techo5/boot.sh')
        if rc != 0:
            fail("the unit's system is too old to test a rescue system: update it in Home Assistant first")
        check_room(kv)
        with open(new, 'rb') as f:
            data = tagged(f.read())
    save_p11(unit, folder, kv['now'], False)
    image_id = data[ID].hex()
    with open(RETURN_SCRIPT, 'rb') as f:
        script = f.read().replace(b'\r\n', b'\n')
    # Without rescue-fixed (flash_steps takes it away): the unit counts on the image only once it has passed its test.
    test = ('ask the unit to test it at its next healthy start',
            'f=%s/%s; cat > $f.new && mv -f $f.new $f && sync' % (S, PROBE_FLAG), 'probe')
    steps = flash_steps(len(data), hashlib.sha256(data).hexdigest(), kv['now']) + arm_steps()[:2] + [test]
    perform(unit, kv['serial'], steps, {'image': data, 'password': (password + '\n').encode(), 'script': script,
                                        'probe': ('pending %s\n' % image_id).encode()}, False)
    write_private(os.path.join(folder, 'reverbox-rescue.img'), data)
    write_private(os.path.join(folder, 'rescue-password.txt'), (password + '\n').encode())
    note('its password is in %s' % os.path.join(folder, 'rescue-password.txt'))
    wait_for_test(unit, image_id)
    note('Rescue Mode: passed its test; the unit counts on it')
    return True


def ensure_from_release(unit, a):
    """ensure() as a command: brings the unit's Rescue Mode up to the release's, with --force even one that is."""
    header = os.path.join(a.folder, 'recovery.img')
    if not os.path.exists(header):
        fail('no TWRP backup at %s: take one with tools/backup.py first' % header)
    os.makedirs(a.work, exist_ok=True)
    rel = build_rescue.ReverboxRelease(a.work, a.release, build_rescue.BOARD)
    note('Reverbox %s: rescue packages checked' % rel.version)
    step('Rescue Mode')
    wrote = ensure(unit, a.serial, a.folder, rel, a.work, a.force)
    print('Done: the unit counts on the rescue system of Reverbox %s%s.' % (rel.version, '' if wrote else ' already'))


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument('action', choices=('write', 'check', 'arm', 'remove', 'ensure'))
    ap.add_argument('--serial', required=True, help="the unit's serial number, compared with the unit's own")
    ap.add_argument('--address', required=True, help="the unit's address on your network")
    ap.add_argument('--backups', default=default_dir('BACKUPS', 'backups'))
    ap.add_argument('--image', help='default: <backups>/<serial>/reverbox-rescue.img (or techo5-rescue.img, its earlier name)')
    ap.add_argument('--boot-b', help='for remove: what goes back into boot_b (default: the backup in <backups>/<serial>)')
    ap.add_argument('--dry-run', action='store_true', help='check everything and name each write, without making one')
    ap.add_argument('--ssh', default='ssh')
    ap.add_argument('--ssh-option', action='append', default=[], metavar='KEY=VALUE',
                    help="a further ssh setting, as in ssh's own configuration; may be given more than once")
    ap.add_argument('--force', action='store_true', help='for ensure: write it again even when the one there is current')
    ap.add_argument('--release', default='latest', help='for ensure: a release tag (vX.Y.Z), or latest')
    ap.add_argument('--work', default=default_dir('WORK', 'build'), help='for ensure: where downloads go')
    a = ap.parse_args()
    a.folder = os.path.join(a.backups, a.serial)
    a.image = a.image or kept_file(a.folder, 'reverbox-rescue.img', 'techo5-rescue.img')
    need(a.ssh, 'an OpenSSH client (built into Windows 10 and later, Linux and macOS)')
    if a.force and a.action != 'ensure':
        fail('--force goes with ensure')
    if a.action == 'ensure' and a.dry_run:
        fail('ensure has no --dry-run')
    {'write': write, 'check': check, 'arm': arm, 'remove': remove, 'ensure': ensure_from_release}[a.action](
        Unit(a.ssh, a.address, a.ssh_option), a)


if __name__ == '__main__':
    run_main(main)
