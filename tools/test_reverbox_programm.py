#!/usr/bin/env python3
"""Tests for the one program (tools/reverbox.py and its starters). No device, no network: ssh, ssh-keygen and the
tools are stand-ins, the mDNS answers come from a responder on 127.0.0.1, and the release is made up.

    python3 tools/test_reverbox_programm.py
"""
import contextlib
import gzip
import hashlib
import io
import json
import os
import re
import shutil
import socket
import subprocess
import sys
import tempfile
import threading
import unittest
import zipfile
from unittest import mock

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import reverbox  # noqa: E402
import reverbox_net as net  # noqa: E402
import reverbox_ui  # noqa: E402
import reverbox_update as update  # noqa: E402
import reverboxlib  # noqa: E402

with open(os.path.join(HERE, 'testdata', 'reverbox-made-up.json'), encoding='utf-8') as _f:
    MADE_UP = json.load(_f)

SERIAL = 'G0911XY012345678'
OTHER_SERIAL = 'G0911ZZ098765432'
TYPE = 'A7WXQPH584YP'
OLD, NEW = '2026.12.2', '2026.12.3'
KERNEL_618 = 'Linux version 6.18.71-techo5-radar (build@host) (gcc) #1 SMP Mon Dec 28 10:00:00 UTC 2026'
KERNEL_61 = 'Linux version 6.1.196-techo5-radar (build@host) (gcc) #1 SMP Mon Dec 14 10:00:00 UTC 2026'
# Words only a developer knows, which have no place on the screen.
JARGON = re.compile(r'\b(slot|slots|slotctl|boot[- ]?image|bootimage|manifest|mdns|partition\w*|initramfs|'
                    r'sha-?256|md5|dropbear|boot_b|p11|p12)\b', re.IGNORECASE)

# ssh as the program and the tools call it: what the Echo is like is in the state file beside it, and everything
# that was asked of it goes into commands.log.
FAKE_SSH = r'''
import hashlib, json, os, re, sys
here = os.path.dirname(os.path.abspath(__file__))
state_file = os.path.join(here, 'echo.json')
with open(state_file, encoding='utf-8') as f:
    st = json.load(f)
command = sys.argv[-1]
options = [sys.argv[i + 1] for i, a in enumerate(sys.argv) if a == '-o']


def save():
    with open(state_file, 'w', encoding='utf-8') as f:
        json.dump(st, f)


def log(text):
    with open(os.path.join(here, 'commands.log'), 'a', encoding='utf-8') as f:
        f.write(json.dumps(text) + '\n')


def refuse(message):
    sys.stderr.write(message + '\n')
    sys.exit(255)


ssh = st.get('ssh', ['ok'])
now = ssh[0]
if 'echo type=' in command and len(ssh) > 1:
    st['ssh'] = ssh[1:]
    save()
if now == 'off':
    refuse('ssh: connect to host 127.0.0.1 port 22: Connection refused')
if now == 'unreachable':
    refuse('ssh: connect to host 192.0.2.1 port 22: Connection timed out')
if now == 'denied' or (now == 'denied-own' and any(o.startswith('IdentityFile=') for o in options)):
    refuse('root@127.0.0.1: Permission denied (publickey,password).')
if now == 'hostkey':
    refuse('@@@@@@@\n@ WARNING: REMOTE HOST IDENTIFICATION HAS CHANGED! @\nHost key verification failed.')
guard = re.match(r'\[ "\$\(.*?\)" = (\S+) \] \|\| \{ echo "another unit.*?; exit 1; \}\n', command, re.S)
if guard:
    wanted = guard.group(1).strip("'")
    if wanted != st['serial']:
        print('another unit answers at this address now; nothing was written to it')
        sys.exit(1)
    command = command[guard.end():]
if 'echo type=' in command:
    booted = st['booted']
    print('type=%s' % st['type'])
    print('serial=%s' % st['serial'])
    print('kernel=%s' % st['banner'].split()[2])
    print('banner=%s' % st['banner'])
    print('release=%s' % st['slots'][booted]['release'])
    print('booted=%s' % booted)
    print('active=%s' % st['active'])
    for s in 'ab':
        print('state_%s=%s' % (s, st['slots'][s]['state']))
        print('release_%s=%s' % (s, st['slots'][s]['release']))
    print('fixed=%s' % ('y' if st['rescue'] != 'missing' else ''))
    print('boot_id=boot-%d' % st['boots'])
    print('free=%d' % st['free'])
    print('end=yes')
    if st['slots'][booted]['state'].startswith('trial'):
        st['slots'][booted]['state'] = 'good'
        save()
    sys.exit(0)
if command == 'cat /dev/mmcblk0p11':
    sys.stdout.write('RESCUE:' + st['rescue'])
    sys.exit(0)
log(command)
upload = os.path.join(here, 'upload.bin')
if command.startswith('rm -f /store/techo5/reverbox-update'):
    if os.path.exists(upload):
        os.remove(upload)
elif command.startswith('cat > /store/techo5/reverbox-update'):
    data = sys.stdin.buffer.read()
    if st.get('break_upload'):
        st['break_upload'] = False
        save()
        with open(upload, 'wb') as f:
            f.write(data[:len(data) // 2])
        refuse('Connection reset by peer')
    with open(upload, 'wb') as f:
        f.write(data)
elif command.startswith('sha256sum < '):
    with open(upload, 'rb') as f:
        print(hashlib.sha256(f.read()).hexdigest() + '  -')
elif command.startswith('slotctl install'):
    target = 'b' if st['active'] == 'a' else 'a'
    if target == st['booted']:
        print('slotctl: slot %s is the running root; refusing to overwrite it' % target)
        sys.exit(1)
    st['slots'][target] = {'release': st['offered'], 'state': 'trial 2'}
    st['active'] = target
    save()
    os.remove(upload)
    print('slotctl: unpacking into slot %s' % target)
    print('slotctl: slot %s: %s - trial 2; active: %s' % (target, st['offered'], target))
    if st.get('die_after_install'):
        st['die_after_install'] = False
        save()
        refuse('Connection reset by peer')
elif 'reboot' in command:
    st['boots'] += 1
    if st.get('new_is_broken') and st['active'] != st['booted']:
        st['slots'][st['active']]['state'] = 'bad'
        st['active'] = st['booted']
    st['booted'] = st['active']
    save()
else:
    print('the stand-in does not know: ' + command)
    sys.exit(1)
'''

