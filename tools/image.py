"""Reverbox's signed release and the boot image built from it, shared by install.py and update-boot.py."""
import os
import re
import subprocess
import sys
import zlib

from reverboxlib import Release, alpine, fail, repo_root, tar_extract_all, tar_read

REPO = 'kewe87/reverbox'
# The Echo 2nd gen's kernel in a release, Linux 6.1 (tools/linux/build-kernel-61.sh): what install.py and
# update-boot.py put on it. Its local version is what tells it from the unit's own kernel, whose config names
# the same board. A kernel carrying another board's device trees must never go onto a unit, so it is installed
# only from a release that names the unit's board's.
KERNEL_61_ASSETS = {'radar': 'reverbox-kernel-61.zImage-dtb'}
KERNEL_61_VERSIONS = {'radar': '-techo5-radar'}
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
        self.alpine = alpine(workdir)

    def rescue_files(self, board):
        """(kernel, program) of the rescue system for board, downloaded and checked against the signed manifest, or None
        for a board that has none, or a release that names not both."""
        names = KERNEL_61_ASSETS.get(board), RESCUE_PROGRAM_ASSET
        if not all(n and self.rel.signed(n) for n in names):
            return None
        return tuple(self.rel.asset(n) for n in names)

    def kernel_for(self, board):
        """The release's Linux 6.1 kernel for board, downloaded and checked against the signed manifest like
        the rest, or None when the release has none for it."""
        name = KERNEL_61_ASSETS.get(board)
        if not name or not self.rel.signed(name):
            return None
        return self.rel.asset(name)


def build_boot_image(recovery, out, alpine_tgz, busybox, wmtup, apks, kernel=None, probe=False):
    """A unit's boot image: its own recovery backup's header (and kernel, without one given), the rescue
    initramfs on Alpine's base, and the slot, network and TWRP tools. probe: for the probe kernel, with the
    probe's init in front of the ordinary one (tools/linux/kernel-618-probe/)."""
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
    for apk in sorted(os.listdir(apks)):
        if apk.endswith('.apk'):
            mk += ['--apk', j(apks, apk)]
    mk += ['--copy', j(linux, 'rootfs', 'etc', 'mdev.conf') + '=/etc/mdev.conf']
    for t in ('slotctl', 'techo5-net', 'wifi-set', 'to-twrp', 'techo5-firewall'):
        mk += ['--script', j(linux, 'rootfs', 'usr', 'local', 'sbin', t) + '=/usr/local/sbin/' + t]
    if probe:
        mk += ['--script', j(linux, 'init') + '=/init.reverbox', '--script', j(linux, 'kernel-618-probe', 'log') + '=/probe-log']
    if subprocess.run(mk).returncode != 0:
        fail('building the boot image failed')


if __name__ == '__main__':
    # The release script checks each kernel it publishes is the board's: python tools/image.py board <file>
    # prints the board, with " 6.1" after it for a Linux 6.1 kernel.
    # python tools/image.py config <file> CONFIG_X prints the value the kernel was built with
    # (y, m, a string), or nothing when it is not set.
    if len(sys.argv) == 4 and sys.argv[1] == 'config':
        config = kernel_config(sys.argv[2]) or b''
        m = re.search(rb'^%s=(.*)$' % re.escape(sys.argv[3].encode()), config, re.M)
        print(m.group(1).decode() if m else '')
        sys.exit(0)
    if len(sys.argv) != 3 or sys.argv[1] != 'board':
        sys.exit('usage: image.py board <zImage-dtb> | config <zImage-dtb> CONFIG_X')
    b = kernel_board(sys.argv[2])
    print((b + (' 6.1' if kernel_is_61(sys.argv[2], b) else '')) if b else '')
