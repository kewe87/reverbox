#!/usr/bin/env python3
"""Build the rescue system of one Echo 2nd gen (radar): the boot image for its boot_b partition. Writes one file on
this computer and touches no unit. What it is for, and how it gets onto the unit: docs/rescue.md.

    python3 tools/build-rescue.py --serial <serial> --backups backups --rescue <techo5-rescue> \\
        --kernel build/kernel-61/reverbox-kernel-61.zImage-dtb --firmware <folder>

The image is this unit's alone and never published. In it are:

  - the header of the unit's own recovery image (TWRP), from its backup (backups/<serial>/recovery.img);
  - the Linux 6.1 kernel (tools/linux/build-kernel-61.sh), the one Reverbox itself runs on, which starts its
    initramfs from a boot slot;
  - an initramfs: Alpine, the rescue packages and Wi-Fi bring-up of the signed release, tools/linux/init-rescue and
    the program techo5-rescue (TECHO5's echod/cmd/techo5-rescue, built for linux/arm, GOARM=7, static);
  - the unit's Wi-Fi firmware, because the rescue system has to come up without the partitions it is otherwise read
    from. It is Amazon's and MediaTek's, so it is in no release and no repository: --firmware names a folder with the
    unit's own copy, and without one the build stops and says how to read it;
  - the root filesystem's e2fsck, to mend a slot store that does not mount;
  - a password for the unit's rescue network and page, made up new for every image. It is not printed. It is written
    to a file on this computer for the unit's owner (--password-file; next to the image unless told otherwise), and the
    unit shows it once the image is installed (/data/misc/echolocal/rescue-password). The image is as private as it.

The same inputs make the same image, but for the password.

tools/install.py builds the same image through build_unit_image. tools/release.ps1 checks that the kernel it
publishes can be the rescue system's with --check-kernel <zImage-dtb>, which reads nothing else.
"""
import argparse
import hashlib
import importlib.util
import lzma
import os
import re
import secrets
import struct
import sys
import tarfile
import zlib

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
from image import (BOARD_NAMES, ReverboxRelease, config_in, config_is_61, is_linux_image, wpa_fixed,  # noqa: E402
                   kernel_board)
from reverboxlib import default_dir, fail, note, repo_root, run_main, step, write_private  # noqa: E402

_spec = importlib.util.spec_from_file_location('mkimage', os.path.join(HERE, 'linux', 'mkimage.py'))
mkimage = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(mkimage)

BOARD = 'radar'
# The name in the image's header by which tools/linux/init and techo5-rescue-now know the rescue system. 15 bytes and
# a NUL are what the field has room for. A later one that p12 must treat differently gets another number.
MARK = b'TECHO5-RESCUE-1'
NAME_AT, NAME_LEN = 48, 16
MAX_SIZE = 16 * 1024 * 1024  # boot_b
# What the rescue kernel of earlier builds, Linux 3.18, says instead of skipping its initramfs
# (a patch TECHO5 carried for it). No image is built with it any more; one a unit already has is told by this.
KERNEL_LINE = b'TECHO5 rescue kernel: skip_initramfs ignored'
# What the Linux 6.1 kernel has to be, each read from the kernel itself (check_linux_61): a zImage with nothing
# before it, its device tree in a 64 KiB slot behind it, no word of skip_initramfs (so it boots its initramfs from
# a boot slot without a patch), and in its Wi-Fi driver the access point, with the access point's fix.
ZIMAGE_AT, ZIMAGE_MAGIC = 0x24, b'\x18\x28\x6f\x01'
TREE_SLOT, TREE_MAGIC = 65536, b'\xd0\x0d\xfe\xed'
ACCESS_POINT = b'mtk_p2p_cfg80211_'
AP_CHECK = b'wlan_mt.techo5_ap_ie_checked'
# Where the unit's TWRP and Reverbox's own boot image are loaded. Fire OS's boot images have a ramdisk half the size,
# at 0x44000000, and what lies above that on this board is not known to be free for one this large.
RAMDISK_ADDR = 0x46000000
# Fire OS's words in the header that are about its system and its root, and the two that the unit's recovery image,
# which Reverbox boots with every day, has in place of them.
CMDLINE_DROP = ('skip_initramfs', 'root=', 'dm=', 'init=', 'rootwait', 'veritykeyid=', 'lowmemorykiller.', 'buildvariant=')
CMDLINE_APPEND = 'androidboot.selinux=permissive buildvariant=eng techo5.rescue=1'
FIRMWARE = ('WIFI_RAM_CODE_8163', 'WMT_SOC.cfg')
PATCHES = re.compile(r'^ROMv2_lm_patch_.*\.bin$')
SCRIPTS = ('slotctl', 'techo5-net', 'techo5-firewall', 'wifi-set')
# The file system check and the libraries it needs, as the release's root filesystem has them.
FSCK = ['sbin/e2fsck'] + ['usr/lib/' + n for n in (
    'libe2p.so.2', 'libext2fs.so.2', 'libcom_err.so.2', 'libblkid.so.1', 'libeconf.so.0', 'libuuid.so.1', 'libgcc_s.so.1')]