# backup.py, update-boot.py and install-rescue.py as the program calls them.
FAKE_TOOL = r'''
import json, os, sys
here = os.path.dirname(os.path.abspath(__file__))
top = os.path.dirname(here)
name = os.path.basename(__file__)
args = sys.argv[1:]
with open(os.path.join(top, 'tools.log'), 'a', encoding='utf-8') as f:
    f.write(json.dumps([name] + args) + '\n')
with open(os.path.join(top, 'echo.json'), encoding='utf-8') as f:
    st = json.load(f)


def value(flag):
    return args[args.index(flag) + 1]


def save():
    with open(os.path.join(top, 'echo.json'), 'w', encoding='utf-8') as f:
        json.dump(st, f)


fail = st.get('tool_fails', {}).get(name)
if fail:
    st['tool_fails'].pop(name)
    save()
    print('error: ' + fail)
    sys.exit(1)
if name == 'backup.py':
    folder = os.path.join(value('--backups'), value('--serial'))
    os.makedirs(folder, exist_ok=True)
    with open(os.path.join(folder, 'recovery.img'), 'wb') as f:
        f.write(b'ANDROID!' + bytes(100))
    print('== backups to ' + folder)
elif name == 'update-boot.py':
    print('== boot image')
    print('== Rescue Mode')
    print('== flashing 127.0.0.1')
    print('   rebooting into the new image; waiting for a healthy boot')
    st['banner'] = st['kernel61'] if '--linux-61' in args else st['kernel618']
    if '--linux-61' not in args:
        st['rescue'] = 'current'
    st['boots'] += 1
else:
    print('== Rescue Mode')
    print('   the unit restarts, tests the rescue system and comes back by itself')
    print('   Rescue Mode: passed its test; the unit counts on it')
    st['rescue'] = 'current'
    st['boots'] += 1
save()
'''

FAKE_KEYGEN = r'''
import json, os, sys
with open(os.path.join(os.path.dirname(os.path.abspath(__file__)), 'made-up.json'), encoding='utf-8') as f:
    made_up = json.load(f)
if '-R' in sys.argv:
    with open(os.path.join(os.path.dirname(os.path.abspath(__file__)), 'forgotten.log'), 'a') as f:
        f.write(' '.join(sys.argv[1:]) + '\n')
else:
    path = sys.argv[sys.argv.index('-f') + 1]
    with open(path, 'w') as f:
        f.write(made_up['private_key_file'])
    with open(path + '.pub', 'w') as f:
        f.write(made_up['public_key'] + '\n')
'''

FAKE_CLIP = r'''
import os, sys
with open(os.path.join(os.path.dirname(os.path.abspath(__file__)), 'clipboard.txt'), 'wb') as f:
    f.write(sys.stdin.buffer.read())
'''


def dns_name(*labels):
    return b''.join(bytes([len(p)]) + p for p in (label.encode('utf-8') for label in labels)) + b'\0'


def dns_record(name, kind, data):
    return name + kind.to_bytes(2, 'big') + b'\0\x01' + b'\0\0\0\x78' + len(data).to_bytes(2, 'big') + data


def announcement(devices):
    """An mDNS answer for devices: (node, friendly name, address, port, {txt})."""
    records = []
    service = dns_name('_esphomelib', '_tcp', 'local')
    for node, name, address, port, txt in devices:
        instance = dns_name(node, '_esphomelib', '_tcp', 'local')
        host = dns_name(node, 'local')
        pairs = [('%s=%s' % kv).encode('utf-8') for kv in dict(txt, friendly_name=name).items()]
        records += [dns_record(service, 12, instance),
                    dns_record(instance, 33, b'\0\0\0\0' + port.to_bytes(2, 'big') + host),
                    dns_record(instance, 16, b''.join(bytes([len(p)]) + p for p in pairs)),
                    dns_record(host, 1, socket.inet_aton(address))]
    return b'\0\0\x84\0\0\0' + len(records).to_bytes(2, 'big') + b'\0\0\0\0' + b''.join(records)


class Responder:
    """Answers mDNS questions on 127.0.0.1 with what is announced."""

    def __init__(self):
        self.devices = []
        self.socket = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
        self.socket.bind(('127.0.0.1', 0))
        self.socket.settimeout(0.1)
        self.address = '127.0.0.1:%d' % self.socket.getsockname()[1]
        self.closed = False
        self.thread = threading.Thread(target=self.serve, daemon=True)
        self.thread.start()

    def serve(self):
        while not self.closed:
            try:
                _, source = self.socket.recvfrom(9000)
                if self.devices:
                    self.socket.sendto(announcement(self.devices), source)
            except OSError:
                continue

    def close(self):
        self.closed = True
        self.thread.join(2)
        self.socket.close()


def echo_txt(board='radar', mac='aabbccddeeff'):
    return {'platform': 'echolocal', 'board': board, 'mac': mac, 'version': '2026.9.0', 'api_encryption': 'Noise'}


class Clock:
    """time, for the waits in reverbox_update: a sleep passes at once."""

    def __init__(self):
        self.now = 1000.0

    def time(self):
        return self.now

    def sleep(self, seconds):
        self.now += seconds


def free_port():
    with socket.socket() as s:
        s.bind(('127.0.0.1', 0))
        return s.getsockname()[1]


