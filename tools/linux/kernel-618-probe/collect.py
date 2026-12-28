#!/usr/bin/env python3
"""Fetches what a try of the Linux 6.18 probe left on a unit, over SSH: run it once the unit is back on 6.1, or
against its rescue system.

    python3 tools/linux/kernel-618-probe/collect.py --address <address> [--out <folder>] [--ssh-option <option> ...]

Into the folder: the probe's kernel logs (probe-log/), what ramoops kept (pstore/, and crash/ where boot.sh
already moved it), the logs on userdata and unit.txt (the running kernel, the boot chain's marks in MISC, the
trial's notes). Nothing on the unit is deleted; where userdata is not mounted (the rescue system), it is mounted
read only for the copy. Passwords and tokens are blanked in what is stored. It then says for each log how far that
start came.
"""
import argparse
import io
import os
import re
import subprocess
import sys
import tarfile
import time
import zlib

REMOTE = r'''
D=/data
if ! grep -q " /data " /proc/mounts; then
	D=/tmp/probe-data
	mkdir -p $D
	[ -b /dev/mmcblk0p16 ] || mknod -m 600 /dev/mmcblk0p16 b 179 16
	mount -t ext4 -o ro /dev/mmcblk0p16 $D >&2 || D=
fi
[ -b /dev/mmcblk0p8 ] || mknod -m 600 /dev/mmcblk0p8 b 179 8
T=/tmp/probe-collect
rm -rf $T
mkdir -p $T/pstore
mount -t pstore pstore /sys/fs/pstore 2>/dev/null
cp /sys/fs/pstore/* $T/pstore/ 2>/dev/null
if [ -n "$D" ]; then
	for d in probe-log crash; do cp -r $D/techo5-linux/$d $T/ 2>/dev/null; done
	cp $D/techo5-linux/*.log $D/techo5-linux/*.log.1 $T/ 2>/dev/null
fi
misc() { dd if=/dev/mmcblk0p8 bs=512 skip=$1 count=$2 2>/dev/null | tr -s '\000' '\n'; }
{
	echo "kernel: $(uname -r)"
	echo "uptime: $(cut -d' ' -f1 /proc/uptime)"
	echo "userdata: ${D:-did not mount}"
	echo "--- misc 14 and 15"
	misc 14 2
	echo "--- crumbs of the last start of p12"
	misc 16 112
	echo "--- crumbs of the rescue system"
	misc 384 32
	echo "--- store"
	ls -l /store/techo5/boot-trial* /store/techo5/linux*.img 2>&1
} > $T/unit.txt
tar -C $T -cf - .
rm -rf $T
[ "$D" != /tmp/probe-data ] || umount $D >&2
'''

SECRETS = re.compile(r'((?:\bpsk|\bpassword|\bpassphrase|\bsae_password|\bwep_key\d|\btoken|\bauthorization)'
                     r'["\']?\s*[=:]\s*)("[^"]*"|\S+)', re.I)
# The stages of a start, in order, and the line that shows each was reached (tools/linux/init, boot.sh, the
# probe's helper).
PHASES = (
    ('the kernel started', r'Booting Linux|Linux version 6\.18'),
    ('the initramfs started', r'Run /init as init process'),
    ('the probe\'s helper runs', r'reverbox probe: writer started'),
    ('the log is on userdata', r'reverbox probe: log on userdata'),
    ('init runs', r'reverbox crumb \d+: init started'),
    ('switching into the slot', r'reverbox crumb \d+: switching into slot'),
    ('boot.sh runs', r'reverbox boot: slot '),
    ('the daemon may start', r'reverbox boot: ready at'),
    ('healthy', r'reverbox boot: healthy'),
)
TROUBLE = re.compile(r'Kernel panic|Unable to handle|Internal error|\bOops\b|soft lockup|blocked for more than|'
                     r'Out of memory|watchdog: .*did not|rcu.*stall|reverbox: not healthy', re.I)


def scrub(text):
    return SECRETS.sub(r'\1(removed)', text)


def readable(text):
    """/dev/kmsg's records ("6,339,5140900,-;message", continuation lines indented) as dmesg prints them."""
    out = []
    for line in text.splitlines():
        m = re.match(r'\d+,\d+,(\d+),[^;]*;(.*)$', line)
        if m:
            out.append('[%12.6f] %s' % (int(m.group(1)) / 1e6, m.group(2)))
        elif not line.startswith(' '):
            out.append(line)
    return '\n'.join(out) + '\n'


def judge(text):
    """(the last stage reached, or None; the first lines that show trouble)."""
    reached = None
    for name, mark in PHASES:
        if re.search(mark, text):
            reached = name
    return reached, [line for line in text.splitlines() if TROUBLE.search(line)][:6]


def store(data, out):
    """The files of the tar stream data under out, scrubbed; only plain files with plain names."""
    names = []
    with tarfile.open(fileobj=io.BytesIO(data), mode='r:') as t:
        for member in t:
            parts = [p for p in member.name.split('/') if p not in ('', '.')]
            if not member.isfile() or not parts or not all(re.fullmatch(r'[A-Za-z0-9_+-][A-Za-z0-9._+-]*', p)
                                                           for p in parts):
                continue
            blob = t.extractfile(member).read()
            name = os.path.join(out, *parts)
            if name.endswith('.enc.z'):
                # A compressed ramoops record the running kernel could not inflate.
                try:
                    blob, name = zlib.decompressobj(-15).decompress(blob), name[:-len('.enc.z')]
                except zlib.error:
                    pass
            if not name.endswith(('.enc.z', '.gz')):
                text = blob.decode('utf-8', 'replace')
                if parts[0] == 'probe-log':
                    text = readable(text)
                blob = scrub(text).encode()
            os.makedirs(os.path.dirname(name), exist_ok=True)
            with open(name, 'wb') as f:
                f.write(blob)
            names.append(os.path.relpath(name, out).replace(os.sep, '/'))
    return sorted(names)


def report(out, names):
    lines = []
    for name in names:
        if not (name.startswith(('probe-log/', 'pstore/', 'crash/'))):
            continue
        with open(os.path.join(out, name), encoding='utf-8', errors='replace') as f:
            text = f.read()
        reached, trouble = judge(text)
        lines.append('%s: %s' % (name, 'last stage reached: ' + reached if reached else 'no stage mark in it'))
        lines.extend('    ' + line for line in trouble)
    if not lines:
        lines.append('No kernel log came back: neither a probe log on userdata nor anything in ramoops.')
    return '\n'.join(lines)


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument('--address', required=True, help="the unit's address on your network")
    ap.add_argument('--user', default='root')
    ap.add_argument('--out', help='where to put it (default: probe-<date and time> here)')
    ap.add_argument('--ssh', default='ssh')
    ap.add_argument('--ssh-option', action='append', default=[], help='passed to ssh as -o <option>')
    a = ap.parse_args()
    out = a.out or time.strftime('probe-%Y%m%d-%H%M%S')
    command = [a.ssh, '-o', 'ConnectTimeout=10']
    for option in a.ssh_option:
        command += ['-o', option]
    r = subprocess.run(command + ['%s@%s' % (a.user, a.address), REMOTE], stdout=subprocess.PIPE)
    if not r.stdout:
        sys.exit('nothing came back from %s (ssh ended with %d)' % (a.address, r.returncode))
    os.makedirs(out, exist_ok=True)
    names = store(r.stdout, out)
    print('%d files in %s' % (len(names), os.path.abspath(out)))
    print(report(out, names))


if __name__ == '__main__':
    main()