PASSWORD_FILE = 'etc/techo5/rescue-password'
NAME_FILE = 'etc/techo5/rescue-name'  # what techo5-rescue calls itself; without it, "Rescue Mode"
# Without what is easily taken for something else: 0 and o, 1 and l and i.
PASSWORD_LETTERS = 'abcdefghjkmnpqrstuvwxyz23456789'
PASSWORD_LENGTH = 14

READ_FIRMWARE = ('   Read it from the unit while it runs Reverbox, with its SSH switch on (Git Bash, Linux or macOS):\n'
                 '     mkdir firmware\n'
                 '     ssh root@<address> tar -C /store/techo5/firmware -cf - . | tar -C firmware -xf -\n'
                 '   and give that folder with --firmware. Keep it to yourself: it is not ours to publish.')


def firmware_files(folder):
    """The unit's Wi-Fi firmware as {name: bytes}. Stops when it is not a whole set."""
    if not folder:
        fail("the rescue system needs the unit's own Wi-Fi firmware, and no folder was given.\n" + READ_FIRMWARE)
    if not os.path.isdir(folder):
        fail('no firmware folder at %s.\n%s' % (folder, READ_FIRMWARE))
    files = {}
    for name in sorted(os.listdir(folder)):
        path = os.path.join(folder, name)
        if os.path.isfile(path) and re.match(r'^[A-Za-z0-9._-]+$', name):
            with open(path, 'rb') as f:
                files[name] = f.read()
    missing = [n for n in FIRMWARE if not files.get(n)]
    if not any(PATCHES.match(n) and files[n] for n in files):
        missing.append('ROMv2_lm_patch_*.bin')
    if missing:
        fail('%s has no %s, so the rescue system would have no Wi-Fi.\n%s' % (folder, ', '.join(missing), READ_FIRMWARE))
    return files


def check_header_image(path):
    """The image whose header the rescue system gets, from the unit's backups: its own recovery image (TWRP). An
    Android boot image with a kernel of this board, and none of ours."""
    if not os.path.exists(path):
        fail("no backup of the unit's recovery at %s (the installer keeps one; --backups points elsewhere)" % path)
    with open(path, 'rb') as f:
        head = f.read(2048)
    if head[:8] != b'ANDROID!':
        fail('%s is not an Android boot image' % path)
    # A rescue system carries its mark in the name field; these tools write their own images' words into the command line.
    if is_linux_image(path) or head[NAME_AT:NAME_AT + NAME_LEN].rstrip(b'\0') == MARK:
        fail("%s is a Linux boot image these tools built, not the unit's TWRP recovery; its first backup is the one to use" % path)
    check_board(path, 'the kernel in %s' % path)