class Home(unittest.TestCase):
    """A made-up household: one Echo, the program's folder, the stand-ins."""

    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.dir = temp.name
        self.tools = os.path.join(self.dir, 'tools')
        os.makedirs(self.tools)
        self.put('made-up.json', json.dumps(MADE_UP))
        self.put('ssh.py', FAKE_SSH)
        self.put('keygen.py', FAKE_KEYGEN)
        self.put('clip.py', FAKE_CLIP)
        for tool in ('backup.py', 'update-boot.py', 'install-rescue.py'):
            self.put(os.path.join('tools', tool), FAKE_TOOL)
        self.responder = Responder()
        self.addCleanup(self.responder.close)
        # What listens where the Echo's Home Assistant port is.
        self.api = socket.socket()
        self.api.bind(('127.0.0.1', 0))
        self.api.listen(64)
        self.addCleanup(self.api.close)
        self.port = self.api.getsockname()[1]
        self.responder.devices = [('kueche', 'Küche', '127.0.0.1', self.port, echo_txt())]
        self.echo()
        env = {'REVERBOX_HOME': os.path.join(self.dir, 'home'), 'REVERBOX_STARTER_DIR': os.path.join(self.dir, 'start'),
               'REVERBOX_TOOLS': self.tools, 'REVERBOX_SSH': self.path('ssh.py'),
               'REVERBOX_SSH_KEYGEN': self.path('keygen.py'), 'REVERBOX_CLIP': self.path('clip.py'),
               'REVERBOX_MDNS': self.responder.address, 'REVERBOX_LANG': 'de', 'REVERBOX_BACKUPS': '',
               'REVERBOX_WORK': '', 'REVERBOX_ARGS': '', 'TECHO5_BACKUPS': '', 'TECHO5_WORK': ''}
        patcher = mock.patch.dict(os.environ, env)
        patcher.start()
        self.addCleanup(patcher.stop)
        self.published = NEW
        self.rootfs_bytes = b'the root filesystem of ' + NEW.encode()
        self.rootfs_sent = None  # what the download brings, when not that

    def path(self, name):
        return os.path.join(self.dir, name)

    def put(self, name, text):
        with open(self.path(name), 'w', encoding='utf-8') as f:
            f.write(text)

    def echo(self, version=NEW, banner=KERNEL_618, rescue='current', **more):
        release = 'reverbox v%s (0123abc)' % version
        state = dict(type=TYPE, serial=SERIAL, banner=banner, kernel61=KERNEL_61, kernel618=KERNEL_618,
                     booted='a', active='a', boots=1, free=400000, rescue=rescue,
                     offered='reverbox v%s (fedcba9)' % NEW,
                     slots={'a': {'release': release, 'state': 'good'}, 'b': {'release': release, 'state': 'good'}},
                     ssh=['ok'])
        state.update(more)
        self.put('echo.json', json.dumps(state))

    def state(self):
        with open(self.path('echo.json'), encoding='utf-8') as f:
            return json.load(f)

    def lines(self, name):
        if not os.path.exists(self.path(name)):
            return []
        with open(self.path(name), encoding='utf-8') as f:
            return [json.loads(line) for line in f]

    def writes(self):
        """What changed anything on the Echo: commands over ssh, and runs of tools that write it."""
        return self.lines('commands.log') + [t for t in self.lines('tools.log') if t[0] != 'backup.py']

    def tool_runs(self):
        return [t[0] for t in self.lines('tools.log')]

    def forget_runs(self):
        for name in ('commands.log', 'tools.log'):
            if os.path.exists(self.path(name)):
                os.remove(self.path(name))

    def release_stand_in(self):
        test = self

        class Release:
            def __init__(self, repo, tag, workdir):
                self.version, self.dir = 'v' + test.published, os.path.join(workdir, 'release')
                os.makedirs(self.dir, exist_ok=True)
                self.manifest = {'rootfs': {'arm-dot': {'url': 'https://example.invalid/rootfs.tar.gz',
                                                        'sha256': hashlib.sha256(test.rootfs_bytes).hexdigest()}}}
                print('   release manifest signed by the project key')

            def signed(self, name):
                return {'sha256': ''}

            def rootfs(self, arch):
                out = os.path.join(self.dir, 'rootfs.tar.gz')

                def open_url(url):
                    return contextlib.closing(io.BytesIO(test.rootfs_sent or test.rootfs_bytes))
                with mock.patch.object(reverboxlib, '_open', open_url):
                    reverboxlib.download_checked(self.manifest['rootfs'][arch]['url'], out,
                                                 self.manifest['rootfs'][arch]['sha256'])
                return out

            def asset(self, name):
                out = os.path.join(self.dir, name)
                data = {'reverbox-kernel-618.zImage-dtb': b'zImage' + gzip.compress(b'\0' + KERNEL_618.encode() + b'\n\0'),
                        'reverbox-kernel-61.zImage-dtb': b'kernel 6.1', 'reverbox-rescue-arm': b'program'}[name]
                with open(out, 'wb') as f:
                    f.write(data)
                return out
        return Release

    def run_program(self, *argv, typed=''):
        """(exit code, what was on the screen). typed: what the user types; the input ends after it."""
        def read_image(path):
            with open(path, 'rb') as f:
                kind = f.read().decode().split(':', 1)[1]
            program = b'program' if kind == 'current' else b'an older program'
            with open(os.path.join(HERE, 'linux', 'init-rescue'), 'rb') as f:
                init = f.read().replace(b'\r\n', b'\n')
            return b'kernel 6.1', {'usr/local/bin/techo5-rescue': (0o755, program), 'init': (0o755, init)}

        screen, clock, browse = io.StringIO(), Clock(), net.browse
        with mock.patch.object(update.reverboxlib, 'Release', self.release_stand_in()), \
                mock.patch.object(update.build_rescue, 'read_image', read_image), \
                mock.patch.object(update, 'time', clock), \
                mock.patch.object(net, 'browse', lambda wait=4.0: browse(0.6)), \
                mock.patch.object(reverbox, 'SSH_EVERY', 0.05), \
                mock.patch.object(sys, 'stdin', io.StringIO(typed)), \
                contextlib.redirect_stdout(screen), contextlib.redirect_stderr(screen):
            code = reverbox.main(list(argv))
        text = screen.getvalue()
        # The folders of this test have names of their own, which are no words of the program.
        self.assertNotRegex(text.replace(self.dir, ''), JARGON)
        self.assertNotIn('Traceback', text)
        return code, text

    def log(self):
        folder = os.path.join(self.dir, 'home', 'logs')
        out = ''
        for name in sorted(os.listdir(folder)):
            with open(os.path.join(folder, name), encoding='utf-8') as f:
                out += f.read()
        return out

    def install_order(self):
        """The kinds of writes, in order."""
        out = []
        for command in self.lines('commands.log'):
            out.append(next((k for k in ('slotctl install', 'cat >', 'sha256sum', 'reboot', 'rm -f') if k in command), command))
        return out


class Announced(unittest.TestCase):
    """Which of the devices on the network are Echos."""

    def read(self, devices):
        return net.echos([(net.records(announcement(devices)), '10.0.0.9')])

    def test_an_echo_and_what_is_said_about_it(self):
        found = self.read([('kueche', 'Küche', '10.0.0.7', 6053, echo_txt())])
        self.assertEqual(found, [net.Device('Küche', 'kueche', '10.0.0.7', 6053, 'aabbccddeeff', 'radar')])

    def test_other_esphome_devices_are_not_echos(self):
        plug = ('plug', 'Plug', '10.0.0.8', 6053, {'platform': 'ESP8266', 'board': 'radar'})
        bare = ('thing', 'Thing', '10.0.0.6', 6053, {})
        self.assertEqual(self.read([plug, bare]), [])

    def test_other_echo_models_keep_their_board(self):
        found = self.read([('dot', 'Dot', '10.0.0.5', 6053, echo_txt('biscuit'))])
        self.assertEqual([d.board for d in found], ['biscuit'])

    def test_what_is_no_answer_gives_nothing(self):
        good = announcement([('kueche', 'Küche', '10.0.0.7', 6053, echo_txt())])
        for broken in (b'', b'\0\0\x84', b'\0' * 12, good[:30], net.query(net.question(net.SERVICE, 12))):
            self.assertEqual(net.echos([(net.records(broken), '10.0.0.9')]), [], broken[:20])


