#!/usr/bin/env python3
"""Tests for the one program (tools/reverbox.py and its starters). No device, no network: ssh, ssh-keygen and the
tools are stand-ins, the mDNS answers come from a responder on 127.0.0.1, and the release is made up.

    python3 tools/test_reverbox_programm.py
"""
import contextlib
import gzip
import hashlib
import http.server
import importlib.util
import io
import json
import os
import re
import shutil
import signal
import socket
import struct
import subprocess
import sys
import tarfile
import tempfile
import threading
import time
import unittest
import urllib.error
import urllib.parse
import zipfile
from unittest import mock

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import reverbox  # noqa: E402
import reverbox_net as net  # noqa: E402
import reverbox_rescue as rescue  # noqa: E402
import reverbox_ui  # noqa: E402
import reverbox_update as update  # noqa: E402
import reverbox_usb as usb  # noqa: E402
import reverbox_wifi as wifi  # noqa: E402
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
    print('switch=%s' % st.get('mark', ''))
    print('healthy=%s' % st.get('healthy', 'y'))
    print('end=yes')
    if st['slots'][booted]['state'].startswith('trial'):
        st['slots'][booted]['state'] = 'good'
        save()
    sys.exit(0)
if command == 'cat /dev/mmcblk0p11':
    sys.stdout.write('RESCUE:' + st['rescue'])
    sys.exit(0)


def give(name):
    with open(os.path.join(here, name), 'rb') as f:
        sys.stdout.buffer.write(f.read())


# The two reads before anybody has said yes to a change from TECHO5 Dot.
if 'echo p$n=' in command:
    for name, value in st['check'].items():
        print('%s=%s' % (name, value))
    print('end=yes')
    sys.exit(0)
if command == 'cat /store/techo5/linux.img':
    give('linux.img')
    sys.exit(0)
log(command)
upload = os.path.join(here, 'upload.bin')
if command == 'sha256sum < /dev/mmcblk0p12':
    with open(os.path.join(here, 'p12.img'), 'rb') as f:
        print(hashlib.sha256(f.read()).hexdigest() + '  -')
elif command == 'cat /dev/mmcblk0p12':
    give('p12.img')
elif command.startswith('cd /data && tar'):
    give('settings.tar.gz')
elif command.startswith('tar -C /store/techo5/slots/'):
    give('spare.tar.gz')
elif 'reverbox-switch.new' in command:
    st['mark'] = 'techo5'
    save()
elif command.startswith('rm -f /store/techo5/reverbox-switch'):
    st['mark'] = ''
    save()
elif command.startswith('printf boot-recovery | dd of=/dev/mmcblk0p8'):
    st['message'] = 'boot-recovery'
    save()
elif command.startswith('rm -f /store/techo5/reverbox-update'):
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
    if 'check' in st:  # TECHO5 Dot's start, which leaves the other word in the message
        st['message'] = 'boot-fastboot'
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
if name == 'install.py':
    # An Echo on the cable is refused for what the real installer refuses it for: where its Fire OS starts from, and
    # what is in that place.
    cable = os.path.join(top, 'usb.json')
    if os.path.exists(cable):
        with open(cable, encoding='utf-8') as f:
            plugged = json.load(f)
        which = 'after' if 'after' in plugged and os.path.exists(os.path.join(top, 'unlocked.flag')) else 'devices'
        for d in plugged[which]:
            if d['serial'] != value('--serial'):
                continue
            place = d['now'][1:]
            if place != 'b':
                print('error: Rescue Mode is part of every install, and it cannot be set up here, because this Echo\'s '
                      'Fire OS starts from the wrong place for it (slot _%s).' % place)
                sys.exit(1)
            if 'Fire OS 6' not in d[place]:
                print('error: could not read the Fire OS version in slot _b')
                sys.exit(1)
    folder = os.path.join(value('--backups'), value('--serial'))
    os.makedirs(folder, exist_ok=True)
    if '--wifi-passphrase-file' in args:
        with open(value('--wifi-passphrase-file'), encoding='utf-8') as f:
            st['passphrase'] = f.read()
    for line in ('== device ' + value('--serial'), '== backups to ' + folder,
                 "== the release, and this unit's boot image", '== boot image into the recovery partition',
                 '== root filesystem into slot a', '== Rescue Mode', '== Linux 6.18',
                 '== arming the Linux boot and rebooting'):
        print(line)
    if '--for-someone-else' not in args and '--dry-run' not in args:
        with open(os.path.join(top, 'made-up.json'), encoding='utf-8') as f:
            key = json.load(f)['api_key']
        with open(os.path.join(folder, 'home-assistant.key'), 'w') as f:
            f.write(key)
        print('    ' + key)
    end = st.get('end')  # install.py's own words for these; see InstallerEnds
    if end in ('gone', 'stuck'):
        save()
        print('INCOMPLETE: the test of Rescue Mode did not pass (%s).' % (
            'the Echo did not come back from it' if end == 'gone' else 'the Echo stayed in the rescue system'))
        sys.exit(1)
    if end == 'unseen':
        print('Installed and rebooted, but nothing answered on the network in time, so the start is not confirmed.')
    elif '--for-someone-else' in args:
        print('Installed and rebooted. Whether it started was not checked from here.')
        print('Rescue Mode: on the Echo, not tested yet.')
    elif end == 'well':  # only with a console of the Echo's own
        print("Installed, and 127.0.0.1:6053 (Home Assistant's API port) answers. The Echo started well.")
        print('Rescue Mode: ready. Its test passed.')
    elif '--dry-run' not in args:  # what a release kernel, which has no console, ends with
        print("Installed, and 127.0.0.1:6053 (Home Assistant's API port) answers. Whether the start counts as healthy "
              "was not checked.")
        print('Rescue Mode: whether its test passed could not be seen from this computer.')
    if st.get('incomplete'):
        save()
        print('INCOMPLETE: the test of Rescue Mode did not pass.')
        sys.exit(1)
elif name == 'backup.py':
    folder = os.path.join(value('--backups'), value('--serial'))
    os.makedirs(folder, exist_ok=True)
    with open(os.path.join(folder, 'recovery.img'), 'wb') as f:
        f.write(b'ANDROID!' + bytes(100))
    print('== backups to ' + folder)
elif name == 'update-boot.py':
    if 'check' in st and st.get('message') != 'boot-recovery':  # install-rescue.py's own condition
        print('error: the unit has not reported itself healthy since it was started')
        sys.exit(1)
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

FAKE_BROWSER = r'''
import os, sys
with open(os.path.join(os.path.dirname(os.path.abspath(__file__)), 'pages.log'), 'a') as f:
    f.write(sys.argv[1] + '\n')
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
                for device in list(self.devices):  # each answers for itself, as on a network
                    self.socket.sendto(announcement([device]), source)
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


# netsh with a German Windows' words, as far as the program reads them. wifi.json holds what the computer knows.
FAKE_NETSH = r'''
import json, os, re, sys
here = os.path.dirname(os.path.abspath(__file__))
path = os.path.join(here, 'wifi.json')
with open(path, encoding='utf-8') as f:
    st = json.load(f)
args = sys.argv[1:]


def save():
    with open(path, 'w', encoding='utf-8') as f:
        json.dump(st, f)


def value(key):
    return next((a.split('=', 1)[1] for a in args if a.startswith(key + '=')), '')


def say(text):
    sys.stdout.buffer.write(text.encode('oem' if os.name == 'nt' else 'utf-8', 'replace') + b'\n')


if not st['card']:
    say('Auf dem System ist keine Drahtlosschnittstelle vorhanden.')
    sys.exit(1)
what = args[:3]
if what == ['wlan', 'show', 'interfaces']:
    say('Es ist 1 Schnittstelle auf dem System vorhanden:\n\n    Name                   : WLAN\n'
        '    Beschreibung           : Testkarte\n    Status                 : ' +
        ('Verbunden' if st['current'] else 'Getrennt'))
    if st['current']:
        say('    SSID                   : %s\n    BSSID                  : 00:11:22:33:44:55\n'
            '    Profil                 : %s' % (st['current'], st['current']))
    sys.exit(0)
with open(os.path.join(here, 'netsh.log'), 'a', encoding='utf-8') as f:
    f.write(json.dumps(' '.join(a for a in args if not a.startswith('filename='))) + '\n')
if what == ['wlan', 'show', 'networks']:
    if st.get('blocked'):
        say('Fuer Netzwerkshellbefehle ist die Standortberechtigung erforderlich.')
        sys.exit(1)
    say('Schnittstellenname : WLAN\n')
    for i, name in enumerate(st['air'], 1):
        say('SSID %d : %s\n    Netzwerktyp             : Infrastruktur' % (i, name))
elif what == ['wlan', 'show', 'profile']:
    sys.exit(0 if value('name') in st['profiles'] else 1)
elif what == ['wlan', 'add', 'profile']:
    with open(value('filename'), encoding='utf-8') as f:
        xml = f.read()
    key = re.search('<keyMaterial>(.*)</keyMaterial>', xml)
    st['profiles'][re.search('<name>(.*?)</name>', xml).group(1)] = key.group(1) if key else ''
    st['modes'] = re.findall('<connectionMode>(.*?)</connectionMode>', xml)
    save()
elif args[:2] == ['wlan', 'connect']:
    name = value('name')
    if name not in st['profiles']:
        sys.exit(1)
    st['current'] = name if st['profiles'][name] == st['keys'].get(name, st['profiles'][name]) else ''
    save()
elif what == ['wlan', 'delete', 'profile']:
    st['profiles'].pop(value('name'), None)
    save()
else:
    sys.exit(1)