def check_board(path, what):
    """Stops for a kernel of another board. The kernel names its board in the config it carries; the device trees do
    not (image.kernel_board), and one that carries no config says nothing against itself."""
    board = kernel_board(path)
    if board is None:
        note('%s does not say which board it is for' % what)
    elif board != BOARD:
        fail('%s is built for %s, not for the %s' % (what, board, BOARD_NAMES[BOARD]))


def unpacked_kernel(data):
    """The kernel inside a zImage: the first gzip stream in it that unpacks."""
    at = data.find(b'\x1f\x8b\x08')
    while at >= 0:
        try:
            return zlib.decompressobj(31).decompress(data[at:])
        except zlib.error:
            at = data.find(b'\x1f\x8b\x08', at + 1)
    return b''


def check_linux_61(data, what):
    """Stops for a kernel that is not this board's Linux 6.1 as the rescue system needs it (ZIMAGE_MAGIC and on)."""
    if not config_is_61(config_in(data), BOARD):
        fail('%s is not the %s\'s Linux 6.1 kernel (tools/linux/build-kernel-61.sh builds it)' % (what, BOARD_NAMES[BOARD]))
    if data[ZIMAGE_AT:ZIMAGE_AT + 4] != ZIMAGE_MAGIC:
        fail('%s does not start as a zImage; a kernel with a MediaTek header before it, for one, does not start' % what)
    if data[-TREE_SLOT:][:4] != TREE_MAGIC:
        fail('%s has no device tree in a 64 KiB slot at its end, which is where the loader looks for it' % what)
    image = unpacked_kernel(data)
    if b'skip_initramfs' in image:
        fail('%s knows skip_initramfs, and would skip its initramfs in a boot slot' % what)
    if ACCESS_POINT not in image or AP_CHECK not in image:
        fail('%s has no Wi-Fi access point with its fix, so the rescue system could open no network of its own' % what)


def check_kernel(path):
    if not os.path.exists(path):
        fail('no kernel at %s (tools/linux/build-kernel-61.sh builds it)' % path)
    check_board(path, path)
    with open(path, 'rb') as f:
        data = f.read()
    check_linux_61(data, path)
    return data


def check_program(path):
    """techo5-rescue: a program for 32-bit ARM that needs no loader and no libraries."""
    if not os.path.exists(path):
        fail('no techo5-rescue at %s' % path)
    with open(path, 'rb') as f:
        data = f.read()
    if data[:4] != b'\x7fELF' or data[4:6] != b'\x01\x01' or struct.unpack_from('<H', data, 18)[0] != 40:
        fail('%s is not a program for 32-bit ARM (GOOS=linux GOARCH=arm GOARM=7)' % path)
    at, size, count = struct.unpack_from('<I', data, 28)[0], *struct.unpack_from('<HH', data, 42)
    if any(struct.unpack_from('<I', data, at + i * size)[0] == 3 for i in range(count)):  # PT_INTERP
        fail('%s needs a dynamic loader the rescue system does not have; build it with CGO_ENABLED=0' % path)
    return data


def check_name(name):
    if name is not None and (not re.fullmatch(r'[A-Za-z0-9 -]{1,16}', name) or not name.strip()):
        fail("--name takes at most 16 letters, digits, hyphens and spaces, not '%s'" % name)


def fsck_files(rootfs):
    """{path: bytes} of FSCK out of the root filesystem, or nothing when it has not got them all (dot-v1.0.18 and
    earlier): the rescue system then does without the check."""
    files = {}
    with tarfile.open(rootfs, 'r:*') as t:
        members = {os.path.normpath(m.name).replace(os.sep, '/').lstrip('/'): m for m in t.getmembers()}
        for name in FSCK:
            m = members.get(name)
            if m is not None and m.issym():
                m = members.get(os.path.dirname(name) + '/' + m.linkname)
            if m is None or not m.isfile():
                note('this release has no %s, so the rescue system will not check the slot store' % name)
                return {}
            files[name] = t.extractfile(m).read()
    return files