class Ssh(unittest.TestCase):
    """Which ssh is used: Windows' own before any on PATH, and none that does not start."""

    def folder(self, top, name, content):
        folder = os.path.join(top, name)
        os.makedirs(folder)
        for program in ('ssh', 'ssh-keygen'):
            path = os.path.join(folder, program + ('.exe' if os.name == 'nt' else ''))
            with open(path, 'wb') as f:
                f.write(content)
            os.chmod(path, 0o755)
        return folder

    def test_one_that_does_not_start_is_passed_over(self):
        with tempfile.TemporaryDirectory() as top:
            # As an ssh whose libraries are missing: it is there, and ends without doing anything.
            broken = self.folder(top, 'broken', b'not a program' if os.name == 'nt' else b'#!/bin/sh\nexit 127\n')
            if os.name == 'nt':
                good = os.path.join(os.environ['SystemRoot'], 'System32', 'OpenSSH')
                if not os.path.exists(os.path.join(good, 'ssh.exe')):
                    self.skipTest('no OpenSSH in Windows here')
            else:
                good = self.folder(top, 'good', b'#!/bin/sh\nexit 1\n')
            empty = os.path.join(top, 'empty')
            os.makedirs(empty)
            pair = net.openssh([empty, broken, good])
            self.assertEqual([os.path.dirname(p) for p in pair], [good, good])
            self.assertEqual(net.openssh([empty, broken]), ('', ''))

    @unittest.skipUnless(os.name == 'nt', 'Windows only')
    def test_windows_own_comes_first(self):
        folders = [os.path.normcase(f) for f in net.openssh_folders()]
        system = os.path.normcase(os.path.join(os.environ['SystemRoot'], 'System32', 'OpenSSH'))
        self.assertEqual(folders[1], system)
        self.assertIn('sysnative', folders[0])

    def test_a_program_that_cannot_make_the_key_is_said_as_such(self):
        with tempfile.TemporaryDirectory() as top:
            failing = os.path.join(top, 'keygen.py')
            with open(failing, 'w') as f:
                f.write('import sys\nsys.exit(1)\n')
            with self.assertRaises(OSError):
                net.own_key(os.path.join(top, 'home'), failing)


class TheCard(Home):
    """What is found on the Echo, and what the menu offers for it. 0 or no input writes nothing."""

    def card(self, typed='0\n'):
        code, text = self.run_program(typed=typed)
        self.assertEqual(code, 0, text)
        self.assertEqual(self.writes(), [])
        return text

    def test_all_current(self):
        text = self.card('\n')
        self.assertIn('„Küche“, 2. Generation, passt', text)
        self.assertIn('Reverbox %s' % NEW, text)
        self.assertIn('Linux 6.18', text)
        self.assertRegex(text, r'Rettungsmodus +bereit')
        self.assertIn('Alles ist auf dem neuesten Stand', text)
        self.assertNotIn('Alles aktualisieren', text)
        self.assertRegex(text, r'0  Beenden +<- Enter')

    def test_old_software(self):
        self.echo(version=OLD)
        text = self.card()
        self.assertIn('neu: %s' % NEW, text)
        self.assertRegex(text, r'1  Alles aktualisieren +<- Enter')

    def test_old_kernel(self):
        self.echo(banner=KERNEL_61)
        text = self.card()
        self.assertIn('Linux 6.1  ->  neu: 6.18', text)
        self.assertIn('Alles aktualisieren', text)

    def test_another_build_of_618(self):
        self.echo(banner=KERNEL_618.replace('10:00:00', '09:00:00'))
        self.assertIn('neue Fassung', self.card())

    def test_rescue_missing_and_outdated(self):
        for rescue, word in (('missing', 'fehlt'), ('outdated', 'veraltet')):
            self.echo(rescue=rescue)
            text = self.card()
            self.assertRegex(text, r'Rettungsmodus +' + word)
            self.assertIn('Alles aktualisieren', text)

    def test_newer_than_the_release_is_not_behind(self):
        self.echo(version='2026.12.3.1')
        self.assertIn('Alles ist auf dem neuesten Stand', self.card())

    def test_english(self):
        os.environ['REVERBOX_LANG'] = 'en'
        self.echo(version=OLD)
        text = self.card()
        self.assertIn('Update everything', text)
        self.assertNotIn('Alles', text)

    def test_end_of_input_changes_nothing(self):
        self.echo(version=OLD)
        self.card('')

    def test_0_at_the_start_question_writes_nothing(self):
        self.echo(version=OLD, banner=KERNEL_61, rescue='missing')
        text = self.card('1\n0\n')
        self.assertIn('Enter startet, 0 bricht ab', text)
        self.assertIn('Am Echo wurde nichts verändert', text)
        self.assertEqual(self.tool_runs(), [])

    def test_ctrl_c_before_the_start_writes_nothing(self):
        self.echo(version=OLD)
        with mock.patch.object(reverbox_ui.UI, 'confirm', side_effect=KeyboardInterrupt):
            code, text = self.run_program(typed='1\n')
        self.assertEqual(code, 130)
        self.assertIn('nichts verändert', text)
        self.assertEqual(self.writes(), [])

    def test_dry_run(self):
        self.echo(version=OLD, rescue='missing')
        code, text = self.run_program('--dry-run', '--update')
        self.assertEqual(code, 0, text)
        self.assertIn('Nichts wurde auf den Echo geschrieben', text)
        self.assertEqual((self.writes(), self.tool_runs()), ([], []))