'''

RESCUE_SSID = 'Rescue-Mode-EEFF'  # the last four of the Echo's Wi-Fi address


class FakeRescue:
    """The rescue page of an Echo, as server.go and page.go serve it, as far as the program uses it."""

    def __init__(self, test):
        self.test = test
        self.mode = 'off'          # 'ap': on its own Wi-Fi; 'home': on the home Wi-Fi, where it wants the password
        self.password = MADE_UP['password']
        self.first = 'system'      # what the page offers first
        self.slots = {'a': 'trial 0', 'b': 'bad'}
        self.active = 'a'
        self.prev = False
        self.healthy_after = True  # whether a restart brings Reverbox back
        self.refuse_upload = False
        self.drop_upload = False
        self.posts, self.files, self.logins = [], {}, []
        self.staged, self.busy, self.note = None, 0, None
        fake = self

        class Handler(http.server.BaseHTTPRequestHandler):
            def log_message(self, *_):
                pass

            def reachable(self):
                if fake.mode == 'home':
                    return True
                return fake.mode == 'ap' and fake.test.wifi_now() == RESCUE_SSID

            def signed_in(self):
                return 'techo5_rescue=session' in (self.headers.get('Cookie') or '')

            def answer(self, status, text, cookie=False, location=''):
                body = text.encode('utf-8')
                self.send_response(status)
                if location:
                    self.send_header('Location', location)
                if cookie:
                    self.send_header('Set-Cookie', 'techo5_rescue=session; Path=/; HttpOnly; SameSite=Strict')
                self.send_header('Content-Length', str(len(body)))
                self.end_headers()
                self.wfile.write(body)

            def do_GET(self):
                if not self.reachable():
                    self.close_connection = True
                    return
                own = fake.mode == 'ap'
                signed = self.signed_in() or own
                if signed and fake.busy:
                    fake.busy -= 1
                    if not fake.busy:
                        fake.finish()
                self.answer(200, fake.page(signed), cookie=own and not self.signed_in())

            def do_POST(self):
                if not self.reachable():
                    self.close_connection = True
                    return
                body = self.rfile.read(int(self.headers['Content-Length']))
                if self.headers.get('Origin') != 'http://' + self.headers['Host']:
                    return self.answer(403, 'wrong origin')
                if self.path == '/login':
                    typed = urllib.parse.parse_qs(body.decode()).get('password', [''])[0]
                    fake.logins.append(typed)
                    if typed != fake.password:
                        fake.note = ('bad', 'That password is not right.')
                        return self.answer(401, fake.page(False))
                    return self.answer(303, '', cookie=True, location='/')
                if not (self.signed_in() or fake.mode == 'ap'):
                    return self.answer(401, fake.page(False))
                if self.path == '/upload':
                    if fake.drop_upload:
                        self.close_connection = True
                        return
                    fields = fake.multipart(self.headers['Content-Type'], body)
                else:
                    fields = {k: v[0] for k, v in urllib.parse.parse_qs(body.decode(), keep_blank_values=True).items()}
                if fields.get('token') != 'the-token':
                    return self.answer(403, fake.page(True))
                fake.posts.append((self.path, {k: v for k, v in fields.items() if k != 'token'}))
                status = fake.act(self.path, fields)
                if status == 303:
                    return self.answer(303, '', location='/')
                self.answer(status, fake.page(True))

        self.server = http.server.ThreadingHTTPServer(('127.0.0.1', 0), Handler)
        self.address = '127.0.0.1:%d' % self.server.server_address[1]
        threading.Thread(target=self.server.serve_forever, args=(0.05,), daemon=True).start()

    def close(self):
        self.server.shutdown()
        self.server.server_close()

    def multipart(self, kind, body):
        boundary = ('--' + kind.split('boundary=')[1]).encode()
        fields, self.files = {}, {}
        for part in body.split(boundary)[1:-1]:
            head, _, data = part[2:-2].partition(b'\r\n\r\n')
            name = re.search(rb'name="([^"]*)"', head).group(1).decode()
            filename = re.search(rb'filename="([^"]*)"', head)
            if filename:
                self.files[filename.group(1).decode()] = data
            else:
                fields[name] = data.decode()
        fields['order'] = ' '.join(self.files)
        return fields

    def act(self, path, fields):
        if path == '/upload':
            manifest = json.loads(self.files['manifest.json'])
            right = hashlib.sha256(self.files['system.tar.gz']).hexdigest() == manifest['rootfs']['arm-dot']['sha256']
            if self.refuse_upload or not right:
                self.note = ('bad', 'This file does not belong to that release. Nothing was changed.')
            else:
                self.staged, self.note = 'the-sum', ('good', 'The file is right and can be installed.')
        elif path == '/install':
            if fields.get('sum') != self.staged:
                return 409
            self.busy, self.note = 3, None
        elif path == '/slot':
            self.active, self.note = fields['slot'], ('good', 'Done. That system starts next.')
        elif path == '/restore-boot':
            self.prev, self.note = False, ('good', 'The previous boot image is back.')
        elif path == '/wifi':
            self.note = ('good', 'Joining the network.')
            return 200
        elif path == '/restart':
            self.note = ('good', 'Restarting.')
            threading.Timer(0.3, self.restarted).start()
            return 200
        return 303

    def finish(self):
        self.active = 'b' if self.active == 'a' else 'a'
        self.slots[self.active] = 'trial 2'
        self.staged, self.note = None, ('good', 'The system is installed.')

    def restarted(self):
        self.mode = 'off'
        if self.healthy_after:
            self.test.responder.devices = [('kueche', 'Küche', '127.0.0.1', self.test.port, echo_txt())]
        else:
            self.test.rescue_at = self.address

    def page(self, signed):
        def form(path, fields='', quiet=False):
            return ('<form method="post" action="%s"><input type="hidden" name="token" value="the-token">%s'
                    '<button class="%s">go</button></form>' % (path, fields, 'quiet' if quiet else ''))

        def hidden(name, value):
            return '<input type="hidden" name="%s" value="%s">' % (name, value)
        out = ['<!DOCTYPE html><html lang="en"><head>']
        if signed and self.busy:
            out.append('<meta http-equiv="refresh" content="3">')
        out.append('</head><body><div class="wrap"><header><h1>Rescue Mode</h1><a href="/?lang=de">Deutsch</a></header>')
        if self.note:
            out.append('<div class="banner %s" role="status"><p>%s</p></div>' % self.note)
        if not signed:
            out.append('<div class="cards"><section><h2>State</h2><p>why</p></section><section><h2>Sign in</h2>'
                       '<form method="post" action="/login"><label><span>Password</span>'
                       '<input type="password" name="password"></label><button>Sign in</button></form></section></div>')
            return ''.join(out)
        if self.busy:
            out.append('<div class="banner" role="status"><p>Installing.</p><p class="note">plug</p></div>')
        other = 'b' if self.active == 'a' else 'a'
        state = ['<section class="wide"><h2>State</h2><p>why</p><dl><dt>Boot image</dt><dd>whole</dd>']
        words = {'good': 'fine the last time', 'trial': 'new, on trial', 'bad': 'did not start'}
        for name in 'ab':
            state.append('<dt>System %s</dt><dd>%s%s<br><span class="note">v2026.12.2</span></dd>' % (
                name.upper(), words[self.slots[name].split()[0]], ', starts next' if name == self.active else ''))
        state.append('</dl></section>')
        out.append('<div class="cards">')
        if self.busy:
            return ''.join(out + state + ['</div></div></body></html>'])
        if self.staged:
            out.append('<section class="wide"><h2>Ready</h2>%s</section>' % form('/install', hidden('sum', self.staged)))
        out.append('<section class="wide"><h2>First</h2>')
        if self.first == 'prev':
            out.append('<details><summary class="btn ">Put it back</summary>%s</details>' % form('/restore-boot'))
        elif self.first == 'slot':
            out.append(form('/slot', hidden('slot', other)))
        elif self.first in ('system', 'boot'):
            out.append(form('/fetch', hidden('kind', self.first)))
        elif self.first == 'wifi':
            out.append(form('/wifi', '<input name="other"><input type="password" name="key">'))
        else:
            out.append(form('/restart'))
        out.append('</section>')
        out += state
        out.append('<h2 class="wide">More</h2><section class="wide">%s%s</section>' % (
            form('/link', '<input type="url" name="url">', True), form('/upload', '<input type="file" name="files">', True)))
        if self.first != 'restart':
            out.append('<section>%s</section>' % form('/restart', quiet=True))
        if self.prev and self.first != 'prev':
            out.append('<section><details>%s</details></section>' % form('/restore-boot'))
        if self.first != 'slot' and self.slots[other] != 'none':
            out.append('<section>%s</section>' % form('/slot', hidden('slot', other), True))
        out.append('</div></div></body></html>')
        return ''.join(out)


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
        for tool in ('backup.py', 'update-boot.py', 'install-rescue.py', 'install.py'):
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
        self.put('netsh.py', FAKE_NETSH)
        self.wifi(card=False)
        self.rescue = FakeRescue(self)
        self.addCleanup(self.rescue.close)
        self.rescue_at = ''  # what rescue-mode.local leads to
        env = {'REVERBOX_HOME': os.path.join(self.dir, 'home'), 'REVERBOX_STARTER_DIR': os.path.join(self.dir, 'start'),
               'REVERBOX_TOOLS': self.tools, 'REVERBOX_SSH': self.path('ssh.py'),
               'REVERBOX_SSH_KEYGEN': self.path('keygen.py'), 'REVERBOX_CLIP': self.path('clip.py'),
               'REVERBOX_MDNS': self.responder.address, 'REVERBOX_LANG': 'de', 'REVERBOX_BACKUPS': '',
               'REVERBOX_WORK': '', 'REVERBOX_ARGS': '', 'TECHO5_BACKUPS': '', 'TECHO5_WORK': '',
               # Never this computer's Wi-Fi, and never the real address of a rescue system.
               'REVERBOX_NETSH': self.path('netsh.py'), 'REVERBOX_NMCLI': '',
               'REVERBOX_RESCUE_AP': self.rescue.address,
               # Never this computer's adb, its downloads or its browser.
               'REVERBOX_ADB': '', 'REVERBOX_FASTBOOT': '', 'REVERBOX_DOWNLOADS': self.path('downloads'),
               'REVERBOX_BROWSER': self.path('browser.py')}
        os.makedirs(self.path('downloads'))
        self.put('browser.py', FAKE_BROWSER)
        patcher = mock.patch.dict(os.environ, env)
        patcher.start()
        self.addCleanup(patcher.stop)
        self.back_wait = 30  # how long a repaired Echo is waited for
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

    def wifi(self, card=True, current='HomeNet', **more):
        state = dict(card=card, current=current, profiles={'HomeNet': 'home-secret-1'},
                     air=['HomeNet', RESCUE_SSID], keys={RESCUE_SSID: MADE_UP['password']})
        state.update(more)
        self.put('wifi.json', json.dumps(state))

    def wifi_state(self):
        with open(self.path('wifi.json'), encoding='utf-8') as f:
            return json.load(f)

    def wifi_now(self):
        try:
            return self.wifi_state()['current']
        except (OSError, ValueError):
            return None

    def save_password(self, password=MADE_UP['password']):
        folder = os.path.join(self.dir, 'home', 'backups', SERIAL)
        os.makedirs(folder, exist_ok=True)
        with open(os.path.join(folder, 'rescue-password.txt'), 'w') as f:
            f.write(password + '\n')

    def release_stand_in(self):
        test = self

        class Release:
            def __init__(self, repo, tag, workdir):
                self.version, self.dir = 'v' + test.published, os.path.join(workdir, 'release')
                os.makedirs(self.dir, exist_ok=True)
                self.manifest = {'version': self.version, 'rootfs': {'arm-dot': {
                    'url': 'https://example.invalid/rootfs.tar.gz',
                    'sha256': hashlib.sha256(test.rootfs_bytes).hexdigest()}}}
                self.raw, self.sig = json.dumps(self.manifest).encode(), b'signed'
                print('   release manifest signed by the project key')

            def signed(self, name):
                return {'sha256': ''}

            def rootfs(self, arch):
                out = os.path.join(self.dir, 'rootfs.tar.gz')
                with open(test.path('netsh.log'), 'a') as f:
                    f.write(json.dumps('download') + '\n')

                def open_url(url):
                    return contextlib.closing(io.BytesIO(test.rootfs_sent or test.rootfs_bytes))
                with mock.patch.object(reverboxlib, '_open', open_url):
                    reverboxlib.download_checked(self.manifest['rootfs'][arch]['url'], out,
                                                 self.manifest['rootfs'][arch]['sha256'])
                return out

            def asset(self, name):
                out = os.path.join(self.dir, name)
                data = {'reverbox-kernel-618.zImage-dtb': b'zImage' + gzip.compress(b'\0' + KERNEL_618.encode() + b'\n\0'),
                        'reverbox-kernel-61.zImage-dtb': b'kernel 6.1', 'reverbox-rescue-arm': b'program',
                        'reverbox-rescue-apks.tar': b'apks'}[name]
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

        def verified(raw, sig):
            if sig != b'signed':
                raise reverboxlib.Fail('the signature is not the project key\'s')
            return json.loads(raw)

        screen, clock, browse = io.StringIO(), Clock(), net.browse
        with mock.patch.object(update.reverboxlib, 'Release', self.release_stand_in()), \
                mock.patch.object(reverboxlib, 'alpine', lambda workdir: None), \
                mock.patch.object(update.build_rescue, 'read_image', read_image), \
                mock.patch.object(update, 'time', clock), \
                mock.patch.object(update, 'verified_manifest', verified), \
                mock.patch.object(usb, 'time', Clock()), \
                mock.patch.object(rescue, 'home_address', lambda wait=2.0: self.rescue_at), \
                mock.patch.object(rescue, 'BACK_WAIT', self.back_wait), \
                mock.patch.object(wifi, 'JOIN_WAIT', 3), \
                mock.patch.object(wifi, 'time', Clock()), \
                mock.patch.object(rescue, 'time', self.rescue_clock()), \
                mock.patch.object(net, 'browse', lambda wait=4.0: browse(0.6)), \
                mock.patch.object(usb, 'LOOK', 0.6, create=True), \
                mock.patch.object(reverbox, 'SSH_EVERY', 0.05), \
                mock.patch.object(sys, 'stdin', io.StringIO(typed)), \
                contextlib.redirect_stdout(screen), contextlib.redirect_stderr(screen):
            code = reverbox.main(list(argv))
        text = screen.getvalue()
        # The folders of this test have names of their own, which are no words of the program.
        self.assertNotRegex(text.replace(self.dir, ''), JARGON)
        self.assertNotIn('Traceback', text)
        return code, text

    def rescue_clock(self):
        """Time for reverbox_rescue: a wait passes quickly, but long enough for the stand-ins to act."""
        real = time.sleep

        class Quick(Clock):
            def sleep(self, seconds):
                self.now += seconds
                real(0.02)
        return Quick()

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


DOT = 'techo5-dot v1.0.119 (220e370)'
KERNEL_318 = 'Linux version 3.18.19 (build@host) (gcc) #1 SMP PREEMPT Sat Oct 17 10:00:00 UTC 2026'
DOT_INIT = os.path.join(HERE, 'testdata', 'techo5-dot', 'v1.0.119', 'init')
DOT_SLOTCTL = os.path.join(HERE, 'testdata', 'techo5-dot', 'v1.0.119', 'slotctl')


def dot_image(version='3.18.19', board='radar', init=None, slotctl=None, cmdline=b'techo5.stay_minutes=15', name=b''):
    """A boot image as TECHO5 Dot builds one: its kernel with the configuration inside, its initramfs with the
    original start scripts."""
    spec = importlib.util.spec_from_file_location('mkimage', os.path.join(HERE, 'linux', 'mkimage.py'))
    mkimage = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mkimage)
    cpio = mkimage.Cpio()
    for member, path, given in (('init', DOT_INIT, init), ('usr/local/sbin/slotctl', DOT_SLOTCTL, slotctl)):
        if given is None:
            with open(path, 'rb') as f:
                given = f.read().replace(b'\r\n', b'\n')
        cpio.add_parents(member)
        cpio.file(member, given, 0o755)
    ramdisk = gzip.compress(cpio.finish())
    config = ('# Linux/arm %s Kernel Configuration\nCONFIG_ARCH_MTK_PROJECT="%s"\n' % (version, board)).encode()
    kernel = b'zImage' + gzip.compress(b'\0IKCFG_ST' + gzip.compress(config) + b'IKCFG_ED')
    pad = lambda data: data + bytes(-len(data) % 2048)
    head = bytearray(2048)
    head[:44] = b'ANDROID!' + struct.pack('<9I', len(kernel), 0x40008000, len(ramdisk), 0x44000000, 0, 0, 0x48000000,
                                          2048, 0)
    head[48:64] = name.ljust(16, b'\0')
    head[64:64 + len(cmdline)] = cmdline
    return bytes(head) + pad(kernel) + pad(ramdisk)


def tgz(files):
    out = io.BytesIO()
    with tarfile.open(fileobj=out, mode='w:gz') as t:
        for name, data in files.items():
            info = tarfile.TarInfo(name)
            info.size = len(data)
            t.addfile(info, io.BytesIO(data))
    return out.getvalue()


class Switching(Home):
    """An Echo with TECHO5 Dot becomes Reverbox over Wi-Fi."""

    def setUp(self):
        super().setUp()
        self.rootfs_bytes = gzip.compress(b'the root filesystem of ' + NEW.encode() + bytes(5000))
        self.dot()

    def dot(self, image=None, release=DOT, check=None, **more):
        image = dot_image() if image is None else image
        p12 = image + bytes(4096)
        for name, data in (('linux.img', image), ('p12.img', p12),
                           ('settings.tar.gz', tgz({'misc/echolocal/name': b'Kitchen'})),
                           ('spare.tar.gz', tgz({'./etc/techo5-release': b'techo5-dot v1.0.100'}))):
            with open(self.path(name), 'wb') as f:
                f.write(data)
        md5 = hashlib.md5(image).hexdigest()
        kv = dict(p8='misc', p11='boot_b', p12='recovery', sectors='32768', loader='_b', store='y', data='y',
                  linux=md5, flashed=md5, twrp='ANDROID!', boot_b='ANDROID!', firmware='y', spare='b',
                  spare_kb='90000')
        kv.update(check or {})
        state = dict(banner=KERNEL_318, rescue='missing', check=kv, slots={'a': {'release': release, 'state': 'good'},
                                                                           'b': {'release': '', 'state': ''}})
        state.update(more)
        self.echo(**state)

    def backups(self):
        folder = os.path.join(self.dir, 'home', 'backups', SERIAL)
        return sorted(os.listdir(folder)) if os.path.isdir(folder) else []

    def kinds(self):
        """What the Echo was asked, in order, short."""
        known = ('sha256sum < /dev/mmcblk0p12', 'cat /dev/mmcblk0p12', 'cd /data && tar', 'tar -C', 'reverbox-switch.new',
                 'slotctl install', 'cat >', 'reboot', 'printf boot-recovery', 'rm -f /store/techo5/reverbox-switch')
        out = [next((k for k in known if k in c), None) for c in self.lines('commands.log')]
        return [k for k in out if k]

    def changes(self):
        return [k for k in self.kinds() if k in ('reverbox-switch.new', 'slotctl install', 'cat >', 'reboot',
                                                 'printf boot-recovery', 'rm -f /store/techo5/reverbox-switch')]

    def done(self, text):
        """The Echo is Reverbox with the new kernel and Rescue Mode, and nothing is left of the change."""
        state = self.state()
        self.assertEqual((state['slots'][state['booted']]['release'], state['banner'], state['rescue'], state['mark']),
                         ('reverbox v%s (fedcba9)' % NEW, KERNEL_618, 'current', ''), text)
        self.assertIn('Reverbox ist eingerichtet', text)

    def test_from_techo5_dot_to_reverbox(self):
        code, text = self.run_program(typed='j\n')
        self.assertEqual(code, 0, text)
        self.assertIn('TECHO5 Dot 1.0.119', text)
        # Changing from TECHO5 Dot has worked on a real Echo: no warning that it is untried.
        self.assertNotIn('noch nicht an einem echten Gerät', text)
        self.done(text)
        # The other system stays in its place.
        self.assertEqual(self.state()['slots']['a'], {'release': DOT, 'state': 'good'})
        # Everything is on this computer before the first change.
        kinds = self.kinds()
        first = min(kinds.index(k) for k in self.changes())
        for read in ('cat /dev/mmcblk0p12', 'cd /data && tar', 'tar -C'):
            self.assertLess(kinds.index(read), first, kinds)
        self.assertEqual(self.changes(), ['reverbox-switch.new', 'cat >', 'slotctl install', 'reboot',
                                          'printf boot-recovery', 'rm -f /store/techo5/reverbox-switch'])
        self.assertEqual(self.tool_runs(), ['backup.py', 'update-boot.py'])
        self.assertEqual([re.sub(r'-[0-9a-f]{12}\.|-\d{8}-\d{6}\.', '.', n) for n in self.backups()],
                         ['recovery.img', 'techo5-boot.img', 'techo5-settings.tar.gz', 'techo5-spare.tar.gz'])
        with open(self.path('p12.img'), 'rb') as f, open(os.path.join(
                self.dir, 'home', 'backups', SERIAL, [n for n in self.backups() if n.startswith('techo5-boot')][0]), 'rb') as g:
            self.assertEqual(f.read(), g.read())

    def test_an_older_one_of_the_checked_releases(self):
        with open(os.path.join(HERE, 'testdata', 'techo5-dot', 'v1.0.19', 'init'), 'rb') as f:
            init = f.read()
        with open(os.path.join(HERE, 'testdata', 'techo5-dot', 'v1.0.19', 'slotctl'), 'rb') as f:
            slotctl = f.read()
        self.dot(dot_image(init=init, slotctl=slotctl), 'techo5-dot v1.0.19 (abc1234)')
        code, text = self.run_program(typed='j\n')
        self.assertEqual(code, 0, text)
        self.done(text)

    def nothing_written(self, *argv, typed='j\n\n'):
        code, text = self.run_program(*argv, typed=typed)
        self.assertEqual((self.changes(), self.writes(), self.tool_runs(), self.backups()), ([], [], [], []), text)
        return code, text

    def test_only_a_known_release_of_it(self):
        for release in ('techo5-dot v1.0.18 (abc1234)', 'techo5-dot v1.0.120 (abc1234)', 'techo5-dot v2.8.0',
                        'techo5-dot v1.0.119-3-g1234567', 'techo5-dot dev', 'techo5 v1.0.100', ''):
            with self.subTest(release=release):
                self.dot(release=release)
                code, text = self.nothing_written()
                self.assertEqual(code, 1)
                self.assertIn('Nichts wurde verändert', text)

    def test_only_a_known_kernel_image(self):
        with open(DOT_INIT, 'rb') as f:
            init = f.read().replace(b'\r\n', b'\n')
        other = dot_image()
        for what, image, check in (
                ('another board', dot_image(board='biscuit'), None),
                ('another series', dot_image(version='4.4.22'), None),
                ('not the running series', dot_image(version='6.1.178'), None),
                ('no start of TECHO5 Dot', dot_image(init=b'#!/bin/sh\nexec /sbin/init\n'), None),
                ('a start that tries no new system', dot_image(init=init.replace(b'slotctl next', b'slotctl last')), None),
                ('not built by TECHO5', dot_image(cmdline=b'console=ttyS0'), None),
                ('Rescue Mode', dot_image(name=b'TECHO5-RESCUE-1'), None),
                ('cut short', other[:5000], None),
                ('not a boot image', b'x' * 5000, None),
                ('not what the partition holds', other, dict(flashed='0' * 32))):
            with self.subTest(what):
                self.dot(image, check=check)
                code, text = self.nothing_written()
                self.assertEqual(code, 1, text)
                self.assertIn('Den Kernel auf diesem Echo kenne ich nicht', text)

    def test_only_an_echo_set_up_as_expected(self):
        for name, value in (('loader', '_a'), ('loader', ''), ('p11', 'boot_b_x'), ('p12', 'boot'), ('sectors', '225280'),
                            ('store', ''), ('data', ''), ('twrp', ''), ('boot_b', ''), ('firmware', '')):
            with self.subTest(name=name, value=value):
                self.dot(check={name: value})
                code, text = self.nothing_written()
                self.assertEqual(code, 1, text)
                self.assertIn('Nichts wurde verändert', text)

    def test_not_while_an_update_is_pending(self):
        for name in ('inplace.pending', 'migrating-618', 'slot-volumes-618'):
            with self.subTest(name):
                self.dot(check=dict(pending=name))
                self.assertIn('wartet noch ein Update', self.nothing_written()[1])
        for slots, active in (({'a': {'release': DOT, 'state': 'trial 1'}, 'b': {'release': DOT, 'state': 'good'}}, 'a'),
                              ({'a': {'release': DOT, 'state': 'good'}, 'b': {'release': DOT, 'state': 'trial 2'}}, 'b')):
            with self.subTest(active=active):
                self.dot(slots=slots, active=active)
                code, text = self.nothing_written()
                self.assertEqual(code, 1, text)
                self.assertIn('wartet noch ein Update', text)

    def test_not_without_being_asked_to(self):
        for argv, typed in ((['--yes'], ''), (['--update'], 'j\n'), (['--linux-61'], 'j\n'), (['--reinstall'], 'j\n'),
                            ([], '\n'), ([], 'n\n'), ([], ''), (['--dry-run'], 'j\n')):
            with self.subTest(argv=argv, typed=typed):
                self.dot()
                self.nothing_written(*argv, typed=typed)

    def test_not_with_a_release_that_lacks_the_new_kernel(self):
        with mock.patch.object(update.Published, 'has_618', lambda self: False):
            code, text = self.nothing_written()
        self.assertIn('fehlt etwas', text)

    def test_not_without_room(self):
        self.dot(free=20000, check=dict(spare_kb='0'))
        code, text = self.nothing_written()
        self.assertIn('zu wenig Platz', text)

    def test_a_backup_that_does_not_arrive_whole_stops_before_any_change(self):
        for name in ('settings.tar.gz', 'spare.tar.gz', 'p12.img'):  # p12.img last: its stand-in stays changed
            with self.subTest(name):
                self.dot()
                self.forget_runs()
                shutil.rmtree(os.path.join(self.dir, 'home', 'backups'), ignore_errors=True)  # a whole copy is kept
                with open(self.path(name), 'rb') as f:
                    whole = f.read()
                if name == 'p12.img':  # what the Echo sums and what it sends are not the same
                    with open(self.path('ssh.py'), encoding='utf-8') as f:
                        ssh = f.read()
                    self.put('ssh.py', ssh.replace("    give('p12.img')", "    sys.stdout.write('half')"))
                else:
                    with open(self.path(name), 'wb') as f:
                        f.write(whole[:len(whole) // 2])
                code, text = self.run_program(typed='j\n')
                self.assertEqual((code, self.changes()), (1, []), text)
                self.assertIn('nicht vollständig angekommen', text)

    # ---- cut short at each step: the next start carries on

    def again(self, typed='j\n'):
        self.forget_runs()
        code, text = self.run_program(typed=typed)
        self.assertEqual(code, 0, text)
        self.done(text)
        return text

    def test_upload_broken_off(self):
        self.dot(break_upload=True)
        code, text = self.run_program(typed='j\n')
        self.assertEqual((code, self.state()['slots']['a']['release'], self.state()['active']), (1, DOT, 'a'), text)
        self.again()

    def test_the_new_system_does_not_start(self):
        self.dot(new_is_broken=True)
        code, text = self.run_program(typed='j\n')
        self.assertEqual((code, self.state()['booted'], self.tool_runs()), (1, 'a', ['backup.py']), text)
        self.assertIn('läuft wieder mit der vorherigen', text)
        state = self.state()
        state['new_is_broken'] = False
        self.put('echo.json', json.dumps(state))
        self.again()

    def test_the_kernel_step_fails_and_the_next_start_finishes(self):
        self.dot(tool_fails={'update-boot.py': 'the Echo did not report a healthy boot'})
        code, text = self.run_program(typed='j\n')
        self.assertEqual((code, self.state()['mark']), (1, 'techo5'), text)
        text = self.again(typed='\n')  # Enter finishes it
        self.assertIn('noch nicht abgeschlossen', text)
        self.assertNotIn('slotctl install', self.kinds())  # the system is on already

    def test_a_half_done_change_is_finished_by_update_yes(self):
        self.dot(tool_fails={'update-boot.py': 'x'})
        self.run_program(typed='j\n')
        self.forget_runs()
        code, text = self.run_program('--update', '--yes')
        self.assertEqual(code, 0, text)
        self.done(text)

    def test_a_half_done_change_can_still_be_backed_up_and_is_left_alone_on_no(self):
        self.dot(tool_fails={'update-boot.py': 'x'})
        self.run_program(typed='j\n')
        self.forget_runs()
        for argv, typed in (([], 'n\n'), (['--dry-run'], ''), (['--linux-61'], '\n')):
            with self.subTest(argv=argv):
                self.run_program(*argv, typed=typed)
                self.assertEqual((self.changes(), self.tool_runs()), ([], []))
        code, text = self.run_program('--backup')
        self.assertEqual((code, self.changes(), self.tool_runs()), (0, [], ['backup.py']), text)

    def test_a_mark_left_over_after_the_new_kernel_is_only_removed(self):
        for rescue_state in ('current', 'missing'):  # what else it lacks is the ordinary program's to offer
            with self.subTest(rescue=rescue_state):
                self.echo(mark='techo5', rescue=rescue_state)
                self.forget_runs()
                code, text = self.run_program(typed='0\n')
                self.assertEqual((code, self.changes(), self.tool_runs()),
                                 (0, ['rm -f /store/techo5/reverbox-switch'], []), text)
                self.assertNotIn('noch nicht abgeschlossen', text)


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


class Rescue(Home):
    """An Echo in Rescue Mode: found, and repaired through its page."""

    def setUp(self):
        super().setUp()
        self.responder.devices = []  # an Echo in Rescue Mode announces no Home Assistant device

    def on_its_wifi(self):
        """This computer is already on the Echo's own network."""
        self.rescue.mode = 'ap'
        self.wifi(current=RESCUE_SSID)
        os.environ['REVERBOX_RESCUE_AP'] = self.rescue.address

    def on_the_home_wifi(self):
        self.rescue.mode = 'home'
        self.rescue_at = self.rescue.address
        nowhere = FakeRescue(self)  # the address of its own network leads nowhere from here
        self.addCleanup(nowhere.close)
        os.environ['REVERBOX_RESCUE_AP'] = nowhere.address

    def in_the_air(self, **more):
        """Only its own network is to be seen."""
        self.rescue.mode = 'ap'
        self.wifi(**more)

    def paths(self):
        return [p for p, _ in self.rescue.posts]

    def netsh(self):
        return self.lines('netsh.log')

    def connects(self):
        return [line for line in self.netsh() if line.startswith('wlan connect')]

    def home_again(self):
        self.assertEqual(self.wifi_state()['current'], 'HomeNet')
        self.assertEqual(list(self.wifi_state()['profiles']), ['HomeNet'])
        self.assertFalse(os.path.exists(os.path.join(self.dir, 'home', 'wifi-return.json')))
        self.assertFalse(os.path.exists(os.path.join(self.dir, 'home', 'wifi-profile.xml')))

    # ---- finding

    def test_one_that_is_still_busy_is_waited_for(self):
        self.on_its_wifi()
        self.rescue.staged, self.rescue.busy = 'left-over', 4  # a run before this one was closed while installing
        code, text = self.run_program(typed='\n\n')
        self.assertEqual(code, 0, text)
        self.assertEqual(self.paths(), ['/upload', '/install', '/restart'])

    def test_on_the_home_wifi_enter_repairs_it(self):
        self.on_the_home_wifi()
        self.save_password()
        code, text = self.run_program(typed='\n\n')  # Enter: repair; Enter: automatically
        self.assertEqual(code, 0, text)
        self.assertIn('Echo im Rettungsmodus gefunden', text)
        self.assertEqual(self.rescue.logins, [MADE_UP['password']])
        self.assertEqual(self.paths(), ['/upload', '/install', '/restart'])
        self.assertEqual(self.rescue.posts[0][1]['order'], 'manifest.json manifest.json.sig system.tar.gz')
        self.assertEqual(self.rescue.files['system.tar.gz'], self.rootfs_bytes)
        self.assertIn('Der Echo „Küche“ läuft wieder', text)
        self.assertNotIn(MADE_UP['password'], text + self.log())
        self.assertEqual(self.connects(), [])

    def test_the_computer_is_already_on_its_wifi(self):
        self.on_its_wifi()
        code, text = self.run_program(typed='\n\n')
        self.assertEqual(code, 0, text)
        self.assertEqual(self.rescue.logins, [])  # the page signs in by itself there
        self.assertEqual(self.paths(), ['/upload', '/install', '/restart'])
        self.assertEqual(self.connects(), [])

    def test_its_name_on_the_home_wifi_is_read_from_the_answers(self):
        host = dns_name('rescue-mode', 'local')
        other = dns_record(dns_name('printer', 'local'), 1, socket.inet_aton('10.0.0.3'))
        answer = b'\0\0\x84\0\0\0\0\x02\0\0\0\0' + other + dns_record(host, 1, socket.inet_aton('10.0.0.8'))
        with mock.patch.object(net, 'ask_network', lambda payload, wait, done=None: [(net.records(answer), '10.0.0.8')]):
            self.assertEqual(rescue.home_address(), '10.0.0.8')

    def test_without_a_yes_the_wifi_is_not_changed(self):
        self.in_the_air()
        self.save_password()
        for typed in ('\nn\n', '\n', 'n\n0\n'):  # no to the repair; the input ends; no to the looking
            code, text = self.run_program(typed=typed)
            self.assertEqual(code, 0, text)
            self.assertEqual((self.connects(), self.paths()), ([], []), typed)
        self.assertEqual(self.netsh().count('wlan show networks'), 2)  # not after a no to the looking

    def test_the_same_page_under_both_addresses_is_one_echo(self):
        self.on_its_wifi()
        self.rescue_at = self.rescue.address
        code, text = self.run_program(typed='\n\n')
        self.assertEqual(code, 0, text)
        self.assertNotIn('Mehrere Echos', text)

    def test_no_to_the_repair_menu_changes_nothing(self):
        self.in_the_air()
        code, text = self.run_program(typed='\n\n0\n')
        self.assertEqual((code, self.connects(), self.paths()), (0, [], []), text)

    def test_from_the_air_download_first_then_change_and_come_back(self):
        self.in_the_air()
        self.save_password()
        code, text = self.run_program(typed='\n\n\n')  # look, repair, automatically
        self.assertEqual(code, 0, text)
        self.assertIn(RESCUE_SSID, text)
        order = self.netsh()
        first_change = next(i for i, line in enumerate(order) if line.startswith(('wlan add', 'wlan connect')))
        self.assertLess(order.index('download'), first_change, order)
        self.assertEqual(self.connects(), ['wlan connect name=%s interface=WLAN' % RESCUE_SSID,
                                           'wlan connect name=HomeNet interface=WLAN'])
        self.assertEqual(self.wifi_state()['modes'], ['manual'])
        self.home_again()
        self.assertIn('wieder im WLAN „HomeNet“', text)
        self.assertEqual(self.paths(), ['/upload', '/install', '/restart'])
        self.assertIn('läuft wieder', text)

    def test_names_that_only_look_alike_are_left_alone(self):
        self.in_the_air(air=['My Rescue-Mode-EEFF', 'Rescue-Mode-EEFF2', 'rescue-mode-eeff',
                             'Reverbox Rescue Mode 12345', 'Reverbox Rescue Mode'])
        code, text = self.run_program(typed='\n0\n')
        self.assertEqual(code, 0, text)
        self.assertIn('Kein Echo im Rettungsmodus', text)
        self.assertEqual(self.netsh(), ['wlan show networks'])

    def test_both_kinds_of_name(self):
        self.in_the_air(air=[RESCUE_SSID, 'Reverbox Rescue Mode 4821'])
        code, text = self.run_program(typed='\n0\n')
        self.assertIn('Mehrere Echos sind im Rettungsmodus', text)
        self.assertIn('Reverbox Rescue Mode 4821', text)
        self.assertEqual(self.connects(), [])

    def test_a_computer_without_wifi_is_not_asked_to_look(self):
        self.wifi(card=False)
        code, text = self.run_program(typed='0\n')
        self.assertEqual(code, 0, text)
        self.assertNotIn('nachsehen', text)
        self.assertIn('Echo im Rettungsmodus reparieren', text)

    def test_the_search_not_allowed(self):
        self.in_the_air(blocked=True)
        code, text = self.run_program(typed='\n0\n')
        self.assertIn('lässt die Suche nach WLANs nicht zu', text)
        self.assertEqual((code, self.connects()), (0, []))

    def test_by_hand(self):
        self.rescue.mode = 'ap'
        self.wifi(card=False)

        real = rescue.connect_by_hand

        def joins(ctx, found):
            self.wifi(card=False, current=RESCUE_SSID)
            return real(ctx, found)
        with mock.patch.object(rescue, 'connect_by_hand', joins):
            code, text = self.run_program(typed='3\n\n\n')
        self.assertEqual(code, 0, text)
        self.assertEqual(self.netsh(), ['download'])
        self.assertEqual(self.paths(), ['/upload', '/install', '/restart'])
        self.assertIn('wieder mit deinem WLAN', text)
        # Nothing tells this Echo from another that is new on the network: it is not claimed to be the repaired one.
        self.assertIn('nicht sicher sagen', text)
        self.assertNotIn('Fertig. Der Echo', text)

    def test_by_hand_the_password_is_named_and_shown_when_asked(self):
        self.rescue.mode = 'ap'
        self.wifi(card=False)
        self.save_password()

        real = rescue.connect_by_hand

        def joins(ctx, found):
            self.wifi(card=False, current=RESCUE_SSID)
            return real(ctx, found)
        with mock.patch.object(rescue, 'connect_by_hand', joins):
            code, text = self.run_program(typed='3\n\n\nj\n')
        self.assertEqual(code, 0, text)
        self.assertIn('rescue-password.txt', text)
        self.assertIn(MADE_UP['password'], text)
        self.assertNotIn(MADE_UP['password'], self.log())

    def test_by_hand_and_never_joined_still_says_to_go_back(self):
        self.rescue.mode = 'ap'
        self.wifi(card=False)
        code, text = self.run_program(typed='3\n\n\n')
        self.assertEqual(code, 1, text)
        self.assertIn('wieder mit deinem WLAN', text)
        self.assertIn('das Passwort stimmt', text)
        self.assertNotIn('näher', text)

    # ---- back to the old Wi-Fi whatever happens

    def test_back_after_a_refusal(self):
        self.in_the_air()
        self.save_password()
        self.rescue.refuse_upload = True
        code, text = self.run_program(typed='\n\n\n')
        self.assertEqual(code, 1, text)
        self.assertIn('Der Echo hat das abgelehnt', text)
        self.assertEqual(self.paths(), ['/upload'])
        self.home_again()

    def test_back_after_the_connection_broke(self):
        self.in_the_air()
        self.save_password()
        self.rescue.drop_upload = True
        code, text = self.run_program(typed='\n\n\n')
        self.assertEqual(code, 1, text)
        self.assertIn('abgerissen', text)
        self.home_again()

    def test_back_after_ctrl_c(self):
        self.in_the_air()
        self.save_password()
        with mock.patch.object(rescue, 'sign_in', side_effect=KeyboardInterrupt):
            code, text = self.run_program(typed='\n\n\n')
        self.assertEqual(code, 130, text)
        self.home_again()
        self.assertEqual(self.paths(), [])

    def test_a_wrong_password_comes_back_too(self):
        self.in_the_air()
        self.save_password('not-that-one-99')
        code, text = self.run_program(typed='\n\n\nnot-this-either\n\n')  # typed once, then given up
        self.assertEqual(code, 1, text)
        self.assertIn('Ohne das Passwort' if 'Ohne das Passwort' in text else 'nicht in das WLAN', text)
        self.home_again()
        self.assertEqual(self.paths(), [])
        self.assertNotIn('not-this-either', self.log())
        self.assertNotIn('not-that-one-99', text + self.log())

    def test_a_typed_password(self):
        self.in_the_air()
        code, text = self.run_program(typed='\n\n\n%s\n' % MADE_UP['password'])
        self.assertEqual(code, 0, text)
        self.home_again()
        self.assertNotIn(MADE_UP['password'], self.log())

    def test_a_network_the_computer_knew_already_stays(self):
        self.in_the_air(profiles={'HomeNet': 'home-secret-1', RESCUE_SSID: MADE_UP['password']})
        self.save_password()
        code, text = self.run_program(typed='\n\n\n')
        self.assertEqual(code, 0, text)
        self.assertEqual(sorted(self.wifi_state()['profiles']), ['HomeNet', RESCUE_SSID])
        self.assertEqual(self.wifi_state()['current'], 'HomeNet')
        self.assertFalse([line for line in self.netsh() if line.startswith(('wlan add', 'wlan delete'))])

    def test_a_run_that_was_closed_is_tidied_up(self):
        self.wifi(current=RESCUE_SSID, profiles={'HomeNet': 'home-secret-1', RESCUE_SSID: MADE_UP['password']})
        os.makedirs(os.path.join(self.dir, 'home'), exist_ok=True)
        self.put(os.path.join('home', 'wifi-return.json'), json.dumps(
            {'ssid': RESCUE_SSID, 'added': True, 'previous': 'HomeNet', 'name': 'HomeNet', 'interface': 'WLAN'}))
        code, text = self.run_program(typed='n\n0\n')
        self.assertIn('wieder im WLAN „HomeNet“', text)
        self.home_again()

    # ---- what is done

    def repaired(self, first, *choices, slots=None):
        self.on_the_home_wifi()
        self.save_password()
        self.rescue.first = first
        if slots:
            self.rescue.slots = slots
        code, text = self.run_program(typed='\n%s\n' % ''.join(choices))
        self.assertEqual(code, 0, text)
        return text

    def test_start_files_from_before(self):
        self.rescue.prev = True
        self.repaired('prev')
        self.assertEqual(self.paths(), ['/restore-boot', '/restart'])
        self.assertNotIn('download', self.netsh())

    def test_the_other_system_that_was_fine(self):
        self.repaired('slot', slots={'a': 'trial 0', 'b': 'good'})
        self.assertEqual(self.rescue.posts[0], ('/slot', {'slot': 'b'}))
        self.assertEqual(self.paths(), ['/slot', '/restart'])

    def test_a_good_other_system_before_loading_it_again(self):
        self.repaired('system', slots={'a': 'trial 0', 'b': 'good'})
        self.assertEqual(self.paths(), ['/slot', '/restart'])

    def test_nothing_broken_is_only_restarted(self):
        text = self.repaired('restart', slots={'a': 'good', 'b': 'good'})
        self.assertEqual(self.paths(), ['/restart'])
        self.assertIn('nichts Kaputtes', text)

    def test_again_and_restart_only(self):
        self.repaired('restart', '2')
        self.assertEqual(self.paths(), ['/upload', '/install', '/restart'])
        self.rescue.posts, self.rescue.mode = [], 'home'
        self.rescue_at, self.responder.devices = self.rescue.address, []
        code, text = self.run_program(typed='\n4\n')
        self.assertEqual((code, self.paths()), (0, ['/restart']), text)

    def test_another_wifi(self):
        self.on_the_home_wifi()
        self.save_password()
        code, text = self.run_program(typed='\n3\nNeues Netz\nanother-secret-2\n')
        self.assertEqual(code, 0, text)
        self.assertEqual(self.rescue.posts, [('/wifi', {'ssid': '', 'other': 'Neues Netz', 'key': 'another-secret-2'})])
        self.assertIn('Neues Netz', text)
        self.assertNotIn('another-secret-2', self.log())

    def test_it_comes_up_in_rescue_again(self):
        self.on_the_home_wifi()
        self.save_password()
        self.rescue.healthy_after = False
        self.back_wait = 600
        code, text = self.run_program(typed='\n\n')
        self.assertEqual(code, 1, text)
        self.assertIn('wieder im Rettungsmodus', text)

    def test_dry_run(self):
        self.in_the_air()
        code, text = self.run_program('--dry-run', typed='\n\n\n')
        self.assertEqual(code, 0, text)
        self.assertEqual((self.connects(), self.paths()), ([], []))

    def test_other_switches_do_not_apply_to_it(self):
        self.on_the_home_wifi()
        code, text = self.run_program('--linux-61', '--yes')
        self.assertEqual((code, self.paths()), (1, []), text)

    def test_a_changed_kept_download_is_not_sent(self):
        self.on_its_wifi()
        keep = os.path.join(self.dir, 'home', 'work', 'rescue-release')
        os.makedirs(keep)
        for name, data in (('manifest.json', json.dumps({'rootfs': {'arm-dot': {'sha256': '0' * 64}}})),
                           ('manifest.json.sig', 'signed'), ('system.tar.gz', 'something else')):
            with open(os.path.join(keep, name), 'w') as f:
                f.write(data)

        def offline(*_):
            raise reverboxlib.Fail('no network')
        with mock.patch.object(Home, 'release_stand_in', lambda self: offline):
            code, text = self.run_program(typed='\n2\n')
        self.assertEqual(code, 1, text)
        self.assertEqual(self.paths(), [])

    def test_the_kept_download_serves_without_internet(self):
        self.on_the_home_wifi()
        self.save_password()
        self.run_program(typed='\n2\n')
        self.rescue.posts, self.rescue.busy = [], 0
        self.on_its_wifi()
        self.rescue_at, self.responder.devices = '', []

        def offline(*_):
            raise reverboxlib.Fail('no network')
        with mock.patch.object(Home, 'release_stand_in', lambda self: offline):
            code, text = self.run_program(typed='\n2\n')
        self.assertEqual(code, 0, text)
        self.assertIn('zuletzt geladene', text)
        self.assertEqual(self.paths(), ['/upload', '/install', '/restart'])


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


USB_SERIAL = 'G0911XY012345678'  # as adb names the Echo: its serial number
# adb and fastboot (by the file's name): what hangs on the cable is in usb.json, what was asked of it to change
# anything in adb.log. 'after' is what is there once unlocked.flag exists (the unlock ran, or the Echo restarted
# into its maintenance mode), 'later' what is there after a number of looks, as when the plug is put back.
FAKE_ADB = r'''
import json, os, sys
here = os.path.dirname(os.path.abspath(__file__))
with open(os.path.join(here, 'usb.json'), encoding='utf-8') as f:
    st = json.load(f)