def check_password_file(path):
    """The password must not end up in the repository: nowhere in it but in backups/, which git ignores."""
    def inside(folder):
        try:
            return os.path.commonpath([os.path.realpath(path), os.path.realpath(folder)]) == os.path.realpath(folder)
        except ValueError:  # another drive
            return False
    if inside(repo_root()) and not inside(os.path.join(repo_root(), 'backups')):
        fail('--password-file %s is in the repository, where it could be published; choose a place outside' % path)


def new_password():
    return ''.join(secrets.choice(PASSWORD_LETTERS) for _ in range(PASSWORD_LENGTH))


def initramfs(alpine, busybox, wmtup, apks, program, firmware, password, name=None, fsck=None, wpa_supplicant=None):
    """The rescue system's files as a cpio archive, in an order and with times that depend on nothing else.
    wpa_supplicant: the program in place of the Alpine package's (ReverboxRelease.wpa_supplicant)."""
    if wpa_supplicant and not wpa_fixed(wpa_supplicant):
        fail("%s is not a wpa_supplicant with upstream's security fixes" % wpa_supplicant)
    if not wpa_supplicant:
        note("no wpa_supplicant with upstream's security fixes at hand: the rescue system keeps Alpine's")
    linux = os.path.join(HERE, 'linux')
    c = mkimage.Cpio()

    def text(src, dest, mode):
        with open(src, 'rb') as f:
            data = f.read().replace(b'\r\n', b'\n')
        c.add_parents(dest)
        c.file(dest, data, mode)

    c.dir('dev')
    c.chardev('dev/console', 5, 1)
    c.chardev('dev/null', 1, 3, 0o666)
    c.chardev('dev/kmsg', 1, 11)
    for d in ('proc', 'sys', 'run', 'data', 'store'):
        c.dir(d)
    c.dir('tmp', 0o1777)
    # Ours first: the archive keeps the first of two files with one name.
    text(os.path.join(linux, 'init-rescue'), 'init', 0o755)
    text(os.path.join(linux, 'rootfs', 'etc', 'mdev.conf'), 'etc/mdev.conf', 0o644)
    for script in SCRIPTS:
        text(os.path.join(linux, 'rootfs', 'usr', 'local', 'sbin', script), 'usr/local/sbin/' + script, 0o755)
    for src, dest in ((busybox, 'bin/busybox.static'), (wmtup, 'usr/local/bin/wmtup'),
                      (wpa_supplicant, 'sbin/wpa_supplicant')):
        if not src:
            continue
        with open(src, 'rb') as f:
            data = f.read()
        c.add_parents(dest)
        c.file(dest, data, 0o755)
    c.file('usr/local/bin/techo5-rescue', program, 0o755)
    text(os.path.join(linux, 'rootfs', 'lib', 'techo5-fsck.sh'), 'lib/techo5-fsck.sh', 0o644)
    for n in sorted(fsck or {}):
        c.add_parents(n)
        c.file(n, fsck[n], 0o755)
    c.add_parents('usr/share/techo5/firmware/x')
    for n in sorted(firmware):
        c.file('usr/share/techo5/firmware/' + n, firmware[n])
    c.add_parents(PASSWORD_FILE)
    c.file(PASSWORD_FILE, password.encode() + b'\n', 0o600)
    if name:
        c.file(NAME_FILE, name.encode() + b'\n')
    c.add_tar(alpine)
    for apk in sorted(a for a in os.listdir(apks) if a.endswith('.apk')):
        c.add_tar(os.path.join(apks, apk), skip_dotfiles=True)
    return c.finish()


def compress(raw):
    """xz, as the kernel unpacks it (CRC32 checks, no BCJ filter): gzip would not leave room for the program."""
    return lzma.compress(raw, format=lzma.FORMAT_XZ, check=lzma.CHECK_CRC32,
                         filters=[{'id': lzma.FILTER_LZMA2, 'preset': 9 | lzma.PRESET_EXTREME, 'dict_size': 32 << 20}])