class Doing(Home):
    def test_enter_alone_updates_everything(self):
        self.echo(version=OLD, banner=KERNEL_61, rescue='outdated')
        code, text = self.run_program(typed='\n\n')  # Enter at the menu, Enter to start
        self.assertEqual(code, 0, text)
        self.assertEqual(text.count('Deine Wahl'), 1)
        self.assertEqual(self.install_order(), ['rm -f', 'cat >', 'sha256sum', 'slotctl install', 'reboot'])
        self.assertEqual(self.tool_runs(), ['backup.py', 'update-boot.py'])  # the boot image brings Rescue Mode
        state = self.state()
        self.assertEqual((state['booted'], state['banner']), ('b', KERNEL_618))
        self.assertIn('Fertig.', text)
        self.assertIn('SSH', text.split('Fertig.')[1])
        # Run again, nothing is left to do.
        self.forget_runs()
        code, text = self.run_program(typed='\n')
        self.assertIn('Alles ist auf dem neuesten Stand', text)
        self.assertEqual(self.writes(), [])

    def test_the_tools_get_this_echo_and_the_programs_own_ssh(self):
        self.echo(banner=KERNEL_61)
        self.run_program('--update', '--yes')
        run = self.lines('tools.log')[-1]
        self.assertEqual(run[0], 'update-boot.py')
        self.assertEqual(run[run.index('--serial') + 1], SERIAL)
        self.assertEqual(run[run.index('--address') + 1], '127.0.0.1')
        options = [run[i + 1] for i, a in enumerate(run) if a == '--ssh-option']
        self.assertIn('StrictHostKeyChecking=accept-new', options)
        self.assertIn('HostKeyAlias=echo-aabbccddeeff', options)
        self.assertTrue(any(o.startswith('UserKnownHostsFile="') and 'home' in o for o in options), options)
        self.assertFalse(any(o.startswith('ConnectTimeout') for o in options), options)

    def test_only_rescue_is_behind(self):
        self.echo(rescue='outdated')
        code, text = self.run_program('--yes')
        self.assertEqual(code, 0, text)
        run = self.lines('tools.log')[-1]
        self.assertEqual((run[0], run[1]), ('install-rescue.py', 'ensure'))
        self.assertNotIn('--force', run)
        self.assertEqual(self.lines('commands.log'), [])
        self.assertIn('Rettungsmodus: Test bestanden', text)

    def test_software_again_keeps_the_kernel(self):
        code, text = self.run_program(typed='2\n\n')
        self.assertEqual(code, 0, text)
        self.assertEqual(self.install_order(), ['rm -f', 'cat >', 'sha256sum', 'slotctl install', 'reboot'])
        self.assertEqual(self.tool_runs(), [])
        self.assertIn('Reverbox %s läuft' % NEW, text)

    def test_rescue_again_even_when_current(self):
        code, text = self.run_program(typed='3\n\n')
        self.assertEqual(code, 0, text)
        self.assertEqual(self.tool_runs(), ['backup.py', 'install-rescue.py'])
        self.assertIn('--force', self.lines('tools.log')[-1])

    def test_back_to_61_and_only_a_backup_are_under_more(self):
        code, text = self.run_program(typed='4\n1\n\n')
        self.assertEqual(code, 0, text)
        self.assertIn('--linux-61', self.lines('tools.log')[-1])
        self.forget_runs()
        code, text = self.run_program(typed='4\n2\n')
        self.assertEqual(code, 0, text)
        self.assertEqual(self.writes(), [])
        self.assertIn('Die Sicherung liegt in', text)

    def test_more_and_back(self):
        code, text = self.run_program(typed='4\n0\n0\n')
        self.assertEqual((code, self.writes(), self.tool_runs()), (0, [], []), text)

    def test_a_backup_that_is_there_beside_the_starter_is_used(self):
        folder = os.path.join(self.dir, 'start', 'backups', SERIAL)
        os.makedirs(folder)
        open(os.path.join(folder, 'recovery.img'), 'wb').close()
        self.run_program('--reinstall-rescue', '--yes')
        run = self.lines('tools.log')[0]
        self.assertEqual(run[0], 'install-rescue.py')
        self.assertEqual(run[run.index('--backups') + 1], os.path.join(self.dir, 'start', 'backups'))

    def test_the_log_has_no_key_password_or_serial(self):
        said = 'password: %s for %s, psk=%s, key %s %s' % (
            MADE_UP['password'], SERIAL, MADE_UP['psk'], MADE_UP['api_key'], MADE_UP['public_key'])
        self.echo(version=OLD, banner=KERNEL_61, ssh=['off', 'ok'], tool_fails={'update-boot.py': said})
        code, text = self.run_program(typed='\n\n')
        self.assertEqual(code, 1, text)
        log = self.log()
        self.assertIn('update-boot.py', log)
        for secret in (MADE_UP['password'], SERIAL, MADE_UP['psk'], MADE_UP['api_key'], MADE_UP['public_key'].split()[1]):
            self.assertNotIn(secret, log)
            self.assertNotIn(secret, text)


class NotThisOne(Home):
    """A device that is not the one meant is never written to."""

    def nothing_happens(self, *argv, typed='\n\n\n'):
        code, text = self.run_program(*argv, typed=typed)
        self.assertEqual((self.writes(), self.tool_runs()), ([], []), text)
        return code, text

    def test_another_type_over_ssh(self):
        self.echo(version=OLD, type='A3S5BH2HU6VAYF')
        code, text = self.nothing_happens()
        self.assertEqual(code, 1)
        self.assertIn('A3S5BH2HU6VAYF', text)

    def test_another_echo_model_on_the_network_is_named_and_left_alone(self):
        self.responder.devices = [('dot', 'Büro', '127.0.0.1', self.port, echo_txt('biscuit'))]
        code, text = self.nothing_happens(typed='0\n')
        self.assertIn('„Büro“, ein anderes Echo-Modell', text)
        self.assertIn('Keinen Echo gefunden', text)

    def test_techo5_dot(self):
        self.echo(slots={'a': {'release': 'techo5-dot v2.8.0', 'state': 'good'}, 'b': {'release': '', 'state': ''}})
        code, text = self.nothing_happens()
        self.assertIn('nicht Reverbox', text)

    def test_another_serial_than_asked_for(self):
        self.echo(version=OLD)
        code, text = self.nothing_happens('--serial', OTHER_SERIAL, '--update', '--yes')
        self.assertEqual(code, 1)
        self.assertIn('Nichts wurde verändert', text)

    def test_another_unit_answers_in_the_middle(self):
        self.echo(version=OLD)

        def swap(*_):
            state = self.state()
            state['serial'] = OTHER_SERIAL
            self.put('echo.json', json.dumps(state))
            return True
        with mock.patch.object(reverbox_ui.UI, 'confirm', swap):
            code, text = self.run_program(typed='1\n')
        self.assertEqual(code, 1, text)
        self.assertEqual(self.lines('commands.log'), [])
        self.assertNotIn('update-boot.py', self.tool_runs())
        self.assertIn('anderes Gerät', text)

    def test_several_echos(self):
        self.responder.devices.append(('bad', 'Bad', '127.0.0.1', self.port, echo_txt(mac='112233445566')))
        code, text = self.nothing_happens(typed='\n')  # Enter alone picks none
        self.assertIn('Mehrere Echos', text)
        self.assertIn('„Bad“', text)
        self.assertIn('„Küche“', text)
        code, text = self.nothing_happens('--yes')
        self.assertIn('--address', text)
        code, text = self.run_program(typed='2\n0\n')
        self.assertIn('Gefunden: Echo „Küche“', text)

    def test_nothing_found(self):
        self.responder.devices = []
        code, text = self.nothing_happens(typed='\n0\n')  # Enter looks again
        self.assertEqual(code, 0)
        self.assertEqual(text.count('Ich suche'), 2)

    def test_a_wrong_download_is_not_used(self):
        self.echo(version=OLD)
        self.rootfs_sent = b'something else'
        code, text = self.run_program('--update', '--yes')
        self.assertEqual(code, 1, text)
        self.assertEqual(self.lines('commands.log'), [])
        self.assertNotIn('update-boot.py', self.tool_runs())
        self.assertIn('nicht richtig angekommen', text)


