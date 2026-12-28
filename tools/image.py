"""Reverbox's signed release and the boot image built from it, shared by install.py and update-boot.py."""
import gzip
import io
import os
import re
import subprocess
import sys
import tarfile
import zlib

from reverboxlib import Release, alpine, fail, note, repo_root, tar_extract_all, tar_read

REPO = 'kewe87/reverbox'
# The Echo 2nd gen's kernel in a release, Linux 6.1 (tools/linux/build-kernel-61.sh): what install.py and
# update-boot.py put on it. Its local version is what tells it from the unit's own kernel, whose config names
# the same board. A kernel carrying another board's device trees must never go onto a unit, so it is installed
# only from a release that names the unit's board's.
KERNEL_61_ASSETS = {'radar': 'reverbox-kernel-61.zImage-dtb'}
KERNEL_61_VERSIONS = {'radar': '-techo5-radar'}
# The kernel of the unit's own boot image from releases on: Linux 6.18 (build-kernel-61.sh --linux-618), with the
# same local version. update-boot.py writes it; install.py and the rescue system stay on Linux 6.1.
KERNEL_618_ASSETS = {'radar': 'reverbox-kernel-618.zImage-dtb'}
# The rescue system of the Echo 2nd gen's second boot partition (docs/rescue.md) is that kernel again and the
# program techo5-rescue, which install.py puts into the image it builds for the unit (tools/build-rescue.py).
RESCUE_PROGRAM_ASSET = 'reverbox-rescue-arm'
# Amazon's device type id, in /proc/idme/device_type_id. A unit with any other is not installed on.
BOARD_TYPE_IDS = {
    'A7WXQPH584YP': 'radar',
}
# What the board is called in what the tools say.
BOARD_NAMES = {
    'radar': 'Echo 2nd gen (radar)',
}
# The board's root filesystem key in a release's manifest, which the units' updater asks for.
ROOTFS_KEYS = {'radar': 'arm-dot'}
PARTS = ['preloader', 'kb', 'dkb', 'lk_a', 'lk_b', 'tee1', 'tee2', 'expdb', 'misc', 'persist', 'boot_a', 'boot_b', 'recovery']
APKS_ASSET = 'reverbox-rescue-apks.tar'
# The units get Alpine's wpa_supplicant with upstream's security fixes (tools/linux/build-wpa-supplicant.sh), never
# Alpine's own. A build with them has these words.
WPA_FIXED_MARK = b'MLD: Invalid link ID %u in Basic MLE'
WPA_BUILD = ('build', 'wpa_supplicant-radar', 'wpa_supplicant')  # in this repository


def is_linux_image(path):
    """A boot image built by these tools: every one carries techo5.* words in its header's command line."""
    with open(path, 'rb') as f:
        head = f.read(576)
    return head.startswith(b'ANDROID!') and b'techo5' in head[64:576]


def board_from_product(product):
    """'radar' when Fire OS's build props (ro.product.device, ro.build.product) name it (radar_puffin), else
    None."""
    return 'radar' if 'radar' in product else None


def kernel_config(path):
    """The kernel config a zImage-dtb carries (CONFIG_IKCONFIG), or None when the kernel is not
    gzip-compressed or carries none."""
    with open(path, 'rb') as f:
        return config_in(f.read())


def config_in(data):
    """The same, of a zImage-dtb's bytes."""
    at = data.find(b'\x1f\x8b\x08')
    if at < 0:
        return None
    try:
        image = zlib.decompressobj(31).decompress(data[at:])
        at = image.find(b'IKCFG_ST')
        if at < 0:
            return None
        return zlib.decompressobj(31).decompress(image[at + 8:])
    except zlib.error:
        return None


def kernel_board(path):
    """The board a zImage-dtb was built for, read from the kernel config it carries: CONFIG_ARCH_MTK_PROJECT,
    'radar' for ours (LibreEcho's 6.1 kernel keeps it). The appended device trees cannot tell the MT8163 boards
    apart. None when the board cannot be read."""
    config = kernel_config(path)
    m = config and re.search(rb'^CONFIG_ARCH_MTK_PROJECT="([a-z0-9_]+)"$', config, re.M)
    return m.group(1).decode() if m else None