def cpio_files(raw):
    """{name: (mode, contents)} of a cpio archive."""
    files, at = {}, 0
    while True:
        f = [int(raw[at + 6 + i * 8:at + 14 + i * 8], 16) for i in range(13)]
        name = raw[at + 110:at + 110 + f[11] - 1].decode()
        at = (at + 110 + f[11] + 3) & ~3
        if name == 'TRAILER!!!':
            return files
        files[name] = (f[1], raw[at:at + f[6]])
        at = (at + f[6] + 3) & ~3


def read_image(path):
    """A rescue image as built here: (kernel, {name: (mode, contents)}). Stops when it is not a whole one."""
    size = os.path.getsize(path)
    if size > MAX_SIZE:
        fail('%s is %d bytes, and boot_b holds %d' % (path, size, MAX_SIZE))
    with open(path, 'rb') as f:
        data = f.read()
    if data[:8] != b'ANDROID!':
        fail('%s is not an Android boot image' % path)
    if data[NAME_AT:NAME_AT + NAME_LEN].rstrip(b'\0') != MARK:
        fail('%s does not carry the mark of the rescue system' % path)
    hdr, kernel, ramdisk, _ = mkimage.read_bootimg(path)
    h = hashlib.sha1()
    for blob in (kernel, ramdisk, b'', b''):
        h.update(blob)
        h.update(struct.pack('<I', len(blob)))
    if bytes(hdr[576:596]) != h.digest():
        fail('%s is damaged: its contents do not match its header' % path)
    if struct.unpack_from('<I', hdr, 20)[0] != RAMDISK_ADDR:
        fail('%s has its initramfs loaded at a different address than this board needs' % path)
    if KERNEL_LINE not in unpacked_kernel(kernel):
        if not config_is_61(config_in(kernel), BOARD):
            fail('the kernel in %s would skip its initramfs in a boot slot' % path)
        check_linux_61(kernel, 'the kernel in %s' % path)
    files = cpio_files(lzma.decompress(ramdisk))
    for name in ('init', 'bin/busybox', 'bin/busybox.static', 'usr/local/bin/techo5-rescue', 'usr/local/bin/wmtup',
                 PASSWORD_FILE) + tuple('usr/share/techo5/firmware/' + n for n in FIRMWARE):
        if name not in files:
            fail('%s has no %s' % (path, name))
    return kernel, files


def same_system(image, other):
    """Whether two rescue images hold the same: the same header hash, or, for two builds that were compressed
    differently, the same kernel and files."""
    with open(image, 'rb') as f, open(other, 'rb') as g:
        if f.read(596)[576:] == g.read(596)[576:]:
            return True
    return read_image(image) == read_image(other)


def build(header_image, kernel, program, firmware, alpine, busybox, wmtup, apks, password, out, name=None, fsck=None,
          password_file=None, wpa_supplicant=None):
    """Writes the image to out, whole or not at all, and reads it back; and its password to password_file, readable for
    its owner alone. Returns the image's size. header_image gives the header: the unit's recovery image."""
    raw = initramfs(alpine, busybox, wmtup, apks, program, firmware, password, name, fsck, wpa_supplicant)
    ramdisk = compress(raw)
    hdr, _, _, page = mkimage.read_bootimg(header_image)
    hdr[NAME_AT:NAME_AT + NAME_LEN] = MARK.ljust(NAME_LEN, b'\0')
    new = out + '.new'  # the recovery image's ramdisk address stays as it is; reading the image back stops at another
    new_file = password_file and password_file + '.new'
    try:
        if new_file:
            if os.path.exists(new_file):
                os.remove(new_file)  # it keeps the mode it has, which may be another
            write_private(new_file, password.encode() + b'\n')
        write_private(new, b'')  # its mode first: the password is in the image
        size = mkimage.write_bootimg(hdr, kernel, ramdisk, page, new, CMDLINE_APPEND, CMDLINE_DROP)
        note('kernel %d bytes, initramfs %d bytes (%d unpacked), image %d of %d bytes' % (
            len(kernel), len(ramdisk), len(raw), size, MAX_SIZE))
        if size > MAX_SIZE:
            fail('the image is %d bytes too large for boot_b; nothing was written' % (size - MAX_SIZE))
        read_image(new)
        os.replace(new, out)
        if new_file:
            os.replace(new_file, password_file)
    finally:
        for path in (new, new_file):
            if path and os.path.exists(path):
                os.remove(path)
    return size