class Access(Home):
    """SSH does not work yet: the guide for Home Assistant, and it carries on by itself once it does."""

    def guided(self, *ssh):
        self.echo(ssh=list(ssh) + ['ok'])
        code, text = self.run_program(typed='0\n')
        self.assertEqual(code, 0, text)
        self.assertEqual(self.writes(), [])
        self.assertIn('Verbindung steht', text)
        return text

    def clipboard(self):
        with open(self.path('clipboard.txt'), encoding='utf-8') as f:
            return f.read()

    def test_switched_off(self):
        text = self.guided('off', 'off', 'off', 'off')
        self.assertEqual(text.count('Version noch unbekannt'), 1)
        self.assertEqual(text.count('1. Einstellungen'), 1)
        self.assertIn('esphome.kueche_ssh_keys', text)
        self.assertIn('ersetzt', text)
        self.assertNotIn('4. ', text)
        self.assertEqual(self.clipboard(), MADE_UP['public_key'])

    def test_key_not_known(self):
        text = self.guided('denied', 'denied', 'denied')
        self.assertIn('kennt den Schlüssel dieses Computers noch nicht', text)
        self.assertEqual(self.clipboard(), MADE_UP['public_key'])

    def test_no_key_can_be_made(self):
        self.put('keygen.py', 'import sys\nsys.exit(1)\n')
        code, text = self.run_program()
        self.assertEqual(code, 1, text)
        self.assertIn('Dateien angelegt werden dürfen', text)
        self.assertNotIn('Lass den Echo am Strom', text)

    def test_a_key_this_computer_already_has_is_used(self):
        self.echo(ssh=['denied-own'])
        code, text = self.run_program(typed='0\n')
        self.assertEqual(code, 0, text)
        self.assertNotIn('Home Assistant:', text)

    def test_without_a_clipboard_the_line_is_shown(self):
        os.environ['REVERBOX_CLIP'] = self.path('missing-program')
        text = self.guided('off', 'off')
        self.assertIn(MADE_UP['public_key'], text)

    def test_not_reachable(self):
        self.responder.devices[0] = ('kueche', 'Küche', '127.0.0.1', free_port(), echo_txt())
        text = self.guided('unreachable', 'unreachable')
        self.assertIn('antwortet unter 127.0.0.1 nicht', text)
        self.assertNotIn('Schalter „SSH“: einschalten', text)

    def test_changed_host_key_asks_first(self):
        self.echo(ssh=['hostkey'])
        code, text = self.run_program(typed='\n')  # Enter is no
        self.assertEqual(code, 1, text)
        self.assertFalse(os.path.exists(self.path('forgotten.log')))
        self.echo(ssh=['hostkey', 'ok'])
        self.put(os.path.join('home', 'known_hosts'), 'echo-aabbccddeeff an-earlier-host-key\n')
        code, text = self.run_program(typed='j\n0\n')
        self.assertEqual(code, 0, text)
        with open(self.path('forgotten.log'), encoding='utf-8') as f:
            self.assertIn('-R echo-aabbccddeeff', f.read())

    def test_gives_up_after_a_while(self):
        self.echo(ssh=['off'])
        with mock.patch.object(reverbox, 'SSH_WAIT_UNATTENDED', 0.5):
            code, text = self.run_program('--update', '--yes')
        self.assertEqual(code, 1, text)
        self.assertIn('kam nicht zustande', text)

    def test_ctrl_c_while_waiting(self):
        self.echo(ssh=['off'])
        with mock.patch.object(reverbox, 'guide', side_effect=KeyboardInterrupt):
            code, text = self.run_program()
        self.assertEqual(code, 130)
        self.assertEqual(self.writes(), [])


class CutShort(Home):
    """Stopped in the middle and started again, it carries on from where the Echo is."""

    def test_upload_broken_off(self):
        self.echo(version=OLD, break_upload=True)
        code, text = self.run_program('--update', '--yes')
        self.assertEqual(code, 1, text)
        self.assertEqual(self.state()['booted'], 'a')
        code, text = self.run_program('--update', '--yes')
        self.assertEqual(code, 0, text)
        self.assertEqual(self.state()['booted'], 'b')

    def test_written_but_not_restarted(self):
        self.echo(version=OLD, die_after_install=True)
        code, text = self.run_program('--update', '--yes')
        self.assertEqual(code, 1, text)
        self.assertEqual((self.state()['booted'], self.state()['active']), ('a', 'b'))
        self.forget_runs()
        code, text = self.run_program('--update', '--yes')
        self.assertEqual(code, 0, text)
        self.assertIn('begonnenes Update', text)
        self.assertEqual(self.state()['booted'], 'b')
        # What was written is started first: the running system is never written over while unproven.
        self.assertEqual(self.install_order()[:1], ['reboot'])

    def test_boot_image_failed_after_the_system(self):
        self.echo(version=OLD, tool_fails={'update-boot.py': 'sending the image failed'})
        code, text = self.run_program('--update', '--yes')
        self.assertEqual(code, 1, text)
        self.assertIn('starte das Programm noch einmal', text)
        self.forget_runs()
        code, text = self.run_program('--update', '--yes')
        self.assertEqual(code, 0, text)
        self.assertEqual((self.lines('commands.log'), self.tool_runs()), ([], ['update-boot.py']))

    def test_the_new_system_does_not_start(self):
        self.echo(version=OLD, new_is_broken=True)
        code, text = self.run_program('--update', '--yes')
        self.assertEqual(code, 1, text)
        self.assertIn('läuft wieder mit der vorherigen', text)
        self.assertNotIn('update-boot.py', self.tool_runs())

    def test_a_failed_rescue_test_is_said(self):
        self.echo(rescue='missing', tool_fails={'install-rescue.py': 'the rescue system did not pass its test on this unit'})
        code, text = self.run_program('--yes')
        self.assertEqual(code, 1, text)
        self.assertIn('Test des Rettungsmodus ist nicht bestanden', text)
        self.assertIn('Protokoll', text)


