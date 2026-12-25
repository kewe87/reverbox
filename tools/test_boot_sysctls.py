#!/usr/bin/env python3
"""Offline tests for the network and perf settings boot.sh makes (t5_sysctls), against a stand-in for
/proc/sys: what is written, that a low fragment threshold goes in before its high one, and that an entry
the kernel does not have is skipped. No root, no network.

    python3 tools/test_boot_sysctls.py
"""
import os
import re
import shutil
import subprocess
import tempfile
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
BOOT = os.path.join(HERE, 'linux', 'rootfs', 'etc', 'techo5', 'boot.sh')

FRAGS = ('net/ipv4/ipfrag', 'net/ipv6/ip6frag', 'net/netfilter/nf_conntrack_frag6')
REDIRECTS = ['net/%s/conf/%s/accept_redirects' % (f, i) for f in ('ipv4', 'ipv6')
             for i in ('all', 'default', 'lo', 'usb0')]


def defaults():
    """The entries as a 3.18 kernel of these units starts with them."""
    d = {}
    for p in FRAGS:
        d[p + '_low_thresh'] = '3145728'
        d[p + '_high_thresh'] = '4194304'
    for r in REDIRECTS:
        d[r] = '1'
    d['net/netfilter/nf_conntrack_helper'] = '1'
    d['kernel/perf_event_paranoid'] = '1'
    return d


def wanted():
    d = {}
    for p in FRAGS:
        d[p + '_low_thresh'] = '196608'
        d[p + '_high_thresh'] = '262144'
    for r in REDIRECTS:
        d[r] = '0'
    d['net/netfilter/nf_conntrack_helper'] = '0'
    d['kernel/perf_event_paranoid'] = '2'
    return d


def functions():
    """t5_set and t5_sysctls out of boot.sh, which starts the unit when it is run whole."""
    with open(BOOT, encoding='utf-8') as f:
        src = f.read()
    start = src.index('t5_set() {')
    end = src.index('\nt5_sysctls\n', start)
    return src[start:end] + '\n'


# The kernel's own limits on the fragment thresholds (proc_dointvec_minmax): a high one is not taken
# under the low one there is, nor a low one over the high one. Every write is printed.
KERNEL = r'''
t5_set() {
    [ -w "$1" ] || return 1
    case "$1" in
    *_high_thresh) [ "$2" -ge "$(cat "${1%_high_thresh}_low_thresh")" ] || { echo "EINVAL ${1#$T5_PROC_SYS/}"; return 1; } ;;
    *_low_thresh) [ "$2" -le "$(cat "${1%_low_thresh}_high_thresh")" ] || { echo "EINVAL ${1#$T5_PROC_SYS/}"; return 1; } ;;
    esac
    echo "set ${1#$T5_PROC_SYS/} $2"
    echo "$2" > "$1"
}
'''


class BootSysctls(unittest.TestCase):
    shell = ['sh']

    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.sys = os.path.join(self.tmp.name, 'sys')
        self.lib = os.path.join(self.tmp.name, 'lib.sh')
        with open(self.lib, 'w', encoding='utf-8', newline='\n') as f:
            f.write(functions())

    def make(self, entries):
        for name, value in entries.items():
            path = os.path.join(self.sys, *name.split('/'))
            os.makedirs(os.path.dirname(path), exist_ok=True)
            with open(path, 'w') as f:
                f.write(value + '\n')

    def values(self):
        got = {}
        for d, _, files in os.walk(self.sys):
            for n in files:
                with open(os.path.join(d, n)) as f:
                    got[os.path.relpath(os.path.join(d, n), self.sys).replace(os.sep, '/')] = f.read().strip()
        return got

    def run_boot(self, kernel=False):
        env = dict(os.environ, LIB=self.lib, KERNEL=KERNEL if kernel else '', T5_PROC_SYS=self.sys)
        r = subprocess.run(self.shell + ['-c', '. "$LIB"; eval "$KERNEL"; t5_sysctls'], env=env,
                           capture_output=True, text=True)
        self.assertEqual(r.stderr, '')
        return r.stdout

    def test_every_setting(self):
        self.make(defaults())
        self.run_boot()
        self.assertEqual(self.values(), wanted())

    def test_the_kernel_takes_each_threshold_in_this_order(self):
        self.make(defaults())
        out = self.run_boot(kernel=True)
        self.assertNotIn('EINVAL', out)
        for p in FRAGS:
            self.assertLess(out.index('set %s_low_thresh 196608' % p), out.index('set %s_high_thresh 262144' % p))
        self.assertEqual(self.values(), wanted())

    def test_entries_the_kernel_lacks_are_skipped(self):
        # No connection tracking, no IPv6 and no perf events: nothing is made, nothing is said.
        have = {k: v for k, v in defaults().items() if k.startswith('net/ipv4/')}
        self.make(have)
        self.assertEqual(self.run_boot(), '')
        self.assertEqual(self.values(), {k: v for k, v in wanted().items() if k in have})

    def test_an_empty_proc_sys(self):
        os.makedirs(self.sys)
        self.assertEqual(self.run_boot(), '')
        self.assertEqual(self.values(), {})

    def test_boot_makes_them_before_the_network(self):
        with open(BOOT, encoding='utf-8') as f:
            lines = f.read().splitlines()
        call = lines.index('t5_sysctls')
        net = [i for i, l in enumerate(lines) if re.search(r'^[^#]*techo5-(firewall|net)\b', l)
               and 'ln -sfn' not in l and not l.startswith('for t in ')]
        self.assertTrue(net)
        self.assertLess(call, min(net))


@unittest.skipUnless(shutil.which('busybox'), 'needs busybox on the host')
class BootSysctlsBusybox(BootSysctls):
    """The same, in the ash the units run."""
    shell = ['busybox', 'sh']


if __name__ == '__main__':
    unittest.main()