args = sys.argv[1:]
which = 'after' if 'after' in st and os.path.exists(os.path.join(here, 'unlocked.flag')) else 'devices'


def save():
    with open(os.path.join(here, 'usb.json'), 'w', encoding='utf-8') as f:
        json.dump(st, f)


def log(*what):
    with open(os.path.join(here, 'adb.log'), 'a', encoding='utf-8') as f:
        f.write(json.dumps(list(what)) + '\n')


if os.path.basename(__file__) == 'fastboot.py':
    if args[:1] == ['-s']:
        d = next(d for d in st[which] if d['serial'] == args[1])
        if args[2:] == ['getvar', 'product']:  # as the real one: on stderr
            sys.stderr.write('product: %s\nFinished. Total time: 0.001s\n' % d.get('fastboot_product', 'RADAR'))
        elif args[2] == 'flash':
            with open(args[4], 'rb') as f:
                log('flash', args[3], f.read(8).decode('latin-1'))
            d['state'] = 'recovery'
            save()
        sys.exit(0)
    for d in st[which]:
        if d['state'] == 'fastboot':
            print(d['serial'] + '\tfastboot')
    sys.exit(0)
if args == ['devices']:
    print('List of devices attached')
    for d in st[which]:
        if d['state'] != 'fastboot':
            print(d['serial'] + '\t' + d['state'])
    if 'later' in st:
        st['later']['looks'] -= 1
        if st['later']['looks'] <= 0:
            st['devices'] = st.pop('later')['devices']
        save()
    sys.exit(0)