class RealTools(unittest.TestCase):
    """What the program passes is taken by the real tools, and it reaches their ssh."""

    def run_tool(self, name, *args):
        with tempfile.TemporaryDirectory() as d:
            seen = os.path.join(d, 'seen.json')
            ssh = os.path.join(d, 'ssh.py')
            with open(ssh, 'w', encoding='utf-8') as f:
                f.write('import json, sys\njson.dump(sys.argv[1:], open(%r, "w"))\nprint("no")\nsys.exit(1)\n' % seen)
            folder = os.path.join(d, 'backups', SERIAL)
            os.makedirs(folder)
            with open(os.path.join(folder, 'recovery.img'), 'wb') as f:
                f.write(b'ANDROID!' + bytes(100))
            argv = [sys.executable, '-B', os.path.join(HERE, name)] + list(args) + [
                '--serial', SERIAL, '--address', '192.0.2.7', '--backups', os.path.join(d, 'backups'), '--ssh', ssh,
                '--ssh-option', 'HostKeyAlias=echo-x', '--ssh-option', 'BatchMode=yes']
            r = subprocess.run(argv, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.STDOUT,
                               timeout=120)
            got = None
            if os.path.exists(seen):
                with open(seen) as f:
                    got = json.load(f)
        return r.returncode, r.stdout.decode('utf-8', 'replace'), got

    def test_backup_and_update_boot(self):
        for name in ('backup.py', 'update-boot.py'):
            code, out, got = self.run_tool(name)
            self.assertEqual(code, 1, out)
            self.assertIn('error:', out)
            self.assertEqual(got[:6], ['-o', 'HostKeyAlias=echo-x', '-o', 'BatchMode=yes', '-o', 'ConnectTimeout=10'], out)

    def test_the_needles_are_what_the_tools_print(self):
        sources = ''
        for name in ('backup.py', 'update-boot.py', 'install-rescue.py'):
            with open(os.path.join(HERE, name), encoding='utf-8') as f:
                sources += f.read()
        for needle, _ in update.PROGRESS:
            # step() prints "== " in front of its text.
            self.assertIn(needle[3:] if needle.startswith('== ') else needle, sources, needle)
        for needle, _ in update.FAILURES:
            self.assertIn(needle, sources, needle)


class Words(unittest.TestCase):
    def test_no_developer_words_on_the_screen(self):
        for key, pair in reverbox_ui.TEXTS.items():
            for text in pair:
                self.assertNotRegex(text, JARGON, key)

    def test_the_log_takes_secrets_out(self):
        log = reverbox_ui.Log()
        log.hide('hunter22')
        text = log.clean(MADE_UP['log_line'])
        for secret in MADE_UP['log_secrets']:
            self.assertNotIn(secret, text)


class AsAProgram(Home):
    """The program started as its own process, its output into a pipe: umlauts arrive as such."""

    def test_umlauts_survive_a_pipe(self):
        self.responder.devices = [('buero', 'Büro', '127.0.0.1', self.port, echo_txt('biscuit'))]
        env = dict(os.environ, PYTHONIOENCODING='cp1252', PYTHONUTF8='0')
        r = subprocess.run([sys.executable, '-B', os.path.join(HERE, 'reverbox.py')], input=b'0\n', env=env,
                           stdout=subprocess.PIPE, stderr=subprocess.STDOUT, timeout=120)
        text = r.stdout.decode('utf-8')
        self.assertEqual(r.returncode, 0, text)
        self.assertIn('„Büro“', text)
        self.assertIn('Außerdem gefunden', text)


REPO = os.path.dirname(HERE)
# A folder name with what trips up scripts: a space, #, &, ! and an umlaut.
AWKWARD = 'Echo # und & mehr ! über'

# Stands in for tools/reverbox.py: says what the starter handed over, and ends with a code of its own.
PROBE_PROGRAM = r'''
import json, os, sys
sys.path.insert(0, os.environ['PROBE_TOOLS'])
import reverbox
words = sys.argv[1:] or reverbox.split_command_line(os.environ.get('REVERBOX_ARGS', ''))
here = os.path.dirname(os.path.abspath(__file__))
sys.stdout.write('PROBE ' + json.dumps({'words': words, 'here': here, 'starter': os.environ['REVERBOX_STARTER_DIR'],
                                        'umlaut': 'Küche'}) + '\n')
sys.exit(7)
'''


class Starter(unittest.TestCase):
    """What the two starters do before the program runs: find Python and the tools."""

    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.dir = temp.name
        self.folder = os.path.join(self.dir, AWKWARD)
        os.makedirs(self.folder)
        self.local = os.path.join(self.dir, 'local')
        os.makedirs(self.local)
        self.env = dict(os.environ, REVERBOX_LANG='de', PROBE_TOOLS=HERE, PYTHONDONTWRITEBYTECODE='1',
                        LOCALAPPDATA=self.local, XDG_DATA_HOME=self.local)
        for name in ('REVERBOX_HOME', 'REVERBOX_STARTER_DIR', 'REVERBOX_ARGS', 'REVERBOX_OWN_PYTHON',
                     'REVERBOX_RELEASE_API', 'REVERBOX_PYTHON_BASE'):
            self.env.pop(name, None)

    def put(self, path, data):
        os.makedirs(os.path.dirname(path), exist_ok=True)
        with open(path, 'wb') as f:
            f.write(data)

    def copy(self, name, ending=b'\n'):
        with open(os.path.join(REPO, name), 'rb') as f:
            data = f.read().replace(b'\r\n', b'\n').replace(b'\n', ending)
        path = os.path.join(self.folder, name)
        self.put(path, data)
        return path

    def url(self, path):
        return 'file:///' + os.path.abspath(path).replace('\\', '/').lstrip('/')

    def release(self):
        """A release as GitHub serves it: the API's answer, and a zip with one top folder."""
        zipped = os.path.join(self.dir, 'code.zip')
        with zipfile.ZipFile(zipped, 'w') as z:
            z.writestr('kewe87-reverbox-0123abc/tools/reverbox.py', PROBE_PROGRAM.encode('utf-8'))
        api = os.path.join(self.dir, 'latest.json')
        self.put(api, json.dumps({'tag_name': 'v9.9.9', 'zipball_url': self.url(zipped)}).encode())
        return self.url(api)

    def seen(self, code, out):
        self.assertEqual(code, 7, out)
        line = next(line for line in out.splitlines() if line.startswith('PROBE '))
        return json.loads(line[6:])


