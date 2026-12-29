"""This computer's Wi-Fi, for the one thing the Reverbox program (tools/reverbox.py) does with it: joining the network
of an Echo in Rescue Mode for a moment and coming back. netsh on Windows, nmcli on Linux, without administrator
rights; on macOS the program says how to do it by hand. REVERBOX_NETSH or REVERBOX_NMCLI names another program in
their place (rehearsals and tests).

A network added here is one the computer never joins by itself, and it is removed again. What is under way is written
to a file first, so that a run which was closed in the middle is tidied up by the next one.
"""
import json
import locale
import os
import re
import shutil
import subprocess
import time
from xml.sax.saxutils import escape

from reverboxlib import IS_MACOS, IS_WINDOWS, tool, write_private

JOIN_WAIT = 40  # seconds until a network is joined


class Blocked(Exception):
    """The system does not let the list of networks be read."""


class Wifi:
    """One way of handling Wi-Fi. current() gives (interface, the network joined or '', what reconnects to it)."""

    def __init__(self, exe, home):
        self.exe, self.home = exe, home
        self.note = os.path.join(home, 'wifi-return.json')

    def run(self, *args):
        encoding = 'oem' if IS_WINDOWS else locale.getpreferredencoding(False)
        try:
            r = subprocess.run(tool(self.exe) + list(args), stdin=subprocess.DEVNULL, stdout=subprocess.PIPE,
                               stderr=subprocess.STDOUT, timeout=60)
        except (OSError, subprocess.TimeoutExpired) as e:
            return 1, str(e)
        return r.returncode, r.stdout.decode(encoding, 'replace')

    def joined(self, ssid, seconds=None):
        deadline = time.time() + (JOIN_WAIT if seconds is None else seconds)
        while True:
            now = self.current()
            if now and now[1] == ssid:
                return True
            if time.time() >= deadline:
                return False
            time.sleep(1)

    def visit(self, ssid, password):
        """Joins ssid (password None: an open network). True once joined. leave() goes back, whatever happened."""
        before = self.current()
        if not before:
            return False
        interface, name, previous = before
        had = self.known(ssid)
        os.makedirs(self.home, exist_ok=True)
        with open(self.note, 'w', encoding='utf-8') as f:
            json.dump({'ssid': ssid, 'added': not had, 'previous': previous, 'name': name, 'interface': interface}, f)
        if not self.join(ssid, password, interface, had):
            return False
        return self.joined(ssid)

    def leave(self):
        """Back to the network this computer was on, and the one added is removed. Returns (the name of that network,
        whether it is joined again); ('', True) when there was nothing to do."""
        try:
            with open(self.note, encoding='utf-8') as f:
                was = json.load(f)
        except (OSError, ValueError):
            return '', True
        if was.get('added'):
            self.forget(was['ssid'])
        back = True
        if was.get('previous'):
            self.reconnect(was['previous'], was.get('interface'))
            back = self.joined(was.get('name'))
        try:
            os.remove(self.note)
        except OSError:
            pass
        return was.get('name', ''), back


_PROFILE = '''<?xml version="1.0"?>
<WLANProfile xmlns="http://www.microsoft.com/networking/WLAN/profile/v1">
  <name>%(name)s</name>
  <SSIDConfig><SSID><name>%(name)s</name></SSID></SSIDConfig>
  <connectionType>ESS</connectionType>
  <connectionMode>manual</connectionMode>
  <MSM><security>
    <authEncryption><authentication>%(auth)s</authentication><encryption>%(cipher)s</encryption><useOneX>false</useOneX></authEncryption>
%(key)s  </security></MSM>
</WLANProfile>
'''