d = next(d for d in st[which] if d['serial'] == args[1])
rest = args[2:]
if rest == ['get-state']:
    print(d['state'])
elif rest[0] == 'push':
    log('push', rest[2])
elif rest[0] == 'reboot':
    log('reboot', *rest[1:])
    if 'active' in d:
        d['now'] = '_' + d['active']
        save()
    if d['state'] == 'device' and d.get('unlocked'):
        d['state'] = 'recovery'
    elif d['state'] == 'device':
        st[which].remove(d)
    save()
elif rest[1].startswith('getprop ro.product.device'):
    print(d['product'])
    print(d['product'])
elif 'for s in a b' in rest[1]:
    print('a=%s\nb=%s\nnow=%s\nroot=' % (d['a'], d['b'], d['now']))
elif 'wpa_supplicant.conf' in rest[1]:
    print('wifi=%s\nown=%s\nname=%s\nkey=%s' % (d.get('wifi', ''), d.get('own', ''), d.get('name', ''), d.get('key', '')))
elif 'installed=y' in rest[1]:
    if d.get('reverbox'):
        print('installed=y')
elif 'df -k /sdcard' in rest[1]:
    print('/dev/block/mmcblk0p16 1274000 1000 %d 1%% /data\nold=' % d.get('free_kb', 1200000))