def kernel_is_61(path, board):
    """Whether a zImage-dtb is board's Linux 6.1 kernel (KERNEL_61_VERSIONS), not another one."""
    return config_is_61(kernel_config(path), board)


def config_is_61(config, board):
    """Whether config, a kernel's (or None), is that of board's Linux 6.1 kernel."""
    want = KERNEL_61_VERSIONS.get(board)
    if not (want and config and re.search(rb'^CONFIG_LOCALVERSION="%s"$' % re.escape(want.encode()), config, re.M)):
        return False
    # Linux 6.18 (build-kernel-61.sh --linux-618) has the same local version; the header of its configuration tells.
    header = re.search(rb'^# Linux/\S+ (\d+\.\d+)\.', config, re.M)
    return not header or header.group(1) == b'6.1'


def kernel_is_618(path, board):
    """Whether a zImage-dtb is board's Linux 6.18 kernel, not another one (the probe's local version differs)."""
    return config_is_618(kernel_config(path), board)


def config_is_618(config, board):
    want = KERNEL_61_VERSIONS.get(board)
    return bool(want and config and re.search(rb'^CONFIG_LOCALVERSION="%s"$' % re.escape(want.encode()), config, re.M)
                and re.search(rb'^# Linux/\S+ 6\.18\.', config, re.M))


def wpa_fixed(path):
    """Whether path is a wpa_supplicant with upstream's security fixes (WPA_FIXED_MARK)."""
    if not path or not os.path.isfile(path):
        return False
    with open(path, 'rb') as f:
        return WPA_FIXED_MARK in f.read()


def release_wpa_supplicant(rootfs, out):
    """The wpa_supplicant for a boot image: the release's root filesystem's, written to out, or, from a release that
    still has Alpine's, the one built here. None with neither."""
    data = tar_read(rootfs, 'sbin/wpa_supplicant')
    if data and WPA_FIXED_MARK in data:
        with open(out, 'wb') as f:
            f.write(data)
        return out
    local = os.path.join(repo_root(), *WPA_BUILD)
    return local if wpa_fixed(local) else None


def with_member(apk, member, path, out):
    """out: the data of the Alpine package apk as a .tar.gz, with member's contents replaced by the file at path.
    mkimage takes the first copy of a path it meets and packages come before --add, so a replacement has to be made
    inside the package."""
    with open(apk, 'rb') as f:
        blob = f.read()
    parts, off = [], 0
    while off < len(blob):  # an apk is three gzip members: signature, control, data
        d = zlib.decompressobj(31)
        parts.append(d.decompress(blob[off:]) + d.flush())
        off = len(blob) - len(d.unused_data)
    src = tarfile.open(fileobj=io.BytesIO(parts[-1]))
    buf = io.BytesIO()
    found = False
    with tarfile.open(fileobj=buf, mode='w') as dst:
        for ti in src.getmembers():
            if ti.name == member:
                with open(path, 'rb') as f:
                    new = f.read()
                ti.size = len(new)
                dst.addfile(ti, io.BytesIO(new))
                found = True
            else:
                dst.addfile(ti, src.extractfile(ti) if ti.isfile() else None)
    if not found:
        fail('%s has no %s to replace' % (os.path.basename(apk), member))
    with open(out, 'wb') as f:
        f.write(gzip.compress(buf.getvalue(), mtime=0))


