#!/usr/bin/env python3
"""Rebuild an Echo's boot image (kernel + initramfs) and put it in the recovery partition of a unit already
running Reverbox, over SSH.

    python3 tools/update-boot.py --serial <serial> --address <address>
    python3 tools/update-boot.py --serial <serial> --address <address> --kernel build/kernel-61/reverbox-kernel-61.zImage-dtb

Home Assistant updates carry the root filesystem only; the boot image is built per unit from its own
recovery backup (kept by the installer) and is never published. This is how a new kernel or rescue
environment reaches a unit without going back through Fire OS or TWRP. By default the kernel (Linux 6.18,
tools/linux/build-kernel-61.sh --linux-618) and the rescue packages come from the signed release, whichever
kernel the unit runs now; --linux-61 is the way back to Linux 6.1.

Linux 6.18 goes onto a unit only when it counts on the release's rescue system (docs/rescue.md), which stays on
Linux 6.1. A missing or older one is written and tested on the unit in the same run, and only after that test
has passed is Linux 6.18 written. The way back to 6.1 asks for nothing of the kind.

The previous image stays in the store as linux-prev.img, and linux.img (what back-to-linux.sh and to-twrp
use) is only replaced once the new image has booted healthy. Needs SSH to the unit: turn on its SSH switch
in Home Assistant, with a key set. Windows, Linux and macOS alike; needs Python 3 and ssh.

If the new image does not come up: when its kernel boots but the system does not, the unit stays in the
new image's rescue environment after five tries (USB console, SSH). When the kernel itself does not boot
there is no rescue, because the rescue environment is in the same image. The way back is then the unit's
own TWRP: hold Volume-Down while powering on for fastboot, `fastboot flash recovery
backups/<serial>/recovery.img`, let it boot TWRP, and `adb shell sh /cache/techo5/back-to-linux.sh` puts
back the last image that booted healthy.

A unit with the rescue system in boot_b (docs/rescue.md) needs none of that: the new image is on
trial there, and the rescue system puts linux-prev.img back when it does not come up, or when the power went
while it was being written.

--probe-618 tries the Linux 6.18 probe kernel (build-kernel-61.sh --linux-618 --probe, docs/building.md) on a
unit that runs 6.1 and has the rescue system: the image gets the probe's init, which feeds the watchdog and keeps
the kernel log on userdata, linux.img stays the 6.1 image, and the image stays on trial, so that the rescue system
puts 6.1 back when a later start fails twice.
"""
import argparse
import hashlib
import importlib.util
import os
import re
import subprocess
import sys
import time

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from reverboxlib import (Fail, default_dir, fail, head_is_android, md5, need, note, run_main, ssh_command,  # noqa: E402
                         step)
from image import (BOARD_TYPE_IDS, KERNEL_61_VERSIONS, ReverboxRelease, build_boot_image,  # noqa: E402
                   is_linux_image, kernel_board, kernel_is_61, kernel_is_618, kernel_is_probe)

_spec = importlib.util.spec_from_file_location('install_rescue', os.path.join(os.path.dirname(os.path.abspath(__file__)),
                                                                             'install-rescue.py'))
install_rescue = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(install_rescue)


