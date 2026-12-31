#!/usr/bin/env python3
"""Writes Reverbox-<version>.zip: the program as people download it, to unpack and double-click.

    python3 tools/program-zip.py --version v2026.12.4 --out DIR

The files are taken from the commit HEAD, not from the working tree, with the line endings .gitattributes gives
them; the entries are sorted, stored uncompressed and dated SOURCE_DATE_EPOCH (else the commit's time). So the
same commit gives the same bytes on every computer: compressing would not, as Python's zlib differs between them.
tools/release.ps1 runs this for both ways a release is built.
"""
import argparse
import os
import subprocess
import sys
import time
import zipfile

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(HERE)
FOLDER = 'Reverbox'  # the one folder in the ZIP

# What the program needs while it runs, and nothing else; tools/test_ci_release.py checks that nothing is missing.
FILES = (
    'LICENSE', 'NOTICE', 'Reverbox.cmd', 'reverbox.sh',
    'tools/backup.py', 'tools/build-rescue.py', 'tools/image.py', 'tools/install-rescue.py', 'tools/install.py',
    'tools/reverbox.py', 'tools/reverbox_net.py', 'tools/reverbox_rescue.py', 'tools/reverbox_switch.py',
    'tools/reverbox_show.py', 'tools/reverbox_ui.py',
    'tools/reverbox_update.py', 'tools/reverbox_usb.py', 'tools/reverbox_wifi.py', 'tools/reverboxlib.py',
    'tools/set-wifi.py', 'tools/update-boot.py',
    'tools/linux/netfetch.py',
    'tools/linux/back-to-linux.sh', 'tools/linux/init', 'tools/linux/init-rescue', 'tools/linux/mkimage.py',
    'tools/linux/readmisc.sh', 'tools/linux/kernel-618-probe/init', 'tools/linux/kernel-618-probe/log',
    # The Echo Shows' installers, with what they load. They stay under show/: their techo5lib.py is not the
    # Echo's tool of that name.
    'show/LICENSE', 'show/NOTICE',
    'show/tools/cronos49-pins.txt', 'show/tools/install-athena.py', 'show/tools/install-cronos618.py',
    'show/tools/install-show.py', 'show/tools/sparrow_ext4.py', 'show/tools/techo5lib.py',
    'show/tools/linux/athena/uboot/pack-uboot.py',
    'show/tools/linux/mt8163/kernel/check-boot.py', 'show/tools/linux/mt8163/kernel/check-hardening.py',
    'show/tools/linux/mt8163/kernel/extract_fpga.py',
    'show/tools/linux/mt8163/kernel/hardening-baseline-checkers-llvm.json',
    'show/tools/linux/mt8163/kernel/hardening-baseline-cronos-llvm.json',
    'show/tools/linux/mt8163/kernel/install-fpga-fw.sh', 'show/tools/linux/mt8163/kernel/pack.py',
)
# Taken once the commit has it: it arrives with the Show tree (tools/import-show.py). Without it the program says it
# cannot set up the Show 5 1st gen yet.
LATER = ('show/tools/install-show5.py',)
FOLDERS = ('tools/linux/rootfs', 'show/tools/boot-logo')  # with everything in them
START = ('tools/program-start.txt', 'START-HERE.txt')  # in the repository, in the ZIP


def git(root, *args):
    return subprocess.run(['git', '-C', root] + list(args), check=True, stdout=subprocess.PIPE).stdout


def entries(root=ROOT):
    """{name in the ZIP: its bytes}."""
    paths = list(FILES)
    for path in LATER:
        if git(root, 'ls-tree', '--name-only', 'HEAD', '--', path):
            paths.append(path)
    for folder in FOLDERS:
        listed = git(root, 'ls-tree', '-r', '-z', '--name-only', 'HEAD', '--', folder).decode('utf-8')
        paths += [p for p in listed.split('\0') if p]
    out = {}
    for path, name in [(p, p) for p in paths] + [START]:
        data = git(root, 'cat-file', 'blob', 'HEAD:' + path)
        if name.endswith(('.cmd', '.txt')):  # opened on Windows
            data = data.replace(b'\r\n', b'\n').replace(b'\n', b'\r\n')
        out['%s/%s' % (FOLDER, name)] = data
    return out


def write(path, files, epoch):
    date = time.gmtime(epoch)[:6]
    with zipfile.ZipFile(path, 'w', zipfile.ZIP_STORED) as z:
        for name in sorted(files):
            info = zipfile.ZipInfo(name, date)
            info.create_system = 3  # Unix, on every computer: the modes below are read on macOS and Linux
            info.external_attr = (0o100755 if name.endswith('.sh') else 0o100644) << 16
            z.writestr(info, files[name])


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument('--version', required=True)
    ap.add_argument('--out', required=True, help='the folder the ZIP is written into')
    a = ap.parse_args(argv)
    epoch = int(os.environ.get('SOURCE_DATE_EPOCH') or git(ROOT, 'log', '-1', '--format=%ct'))
    path = os.path.join(a.out, 'Reverbox-%s.zip' % a.version)
    write(path, entries(), epoch)
    print(path)
    return 0


if __name__ == '__main__':
    sys.exit(main())