@unittest.skipUnless(os.name == 'nt', 'Reverbox.cmd is for Windows')
class CmdStarter(Starter):
    def start(self, script, *words):
        # As Explorer starts it on a double-click: the whole command in quotes of its own.
        line = 'cmd.exe /d /c ""%s"%s"' % (script, ''.join(' ' + w for w in words))
        r = subprocess.run(line, input=b'', env=self.env, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, timeout=120)
        return r.returncode, r.stdout.decode('utf-8', 'replace')

    def test_from_an_awkward_folder_with_either_line_ending(self):
        self.put(os.path.join(self.folder, 'tools', 'reverbox.py'), PROBE_PROGRAM.encode('utf-8'))
        for ending in (b'\r\n', b'\n'):
            got = self.seen(*self.start(self.copy('Reverbox.cmd', ending)))
            self.assertEqual(got['words'], [])
            self.assertEqual(got['umlaut'], 'Küche')
            self.assertEqual(os.path.normcase(got['starter'].rstrip('\\')), os.path.normcase(self.folder))

    def test_words_after_the_name_arrive(self):
        self.put(os.path.join(self.folder, 'tools', 'reverbox.py'), PROBE_PROGRAM.encode('utf-8'))
        got = self.seen(*self.start(self.copy('Reverbox.cmd'), '--address', '10.0.0.5', '"two words!"', '--yes'))
        self.assertEqual(got['words'], ['--address', '10.0.0.5', 'two words!', '--yes'])

    def test_alone_it_fetches_the_tools_of_the_release(self):
        self.env['REVERBOX_RELEASE_API'] = self.release()
        script = self.copy('Reverbox.cmd')
        code, out = self.start(script)
        self.assertIn('Ich lade Reverbox v9.9.9', out)
        got = self.seen(code, out)
        self.assertEqual(os.path.normcase(got['here']),
                         os.path.normcase(os.path.join(self.local, 'Reverbox', 'app', 'v9.9.9', 'tools')))
        # Offline afterwards, the copy that is there serves.
        self.env['REVERBOX_RELEASE_API'] = self.url(os.path.join(self.dir, 'gone.json'))
        code, out = self.start(script)
        self.assertNotIn('Ich lade', out)
        self.seen(code, out)

    def test_alone_and_offline_says_what_to_do(self):
        self.env['REVERBOX_RELEASE_API'] = self.url(os.path.join(self.dir, 'gone.json'))
        code, out = self.start(self.copy('Reverbox.cmd'))
        self.assertEqual(code, 1, out)
        self.assertIn('nicht laden', out)

    def test_a_python_with_the_wrong_hash_is_not_run(self):
        self.put(os.path.join(self.folder, 'tools', 'reverbox.py'), PROBE_PROGRAM.encode('utf-8'))
        with open(os.path.join(REPO, 'Reverbox.cmd'), encoding='utf-8') as f:
            version = re.search(r"\$pythonVersion = '([^']+)'", f.read()).group(1)
        mirror = os.path.join(self.dir, 'mirror')
        ran = os.path.join(self.dir, 'ran')
        for arch in ('amd64', 'arm64', 'win32'):
            path = os.path.join(mirror, version, 'python-%s-embed-%s.zip' % (version, arch))
            os.makedirs(os.path.dirname(path), exist_ok=True)
            with zipfile.ZipFile(path, 'w') as z:
                z.writestr('python.exe', '@echo x > "%s"' % ran)
        self.env.update(REVERBOX_OWN_PYTHON='1', REVERBOX_PYTHON_BASE=self.url(mirror))
        code, out = self.start(self.copy('Reverbox.cmd'))
        self.assertEqual(code, 1, out)
        self.assertIn('nicht die erwartete', out)
        self.assertNotIn('PROBE', out)
        self.assertEqual([n for _, _, names in os.walk(self.local) for n in names], [])
        self.assertFalse(os.path.exists(ran))


@unittest.skipUnless(shutil.which('sh'), 'no sh here')
class ShStarter(Starter):
    def start(self, script, *words):
        r = subprocess.run([shutil.which('sh'), script.replace('\\', '/')] + list(words), input=b'', env=self.env,
                           stdout=subprocess.PIPE, stderr=subprocess.STDOUT, timeout=120)
        return r.returncode, r.stdout.decode('utf-8', 'replace')

    def test_syntax(self):
        r = subprocess.run([shutil.which('sh'), '-n', os.path.join(REPO, 'reverbox.sh').replace('\\', '/')])
        self.assertEqual(r.returncode, 0)

    def test_words_arrive_from_an_awkward_folder(self):
        self.put(os.path.join(self.folder, 'tools', 'reverbox.py'), PROBE_PROGRAM.encode('utf-8'))
        got = self.seen(*self.start(self.copy('reverbox.sh'), '--address', '10.0.0.5', 'two words!'))
        self.assertEqual(got['words'], ['--address', '10.0.0.5', 'two words!'])

    def test_alone_it_fetches_the_tools_of_the_release(self):
        self.env.update(REVERBOX_HOME=os.path.join(self.local, 'own'), REVERBOX_RELEASE_API=self.release())
        script = self.copy('reverbox.sh')
        code, out = self.start(script)
        self.assertIn('Ich lade Reverbox v9.9.9', out)
        self.seen(code, out)
        self.env['REVERBOX_RELEASE_API'] = self.url(os.path.join(self.dir, 'gone.json'))
        code, out = self.start(script)
        self.assertNotIn('Ich lade', out)
        self.seen(code, out)


if __name__ == '__main__':
    unittest.main()