# What writes the image on the unit. With the rescue system in boot_b (docs/rescue.md; the rule is
# tools/linux/init's, and the store is there, since the image has just been put into it) an empty bootloader
# message starts that: so the message is cleared before the first byte goes to p12, and asks for p12 again only once
# what is there has been read back. The image is then on trial, and the rescue system puts linux-prev.img back if it
# does not come up. The order is the rescue system's own: the way back, the image's name, the count, the message, p12.
# Everywhere else an empty message would start Fire OS, and nothing about it changes.
FLASH = r'''set -e
S=/store/techo5
[ "$(md5sum < $S/linux-next.img | cut -d" " -f1)" = %(w)s ] || { echo "transfer mismatch"; exit 1; }
P11=/dev/mmcblk0p11
[ -b $P11 ] || mknod -m 600 $P11 b 179 11 2>/dev/null || true
if ! { [ "$(dd if=$P11 bs=8 count=1 2>/dev/null | tr -d '\000')" = 'ANDROID!' ] &&
	[ "$(dd if=$P11 bs=1 skip=48 count=16 2>/dev/null | tr -d '\000')" = TECHO5-RESCUE-1 ] && [ -e $S/rescue-fixed ]; }; then
	cp -f $S/linux.img $S/linux-prev.img
	dd if=$S/linux-next.img of=/dev/mmcblk0p12 bs=1048576 2>/dev/null
	sync
	got=$(head -c %(n)d /dev/mmcblk0p12 | md5sum | cut -d" " -f1)
	[ "$got" = %(w)s ] || { dd if=$S/linux-prev.img of=/dev/mmcblk0p12 bs=1048576 2>/dev/null; sync; echo "read back $got; previous image restored"; exit 1; }
	echo "flashed $got"
	exit 0
fi
MISC=/dev/mmcblk0p8
# What p12 holds, from the flash and not from memory.
p12_sum() {
	sync
	{ echo 3 > /proc/sys/vm/drop_caches; } 2>/dev/null || true
	head -c $1 /dev/mmcblk0p12 | md5sum | cut -d" " -f1
}
ask_for_p12() {
	printf boot-recovery | dd of=$MISC bs=32 count=1 conv=notrunc,sync 2>/dev/null
	sync
}
# A start that is not healthy yet must not ask for p12 in the middle of this (rescue_healthy in etc/techo5/boot.sh).
mkdir -p /run/techo5
: > /run/techo5/rescue-now
trap 'rm -f /run/techo5/rescue-now $S/linux-prev.img.new' EXIT
cp -f $S/linux.img $S/linux-prev.img.new || { echo "no room in the store for the way back; p12 was not touched"; exit 1; }
sync
cmp -s $S/linux.img $S/linux-prev.img.new || { echo "the copy of linux.img is not the same; p12 was not touched"; exit 1; }
mv -f $S/linux-prev.img.new $S/linux-prev.img
sync
echo %(sha)s > $S/boot-trial.new
mv -f $S/boot-trial.new $S/boot-trial
sync
printf 'TECHO5-RETURN 0 on trial\n' | dd of=$MISC bs=512 seek=15 count=1 conv=notrunc,sync 2>/dev/null
sync
dd if=/dev/zero of=$MISC bs=32 count=1 conv=notrunc 2>/dev/null
sync
[ -z "$(dd if=$MISC bs=32 count=1 2>/dev/null | tr -d '\000')" ] || { echo "the bootloader message could not be cleared; p12 was not touched"; exit 1; }
dd if=$S/linux-next.img of=/dev/mmcblk0p12 bs=1048576 2>/dev/null || true
got=$(p12_sum %(n)d)
if [ "$got" = %(w)s ]; then
	ask_for_p12
	echo "flashed $got, on trial"
	exit 0
fi
dd if=$S/linux-prev.img of=/dev/mmcblk0p12 bs=1048576 2>/dev/null || true
if [ "$(p12_sum $(stat -c %%s $S/linux-prev.img))" = "$(md5sum < $S/linux-prev.img | cut -d" " -f1)" ]; then
	rm -f $S/boot-trial
	sync
	ask_for_p12
	echo "read back $got; previous image restored"
else
	echo "read back $got, and the previous image could not be put back either; the next start is the rescue system"
fi
exit 1
'''


# Whether the unit can take a probe image back by itself: the rescue system counted on (as in FLASH) and a last good
# image to put back.
PROBE_READY = r'''S=/store/techo5
P11=/dev/mmcblk0p11
[ -b $P11 ] || mknod -m 600 $P11 b 179 11 2>/dev/null || true
[ "$(dd if=$P11 bs=8 count=1 2>/dev/null | tr -d '\000')" = 'ANDROID!' ] &&
	[ "$(dd if=$P11 bs=1 skip=48 count=16 2>/dev/null | tr -d '\000')" = TECHO5-RESCUE-1 ] &&
	[ -e $S/rescue-fixed ] && [ -s $S/linux.img ] && echo probe-ready'''