class Netsh(Wifi):
    """Windows. netsh answers in the system's language; SSID, Name and Profil(e) are what is read."""

    def current(self):
        code, text = self.run('wlan', 'show', 'interfaces')
        if code != 0:
            return None
        cards = []
        for line in text.splitlines():
            m = re.match(r'\s*(Name|SSID|Profile|Profil)\s*:\s(.*?)\s*$', line)
            if not m:
                continue
            label, value = m.group(1), m.group(2)
            if label == 'Name':
                cards.append({'Name': value})
            elif cards:
                cards[-1]['SSID' if label == 'SSID' else 'Profile'] = value
        if not cards:
            return None
        card = next((c for c in cards if c.get('SSID')), cards[0])
        return card['Name'], card.get('SSID', ''), card.get('Profile', '') if card.get('SSID') else ''

    def networks(self):
        code, text = self.run('wlan', 'show', 'networks')
        if code != 0:
            raise Blocked(text)
        found = (re.match(r'\s*SSID\s+\d+\s*:\s(.*?)\s*$', line) for line in text.splitlines())
        return [m.group(1) for m in found if m]

    def known(self, ssid):
        return self.run('wlan', 'show', 'profile', 'name=%s' % ssid)[0] == 0

    def join(self, ssid, password, interface, had):
        if not had:
            key = ''
            if password:
                key = ('    <sharedKey><keyType>passPhrase</keyType><protected>false</protected>'
                       '<keyMaterial>%s</keyMaterial></sharedKey>\n' % escape(password))
            path = os.path.join(self.home, 'wifi-profile.xml')
            with open(path, 'w', encoding='utf-8') as f:
                f.write(_PROFILE % dict(name=escape(ssid), auth='WPA2PSK' if password else 'open',
                                        cipher='AES' if password else 'none', key=key))
            try:
                if self.run('wlan', 'add', 'profile', 'filename=%s' % path, 'user=current')[0] != 0:
                    return False
            finally:
                os.remove(path)  # it holds the password
        return self.run('wlan', 'connect', 'name=%s' % ssid, 'interface=%s' % interface)[0] == 0

    def forget(self, ssid):
        self.run('wlan', 'delete', 'profile', 'name=%s' % ssid)

    def reconnect(self, previous, interface):
        args = ['wlan', 'connect', 'name=%s' % previous]
        self.run(*(args + (['interface=%s' % interface] if interface else [])))


class Nmcli(Wifi):
    """Linux with NetworkManager."""

    @staticmethod
    def fields(line):
        return [f.replace('\\:', ':').replace('\\\\', '\\') for f in re.split(r'(?<!\\):', line)]

    def current(self):
        code, text = self.run('-t', '-f', 'DEVICE,TYPE,CONNECTION', 'device', 'status')
        if code != 0:
            return None
        cards = [f for f in (self.fields(line) for line in text.splitlines()) if len(f) == 3 and f[1] == 'wifi']
        if not cards:
            return None
        device, _, connection = next((c for c in cards if c[2] not in ('', '--')), cards[0])
        if connection in ('', '--'):
            return device, '', ''
        code, text = self.run('-t', '-f', '802-11-wireless.ssid', 'connection', 'show', connection)
        ssid = self.fields(text.strip())[-1] if code == 0 and text.strip() else connection
        return device, ssid, connection

    def networks(self):
        code, text = self.run('-t', '-f', 'SSID', 'device', 'wifi', 'list', '--rescan', 'yes')
        if code != 0:
            raise Blocked(text)
        return [self.fields(line)[0] for line in text.splitlines() if line]

    def known(self, ssid):
        code, text = self.run('-t', '-f', 'NAME', 'connection', 'show')
        return code == 0 and ssid in [self.fields(line)[0] for line in text.splitlines()]

    def join(self, ssid, password, interface, had):
        if had:
            return self.run('connection', 'up', 'id', ssid)[0] == 0
        # Added by hand, not by "device wifi connect": only so it is never joined by itself, and the password is
        # read from a file instead of standing in the arguments, where every program on this computer sees them.
        add = ['connection', 'add', 'type', 'wifi', 'con-name', ssid, 'ifname', interface, 'ssid', ssid,
               'autoconnect', 'no'] + (['wifi-sec.key-mgmt', 'wpa-psk'] if password else [])
        if self.run(*add)[0] != 0:
            return False
        if not password:
            return self.run('connection', 'up', 'id', ssid)[0] == 0
        path = os.path.join(self.home, 'wifi-secret')
        write_private(path, '802-11-wireless-security.psk:%s\n' % password)
        try:
            return self.run('connection', 'up', 'id', ssid, 'passwd-file', path)[0] == 0
        finally:
            os.remove(path)

    def forget(self, ssid):
        self.run('connection', 'delete', 'id', ssid)

    def reconnect(self, previous, interface):
        self.run('connection', 'up', 'id', previous)


def backend(home):
    """This computer's Wi-Fi, or None when the program cannot handle it (no card, macOS, nothing to do it with)."""
    for setting, kind in (('REVERBOX_NETSH', Netsh), ('REVERBOX_NMCLI', Nmcli)):
        if os.environ.get(setting):
            found = kind(os.environ[setting], home)
            return found if found.current() else None
    if IS_WINDOWS:
        system = os.path.join(os.environ.get('SystemRoot', r'C:\Windows'), 'System32', 'netsh.exe')
        found = Netsh(system, home)
    elif not IS_MACOS and shutil.which('nmcli'):
        found = Nmcli(shutil.which('nmcli'), home)
    else:
        return None
    return found if found.current() else None
