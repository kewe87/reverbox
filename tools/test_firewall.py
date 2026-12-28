#!/usr/bin/env python3
"""Offline tests for the Dot's firewall (linux/rootfs/usr/local/sbin/techo5-firewall), against a stand-in
for iptables that keeps each chain in a file. No root, no network.

    python3 tools/test_firewall.py
"""
import os
import shutil
import subprocess
import tempfile
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
SCRIPT = os.path.join(HERE, 'linux', 'rootfs', 'usr', 'local', 'sbin', 'techo5-firewall')
TOOLS = ('iptables-legacy', 'ip6tables-legacy')

# Enough of iptables for the script: a chain is a file, a rule a line of it. With NO_OWNER set a rule that
# uses the owner match fails, as on a kernel built without it; with NO_REJECT one that adds a REJECT rule
# does; with NO_DROP the DROP policy does.
MOCK = r'''#!/bin/sh
d="$MOCK/${0##*/}"
[ "$1" = -w ] && shift
op=$1 c=$2
shift 2
[ -n "$NO_OWNER" ] && case " $* " in *" owner "*) exit 2 ;; esac
[ -n "$NO_REJECT" ] && [ "$op" = -A ] && case " $* " in *" REJECT "*)
	echo "iptables: No chain/target/match by that name." >&2; exit 1 ;;
esac
case $op in
-P) [ -n "$NO_DROP" ] && [ "$1" = DROP ] && exit 1; echo "$1" > "$d/$c.policy" ;;
-N) [ -e "$d/$c" ] && exit 1; : > "$d/$c" ;;
-F) [ -e "$d/$c" ] || exit 1; : > "$d/$c" ;;
-X) [ -e "$d/$c" ] && [ ! -s "$d/$c" ] || exit 1; rm "$d/$c" ;;
-C) [ -e "$d/$c" ] && grep -qxF -e "$*" "$d/$c" ;;
-A) [ -e "$d/$c" ] || exit 1; printf '%s\n' "$*" >> "$d/$c" ;;
-I) [ -e "$d/$c" ] || exit 1
	case $1 in [0-9]*) shift ;; esac
	{ printf '%s\n' "$*"; cat "$d/$c"; } > "$d/$c.new" && mv "$d/$c.new" "$d/$c" ;;
-D) [ -e "$d/$c" ] && grep -qxF -e "$*" "$d/$c" || exit 1
	awk -v r="$*" '$0 == r && !done { done = 1; next } { print }' "$d/$c" > "$d/$c.new" && mv "$d/$c.new" "$d/$c" ;;
*) exit 2 ;;
esac
'''

# The TCP ports of the add-on catalog's reserved list (TECHO5's feature/addons/catalog) but SSH's.
RESERVED = (4070, 5000, 6053, 6638, 7000, 8181, 8443, 8554, 8928, 8940)
JUMP = '-o lo -p tcp -m owner --uid-owner 30000-30999 -j TECHO5-ADDON-LO'
REFUSED = ['-j TECHO5-ADDON-OK'] + ['-p tcp --dport %d -j REJECT --reject-with tcp-reset' % p for p in RESERVED]
DROPPED = ['-j TECHO5-ADDON-OK'] + ['-p tcp --dport %d -j DROP' % p for p in RESERVED]