elif rest[1] == 'bcbtool get_active':  # what the next start takes; this one's is ro.boot.slot_suffix
    print(d.get('active', d['now'][1:]))
else:
    log('shell', rest[1])
    other = 'b' if d['now'] == '_a' else 'a'
    if rest[1] == 'twrp install /sdcard/update.zip' and not d.get('update_broken'):
        d[other] = 'Fire OS 6.6.0.0'
        if d.get('update_switches'):  # an update may make what it wrote the active one, or may not
            d['active'] = other
    elif rest[1].startswith('bcbtool set_active ') and not d.get('slot_stuck'):
        d['active'] = rest[1][-1]
    save()
'''

SIX, FIVE = 'Fire OS 6.5.5.5', 'Fire OS 5.4.2.5'
# What Amazon's own update files for this board say about themselves; the one of Fire OS 5 has an updater-script too.
SIX_METADATA = ('pre-device=radar_puffin\n'
                'post-build=Amazon/radar_puffin/radar_puffin:6.0/NS65751/8888N:user/amz-p,release-keys\n')
FIVE_METADATA = 'pre-device=radar\npost-build=Amazon/csm_radar/radar:5.1.1/LVY48F/1:user/release-keys\n'


def plugged(state='recovery', fireos=SIX, **more):
    d = dict(serial=USB_SERIAL, state=state, product='radar_puffin', a=fireos, b=fireos, now='_b', wifi='HomeNet',
             unlocked=True)
    d.update(more)
    return d


class OnTheCable(Home):
    """A new Echo, or one that changes over: the whole way through the USB cable."""

    def setUp(self):
        super().setUp()
        self.responder.devices = []
        self.put('adb.py', FAKE_ADB)
        self.put('fastboot.py', FAKE_ADB)
        os.environ.update(REVERBOX_ADB=self.path('adb.py'), REVERBOX_FASTBOOT=self.path('fastboot.py'))
        self.cable([plugged()])

    def cable(self, devices, **more):
        self.put('usb.json', json.dumps(dict(devices=devices, **more)))

    def asked(self):
        """What adb was asked to change."""
        return self.lines('adb.log')

    def installed(self):
        runs = [t for t in self.lines('tools.log') if t[0] == 'install.py']
        self.assertEqual(len(runs), 1, runs)
        return runs[0][1:]

    def nothing_written(self):
        self.assertEqual((self.asked(), self.tool_runs()), ([], []))

    def clipboard(self):
        if not os.path.exists(self.path('clipboard.txt')):
            return ''
        with open(self.path('clipboard.txt'), encoding='utf-8') as f:
            return f.read()

    def download(self, name, members=None, data=None):
        path = os.path.join(self.path('downloads'), name)
        if members is None and data is None:
            members = {'META-INF/com/android/metadata': SIX_METADATA, 'system.new.dat': 'x' * 2000}
        if members is None:
            with open(path, 'wb') as f:
                f.write(data)
        else:
            with zipfile.ZipFile(path, 'w') as z:
                for member, text in members.items():
                    z.writestr(member, text)
        return path

    def unlock_members(self, ps1='', sh=''):
        """What the unlock package holds, as far as the program looks: the script, the device's profile beside it and
        an image. The script stands in: it says it ran, and notes the PATH it was given."""
        flag, path = self.path('unlocked.flag'), self.path('unlock-path.txt')
        return {
            'amonet/fastbrick.ps1': "Set-Content -LiteralPath '%s' -Value 1\nSet-Content -LiteralPath '%s' -Value $env:PATH\n"
                                    % (flag.replace("'", "''"), path.replace("'", "''")) + ps1,
            'amonet/fastbrick.sh': "echo 1 > '%s'\necho \"$PATH\" > '%s'\n"
                                   % (flag.replace('\\', '/'), path.replace('\\', '/')) + sh,
            'amonet/profile.ps1': '# Amazon Echo 2nd Gen (2017)\n$DefaultImage = "bin\\fastbrick.img"\n',
            'amonet/profile.sh': '# Amazon Echo 2nd Gen (2017)\n', 'amonet/bin/fastbrick.img': 'image'}

    def unlock_zip(self, name='amonet-radar-v1.0.0.zip', members=None):
        return self.download(name, members or self.unlock_members())

    def test_enter_is_enough(self):
        code, text = self.run_program(typed='\n\n\n\n')
        self.assertEqual(code, 0, text)
        args = self.installed()
        self.assertEqual(args[args.index('--serial') + 1], USB_SERIAL)
        self.assertEqual(args[args.index('--name') + 1], 'Echo')
        self.assertNotIn('--wifi', args)  # the network Fire OS saved
        with open(args[args.index('--ssh-key') + 1]) as f:
            self.assertEqual(f.read().strip(), MADE_UP['public_key'])
        self.assertEqual(self.clipboard(), MADE_UP['api_key'])
        self.assertNotIn(MADE_UP['api_key'], text)
        self.assertNotIn(MADE_UP['api_key'], self.log())
        self.assertNotIn(USB_SERIAL, self.log())
        for said in ('2. Generation am USB-Kabel', 'das WLAN „HomeNet“', 'Ich sichere', 'meldet sich im WLAN',
                     'Entdeckt', 'Rettungsmodus bereit'):
            self.assertIn(said, text)
        self.assertEqual(self.asked(), [])  # only install.py writes

    def test_another_wifi_is_typed_and_its_password_stays_nowhere(self):
        code, text = self.run_program(typed='\nn\nNeues Netz\nkurz\n\ngeheim-geheim\nKüche\n\n')
        self.assertEqual(code, 0, text)
        args = self.installed()
        self.assertEqual(args[args.index('--wifi') + 1], 'Neues Netz')
        self.assertEqual(args[args.index('--name') + 1], 'Küche')
        self.assertEqual(self.state()['passphrase'], 'geheim-geheim')
        self.assertFalse(os.path.exists(args[args.index('--wifi-passphrase-file') + 1]))
        self.assertIn('8 bis 63 Zeichen', text)
        self.assertNotIn('geheim-geheim', text)
        self.assertNotIn('geheim-geheim', self.log())

    def test_for_someone_else(self):
        code, text = self.run_program(typed='4\n1\n\n')
        self.assertEqual(code, 0, text)
        args = self.installed()
        self.assertIn('--for-someone-else', args)
        for switch in ('--name', '--ssh-key', '--wifi'):
            self.assertNotIn(switch, args)
        self.assertEqual(self.clipboard(), '')
        self.assertIn('rescue-password.txt', text)

    def test_nothing_is_written_before_enter(self):
        for typed in ('0\n', '\n\n\n0\n', '\n\n\n'):  # quit at the menu, at the last question, or the input just ends
            with self.subTest(typed=typed):
                code, text = self.run_program(typed=typed)
                self.assertEqual(code, 0, text)
                self.nothing_written()

    def test_ctrl_c_before_the_start(self):
        with mock.patch.object(reverbox_ui.UI, 'confirm', side_effect=KeyboardInterrupt):
            code, text = self.run_program(typed='\n\n\n')
        self.assertEqual(code, 130, text)
        self.assertIn('Am Echo wurde nichts verändert', text)
        self.nothing_written()

    def test_a_dry_run(self):
        self.cable([plugged()])
        code, text = self.run_program('--dry-run', typed='\n\n\n\n')
        self.assertEqual(code, 0, text)
        self.assertIn('--dry-run', self.installed())
        self.assertEqual(self.asked(), [])
        self.assertIn('Probelauf', text)

    def test_a_dry_run_does_not_hand_the_installer_an_echo_it_would_refuse(self):
        for device, words in ((plugged(fireos=FIVE), 'Fire OS 6 aufspielen'), (plugged(now='_a'), 'Platz B umstellen')):
            with self.subTest(words):
                self.cable([device])
                code, text = self.run_program('--dry-run', typed='\n\n\n\n')
                self.assertEqual(code, 0, text)
                self.assertIn(words, text)
                self.assertEqual((self.asked(), self.tool_runs()), ([], []))

    def test_fire_os_5_gets_6_first(self):
        self.cable([plugged(fireos=FIVE)])
        self.download('update-kindle-radar_puffin-NS65751_8888.bin')
        code, text = self.run_program(typed='\n\ngeheim-geheim\n\n\n')
        self.assertEqual(code, 0, text)
        self.assertEqual(self.asked(), [
            ['shell', 'twrp wipe cache'], ['shell', 'twrp wipe data'], ['push', '/sdcard/update.zip'],
            ['shell', 'twrp install /sdcard/update.zip'], ['shell', 'bcbtool set_active a'], ['reboot', 'recovery'],
            ['shell', 'twrp install /sdcard/update.zip'], ['shell', 'bcbtool set_active b'], ['reboot', 'recovery']])
        args = self.installed()
        # The saved network's password goes with the data that is deleted: asked for although the name is known.
        self.assertEqual(args[args.index('--wifi') + 1], 'HomeNet')
        self.assertIn('Daten auf dem Echo gelöscht', text)

    def test_the_update_file_is_asked_for_and_checked(self):
        self.cable([plugged(fireos=FIVE)])
        wrong = os.path.join(self.dir, 'other.bin')
        with open(wrong, 'wb') as f:
            f.write(b'not a package')
        code, text = self.run_program(typed='\n"%s"\n' % wrong)
        self.assertEqual(code, 1, text)
        with open(self.path('pages.log')) as f:
            self.assertEqual(f.read().strip(), usb.FIREOS_PAGE)
        self.nothing_written()

    def test_an_update_that_does_not_arrive_stops_before_reverbox(self):
        self.cable([plugged(fireos=FIVE, update_broken=True)])
        self.download('update-kindle-radar_puffin-NS65751_8888.bin')
        code, text = self.run_program(typed='\n\ngeheim-geheim\n\n\n')
        self.assertEqual(code, 1, text)
        self.assertIn('nicht richtig angekommen', text)
        self.assertEqual(self.tool_runs(), [])

    def test_a_new_echo_is_unlocked_on_the_way(self):
        self.cable([], after=[plugged()])
        self.unlock_zip()
        # Nothing found: set up over USB; cable in; unlock; yes; the button; then as ever.
        code, text = self.run_program(typed='4\n\n1\nj\n\n\n\n\n\n')
        self.assertEqual(code, 0, text)
        self.assertTrue(os.path.exists(self.path('unlocked.flag')), text)
        self.installed()
        for said in ('TP15', 'WARNUNG', 'Taste mit dem Punkt'):
            self.assertIn(said, text)
        self.assertLess(text.index('WARNUNG'), text.index('Da ist er.'))

    def test_a_stop_after_the_unlock_began_does_not_say_nothing_changed(self):
        self.cable([])
        self.unlock_zip()
        with mock.patch.object(usb.subprocess, 'call', side_effect=KeyboardInterrupt):
            code, text = self.run_program('--setup', typed='\n1\nj\n\n')
        self.assertEqual(code, 130, text)
        self.assertNotIn('nichts verändert', text)
        self.assertIn('Starte das Programm noch einmal', text)

    def test_without_the_yes_nothing_is_unlocked(self):
        self.cable([], after=[plugged()])
        self.unlock_zip()
        code, text = self.run_program('--setup', typed='\n1\n\n')
        self.assertEqual(code, 1, text)
        self.assertFalse(os.path.exists(self.path('unlocked.flag')))
        self.assertFalse(os.path.exists(os.path.join(self.dir, 'home', 'unlock')))
        self.nothing_written()

    def test_an_unlock_file_that_reaches_outside_is_refused(self):
        self.cable([])
        self.download('amonet-radar-v1.0.0.zip', {'../../outside.txt': 'x', 'fastbrick.ps1': '', 'fastbrick.sh': ''})
        code, text = self.run_program('--setup', typed='\n1\nj\n\n')
        self.assertEqual(code, 1, text)
        self.assertIn('nicht die richtige', text)
        self.assertFalse(os.path.exists(os.path.join(self.dir, 'home', 'outside.txt')))
        self.assertFalse(os.path.exists(os.path.join(self.dir, 'outside.txt')))

    def test_fire_os_with_adb_is_restarted_into_maintenance(self):
        self.cable([plugged(state='device')])
        code, text = self.run_program(typed='\n\n\n\n')
        self.assertEqual(code, 0, text)
        self.assertEqual(self.asked(), [['reboot', 'recovery']])
        self.installed()

    def test_from_fastboot_the_plus_button_leads_on(self):
        self.cable([plugged(state='fastboot')], later={'looks': 3, 'devices': [plugged()]})
        code, text = self.run_program(typed='\n\n\n\n')
        self.assertEqual(code, 0, text)
        self.assertIn('Taste + gedrückt', text)
        self.installed()

    def test_another_android_device_is_never_written_to(self):
        self.cable([plugged(state='device', product='sailfish', serial='PHONE0000000001')])
        code, text = self.run_program('--setup', typed='\n0\n')
        self.assertIn('anderes Gerät (sailfish)', text)
        self.nothing_written()
        # Beside an Echo it is still left alone.
        self.cable([plugged(state='device', product='sailfish', serial='PHONE0000000001'), plugged()])
        code, text = self.run_program(typed='\n\n\n\n')
        self.assertEqual((code, self.asked()), (0, []), text)
        self.assertEqual(self.installed()[1], USB_SERIAL)

    def test_an_echo_on_the_cable_and_one_on_the_network(self):
        self.responder.devices = [('kueche', 'Küche', '127.0.0.1', self.port, echo_txt())]
        code, text = self.run_program(typed='0\n')
        self.assertIn('Echo am USB-Kabel', text)
        self.assertIn('„Küche“', text)
        self.nothing_written()

    def test_switches_for_a_running_echo_leave_the_cable_alone(self):
        code, text = self.run_program('--update', '--yes')
        self.assertEqual(code, 1, text)
        self.nothing_written()

    def test_a_failure_says_so_and_a_new_start_goes_through(self):
        state = self.state()
        state['tool_fails'] = {'install.py': 'copy does not match the device'}
        self.put('echo.json', json.dumps(state))
        code, text = self.run_program(typed='\nn\nNetz\ngeheim-geheim\n\n\n')
        self.assertEqual(code, 1, text)
        self.assertIn('nicht zuverlässig', text)
        self.assertEqual([n for n in os.listdir(os.path.join(self.dir, 'home')) if n.startswith('wifi-pass')], [])
        self.forget_runs()
        code, text = self.run_program(typed='\n\n\n\n')
        self.assertEqual(code, 0, text)
        self.installed()

    def test_rescue_mode_left_unfinished_is_said(self):
        state = self.state()
        state['incomplete'] = True
        self.put('echo.json', json.dumps(state))
        code, text = self.run_program(typed='\n\n\n\n')
        self.assertEqual(code, 0, text)
        self.assertIn('Rettungsmodus ist noch nicht bereit', text)

    # ---- what the installer could not confirm

    def ends(self, end):
        state = self.state()
        state['end'] = end
        self.put('echo.json', json.dumps(state))
        return self.run_program(typed='\n\n\n\n')

    def test_an_echo_that_did_not_come_back_from_the_test_is_not_called_done(self):
        for end, words in (('gone', 'nicht zurückgekommen'), ('stuck', 'im Rettungsmodus geblieben')):
            with self.subTest(end):
                self.forget_runs()
                code, text = self.ends(end)
                self.assertEqual(code, 1, text)
                for said in (words, 'Noch nicht fertig', 'Taste + gedrückt', 'Sobald er läuft'):
                    self.assertIn(said, text)
                self.assertNotIn('  Fertig.', text)
                self.assertNotIn('Reverbox läuft, aber', text)

    def test_an_echo_that_was_not_seen_on_the_network_is_not_called_done(self):
        code, text = self.ends('unseen')
        self.assertEqual(code, 1, text)
        for said in ('noch nicht im WLAN gesehen', 'Taste + halten', 'WLAN-Passwort', 'Die Einrichtung wurde'):
            self.assertIn(said, text)
        self.assertNotIn('  Fertig.', text)

    def test_what_to_do_about_a_dark_echo_is_on_the_screen_while_it_restarts(self):
        code, text = self.run_program(typed='\n\n\n\n')
        self.assertIn('länger als fünf Minuten dunkel', text)

    # ---- a dry run

    def test_a_dry_run_unlocks_nothing(self):
        # From the menu with nothing to see, and by way of an Android that does not start its maintenance mode.
        for devices, typed in (([], '\n1\nj\n\n'), ([plugged(state='device', unlocked=False)], 'j\n\n')):
            with self.subTest(devices=len(devices)):
                self.cable(devices, after=[plugged()])
                self.unlock_zip()
                code, text = self.run_program('--dry-run', '--setup', typed=typed)
                self.assertEqual(code, 0, text)
                self.assertFalse(os.path.exists(self.path('unlocked.flag')))
                self.assertIn('Probelauf: Hier würde ich den Echo freischalten', text)
                self.assertEqual(self.tool_runs(), [])

    # ---- the unlock package

    def unlocked_with(self, name='amonet-radar-v1.0.0.zip', members=None, typed='\n1\nj\n\n\n\n\n\n'):
        self.cable([], after=[plugged()])
        self.unlock_zip(name, members)
        return self.run_program('--setup', typed=typed)

    def test_the_unlock_script_finds_the_fetched_fastboot_first(self):
        code, text = self.unlocked_with()
        self.assertEqual(code, 0, text)
        with open(self.path('unlock-path.txt'), encoding='utf-8-sig', errors='replace') as f:
            first = f.read().strip().split(os.pathsep)[0]
        self.assertEqual(os.path.normcase(os.path.realpath(first)), os.path.normcase(os.path.realpath(self.dir)))

    def test_an_unlock_package_for_something_else_is_not_run(self):
        members = self.unlock_members()
        no_profile = {k: v for k, v in members.items() if '/profile.' not in k}
        other = dict(members, **{'amonet/profile.ps1': '# Echo Dot\n', 'amonet/profile.sh': '# Echo Dot\n'})
        no_image = {k: v for k, v in members.items() if '/bin/' not in k}
        for what, content in (('no profile', no_profile), ('other device', other), ('no image', no_image)):
            with self.subTest(what):
                code, text = self.unlocked_with(members=content)
                self.assertEqual(code, 1, text)
                self.assertIn('nicht die richtige', text)
                self.assertFalse(os.path.exists(self.path('unlocked.flag')))

    def test_another_version_of_the_unlock_runs_only_after_a_yes(self):
        code, text = self.unlocked_with(name='amonet-radar-v1.2.0.zip', typed='\n1\nj\n\n\n\n')
        self.assertEqual(code, 1, text)
        self.assertIn('nicht erkennbar die Version 1.0.0', text)
        self.assertFalse(os.path.exists(self.path('unlocked.flag')))
        code, text = self.unlocked_with(name='amonet-radar-v1.2.0.zip', typed='\n1\nj\nj\n\n\n\n\n\n')
        self.assertEqual(code, 0, text)
        self.assertTrue(os.path.exists(self.path('unlocked.flag')))

    # ---- Fire OS

    def test_a_damaged_or_foreign_fire_os_file_deletes_nothing(self):
        self.cable([plugged(fireos=FIVE)])
        name = 'update-kindle-radar_puffin-NS65751_8888.bin'
        whole = self.download(name)
        with open(whole, 'rb') as f:
            data = f.read()
        files = (('cut off', dict(data=data[:len(data) // 2])),
                 ('a part damaged', dict(data=data.replace(b'xxxxxxxx', b'xxxxyxxx', 1))),
                 ('for another device', dict(members={'META-INF/com/android/metadata': 'pre-device=biscuit_puffin\n'})),
                 ('not saying', dict(members={'system.new.dat': 'x'})),
                 ('only its first letters', dict(data=b'PK\x03\x04 update')))
        for what, content in files:
            with self.subTest(what):
                self.download(name, **content)
                code, text = self.run_program(typed='\n\ngeheim-geheim\n\n\n')
                self.assertEqual(code, 1, text)
                self.assertIn('nicht die richtige', text)
                self.nothing_written()

    def change_again(self, device, typed='\n\ngeheim-geheim\n\n\n'):
        self.cable([device])
        self.download('update-kindle-radar_puffin-NS65751_8888.bin')
        code, text = self.run_program(typed=typed)
        self.assertEqual(code, 0, text)
        self.assertIn(['shell', 'twrp wipe data'], self.asked())
        self.assertIn('Fire OS 6 ist drauf.', text)
        self.installed()
        return text

    def test_half_a_fire_os_is_changed_again_after_a_yes(self):
        # One of the two places cannot be read: the one in use not, and, in the other run, the one in use.
        for what, device in (('other place', plugged(a='')), ('place in use', plugged(b=''))):
            with self.subTest(what):
                self.forget_runs()
                if os.path.exists(self.path('adb.log')):
                    os.remove(self.path('adb.log'))
                text = self.change_again(device, typed='j\n\n\ngeheim-geheim\n\n\n')
                self.assertIn('leer oder unlesbar', text)
                self.assertNotIn('nichts verändert', text.lower())

    def test_a_change_of_fire_os_that_did_not_finish_is_made_again(self):
        self.cable([plugged(fireos=FIVE, update_broken=True)])
        self.download('update-kindle-radar_puffin-NS65751_8888.bin')
        code, text = self.run_program(typed='\n\ngeheim-geheim\n\n\n')
        self.assertEqual(code, 1, text)
        marker = os.path.join(self.dir, 'home', 'fireos-' + USB_SERIAL)
        self.assertTrue(os.path.exists(marker))
        os.remove(self.path('adb.log'))
        self.forget_runs()
        self.change_again(plugged(a=''))
        self.assertFalse(os.path.exists(marker))

    def test_a_change_of_fire_os_that_did_finish_is_not_made_twice(self):
        # Finding 9: both places read as Fire OS 6, so the note of a cut-short change goes and nothing is deleted.
        marker = os.path.join(self.dir, 'home', 'fireos-' + USB_SERIAL)
        os.makedirs(os.path.dirname(marker), exist_ok=True)
        with open(marker, 'w') as f:
            f.write('Fire OS was being changed\n')
        code, text = self.run_program(typed='\n\n\n\n')
        self.assertEqual(code, 0, text)
        self.assertEqual(self.asked(), [])
        self.assertFalse(os.path.exists(marker))
        self.installed()

    # ---- cut short after the Echo's maintenance mode was replaced: back over fastboot, from the backup

    def backup(self, serial=None, content=b'ANDROID!' + bytes(600)):
        folder = os.path.join(self.dir, 'home', 'backups', serial or USB_SERIAL)
        os.makedirs(folder, exist_ok=True)
        with open(os.path.join(folder, 'recovery.img'), 'wb') as f:
            f.write(content)

    def flashed(self):
        return [line for line in self.asked() if line[0] == 'flash']

    def test_an_echo_in_fastboot_is_restored_from_its_backup(self):
        self.backup()
        self.cable([plugged(state='fastboot')])
        code, text = self.run_program('--setup', typed='j\n\n\n\n\n\n')
        self.assertEqual(code, 0, text)
        self.assertEqual(self.flashed(), [['flash', 'recovery', 'ANDROID!']])
        self.assertIn('Taste + gedrückt', text)
        self.installed()

    def test_restoring_is_offered_when_nothing_is_to_be_seen(self):
        self.backup()
        self.cable([], later={'looks': 5, 'devices': [plugged(state='fastboot')]})
        code, text = self.run_program(typed='4\n\n4\n\n\n\n\n\n\n')
        self.assertEqual(code, 0, text)
        self.assertIn('auch nach einem Abbruch', text)
        self.assertIn('Taste − (leiser)', text)
        self.assertEqual(self.flashed(), [['flash', 'recovery', 'ANDROID!']])

    def test_nothing_is_written_back_that_does_not_belong(self):
        linux = b'ANDROID!' + bytes(56) + b'techo5.slot=a' + bytes(600)
        cases = (('no backup of this one', dict(serial='G0911ZZ098765432'), {}, ()),
                 ('the backup is a Linux image', dict(content=linux), {}, ()),
                 ('another product', {}, dict(fastboot_product='BISCUIT'), ()),
                 ('a dry run', {}, {}, ('--dry-run',)))
        for what, kept, device, switches in cases:
            with self.subTest(what):
                shutil.rmtree(os.path.join(self.dir, 'home', 'backups'), ignore_errors=True)
                self.backup(**kept)
                self.cable([plugged(state='fastboot', **device)])
                code, text = self.run_program('--setup', *switches, typed='j\n\n\n')
                self.assertEqual(self.flashed(), [], text)
                self.assertEqual(self.tool_runs(), [], text)

    def test_zero_at_the_restore_writes_nothing(self):
        self.backup()
        self.cable([plugged(state='fastboot')])
        code, text = self.run_program('--setup', typed='j\n0\n')
        self.assertEqual((self.flashed(), self.tool_runs()), ([], []), text)

    # ---- two on the cable, and the older kernel

    def two(self):
        self.cable([plugged(), plugged(serial='G0911XY099998888')])

    def test_the_second_of_two_on_the_cable_is_the_one_set_up(self):
        for switches in ((), ('--setup',)):
            with self.subTest(switches):
                self.forget_runs()
                self.two()
                code, text = self.run_program(*switches, typed='2\n\n\n\n\n')
                self.assertEqual(code, 0, text)
                self.assertIn('endet auf …5678', text)
                self.assertIn('endet auf …8888', text)
                args = self.installed()
                self.assertEqual(args[args.index('--serial') + 1], 'G0911XY099998888')
                self.assertNotIn('…8888', self.log())

    def test_set_up_with_linux_61(self):
        code, text = self.run_program('--setup', '--linux-61', typed='\n\n\n\n')
        self.assertEqual(code, 0, text)
        self.assertIn('--linux-61', self.installed())
        with self.assertRaises(SystemExit), contextlib.redirect_stderr(io.StringIO()):
            reverbox.arguments(['--update', '--linux-61'])

    # ---- Ctrl+C while the unlock program writes

    def test_ctrl_c_during_the_unlock_never_stops_it(self):
        self.cable([], after=[plugged()])
        self.unlock_zip()

        def unlocking(*_, **__):
            signal.raise_signal(signal.SIGINT)
            signal.raise_signal(signal.SIGINT)
            with open(self.path('unlocked.flag'), 'w') as f:
                f.write('1')
            return 0
        with mock.patch.object(usb.subprocess, 'call', unlocking):
            code, text = self.run_program('--setup', typed='\n1\nj\n\n\n\n\n\n')
        self.assertEqual(code, 0, text)
        self.assertIn('Strg+C hält das nicht an', text)
        self.installed()

    @unittest.skipIf(reverboxlib.IS_WINDOWS, 'there the program gets a process group of its own')
    def test_a_ctrl_c_in_the_window_does_not_reach_the_unlock_program(self):
        self.cable([], after=[plugged()])
        survived = self.path('survived.txt')
        self.unlock_zip(members=self.unlock_members(sh="kill -INT $$\necho yes > '%s'\n" % survived))
        code, text = self.run_program('--setup', typed='\n1\nj\n\n\n\n\n\n')
        self.assertEqual(code, 0, text)
        self.assertTrue(os.path.exists(survived), text)

    # ---- the place Fire OS starts from: Rescue Mode, and with it the installer, needs b

    def now(self):
        with open(self.path('usb.json'), encoding='utf-8') as f:
            return json.load(f)['devices'][0]['now']

    def test_an_echo_that_starts_from_place_a_is_switched_first(self):
        self.cable([plugged(now='_a')])
        code, text = self.run_program(typed='\n\n\n\n')
        self.assertEqual(code, 0, text)
        self.assertEqual(self.asked(), [['shell', 'bcbtool set_active b'], ['reboot', 'recovery']])
        self.assertEqual(self.now(), '_b')
        self.installed()

    def test_after_a_change_of_fire_os_it_starts_from_b_whoever_switches(self):
        self.download('update-kindle-radar_puffin-NS65751_8888.bin')
        for now in ('_a', '_b'):
            for switches in (False, True):
                with self.subTest(now=now, update_switches=switches):
                    self.forget_runs()
                    self.cable([plugged(fireos=FIVE, now=now, update_switches=switches)])
                    code, text = self.run_program(typed='\n\ngeheim-geheim\n\n\n')
                    self.assertEqual(code, 0, text)
                    self.assertIn('Fire OS 6 ist drauf.', text)
                    self.assertEqual(self.now(), '_b')
                    self.installed()

    def test_a_place_that_will_not_switch_says_so_honestly(self):
        self.download('update-kindle-radar_puffin-NS65751_8888.bin')
        for what, device in (('as it is', plugged(now='_a', slot_stuck=True)),
                             ('after a change of Fire OS', plugged(fireos=FIVE, slot_stuck=True))):
            with self.subTest(what):
                self.cable([device])
                code, text = self.run_program(typed='\n\ngeheim-geheim\n\n\n')
                self.assertEqual(code, 1, text)
                self.assertIn('nicht sicher auf den richtigen Fire-OS-Platz', text)
                self.assertIn('bcbtool set_active b', text)
                self.assertNotIn('nichts verändert', text.lower())
                self.assertEqual(self.tool_runs(), [])

    def test_place_a_without_two_whole_fire_os_stops_before_anything_is_written(self):
        self.cable([plugged(now='_a', b='')])
        code, text = self.run_program(typed='\n\n\n\n\n')  # no to putting Fire OS on again
        self.assertEqual(code, 1, text)
        self.assertIn('Reverbox braucht Platz B', text)
        self.nothing_written()

    def test_what_the_installer_refuses_after_a_change_is_not_called_nothing_changed(self):
        self.download('update-kindle-radar_puffin-NS65751_8888.bin')
        self.cable([plugged(fireos=FIVE)])
        state = self.state()
        state['tool_fails'] = {'install.py': 'Rescue Mode is part of every install, and it cannot be set up here'}
        self.put('echo.json', json.dumps(state))
        code, text = self.run_program(typed='\n\ngeheim-geheim\n\n\n')
        self.assertEqual(code, 1, text)
        self.assertIn('Rettungsmodus lässt sich auf diesem Echo nicht einrichten', text)
        self.assertNotIn('Nichts wurde verändert', text)

    # ---- an Echo whose setup was cut short is restored before it is unlocked again

    def test_a_fire_os_that_will_not_restart_but_has_a_backup_is_restored_first(self):
        self.backup()
        self.cable([plugged(state='device', unlocked=False)],
                   later={'looks': 60, 'devices': [plugged(state='fastboot')]})
        code, text = self.run_program(typed='\n\n\n\n\n\n')
        self.assertEqual(code, 0, text)
        self.assertEqual(self.flashed(), [['flash', 'recovery', 'ANDROID!']])
        self.assertNotIn('WARNUNG', text)
        self.assertNotIn('noch nicht freigeschaltet', text)
        self.installed()

    # ---- a Wi-Fi password that did not work

    def test_an_unseen_echo_is_asked_for_its_wifi_again(self):
        code, text = self.run_program_ending('unseen', typed='\nn\nNetz\nfalsch-falsch\n\n\n')
        self.assertEqual(code, 1, text)
        self.assertIn('ist wahrscheinlich das WLAN-Passwort falsch', text)
        # The Echo has stored it by now.
        self.forget_runs()
        self.cable([plugged(own='y', name='Echo', key='y')])
        code, text = self.run_program_ending(None, typed='\n\nrichtig-richtig\n\n')
        self.assertEqual(code, 0, text)
        self.assertIn('[Netz]', text)
        args = self.installed()
        self.assertEqual(args[args.index('--wifi') + 1], 'Netz')
        self.assertEqual(self.state()['passphrase'], 'richtig-richtig')
        # Seen this time: what the Echo stores is kept again.
        self.forget_runs()
        code, text = self.run_program_ending(None, typed='\n\n\n')
        self.assertEqual(code, 0, text)
        self.assertNotIn('--wifi', self.installed())

    def run_program_ending(self, end, typed):
        state = self.state()
        state['end'] = end
        self.put('echo.json', json.dumps(state))
        return self.run_program(typed=typed)

    # ---- done only for what was seen

    def test_done_only_with_a_checked_start_and_a_passed_test(self):
        code, text = self.ends('well')
        self.assertEqual(code, 0, text)
        self.assertIn('  Fertig.', text)
        self.forget_runs()
        code, text = self.ends(None)  # answers on the network, nothing more
        self.assertEqual(code, 0, text)
        self.assertNotIn('  Fertig.', text)
        for said in ('sehe ich von hier nicht', 'So prüfst du das', 'Rettungsmodus bereit'):
            self.assertIn(said, text)

    def test_an_unfinished_rescue_mode_is_not_called_done(self):
        state = self.state()
        state['incomplete'] = True
        self.put('echo.json', json.dumps(state))
        code, text = self.run_program(typed='\n\n\n\n')
        self.assertIn('Noch nicht fertig', text)
        self.assertNotIn('  Fertig.', text)

    def test_a_gift_is_not_called_done_and_says_what_to_look_at(self):
        code, text = self.run_program(typed='4\n1\n\n')
        self.assertEqual(code, 0, text)
        self.assertNotIn('  Fertig.', text)
        self.assertIn('kann ich hier nicht prüfen', text)
        self.assertIn('atmet er orange', text)

    # ---- two Echos of one name

    def twin(self, mac='001122334455'):
        return ('echo', 'Echo', '127.0.0.1', self.port, echo_txt(mac=mac))

    def test_a_name_another_echo_has_is_not_given_again(self):
        self.responder.devices = [self.twin()]
        for switches, typed in ((('--setup',), '\n\n\n\n'), (('--setup', '--yes'), ''),
                                (('--setup',), '\n\nEcho\n\n\n')):
            with self.subTest(switches=switches, typed=typed):
                self.forget_runs()
                code, text = self.run_program(*switches, typed=typed)
                args = self.installed()
                self.assertEqual(args[args.index('--name') + 1], 'Echo 2', text)
        self.assertIn('hat schon ein anderes Gerät', text)

    def test_the_answer_of_another_echo_of_the_same_name_is_not_this_one(self):
        self.responder.devices = [self.twin()]
        self.cable([plugged(name='Echo', key='y')])
        state = self.state()
        state['end'] = 'well'
        self.put('echo.json', json.dumps(state))
        code, text = self.run_program('--setup', typed='\n\n\n')
        self.assertEqual(code, 1, text)
        self.assertIn('nur ein anderes Gerät', text)
        self.assertNotIn('  Fertig.', text)
        # With this one answering too, which it did not before, it is seen.
        self.forget_runs()
        real = usb.install

        def installing(*args):
            ends = real(*args)
            self.responder.devices.append(self.twin(mac='665544332211'))
            return ends
        with mock.patch.object(usb, 'install', installing):
            # Not seen last time, so the Wi-Fi is asked for again.
            code, text = self.run_program('--setup', typed='\n\ngeheim-geheim\n\n')
        self.assertEqual(code, 0, text)
        self.assertIn('  Fertig.', text)

    # ---- Fire OS goes on again by itself only where it has to

    def test_an_empty_place_on_an_echo_with_reverbox_deletes_nothing_by_itself(self):
        for what, device in (('empty place', plugged(a='', reverbox=True)),
                             ('old Fire OS in one place', plugged(a=FIVE, reverbox=True))):
            with self.subTest(what):
                self.forget_runs()
                self.cable([device])
                self.download('update-kindle-radar_puffin-NS65751_8888.bin')
                code, text = self.run_program(typed='\n\n\n\n\n')
                self.assertEqual(self.asked(), [], text)
                self.assertIn('Auf diesem Echo ist schon Reverbox', text)
                self.assertIn('[j/N]', text)

    def test_with_a_yes_it_goes_on_again_all_the_same(self):
        self.cable([plugged(a='', reverbox=True)])
        self.download('update-kindle-radar_puffin-NS65751_8888.bin')
        code, text = self.run_program(typed='j\n\n\ngeheim-geheim\n\n\n')
        self.assertEqual(code, 0, text)
        self.assertIn(['shell', 'twrp wipe data'], self.asked())

    def test_nothing_is_deleted_before_the_release_is_here(self):
        self.cable([plugged(fireos=FIVE)])
        self.download('update-kindle-radar_puffin-NS65751_8888.bin')
        self.rootfs_sent = b'not what the release lists'
        code, text = self.run_program(typed='\n\ngeheim-geheim\n\n\n')
        self.assertEqual(code, 1, text)
        self.nothing_written()

    def test_nothing_is_deleted_without_room_for_the_fire_os(self):
        self.cable([plugged(fireos=FIVE, free_kb=1000)])
        self.download('update-kindle-radar_puffin-NS65751_8888.bin')
        code, text = self.run_program(typed='\n\ngeheim-geheim\n\n\n')
        self.assertEqual(code, 1, text)
        self.assertIn('nicht sicher genug Platz', text)
        self.nothing_written()

    def test_only_a_fire_os_6_for_this_echo_is_taken(self):
        self.cable([plugged(fireos=FIVE)])
        name = 'update-kindle-radar_puffin-NS65751_8888.bin'
        script = 'META-INF/com/google/android/updater-script'
        for what, members in (
                ("Amazon's Fire OS 5", {'META-INF/com/android/metadata': FIVE_METADATA, script: 'radar'}),
                ('a later version', {'META-INF/com/android/metadata': SIX_METADATA.replace(':6.0/', ':7.1/')}),
                ('a script alone', {script: 'radar_puffin'})):
            with self.subTest(what):
                self.download(name, members)
                code, text = self.run_program(typed='\n\ngeheim-geheim\n\n\n')
                self.assertEqual(code, 1, text)
                self.assertIn('nicht die richtige', text)
                self.nothing_written()

    # ---- the computer stays awake while it writes

    def test_the_computer_does_not_sleep_while_it_writes(self):
        said = []
        if reverboxlib.IS_WINDOWS:
            import ctypes
            with mock.patch.object(ctypes.windll.kernel32, 'SetThreadExecutionState',
                                   lambda state: said.append((state, len(self.tool_runs())))):
                code, text = self.run_program(typed='\n\n\n\n')
            self.assertEqual(said, [(0x80000001, 0), (0x80000000, 1)])
        else:
            os.makedirs(self.path('bin'))
            for name in ('systemd-inhibit', 'caffeinate'):
                with open(self.path('bin/' + name), 'w') as f:
                    f.write('#!/bin/sh\necho "$0 $1" >> "%s"\nexec sleep 30\n' % self.path('awake.log'))
                os.chmod(self.path('bin/' + name), 0o755)
            with mock.patch.dict(os.environ, PATH=self.path('bin') + os.pathsep + os.environ['PATH']):
                code, text = self.run_program(typed='\n\n\n\n')
            with open(self.path('awake.log')) as f:
                self.assertIn('--what=sleep:idle' if not reverboxlib.IS_MACOS else '-i', f.read())
        self.assertEqual(code, 0, text)

    # ---- two in fastboot

    def test_of_two_in_fastboot_the_chosen_one_is_restored(self):
        other = 'G0911XY099998888'
        self.backup(serial=other)
        # Nothing to see at first, then both at once. From the menu: restore, the second.
        both = [plugged(state='fastboot'), plugged(state='fastboot', serial=other)]
        self.cable([], later={'looks': 4, 'devices': both})
        code, text = self.run_program('--setup', typed='\n4\n2\n\n\n\n\n\n')
        self.assertIn('endet auf …8888', text)
        self.assertEqual(self.flashed(), [['flash', 'recovery', 'ANDROID!']], text)
        # What fastboot says it is counts for the one chosen, not for the first.
        os.remove(self.path('adb.log'))
        both[1]['fastboot_product'] = 'BISCUIT'
        self.cable([], later={'looks': 4, 'devices': both})
        code, text = self.run_program('--setup', typed='\n4\n2\n\n\n')
        self.assertEqual((code, self.flashed()), (1, []), text)
        self.assertIn('kein Echo 2', text)


class RealShell(unittest.TestCase):
    """The questions to the Echo that decide whether Fire OS goes on again, run by a real shell on made-up places."""

    def asked(self, command, files):
        """What command prints on an Echo with these files: {path: content}. A partition of Fire OS is a folder under
        dev/by-name, boot_b a file there, and store/ is what the cache partition holds."""
        sh = shutil.which('sh')
        if not sh:
            self.skipTest('no sh here')
        with tempfile.TemporaryDirectory() as tmp:
            top = tmp.replace('\\', '/')
            for path, content in dict(files, mounts=' %s/store ext4\n' % top).items():
                full = os.path.join(tmp, path)
                os.makedirs(os.path.dirname(full), exist_ok=True)
                with open(full, 'wb') as f:
                    f.write(content.encode())
            command = (command.replace('/dev/block', top + '/dev').replace('/tmp/t5sys', top + '/t5sys')
                       .replace('/system_root', top + '/system_root').replace('/proc/mounts', top + '/mounts')
                       .replace('/cache/', top + '/store/').replace("' /cache '", "' %s/store '" % top))
            # mount copies the place's folder, umount empties it again; a place that is not there cannot be mounted.
            played = ('mount() { [ -d "$5" ] && cp -r "$5/." "$6/"; }; umount() { rm -rf "$1"/*; }; '
                      'getprop() { echo _b; }; ')
            r = subprocess.run([sh, '-c', played + command], capture_output=True, text=True, timeout=60)
            return r.stdout

    def test_the_two_places_of_fire_os_are_read(self):
        # Fire OS 6 keeps build.prop under system/, Fire OS 5 at the top; an empty place has neither.
        six = ('system/build.prop', 'ro.build.version.name=Fire OS 6.5.5.5\n')
        five = ('build.prop', 'ro.build.version.name=Fire OS 5.4.2.5\n')
        empty = ('lost+found/nothing', '')
        for places, a, b, old, half in (
                ((six, six), 'Fire OS 6.5.5.5', 'Fire OS 6.5.5.5', False, False),
                ((empty, six), '', 'Fire OS 6.5.5.5', False, True),
                ((five, six), 'Fire OS 5.4.2.5', 'Fire OS 6.5.5.5', True, False)):
            with self.subTest(a=a, b=b):
                files = {'dev/by-name/system_%s/%s' % (place, name): text for place, (name, text) in zip('ab', places)}
                there = usb.fire_os(mock.Mock(sh=lambda command, files=files: self.asked(command, files)))
                self.assertEqual((there.a, there.b, there.now, there.old, there.half), (a, b, 'b', old, half))

    def test_reverbox_is_known_by_what_it_keeps(self):
        nothing = {'dev/by-name/cache': '', 'dev/by-name/boot_b': '\0' * 64}
        self.assertNotIn('installed=y', self.asked(usb.INSTALLED, nothing))
        for what, more in (('its systems', {'store/techo5/slots/a/etc/x': ''}),
                           ('its copy of TWRP', {'store/techo5/twrp.img': 'ANDROID!'}),
                           ('Rescue Mode in boot_b', {'dev/by-name/boot_b': '\0' * 48 + 'TECHO5-RESCUE-1\0'})):
            with self.subTest(what):
                self.assertIn('installed=y', self.asked(usb.INSTALLED, dict(nothing, **more)))


class FetchingAdb(Home):
    """adb from Google, in the version and with the checksum written in the program."""

    def fetch(self, content, wanted=None):
        packed = io.BytesIO()
        with zipfile.ZipFile(packed, 'w') as z:
            for name in ('adb', 'fastboot'):
                z.writestr('platform-tools/' + name + ('.exe' if os.name == 'nt' else ''), content)
        data = packed.getvalue()
        asked = []

        def open_url(url):
            asked.append(url)
            return contextlib.closing(io.BytesIO(data))
        sha = wanted or hashlib.sha256(data).hexdigest()
        ctx = mock.Mock(home=os.path.join(self.dir, 'home'), ui=reverbox_ui.UI(reverbox_ui.Log()))
        with mock.patch.object(reverboxlib, '_open', open_url), \
                mock.patch.object(usb, 'PLATFORM_PACKAGES', dict.fromkeys(('win32', 'darwin', 'linux'), ('any', sha))), \
                contextlib.redirect_stdout(io.StringIO()):
            cable = usb.Cable(ctx)
            self.assertIsNone(cable.adb)
            cable.fetch()
        return cable, asked

    def test_kept_in_the_programs_folder(self):
        cable, asked = self.fetch(b'the program')
        self.assertEqual(asked, [usb.PLATFORM_TOOLS_URL % (usb.PLATFORM_TOOLS, 'any')])
        self.assertTrue(cable.adb.startswith(os.path.join(self.dir, 'home', 'platform-tools-')), cable.adb)
        self.assertEqual(sorted(os.listdir(os.path.join(self.dir, 'home'))), ['platform-tools-' + usb.PLATFORM_TOOLS])

    def test_a_wrong_checksum_keeps_nothing(self):
        with self.assertRaises(reverbox_ui.Stop) as caught:
            self.fetch(b'something else', wanted='0' * 64)
        self.assertEqual(caught.exception.what, 'u_fetch_failed')
        self.assertEqual([n for n in os.listdir(os.path.join(self.dir, 'home')) if 'platform-tools' in n], [])


class Dropouts(unittest.TestCase):
    """A network that drops out for a moment (tools/linux/netfetch.py). Nothing waits and nothing leaves."""

    def setUp(self):
        self.net = reverboxlib.netfetch
        self.waited, self.asked = [], 0
        for name, value in (('sleep', self.waited.append),):
            patch = mock.patch.object(self.net, name, value)
            patch.start()
            self.addCleanup(patch.stop)
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.out = os.path.join(tmp.name, 'file')

    def served(self, *answers):
        """_open that gives one answer per call, the last one from then on: an error to raise, or bytes."""
        def open_url(url):
            answer = answers[min(self.asked, len(answers) - 1)]
            self.asked += 1
            if isinstance(answer, BaseException):
                raise answer
            return contextlib.closing(answer if hasattr(answer, 'read') else io.BytesIO(answer))
        return mock.patch.object(reverboxlib, '_open', open_url)

    def http(self, code):
        return urllib.error.HTTPError('https://example.invalid/f', code, 'said', {}, io.BytesIO())

    def get(self):
        with contextlib.redirect_stderr(io.StringIO()):
            reverboxlib.download_checked('https://example.invalid/f', self.out, hashlib.sha256(b'whole').hexdigest())
        with open(self.out, 'rb') as f:
            return f.read()

    def test_two_failures_then_good(self):
        with self.served(urllib.error.URLError(TimeoutError(110, 'timed out')), self.http(503), b'whole'):
            self.assertEqual(self.get(), b'whole')
        self.assertEqual((self.asked, self.waited), (3, [5, 15]))

    def test_names_resets_and_busy_servers_pass(self):
        for error in (urllib.error.URLError(socket.gaierror(-3, 'no name')), ConnectionResetError(), self.http(429),
                      self.http(500), socket.timeout()):
            self.assertTrue(self.net.transient(error), error)

    def test_a_cut_off_transfer_is_tried_again(self):
        class Cut(io.BytesIO):
            headers = {'Content-Length': '5'}
        with self.served(Cut(b'who'), b'whole'):
            self.assertEqual(self.get(), b'whole')
        self.assertEqual(self.asked, 2)

    def test_not_found_fails_at_once(self):
        for code in (404, 403):
            self.asked = 0
            with self.served(self.http(code)), self.assertRaises(urllib.error.HTTPError):
                self.get()
            self.assertEqual((self.asked, self.waited), (1, []))

    def test_gives_up_after_four_attempts_and_leaves_nothing(self):
        with self.served(ConnectionResetError('gone')), self.assertRaises(ConnectionResetError):
            self.get()
        self.assertEqual((self.asked, self.waited), (4, [5, 15, 45]))
        self.assertEqual(os.listdir(os.path.dirname(self.out)), [])

    def test_the_program_says_so_in_both_languages(self):
        for language, words in (('de', 'Versuch 2 von 4'), ('en', 'attempt 2 of 4')):
            self.asked = 0
            screen = io.StringIO()
            with self.served(ConnectionResetError('gone'), b'x'), contextlib.redirect_stdout(screen):
                with reverbox_ui.UI(reverbox_ui.Log(), language).quiet():
                    self.assertEqual(reverboxlib.fetch('https://example.invalid/f'), b'x')
            self.assertIn(words, screen.getvalue())
            self.assertNotIn('example.invalid', screen.getvalue())


ASKED = ('  Sprache / Language\n\n  1  Deutsch%s\n  2  English%s\n\n  Auswahl / Choice [%s]: ')
ASKED_ON = {'de': ASKED % ('   <- Enter', '', '1'), 'en': ASKED % ('', '   <- Enter', '2')}


def german_in(text):
    """The pieces of German sentences the program knows that are in this text."""
    english = '\n'.join(pair[1] for pair in reverbox_ui.TEXTS.values())
    return [piece for de, en in reverbox_ui.TEXTS.values() if de != en
            for piece in (p.strip() for p in re.split(r'\n|%\(\w+\)\w|%[sd]', de))
            if len(piece) >= 8 and piece not in english and piece in text]


class Language(Home):
    """The first question, in both languages."""

    def setUp(self):
        super().setUp()
        del os.environ['REVERBOX_LANG']

    def start(self, system, typed, *argv):
        with mock.patch.object(reverbox_ui, 'system_language', lambda: system):
            code, text = self.run_program(*argv, typed=typed)
        self.assertEqual(code, 0, text)
        return text

    def test_enter_takes_the_language_of_the_system(self):
        for system, word in (('de', 'Deine Wahl'), ('en', 'Your choice')):
            text = self.start(system, '\n0\n')
            self.assertTrue(text.startswith(ASKED_ON[system]), text)
            self.assertIn(word, text)
            self.assertEqual(os.environ.pop('REVERBOX_LANG'), system)

    def test_1_is_german_and_2_is_english(self):
        for system, typed, language in (('en', '1', 'de'), ('de', '2', 'en'), ('de', '1', 'de'), ('en', '2', 'en')):
            text = self.start(system, typed + '\n0\n')
            after = text[len(ASKED_ON[system]):]
            self.assertIn({'de': 'Reverbox: einrichten', 'en': 'Reverbox: set up'}[language], after)
            self.assertEqual(os.environ.pop('REVERBOX_LANG'), language)

    def test_after_2_on_a_german_system_nothing_is_german(self):
        self.assertTrue(german_in(self.start('de', '1\n0\n')))  # the check itself finds German
        del os.environ['REVERBOX_LANG']
        after = self.start('de', '2\n0\n')[len(ASKED_ON['de']):]
        self.assertIn('Your choice', after)
        self.assertEqual(german_in(after), [])

    def test_a_wrong_key_is_asked_again(self):
        text = self.start('de', 'x\n2\n0\n')
        self.assertIn('Bitte 1 oder 2. / Please type 1 or 2.', text)
        self.assertEqual(text.count('Auswahl / Choice [1]:'), 2)
        self.assertIn('Reverbox: set up', text)

    def test_with_nothing_to_type_it_goes_on_in_the_system_language(self):
        for system, title in (('de', 'Reverbox: einrichten'), ('en', 'Reverbox: set up')):
            self.assertIn(title, self.start(system, ''))
            del os.environ['REVERBOX_LANG']

    def test_not_asked_when_already_said(self):
        for argv, setting, title in ((('--language', 'en'), '', 'set up'), (('--language', 'de'), 'en', 'einrichten'),
                                     ((), 'en', 'set up'), (('--yes',), '', 'set up')):
            if setting:
                os.environ['REVERBOX_LANG'] = setting
            text = self.start('en', '0\n', *argv)
            self.assertNotIn('Sprache / Language', text)
            self.assertIn('Reverbox: ' + title, text)
            os.environ.pop('REVERBOX_LANG', None)


class Words(unittest.TestCase):
    def test_no_developer_words_on_the_screen(self):
        for key, pair in reverbox_ui.TEXTS.items():
            for text in pair:
                self.assertNotRegex(text, JARGON, key)

    def test_the_cable_step_warns_before_it_begins(self):
        for said, words in zip(reverbox_ui.TEXTS['u_wire'],
                               ((('gelötet', 'noch nicht am echten Gerät getestet', 'braucht kein Kabel', 'über WLAN'),
                                 'Schritt 1'),
                                (('soldering', 'not yet tested on a real device', 'needs no cable', 'over Wi-Fi'),
                                 'Step 1'))):
            before = said.split(words[1])[0]
            for word in words[0]:
                self.assertIn(word, before)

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


class Keyboard(io.StringIO):
    """Input that is a keyboard."""

    def isatty(self):
        return True


class Secrets(unittest.TestCase):
    """What is secret is not shown while it is typed, and not put where other programs see it."""

    def ctx(self):
        log = reverbox_ui.Log()
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        d = folder.name
        return mock.Mock(args=mock.Mock(yes=False), log=log, ui=reverbox_ui.UI(log, 'de'), backups=d, starter=d, home=d)

    def test_the_wifi_and_rescue_passwords_are_typed_unseen(self):
        typed = iter([MADE_UP['password'], MADE_UP['password']])
        prompts = []

        def unseen(prompt):
            prompts.append(prompt)
            return next(typed)
        with mock.patch.object(sys, 'stdin', Keyboard('Netz\n')), mock.patch('getpass.getpass', unseen), \
                contextlib.redirect_stdout(io.StringIO()) as screen:
            ctx = self.ctx()
            self.assertEqual(rescue.ask_wifi(ctx), ('Netz', MADE_UP['password']))
            self.assertEqual(next(rescue.passwords(ctx)), MADE_UP['password'])
        self.assertEqual(len(prompts), 2, prompts)
        self.assertNotIn(MADE_UP['password'], screen.getvalue())

    def test_networkmanager_gets_a_profile_it_never_joins_by_itself_and_no_password_as_a_word(self):
        with tempfile.TemporaryDirectory() as home:
            computer = wifi.Nmcli('nmcli', home)
            calls, files = [], []

            def run(*args):
                calls.append(args)
                if 'passwd-file' in args:
                    with open(args[args.index('passwd-file') + 1]) as f:
                        files.append(f.read())
                return 0, ''
            computer.run = run
            self.assertTrue(computer.join(RESCUE_SSID, MADE_UP['password'], 'wlan0', False))
            words = [word for call in calls for word in call]
            self.assertNotIn(MADE_UP['password'], words)
            self.assertIn(('autoconnect', 'no'), list(zip(words, words[1:])))
            self.assertEqual(files, ['802-11-wireless-security.psk:%s\n' % MADE_UP['password']])
            self.assertEqual(os.listdir(home), [])  # the file with the password is gone


class CameBack(unittest.TestCase):
    """Which Echo on the network is the repaired one."""

    def look(self, found, before=(), suffix='', ip=''):
        ctx = mock.Mock()
        with mock.patch.object(net, 'browse', lambda: found), mock.patch.object(net, 'reachable', lambda *a: True), \
                mock.patch.object(rescue, 'time', Clock()), mock.patch.object(rescue, 'home_address', lambda: ''):
            return rescue.came_back(ctx, set(before), suffix, ip)

    def test_only_its_address_or_the_end_of_its_wifi_address_make_it_sure(self):
        new = net.Device('flur', 'Flur', '10.0.0.5', 6053, 'aabbccddeeff', 'radar')
        self.assertEqual(self.look([new]), (new, False))
        self.assertEqual(self.look([new], ip='10.0.0.9'), (new, False))
        self.assertEqual(self.look([new], ip='10.0.0.5'), (new, True))
        self.assertEqual(self.look([new], suffix='EEFF'), (new, True))
        self.assertEqual(self.look([new], suffix='1234'), (None, False))

    def test_the_page_tells_the_end_of_its_address(self):
        page = rescue.View('<dl><dt>Network</dt><dd>Own network<br><span class="note">%s</span></dd></dl>' % RESCUE_SSID)
        self.assertEqual(rescue.suffix_on(page), 'EEFF')


class InstallerEnds(unittest.TestCase):
    """install.py's own words for how it ended are the ones the program goes by."""

    def said(self, verdict, address=''):
        import install
        with tempfile.TemporaryDirectory() as unit:
            a = mock.Mock(for_someone_else=False, serial=SERIAL, backups=unit, release='latest', linux_61=False,
                          ssh_key=None)
            made = {'state': 'test', 'id': 'ab', 'name': 'Rescue Mode', 'password': MADE_UP['password']}
            out = io.StringIO()
            with mock.patch.object(install, 'watch_test', return_value=(verdict, address)), \
                    mock.patch.object(install, 'Console'), contextlib.redirect_stdout(out):
                install.finish_without_console(a, None, ('Echo', 'KEY'), 'key', made, unit)
            incomplete = install.incomplete(made, verdict)
        return usb.outcome(1 if incomplete else 0, out.getvalue(), False)

    def test_each_end_is_told_apart(self):
        self.assertEqual(self.said('gone'), {'gone'})
        self.assertEqual(self.said('stuck'), {'stuck'})
        self.assertEqual(self.said('unknown'), {'unseen'})
        # Answering on the network shows neither a healthy start nor a passed test.
        self.assertEqual(self.said('unknown', '10.0.0.7'), {'unchecked'})
        self.assertEqual(self.said('ready', '10.0.0.7'), set())
        self.assertEqual(self.said('failed', '10.0.0.7'), {'unfinished', 'unchecked'})

    def test_a_failed_installer_is_no_end(self):
        self.assertIsNone(usb.outcome(1, 'FAILED: reading recovery failed', False))


class Workflow(unittest.TestCase):
    def test_the_windows_starter_is_tested_where_it_runs(self):
        with open(os.path.join(REPO, '.github', 'workflows', 'check.yml'), encoding='utf-8') as f:
            text = f.read()
        job = text[text.index('windows-latest'):]
        self.assertIn('test_reverbox_programm.py CmdStarter', job)


if __name__ == '__main__':
    unittest.main()