def release_618_problems(kernel, config, source, root):
    """What keeps the Linux 6.18 kernel, its configuration and its source archive from going out together: a
    list, empty when the three belong together and the archive was made by root's build files."""
    with open(kernel, 'rb') as f:
        data = f.read()
    with open(config, 'rb') as f:
        wanted = f.read()
    problems = []
    if config_in(data) != wanted:
        problems.append('%s is not the configuration the kernel was built with' % config)
    linux = os.path.join(root, 'tools', 'linux')
    # The archive's reverbox/ folder (build-kernel-61.sh --source-tarball), each file and its place here.
    files = {name: name for name in ('build-kernel-61.sh', 'kernel-61-radar.fragment', 'kernel-618-radar.fragment',
                                     'kernel-618-probe.fragment')}
    files['merge.sh'] = 'kernel-618-stable/merge.sh'
    for name in os.listdir(os.path.join(linux, 'kernel-618-patches')):
        files['kernel-618-patches/' + name] = 'kernel-618-patches/' + name
    have = {}
    with tarfile.open(source) as t:
        for m in t:
            parts = m.name.split('/', 2)
            if len(parts) == 3 and parts[1] == 'reverbox' and m.isfile():
                have[parts[2]] = t.extractfile(m).read()
    for name, here in sorted(files.items()):
        with open(os.path.join(linux, *here.split('/')), 'rb') as f:
            if have.get(name, b'').replace(b'\r\n', b'\n') != f.read().replace(b'\r\n', b'\n'):
                problems.append("the source archive's reverbox/%s is not tools/linux/%s" % (name, here))
    for name in sorted(set(have) - set(files) - {'README', 'KBUILD_BUILD_TIMESTAMP'}):
        problems.append('the source archive has reverbox/%s, which this repository has not' % name)
    stamp = have.get('KBUILD_BUILD_TIMESTAMP', b'').strip()
    at = data.find(b'\x1f\x8b\x08')
    try:
        image = zlib.decompressobj(31).decompress(data[at:]) if at >= 0 else b''
    except zlib.error:
        image = b''
    if not stamp or stamp not in image:
        problems.append('the kernel is not the build the source archive is of (its build time differs)')
    return problems


def kernel_is_probe(path):
    """Whether a zImage-dtb is the probe kernel (build-kernel-61.sh --linux-618 --probe), which only starts in an
    image with the probe's init (build_boot_image with probe): without it, it restarts after two minutes."""
    return bool(re.search(rb'^CONFIG_LOCALVERSION="-techo5-radar-probe"$', kernel_config(path) or b'', re.M))


class ReverboxRelease:
    """The release's files, downloaded into workdir and checked against the release's signed manifest,
    which covers the root filesystem, the kernel and the rescue packages alike."""

    def __init__(self, workdir, tag='latest', board='radar'):
        rel = Release(REPO, tag, workdir)
        self.rel = rel
        self.version = rel.version
        self.board = board
        self.rootfs = rel.rootfs(ROOTFS_KEYS[board])
        self.apks = os.path.join(rel.dir, 'apks-dot')
        tar_extract_all(rel.asset(APKS_ASSET), self.apks)
        # What the boot image needs from the root filesystem: busybox and the Wi-Fi bring-up (wmtup).
        self.busybox = os.path.join(rel.dir, 'busybox.static')
        self.wmtup = os.path.join(rel.dir, 'wmtup')
        for member, out in (('bin/busybox.static', self.busybox), ('usr/local/bin/wmtup', self.wmtup)):
            data = tar_read(self.rootfs, member)
            if data is None:
                fail('the root filesystem has no %s' % member)
            with open(out, 'wb') as f:
                f.write(data)
        # None only for a release from before the fixes, on a computer that has not built one either.
        self.wpa_supplicant = release_wpa_supplicant(self.rootfs, os.path.join(rel.dir, 'wpa_supplicant'))
        self.alpine = alpine(workdir)

    def rescue_files(self, board):
        """(kernel, program) of the rescue system for board, downloaded and checked against the signed manifest, or None
        for a board that has none, or a release that names not both."""
        names = KERNEL_61_ASSETS.get(board), RESCUE_PROGRAM_ASSET
        if not all(n and self.rel.signed(n) for n in names):
            return None
        return tuple(self.rel.asset(n) for n in names)

    def kernel_618_for(self, board):
        """The release's Linux 6.18 kernel for board, downloaded and checked like the rest, or None when the release
        has none for it."""
        name = KERNEL_618_ASSETS.get(board)
        if not name or not self.rel.signed(name):
            return None
        return self.rel.asset(name)

    def kernel_for(self, board):
        """The release's Linux 6.1 kernel for board, downloaded and checked against the signed manifest like
        the rest, or None when the release has none for it."""
        name = KERNEL_61_ASSETS.get(board)
        if not name or not self.rel.signed(name):
            return None
        return self.rel.asset(name)