@unittest.skipUnless(shutil.which('sh'), 'no shell to run the firewall with')
class Firewall(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.dir = tmp.name.replace('\\', '/')
        for d in ('bin', 'run') + TOOLS:
            os.mkdir(os.path.join(self.dir, d))
        for tool in TOOLS:
            self.write('bin/' + tool, MOCK)
            self.write(tool + '/INPUT', '')
            self.write(tool + '/OUTPUT', '')
        for program in ('techo5-nqptp', 'techo5-shairport-sync'):
            self.write('bin/' + program, '#!/bin/sh\n')
        with open(SCRIPT, encoding='utf-8') as f:
            script = f.read()
        # A /proc/sys entry read a byte at a time, as the shell's read does, gives its first byte only; a file
        # standing in for one does not show that.
        self.assertNotRegex(script, r'\bread [^\n]*< */proc/sys/')
        # The stand-ins first on PATH; pwd spells the folder as PATH wants it, on Windows too (Git Bash).
        self.assertIn('\nPATH=/usr/local/sbin:', script)
        script = script.replace('\nPATH=', '\nPATH="$(cd \'%s/bin\' && pwd)":' % self.dir, 1)
        for old, new in (('/usr/local/bin/techo5-', '/bin/techo5-'),
                         ('/proc/sys/net/ipv4/ip_local_port_range', '/port_range'),
                         ('/run/', '/run/')):
            script = script.replace(old, self.dir + new)
        self.write('techo5-firewall', script)

    def write(self, name, text):
        path = os.path.join(self.dir, name)
        with open(path, 'w', encoding='utf-8', newline='\n') as f:
            f.write(text)
        os.chmod(path, 0o755)

    def run_it(self, **env):
        return subprocess.run(['sh', self.dir + '/techo5-firewall'], env=dict(os.environ, MOCK=self.dir, **env),
                              stdout=subprocess.PIPE, stderr=subprocess.STDOUT, universal_newlines=True)

    def rules(self, tool, chain):
        """A chain's rules, or None when there is no such chain."""
        path = os.path.join(self.dir, tool, chain)
        if not os.path.exists(path):
            return None
        with open(path, encoding='utf-8') as f:
            return f.read().splitlines()

    def marked(self, name):
        return os.path.exists(os.path.join(self.dir, 'run', name))

    def test_addons_are_kept_off_techo5s_ports(self):
        self.assertEqual(self.run_it().returncode, 0)
        through = '-p tcp --dport 8181 -m owner --uid-owner 30000 -j ACCEPT'  # the daemon's, for a media add-on
        for tool in TOOLS:
            self.write(tool + '/TECHO5-ADDON-OK', through + '\n')
        r = self.run_it()
        self.assertEqual(r.returncode, 0, r.stdout)
        self.assertIn("add-ons kept off TECHO5's ports", r.stdout)
        for tool in TOOLS:
            self.assertEqual(self.rules(tool, 'OUTPUT'), [JUMP], tool)
            self.assertEqual(self.rules(tool, 'TECHO5-ADDON-LO'), REFUSED, tool)
            self.assertEqual(self.rules(tool, 'TECHO5-ADDON-OK'), [through], tool)
            self.assertIsNone(self.rules(tool, 'TECHO5-ADDON-TRY'), tool)
        self.assertFalse(self.marked('techo5-no-addon-fence'))

    def test_without_the_reject_target_the_ports_are_dropped(self):
        through = '-p tcp --dport 8181 -m owner --uid-owner 30000 -j ACCEPT'
        r = self.run_it(NO_REJECT='1')
        self.assertEqual(r.returncode, 0, r.stdout)
        self.assertIn("add-ons kept off TECHO5's ports", r.stdout)
        self.assertNotIn('No chain/target/match', r.stdout)
        for tool in TOOLS:
            self.write(tool + '/TECHO5-ADDON-OK', through + '\n')
        # Run again, on the same kernel or one that now takes REJECT, nothing changes.
        for env in ({'NO_REJECT': '1'}, {}):
            self.assertEqual(self.run_it(**env).returncode, 0)
            for tool in TOOLS:
                self.assertEqual(self.rules(tool, 'OUTPUT'), [JUMP], tool)
                self.assertEqual(self.rules(tool, 'TECHO5-ADDON-LO'), DROPPED, tool)
                self.assertEqual(self.rules(tool, 'TECHO5-ADDON-OK'), [through], tool)
                self.assertIsNone(self.rules(tool, 'TECHO5-ADDON-TRY'), tool)
            self.assertFalse(self.marked('techo5-no-addon-fence'))

    def test_without_the_reject_target_or_the_owner_match(self):
        r = self.run_it(NO_REJECT='1', NO_OWNER='1')
        self.assertEqual(r.returncode, 0, r.stdout)
        self.assertTrue(self.marked('techo5-no-addon-fence'))
        for tool in TOOLS:
            self.assertEqual(self.rules(tool, 'OUTPUT'), [], tool)
            for chain in ('TECHO5-ADDON-LO', 'TECHO5-ADDON-OK', 'TECHO5-ADDON-TRY'):
                self.assertIsNone(self.rules(tool, chain), (tool, chain))

    def test_without_the_owner_match(self):
        r = self.run_it(NO_OWNER='1')
        self.assertEqual(r.returncode, 0, r.stdout)
        self.assertIn('add-ons could not be fenced', r.stdout)
        self.assertTrue(self.marked('techo5-no-addon-fence'))
        for tool in TOOLS:
            self.assertEqual(self.rules(tool, 'OUTPUT'), [], tool)
            self.assertIsNone(self.rules(tool, 'TECHO5-ADDON-LO'), tool)
            self.assertIsNone(self.rules(tool, 'TECHO5-ADDON-OK'), tool)
            self.assertEqual(self.rules(tool, 'INPUT.policy'), ['DROP'], tool)
        without = [self.rules(tool, 'INPUT') for tool in TOOLS]
        # With it again, the mark goes, and the inbound side is the same either way.
        self.assertEqual(self.run_it().returncode, 0)
        self.assertFalse(self.marked('techo5-no-addon-fence'))
        self.assertEqual([self.rules(tool, 'INPUT') for tool in TOOLS], without)

    def test_an_airplay_sender_gets_the_kernels_port_range_only(self):
        for text, want in (('40000\t41000\n', '40000:41000'), ('2000\t61000\n', '10000:61000'),
                           ('', '32768:60999'), (None, '32768:60999')):
            if text is None:
                os.remove(os.path.join(self.dir, 'port_range'))
            else:
                self.write('port_range', text)
            self.assertEqual(self.run_it().returncode, 0)
            for tool in TOOLS:
                ports = [r.split('--dport ')[1].split()[0] for r in self.rules(tool, 'TECHO5-AP2') if '--rcheck' in r]
                self.assertEqual(ports, [want, want], (tool, text))

    def test_the_status_says_whether_inbound_is_closed(self):
        self.assertNotEqual(self.run_it(NO_DROP='1').returncode, 0)


if __name__ == '__main__':
    unittest.main()