def build_unit_image(header_image, kernel, program, firmware, rel, out, password, password_file, name=None):
    """build() with what comes from a release (image.ReverboxRelease): the rescue packages, Wi-Fi bring-up and file
    system check. For this tool and tools/install.py, so both make the same image."""
    return build(header_image, kernel, program, firmware, rel.alpine, rel.busybox, rel.wmtup, rel.apks, password, out, name,
                 fsck_files(rel.rootfs), password_file, rel.wpa_supplicant)


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument('--serial', help="the unit's serial number, which names its folder in --backups")
    ap.add_argument('--backups', default=default_dir('BACKUPS', 'backups'))
    ap.add_argument('--rescue', help='the program techo5-rescue, built for the unit')
    ap.add_argument('--kernel', help="the Echo 2nd gen's Linux 6.1 kernel: the release's "
                                     'reverbox-kernel-61.zImage-dtb, or one from build-kernel-61.sh')
    ap.add_argument('--linux-61', action='store_true', help='kept for older command lines: --kernel is always Linux 6.1')
    ap.add_argument('--firmware', help="a folder with the unit's own Wi-Fi firmware (without it: how to read it)")
    ap.add_argument('--name', help='what the rescue system calls itself, on its page and in the name of its Wi-Fi network: '
                                   'up to 16 letters, digits, hyphens and spaces, in place of "Rescue Mode"')
    ap.add_argument('--release', default='latest', help='the release the packages come from: a tag (vX.Y.Z), or latest')
    ap.add_argument('--work', default=default_dir('WORK', 'build'))
    ap.add_argument('-o', '--output', help='default: <backups>/<serial>/reverbox-rescue.img')
    ap.add_argument('--password-file', help="where the rescue network's password goes on this computer, for the unit's owner "
                                            '(default: <backups>/<serial>/rescue-password.txt; never in the repository)')
    ap.add_argument('--check-kernel', metavar='ZIMAGE', help="only check that this kernel can be the rescue system's, "
                                                            'and stop')
    a = ap.parse_args()
    if a.check_kernel:
        check_kernel(a.check_kernel)
        note('%s can be the kernel of the rescue system' % a.check_kernel)
        return
    missing = [n for n, v in (('--serial', a.serial), ('--rescue', a.rescue), ('--kernel', a.kernel)) if not v]
    if missing:
        ap.error('the following arguments are required: %s' % ', '.join(missing))
    unit = os.path.join(a.backups, a.serial)
    out = a.output or os.path.join(unit, 'reverbox-rescue.img')
    password_file = a.password_file or os.path.join(unit, 'rescue-password.txt')

    # Everything of the unit's before anything is downloaded.
    step('inputs')
    check_name(a.name)
    check_password_file(password_file)
    header_image = os.path.join(unit, 'recovery.img')
    check_header_image(header_image)
    kernel = check_kernel(a.kernel)
    program = check_program(a.rescue)
    firmware = firmware_files(a.firmware)
    note("header, kernel, program and %d firmware files are this board's" % len(firmware))
    os.makedirs(a.work, exist_ok=True)
    rel = ReverboxRelease(a.work, a.release, BOARD)
    note('Reverbox %s: rescue packages checked' % rel.version)

    step('rescue image')
    build_unit_image(header_image, kernel, program, firmware, rel, out, new_password(), password_file, a.name)
    note('written: %s' % out)
    note('the password of its Wi-Fi network and its page: %s' % password_file)
    note('keep both to yourself: the image holds the password too')


if __name__ == '__main__':
    run_main(main)