def build_boot_image(recovery, out, alpine_tgz, busybox, wmtup, apks, kernel=None, probe=False, wpa_supplicant=None):
    """A unit's boot image: its own recovery backup's header (and kernel, without one given), the rescue
    initramfs on Alpine's base, and the slot, network and TWRP tools. probe: for the probe kernel, with the
    probe's init in front of the ordinary one (tools/linux/kernel-618-probe/). wpa_supplicant: the program that
    takes the place of the one in the Alpine package (ReverboxRelease.wpa_supplicant)."""
    j = os.path.join
    linux = j(repo_root(), 'tools', 'linux')
    mk = [sys.executable, j(linux, 'mkimage.py'), '--kernel-image', recovery, '--rootfs', alpine_tgz,
          '--init', j(linux, 'kernel-618-probe', 'init') if probe else j(linux, 'init'),
          '--add', busybox + '=/bin/busybox.static',
          '--cmdline-drop', 'skip_initramfs', '--cmdline-drop', 'root=', '--cmdline-drop', 'dm=',
          '--cmdline-append', 'techo5.stay_minutes=15', '-o', out,
          '--add', wmtup + '=/usr/local/bin/wmtup']
    if kernel:
        mk += ['--kernel', kernel]
    swapped = out + '.wpa_supplicant.tar.gz'
    if not wpa_supplicant:
        note("no wpa_supplicant with upstream's security fixes at hand: the boot image keeps Alpine's")
    for apk in sorted(os.listdir(apks)):
        if not apk.endswith('.apk'):
            continue
        if wpa_supplicant and apk.startswith('wpa_supplicant-'):
            with_member(j(apks, apk), 'sbin/wpa_supplicant', wpa_supplicant, swapped)
            mk += ['--apk', swapped]
        else:
            mk += ['--apk', j(apks, apk)]
    mk += ['--copy', j(linux, 'rootfs', 'etc', 'mdev.conf') + '=/etc/mdev.conf']
    for t in ('slotctl', 'techo5-net', 'wifi-set', 'to-twrp', 'techo5-firewall'):
        mk += ['--script', j(linux, 'rootfs', 'usr', 'local', 'sbin', t) + '=/usr/local/sbin/' + t]
    if probe:
        mk += ['--script', j(linux, 'init') + '=/init.reverbox', '--script', j(linux, 'kernel-618-probe', 'log') + '=/probe-log']
    try:
        if subprocess.run(mk).returncode != 0:
            fail('building the boot image failed')
    finally:
        if os.path.exists(swapped):
            os.remove(swapped)


if __name__ == '__main__':
    # The release script checks each kernel it publishes is the board's: python tools/image.py board <file>
    # prints the board, with " 6.1" or " 6.18" after it for that Linux kernel.
    # python tools/image.py config <file> CONFIG_X prints the value the kernel was built with
    # (y, m, a string), or nothing when it is not set.
    # python tools/image.py wpa <file> ends with 0 when the file is a wpa_supplicant with the security fixes.
    # python tools/image.py release-618 <zImage-dtb> <config> <source.tar.xz> <repository> ends with 0 when the
    # Linux 6.18 kernel, its configuration and its source belong together.
    if len(sys.argv) == 6 and sys.argv[1] == 'release-618':
        problems = release_618_problems(*sys.argv[2:])
        for line in problems:
            print(line, file=sys.stderr)
        sys.exit(1 if problems else 0)
    if len(sys.argv) == 3 and sys.argv[1] == 'wpa':
        sys.exit(0 if wpa_fixed(sys.argv[2]) else 1)
    if len(sys.argv) == 4 and sys.argv[1] == 'config':
        config = kernel_config(sys.argv[2]) or b''
        m = re.search(rb'^%s=(.*)$' % re.escape(sys.argv[3].encode()), config, re.M)
        print(m.group(1).decode() if m else '')
        sys.exit(0)
    if len(sys.argv) != 3 or sys.argv[1] != 'board':
        sys.exit('usage: image.py board <zImage-dtb> | config <zImage-dtb> CONFIG_X | wpa <file> | '
                 'release-618 <zImage-dtb> <config> <source.tar.xz> <repository>')
    b = kernel_board(sys.argv[2])
    series = ' 6.1' if b and kernel_is_61(sys.argv[2], b) else ' 6.18' if b and kernel_is_618(sys.argv[2], b) else ''
    print(b + series if b else '')