# The probe's helper notes the image as on trial again after each healthy start; this makes sure of it right away.
PROBE_TRIAL = r'''S=/store/techo5
[ -e $S/boot-trial ] || { echo probe > $S/boot-trial.new && mv -f $S/boot-trial.new $S/boot-trial; }
sync
[ -s $S/boot-trial ] && [ -s $S/linux-prev.img ] && echo probe-on-trial'''


def flash_command(image):
    """The shell command that writes image, already on the unit as linux-next.img, to p12."""
    with open(image, 'rb') as f:
        sha = hashlib.sha256(f.read()).hexdigest()
    return FLASH % {'w': md5(image), 'n': os.path.getsize(image), 'sha': sha}


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument('--serial', required=True)
    ap.add_argument('--address', required=True, help="the unit's address on your network")
    ap.add_argument('--kernel', help="a kernel you built (tools/linux/build-kernel-61.sh) instead of the release's")
    ap.add_argument('--no-bluetooth-kernel', action='store_true', help="keep the kernel from the unit's recovery backup")
    ap.add_argument('--linux-61', action='store_true', help="the release's Linux 6.1 kernel: the way back from 6.18")
    ap.add_argument('--probe-618', action='store_true', help="try the Linux 6.18 probe kernel given with --kernel; "
                    "linux.img stays the 6.1 image, and the image stays on trial")
    ap.add_argument('--release', default='latest', help="a release tag (vX.Y.Z), or latest")
    ap.add_argument('--backups', default=default_dir('BACKUPS', 'backups'))
    ap.add_argument('--work', default=default_dir('WORK', 'build'))
    ap.add_argument('--ssh', default='ssh')
    ap.add_argument('--ssh-option', action='append', default=[], metavar='KEY=VALUE',
                    help="a further ssh setting, as in ssh's own configuration; may be given more than once")
    a = ap.parse_args()
    need(a.ssh, 'an OpenSSH client (built into Windows 10 and later, Linux and macOS)')

    unit = os.path.join(a.backups, a.serial)
    os.makedirs(a.work, exist_ok=True)
    image = os.path.join(unit, 'reverbox-linux-next.img')

    target = 'root@' + a.address
    ssh = ssh_command(a.ssh, a.ssh_option) + ['-o', 'ConnectTimeout=10', target]

    def remote(command):
        r = subprocess.run(ssh + [command], stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
        return r.returncode, r.stdout.decode('utf-8', 'replace').strip()

    # Another board's kernel has other device trees: on a unit it was not built for, it would not come up, if
    # at all, and a kernel that does not boot leaves no rescue to reach. So the board is read before anything
    # is built, and an id that is empty or not this board's is refused, not guessed.
    # The 3.18 kernels have the vendor idme in /proc; LibreEcho's 6.1 has it in the device tree.
    rc, out = remote("echo type=$({ cat /proc/idme/device_type_id || cat /proc/device-tree/idme/device_type_id/value; } "
                     "2>/dev/null | tr -d '\\000'); "
                     "echo release=$(uname -r)")
    m = re.search(r'^type=(\S*)$', out, re.M)
    if rc != 0 or not m:
        fail('could not read the board over SSH from %s (%s); nothing was flashed' % (a.address, out or 'no output'))
    type_id = m.group(1)
    board = BOARD_TYPE_IDS.get(type_id)
    if not board:
        fail("%s reports device type id '%s', not an Echo 2nd gen (radar); nothing was flashed" % (a.address, type_id))
    if a.linux_61 and (a.kernel or a.no_bluetooth_kernel):
        fail("--linux-61 chooses the release's kernel; leave out --kernel and --no-bluetooth-kernel")
    r = re.search(r'^release=(\S*)$', out, re.M)
    # uname -r: 6.1.178-techo5-radar, with a + after it when built from a tree without a release tag. 6.18 has the
    # same local version (6.18.71-techo5-radar, the probe's -techo5-radar-probe).
    ours = bool(r and KERNEL_61_VERSIONS[board] in r.group(1))  # one of the release's kernels, 6.1 or 6.18
    on61 = ours and r.group(1).startswith('6.1.')
    if a.probe_618:
        if not a.kernel or a.no_bluetooth_kernel:
            fail('--probe-618 takes the probe kernel with --kernel')
        if not on61:
            fail('the probe starts from Linux 6.1; %s runs %s. Nothing was flashed' % (a.address, r.group(1) if r else '?'))
        rc, out = remote(PROBE_READY)
        if 'probe-ready' not in out:
            fail('%s has no rescue system that would put 6.1 back by itself (docs/rescue.md), or no linux.img; '
                 'nothing was flashed' % a.address)
    # Every unit gets one of the release's kernels. --no-bluetooth-kernel keeps the recovery backup's kernel, but
    # never takes a unit off those that way.
    released = ours or not a.no_bluetooth_kernel
    # recovery is the unit's TWRP backup, the image the new one is built on (installer, step 2).
    recovery = os.path.join(unit, 'recovery.img')
    if not os.path.exists(recovery):
        fail('no TWRP backup for %s at %s (the installer keeps one; --backups points elsewhere, or take a fresh '
             'set over SSH with: python3 tools/backup.py --serial %s --address %s)'
             % (a.serial, recovery, a.serial, a.address))
    if not head_is_android(recovery) or is_linux_image(recovery):
        fail("%s is not the unit's TWRP Android boot image; nothing was flashed" % recovery)

    step('boot image')
    rel = ReverboxRelease(a.work, a.release, board)
    note('Reverbox %s: kernel and rescue packages checked' % rel.version)
    if a.no_bluetooth_kernel:
        kernel = None
    elif a.kernel:
        kernel = os.path.abspath(a.kernel)
    elif a.linux_61:
        kernel = rel.kernel_for(board)
    else:
        # A release from before Linux 6.18 has 6.1 alone.
        kernel = rel.kernel_618_for(board) or rel.kernel_for(board)
    if kernel is None and released and not a.kernel:
        # Never another kernel in its place.
        fail('release %s has no Linux 6.1 kernel for %s; nothing was flashed' % (rel.version, board))
    if kernel:
        # A kernel built for another board would not boot this one, and on the Echo 2nd gen getting back
        # means opening the case: the board is read from the kernel's own configuration first.
        if not os.path.exists(kernel):
            fail('no kernel at %s' % kernel)
        kb = kernel_board(kernel)
        if kb != board:
            fail('%s is %s, not a kernel for this %s; nothing was flashed' % (
                kernel, 'built for %s' % kb if kb else 'a kernel whose board cannot be read', board))
    if kernel and not os.path.exists(kernel):
        fail('no kernel at %s' % kernel)
    if kernel and kernel_is_probe(kernel) != a.probe_618:
        fail('%s is a probe kernel, which only starts with --probe-618; nothing was flashed' % kernel
             if not a.probe_618 else '%s is not the probe kernel (build-kernel-61.sh --linux-618 --probe); '
             'nothing was flashed' % kernel)
    on_618 = bool(kernel) and not a.probe_618 and kernel_is_618(kernel, board)
    series = 'Linux 6.18' if on_618 else 'Linux 6.1' if kernel and kernel_is_61(kernel, board) else 'another Linux'
    note('kernel: %s' % ('%s (%s)' % (os.path.basename(kernel), series)
                         if kernel else 'from the recovery backup (no Bluetooth)'))
    build_boot_image(recovery, image, rel.alpine, rel.busybox, rel.wmtup, rel.apks, kernel, probe=a.probe_618,
                     wpa_supplicant=rel.wpa_supplicant)
    want = md5(image)
    size = os.path.getsize(image)

    if on_618:
        # Before anything of 6.18 is written: the way back the unit takes by itself. It may restart the unit.
        step('Rescue Mode')
        try:
            install_rescue.ensure(install_rescue.Unit(a.ssh, a.address, a.ssh_option), a.serial, unit, rel, a.work)
        except Fail as e:
            fail('%s.\n   Linux 6.18 was not written, and the unit keeps the kernel it had.' % str(e).rstrip('.'))

    # A boot is told apart from the one before it by the kernel's boot id, so the healthy mark the old boot
    # left in MISC is never mistaken for the new one's. Read before anything is written: an empty id would
    # be "in" every later reply, and the wait below could never see the new boot as healthy.
    rc, out = remote('cat /proc/sys/kernel/random/boot_id')
    m = re.search(r'[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}', out)
    if rc != 0 or not m:
        fail("could not read the running boot's id over SSH from %s (%s); nothing was flashed" % (a.address, out or 'no output'))
    boot_id = m.group(0)

    step('flashing %s' % a.address)
    with open(image, 'rb') as f:
        if subprocess.run(ssh + ['cat > /store/techo5/linux-next.img'], stdin=f).returncode != 0:
            fail('sending the image failed')
    _, out = remote(flash_command(image))
    note(out)
    if 'flashed ' + want not in out:
        fail('flashing failed')
    trial = 'flashed %s, on trial' % want in out  # the unit has the rescue system

    remote('sync; (sleep 2; reboot) >/dev/null 2>&1 &')
    note('rebooting into the new image; waiting for a healthy boot')
    time.sleep(40)
    healthy = False
    deadline = time.time() + 6 * 60
    while time.time() < deadline:
        r = subprocess.run(ssh_command(a.ssh, a.ssh_option) + [
                            '-o', 'ConnectTimeout=4', '-o', 'BatchMode=yes', target,
                            'cat /proc/sys/kernel/random/boot_id; dd if=/dev/mmcblk0p8 bs=512 skip=14 count=1 2>/dev/null | tr -d "\\000"'],
                           stdout=subprocess.PIPE, stderr=subprocess.DEVNULL)
        text = r.stdout.decode('utf-8', 'replace')
        if 'healthy' in text and boot_id not in text:
            healthy = True
            break
        time.sleep(10)
    if not healthy and trial:
        fail('the unit did not report a healthy boot yet.\n'
             '   Its rescue system puts the previous image back after three failed starts. A start that hangs is ended\n'
             '   after 15 minutes; if nothing at all happens, unplug it and plug it back in. If the previous image does\n'
             '   not come up either, the unit opens its rescue network, with a page to repair it.\n'
             '   (linux.img in the store was not replaced.)')
    if healthy and trial:
        # Healthy may be the previous image, which the rescue system has put back.
        _, out = remote('head -c %d /dev/mmcblk0p12 | md5sum' % size)
        if want not in out:
            fail('the new image did not come up: the rescue system has put the previous one back, and the unit runs\n'
                 '   that, healthy. linux.img in the store was not replaced.')
    if not healthy:
        fail('the unit did not report a healthy boot.\n'
             '   If the new kernel boots, the unit stays in its rescue environment after five tries: reach it on\n'
             '   the USB console or over SSH.\n'
             '   If the new kernel does not boot at all (no console, no SSH), there is no rescue to reach, since it\n'
             '   is in the same image. Go back through TWRP: hold Volume-Down while powering on for fastboot, then\n'
             '     fastboot flash recovery %s\n'
             '   let it boot TWRP, and run: adb shell sh /cache/techo5/back-to-linux.sh\n'
             '   That puts back the last Linux image that booted healthy (linux.img in the store was not replaced).'
             % recovery)
    if a.probe_618:
        _, out = remote(PROBE_TRIAL)
        if 'probe-on-trial' not in out:
            fail('the probe is up, but it could not be noted as on trial again (%s); put 6.1 back with '
                 'update-boot.py --serial %s --address %s' % (out, a.serial, a.address))
        _, out = remote('uname -r')
        note('kernel %s' % out)
        print("Done: %s booted the probe healthy. linux.img is still the 6.1 image and the probe stays on trial; put 6.1 "
              "back with the same command without --kernel and --probe-618." % a.serial)
        return
    _, out = remote('mv -f /store/techo5/linux-next.img /store/techo5/linux.img; sync; uname -r')
    note('kernel %s' % out)
    print("Done: %s booted the new image healthy; it is now the unit's linux.img." % a.serial)
    if on_618:
        print('Back to Linux 6.1 at any time: the same command with --linux-61.')


if __name__ == '__main__':
    run_main(main)
