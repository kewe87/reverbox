#!/usr/bin/env python3
"""Tests for the Echo Show in the one program (tools/reverbox_show.py). No device and no network: adb and fastboot are
stand-ins, install-show5.py is one too, and in the last class the real one runs against the made-up unit of its own
tests (show/tools/test_install_show5.py).

    python3 tools/test_reverbox_show.py
"""
import base64
import hashlib
import contextlib
import importlib.util
import io
import json
import os
import shutil
import subprocess
import sys
import tempfile
import types
import unittest
from unittest import mock

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import test_reverbox_programm as programm  # noqa: E402  (the made-up household)
import reverbox_show as shows  # noqa: E402
import reverbox_usb as usb  # noqa: E402
import reverboxlib  # noqa: E402
import reverbox_ui  # noqa: E402

SHOW_TOOLS = os.path.join(os.path.dirname(HERE), 'show', 'tools')
SERIAL = 'G090FAKE00000001'
MAC = '02:00:00:12:34:56'
SSID = 'Testnetz Nord'
# What is typed where the Wi-Fi's is asked for; the log must not hold it. From the made-up household's file.
TYPED_WORD = programm.MADE_UP['password']

# adb and fastboot (by the file's name): what hangs on the cable is in usb.json; 'later' is there after so many looks.
FAKE_CABLE = r'''
import json, os, sys
here = os.path.dirname(os.path.abspath(__file__))
with open(os.path.join(here, 'usb.json'), encoding='utf-8') as f:
    st = json.load(f)
args = sys.argv[1:]
fastboot = os.path.basename(__file__) == 'fastboot.py'
if args == ['devices']:
    if not fastboot:
        print('List of devices attached')
    for d in st['devices']:
        if (d['state'] == 'fastboot') == fastboot:
            print(d['serial'] + '\t' + d['state'])
    if not fastboot and 'later' in st:
        st['looks'] -= 1
        if st['looks'] <= 0:
            st = {'devices': st['later']}
        with open(os.path.join(here, 'usb.json'), 'w', encoding='utf-8') as f:
            json.dump(st, f)
    sys.exit(0)
d = next(d for d in st['devices'] if d['serial'] == args[1])
if args[2:] == ['getvar', 'product']:
    sys.stderr.write('product: %s\n' % d['product'])
elif args[2:] == ['getvar', 'unlock_status']:
    sys.stderr.write('unlock_status: %s\n' % d.get('unlock', 'true'))
elif args[2] == 'shell' and args[3].startswith('getprop ro.product.device'):
    print(d['product'])
    print(d['product'])
else:
    sys.stderr.write('not in this rehearsal: %r\n' % args)
    sys.exit(1)
'''

# install-show5.py as far as the program sees it. what.json says what goes wrong; calls.log what was asked of it.
FAKE_INSTALLER = r'''
import json, os
HERE = os.path.dirname(os.path.abspath(__file__))
KEEP_POWER = ('Am Show ist noch etwas nicht fertig. Lass den Strom dran, zieh ihn nicht ab. Die Sicherung liegt in %s',
              'Something on the Show is not finished. Keep the power plugged in. The backup is in %s')


class Fail(Exception):
    pass


def what():
    with open(os.path.join(HERE, 'what.json'), encoding='utf-8') as f:
        return json.load(f)


def note(*words):
    with open(os.path.join(HERE, 'calls.log'), 'a', encoding='utf-8') as f:
        f.write(json.dumps(list(words)) + '\n')


def read(*path):
    try:
        with open(os.path.join(*path), encoding='utf-8') as f:
            return json.load(f)
    except (OSError, ValueError):
        return {}


class Show5:
    def __init__(self, ui, work=None, adb='adb', fastboot='fastboot', packages=None, serial=None):
        self.ui, self.serial = ui, serial
        self.work = work or os.path.join(os.path.expanduser('~'), 'Reverbox-Backup')
        if adb != 'adb':    # the one that is to reach the Show; the others only read this computer's disk
            note('new', work, adb, fastboot, packages, serial)

    def t(self, german, english):
        return german if self.ui.lang == 'de' else english

    def folder(self):
        return os.path.join(self.work, 'show5-20260101')

    def state(self):
        return read(self.folder(), 'state.json')

    def set_state(self, **kw):
        os.makedirs(self.folder(), exist_ok=True)
        with open(os.path.join(self.folder(), 'unit.json'), 'w', encoding='utf-8') as f:
            json.dump({'serial': self.serial}, f)
        state = dict(self.state(), stage=kw.pop('stage', 'install'), since=1, **kw)
        with open(os.path.join(self.folder(), 'state.json'), 'w', encoding='utf-8') as f:
            json.dump(state, f)

    def pending(self):
        state, unit = self.state(), read(self.folder(), 'unit.json')
        unsafe = state.get('bootloader') == 'unsafe'
        if not (unsafe or state.get('writing') and not state.get('installed')):
            return None
        if self.serial not in (None, unit.get('serial')):
            return None
        return {'stage': state['stage'], 'since': 1, 'folder': self.folder(),
                'bootloader': 'unsafe' if unsafe else 'ok'}

    def keep_power(self, run):
        return KEEP_POWER[0 if self.ui.lang == 'de' else 1] % run['folder']

    def check(self):
        note('check')
        self.ui.say(self.t('Suche den Echo Show …', 'Looking for the Echo Show …'))
        self.ui.progress(1, 2, self.t('Sichere das System (48 MB) …', 'Saving the system (48 MB) …'))
        self.ui.say('cmdline androidboot.serialno=%s wifimac=%s' % (self.serial, what().get('mac', '-')))
        missing = what().get('missing')
        return {'ok': not missing, 'missing': [missing] if missing else [], 'report': ''}

    def install(self):
        note('install')
        missing = self.check()['missing']
        if missing:
            raise Fail(self.t('Ergebnis: Nicht installierbar. Es fehlt: %s. Am Gerät wurde nichts geändert.',
                              'Result: cannot be installed. Missing: %s. Nothing was changed on the unit.')
                       % missing[0])
        if not self.ui.confirm(self.t('Jetzt installieren? Fire OS wird ersetzt, und alle Daten auf dem Show werden '
                                      'gelöscht.', 'Install now? Fire OS is replaced and all data on the Show is '
                                      'erased.')):
            raise Fail(self.t('Abgebrochen. Am Gerät wurde nichts geändert.',
                              'Cancelled. Nothing was changed on the unit.'))
        ssid = self.ui.ask(self.t('Name Ihres WLANs', 'Name of your Wi-Fi'), '')
        word = self.ui.secret(self.t('WLAN-Kennwort', 'Wi-Fi password')) if ssid else ''
        name = self.ui.ask(self.t('Name für diesen Show', 'A name for this Show'), 'Reverbox Show')
        note('answers', ssid, len(word), name)
        if (self.pending() or {}).get('bootloader') == 'unsafe':
            note('repair')
            self.set_state(bootloader='ok')
        self.set_state(writing=True, installed=False)
        self.ui.progress(1, 2, self.t('Lösche die Benutzerdaten …', 'Erasing the user data …'))
        broken = what().get('breaks')
        if broken == 'interrupt':
            raise KeyboardInterrupt
        if broken == 'logo':
            self.set_state(bootloader='unsafe')
            raise Fail('ACHTUNG: Der Bootloader des Show ließ sich nicht prüfen oder reparieren.')
        if broken == 'fail':
            raise Fail('Schritt „Kopiere Reverbox …“ ist auf dem Show fehlgeschlagen. Programm einfach erneut starten.')
        if broken == 'disk':
            raise OSError('No space left on device')
        if broken == 'bug':
            raise ValueError('a bug')
        self.ui.progress(2, 2, self.t('Schreibe den Start …', 'Writing the start-up …'))
        self.set_state(installed=True)
        self.ui.say(self.t('Fertig. Reverbox läuft.', 'Done. Reverbox is running.'))
        return {'confirmed': True}

    def restore(self):
        note('restore')
        if not self.ui.confirm(self.t('Fire OS zurückspielen?', 'Put Fire OS back?')):
            raise Fail(self.t('Abgebrochen. Am Gerät wurde nichts geändert.',
                              'Cancelled. Nothing was changed on the unit.'))
        self.set_state(writing=False, installed=False, stage='restore', bootloader='ok')
        self.ui.say(self.t('Fire OS ist wieder da. Der Show startet neu.', 'Fire OS is back. The Show is restarting.'))
'''

ANSWERS = 'j\n%s\n%s\nKüche\n' % (SSID, TYPED_WORD)


def as_a_terminal_shows(text):
    """A line written over after a carriage return shows only what was written last."""
    return '\n'.join(line.rstrip('\r').rsplit('\r', 1)[-1] for line in text.split('\n'))


def show(state='recovery', product='checkers', serial=SERIAL, **more):
    return dict(serial=serial, state=state, product=product, **more)


def sign(seed, message):
    """(public key, signature) of a throwaway ed25519 key: nothing here holds the project's."""
    def packed(point):
        x, y, z, _ = point
        inverse = pow(z, -1, reverboxlib._P)
        x, y = x * inverse % reverboxlib._P, y * inverse % reverboxlib._P
        return (y | (x & 1) << 255).to_bytes(32, 'little')
    h = hashlib.sha512(seed).digest()
    a = int.from_bytes(h[:32], 'little') & ((1 << 254) - 8) | (1 << 254)
    public = packed(reverboxlib._point_mul(a, reverboxlib._G))
    r = int.from_bytes(hashlib.sha512(h[32:] + message).digest(), 'little') % reverboxlib._L
    big_r = packed(reverboxlib._point_mul(r, reverboxlib._G))
    k = int.from_bytes(hashlib.sha512(big_r + public + message).digest(), 'little') % reverboxlib._L
    return public, big_r + ((r + k * a) % reverboxlib._L).to_bytes(32, 'little')


class Cabled(programm.Home):
    """The household of the program's tests, with stand-ins for adb, fastboot and a user folder of its own."""

    def setUp(self):
        super().setUp()
        self.responder.devices = []
        self.put('adb.py', FAKE_CABLE)
        self.put('fastboot.py', FAKE_CABLE)
        os.makedirs(self.path('user'))
        os.environ.update(REVERBOX_ADB=self.path('adb.py'), REVERBOX_FASTBOOT=self.path('fastboot.py'),
                          USERPROFILE=self.path('user'), HOME=self.path('user'))
        self.backup_home = os.path.join(self.path('user'), 'Reverbox-Backup')
        patcher = mock.patch.object(shows, 'time', programm.Clock())
        patcher.start()
        self.addCleanup(patcher.stop)
        self.cable([show()])

    def cable(self, devices, **more):
        self.put('usb.json', json.dumps(dict(devices=devices, **more)))


class WithStandIn(Cabled):
    def setUp(self):
        super().setUp()
        self.put('show5.py', FAKE_INSTALLER)
        self.goes_wrong()
        patcher = mock.patch.object(shows, 'INSTALLER', self.path('show5.py'))
        patcher.start()
        self.addCleanup(patcher.stop)

    def goes_wrong(self, **what):
        self.put('what.json', json.dumps(what))

    def calls(self, kind=None):
        calls = self.lines('calls.log')
        return [c[0] for c in calls] if kind is None else [c[1:] for c in calls if c[0] == kind]

    def unit_folder(self):
        return os.path.join(self.backup_home, 'show5-20260101')

    def state_is(self, **state):
        os.makedirs(self.unit_folder(), exist_ok=True)
        with open(os.path.join(self.unit_folder(), 'unit.json'), 'w') as f:
            json.dump({'serial': SERIAL}, f)
        with open(os.path.join(self.unit_folder(), 'state.json'), 'w') as f:
            json.dump(dict({'stage': 'install', 'since': 1}, **state), f)

    def saved_state(self):
        """What of the note about the Show the tests look at."""
        try:
            with open(os.path.join(self.unit_folder(), 'state.json')) as f:
                state = json.load(f)
        except OSError:
            return {}
        return {k: v for k, v in state.items() if k not in ('stage', 'since')}


class Installing(WithStandIn):
    def test_recognised_saved_warned_installed(self):
        self.goes_wrong(mac=MAC)
        code, text = self.run_program(typed=ANSWERS)
        self.assertEqual(code, 0, text)
        self.assertIn('Gefunden: Echo Show 5 (1. Generation) am USB-Kabel.', text)
        self.assertEqual(text.count('alle Daten auf dem Show werden gelöscht'), 1)
        self.assertLess(text.index('Sichere den Show: 1 von 2'), text.index('Jetzt installieren?'))
        self.assertIn('Gib den Ordner mit der Sicherung nicht weiter', text)
        self.assertEqual(self.calls(), ['new', 'install', 'check', 'answers'])
        # where the copies go is the installer's to say
        self.assertEqual(self.calls('new')[0], [None, self.path('adb.py'), self.path('fastboot.py'), None, SERIAL])
        self.assertEqual(self.calls('answers'), [[SSID, len(TYPED_WORD), 'Küche']])
        self.assertNotIn('Suche deinen Echo', text)
        log = self.log()
        for hidden in (SERIAL, MAC, SSID, TYPED_WORD):
            self.assertNotIn(hidden.lower(), log.lower(), hidden)
        self.assertIn('Fertig. Reverbox läuft.', log)

    def test_in_english(self):
        os.environ['REVERBOX_LANG'] = 'en'
        code, text = self.run_program(typed=ANSWERS.replace('j\n', 'y\n', 1))
        self.assertEqual(code, 0, text)
        self.assertIn('Found: Echo Show 5 (1st gen) on the USB cable.', text)
        self.assertIn('all data on the Show is erased', text)
        self.assertIn('Keep the folder with the backup to yourself', text)
        self.assertNotIn('Gefunden', text)

    def test_2_at_the_language_question_holds_for_the_whole_way(self):
        del os.environ['REVERBOX_LANG']
        with mock.patch.object(reverbox_ui, 'system_language', lambda: 'de'):
            code, text = self.run_program(typed='2\n' + ANSWERS.replace('j\n', 'y\n', 1))
        self.assertEqual(code, 0, text)
        after = text[len(programm.ASKED_ON['de']):]
        for said in ('Found: Echo Show 5 (1st gen) on the USB cable.', 'Saving the Show: 1 of 2',
                     'Install now? Fire OS is replaced', 'Done. Reverbox is running.'):
            self.assertIn(said, as_a_terminal_shows(after))
        self.assertEqual(programm.german_in(after), [])

    def test_the_warning_is_not_passed_by_enter(self):
        for typed in ('n\n', '\n', ''):
            code, text = self.run_program(typed=typed)
            self.assertEqual(code, 0, (typed, text))
            self.assertIn('Abgebrochen. Am Gerät wurde nichts geändert.', text)
            self.assertEqual(self.saved_state(), {})

    def test_something_missing_ends_with_the_installers_words(self):
        self.goes_wrong(missing='WLAN-Firmware')
        code, text = self.run_program(typed=ANSWERS)
        self.assertEqual(code, 1, text)
        self.assertIn('Es fehlt: WLAN-Firmware. Am Gerät wurde nichts geändert.', text)
        self.assertNotIn('Jetzt installieren?', text)
        self.assertIn(os.path.join(self.dir, 'home', 'logs'), text)
        self.assertEqual(self.saved_state(), {})

    def test_a_dry_run_only_checks(self):
        code, text = self.run_program('--dry-run')
        self.assertEqual(code, 0, text)
        self.assertEqual(self.calls(), ['new', 'check'])

    def test_yes_does_not_erase_anything_by_itself(self):
        code, text = self.run_program('--yes')
        self.assertEqual(code, 1, text)
        self.assertEqual(self.calls(), [])

    def test_without_the_installer_it_says_so(self):
        os.remove(self.path('show5.py'))
        code, text = self.run_program(typed=ANSWERS)
        self.assertEqual(code, 1, text)
        self.assertIn('kann den Echo Show noch nicht einrichten', text)


class NotWritten(WithStandIn):
    """What ends before the installer is even asked."""

    def nothing(self, typed=ANSWERS, code=1):
        got, text = self.run_program(typed=typed)
        self.assertEqual(got, code, text)
        self.assertEqual(self.calls(), [], text)
        self.assertEqual(self.saved_state(), {})
        return text

    def test_other_models_are_named_and_left_alone(self):
        for product, name, needle in (('cronos', 'Show 5 (2. Generation)', 'richtet ihn noch nicht ein'),
                                      ('athena', 'Show 8 (2. Generation)', 'richtet ihn noch nicht ein'),
                                      ('crown', 'Show 8 (1. Generation)', 'gibt es Reverbox noch nicht')):
            for state in ('recovery', 'device', 'fastboot'):
                self.cable([show(state, product)])
                text = self.nothing()
                self.assertIn(name, text)
                self.assertIn(needle, text)
                self.assertIn('install-show.de.md', text)

    def test_two_devices_at_once(self):
        for second in (show(serial='G090FAKE00000002'), show(product='radar_puffin', serial='G0911XY012345678'),
                       show('unauthorized', serial='PHONE0001'), show('fastboot', 'phone', serial='PHONE0002')):
            self.cable([show(), second])
            self.assertIn('mehrere Geräte', self.nothing())

    def test_no_device_looks_for_echos_as_ever(self):
        self.cable([])
        text = self.nothing(typed='0\n', code=0)
        self.assertIn('5  Echo Show am USB-Kabel einrichten', text)

    def test_no_device_at_the_show_entry_waits_and_gives_up(self):
        self.cable([])
        text = self.nothing(typed='5\n')
        self.assertIn('„Lauter“', text)
        self.assertIn('Der Show hat sich nicht gemeldet. Am Gerät wurde nichts geändert.', text)

    def test_a_locked_show(self):
        self.cable([show('fastboot', unlock='false')])
        text = self.nothing()
        self.assertIn('ist gesperrt', text)
        self.assertIn('Entsperren ist ein eigener Schritt davor', text)

    def test_from_android_and_fastboot_it_leads_into_twrp(self):
        for state, looks in (('device', 3), ('fastboot', 4)):
            self.cable([show(state)], looks=looks, later=[show()])
            code, text = self.run_program(typed=ANSWERS)
            self.assertEqual(code, 0, text)
            self.assertIn('noch nicht in TWRP', text)
            self.assertIn('Halte die Taste „Lauter“ gedrückt', text)
            self.assertIn('install', self.calls())
            os.remove(os.path.join(self.unit_folder(), 'state.json'))

    def test_a_missing_driver_is_named(self):
        with mock.patch.object(shows, 'usb_interfaces', lambda ctx: [('fastboot', False, True, '0bb4:0c01')]):
            text = self.nothing(typed='\n')
        for needle in ('Google USB Driver', 'Android Bootloader Interface', 'Geräte-Manager', shows.DRIVER_PAGE):
            self.assertIn(needle, text)

    def test_missing_rights_on_linux_are_said(self):
        with mock.patch.object(shows, 'usb_interfaces', lambda ctx: [('adb', True, False, '1949:02a1')]):
            text = self.nothing(typed='\n')
        self.assertIn('ATTR{idVendor}=="1949"', text)
        self.assertIn('/etc/udev/rules.d/51-reverbox.rules', text)


class OtherThingsOnTheCable(WithStandIn):
    """Only what goes by an Echo Show's USB ids is spoken of; anything else never holds up the search for Echos."""

    def seen(self, *interfaces):
        patcher = mock.patch.object(shows, 'usb_interfaces', lambda ctx: list(interfaces))
        patcher.start()
        self.addCleanup(patcher.stop)
        self.cable([])

    def test_a_phone_without_driver_or_access_is_passed_over(self):
        for interface in (('adb', False, True, '2717:ff48'), ('adb', True, False, '04e8:6860'),
                          ('adb', False, True, '18d1:4ee7'), ('fastboot', False, True, '18d1:d00d')):
            self.seen(interface)
            code, text = self.run_program(typed='0\n')
            self.assertEqual(code, 0, (interface, text))
            self.assertIn('5  Echo Show am USB-Kabel einrichten', text)
            for word in ('Treiber', 'udev', 'Ohne das Kabel'):
                self.assertNotIn(word, text, interface)

    def test_a_show_without_driver_is_said_and_the_cable_can_be_left(self):
        for ids in ('1949:02a1', '0e8d:201c', '18d1:d001', '0bb4:0c01'):
            self.seen(('adb', False, True, ids))
            code, text = self.run_program(typed='j\n0\n')
            self.assertEqual(code, 0, (ids, text))
            self.assertLess(text.index('Google USB Driver'), text.index('Ohne das Kabel weitermachen?'))
            self.assertIn('5  Echo Show am USB-Kabel einrichten', text)
            code, text = self.run_program(typed='\n')
            self.assertEqual(code, 1, (ids, text))
            self.assertIn('Richte den Zugriff wie oben beschrieben ein', text)
            self.assertNotIn('5  Echo Show', text)
            self.assertEqual(self.calls(), [])

    def test_at_the_show_entry_it_says_what_is_missing_and_waits_on(self):
        self.seen(('adb', False, True, '18d1:d001'))
        code, text = self.run_program(typed='j\n5\n')
        self.assertEqual(code, 1, text)
        self.assertEqual(text.count('Ohne das Kabel weitermachen?'), 1)
        self.assertEqual(text.count('Google USB Driver'), 2)  # not once more for every look
        self.assertIn('Ich warte weiter', text)
        self.assertIn('ich warte noch', text)
        self.assertNotIn('Noch kein Show zu sehen', text)  # the driver is the reason, said already

    def test_unattended_it_goes_on_without_the_cable(self):
        self.seen(('adb', False, True, '18d1:d001'))
        code, text = self.run_program('--yes')
        self.assertNotIn('Ohne das Kabel weitermachen?', text)
        self.assertNotIn('Richte den Zugriff wie oben', text)


class NothingSeen(WithStandIn):
    """A minute without a Show: the usual reasons, and it waits on."""

    def waits(self, windows):
        self.cable([])
        patcher = mock.patch.object(shows, 'IS_WINDOWS', windows)
        patcher.start()
        self.addCleanup(patcher.stop)
        code, text = self.run_program(typed='5\n')
        self.assertEqual(code, 1, text)
        self.assertEqual(text.count('Noch kein Show zu sehen'), 1)
        for needle in ('Ladekabel', 'TWRP', 'Ich warte weiter'):
            self.assertIn(needle, text[text.index('Noch kein Show'):])
        self.assertLess(text.index('Noch kein Show'), text.index('ich warte noch'))
        return text

    def test_on_windows(self):
        text = self.waits(True)
        for needle in ('Geräte-Manager', 'Windows-Taste + X', 'android_winusb.inf', shows.DRIVER_PAGE):
            self.assertIn(needle, text)
        self.assertNotIn('udev', text)

    def test_on_linux(self):
        text = self.waits(False)
        self.assertIn('ATTR{idVendor}=="1949|0e8d|18d1|0bb4"', text)
        self.assertNotIn('Geräte-Manager', text)

    def test_a_show_that_comes_later_is_taken(self):
        self.cable([], looks=40, later=[show()])  # longer than the minute
        code, text = self.run_program(typed='5\n' + ANSWERS)
        self.assertEqual(code, 0, text)
        self.assertIn('Noch kein Show zu sehen', text)
        self.assertIn('install', self.calls())


PLUG = ('Netzteil', 'Zieh den Strom', 'Zieh das', 'Unplug', 'unplug the power')


class Unchecked(WithStandIn):
    """While the bootloader is unchecked the Show keeps its power: keep_power() is said, and nothing about a plug."""

    def held(self, text):
        self.assertIn('Lass den Strom dran', text)
        self.assertIn(self.unit_folder(), text)
        for word in PLUG:
            self.assertNotIn(word, text)

    def test_a_stop_at_the_logo(self):
        self.goes_wrong(breaks='logo')
        code, text = self.run_program(typed=ANSWERS)
        self.assertEqual(code, 1, text)
        self.held(text[text.index('Lösche die Benutzerdaten'):])
        self.assertNotIn('Starte Reverbox noch einmal: Dann', text)

    def test_the_next_start_repairs_and_goes_on(self):
        self.state_is(writing=True, installed=False, bootloader='unsafe')
        code, text = self.run_program(typed='\n' + ANSWERS)
        self.assertEqual(code, 0, text)
        self.held(text[:text.index('Weitermachen')])
        self.assertIn('repair', self.calls())
        self.assertIn('Fertig. Reverbox läuft.', text)

    def test_no_show_in_sight(self):
        self.state_is(writing=True, installed=False, bootloader='unsafe')
        self.cable([])
        code, text = self.run_program(typed='\n')  # yes, go on: it waits, without end
        self.assertEqual(code, 130, text)
        self.held(text)
        self.assertNotIn('nichts geändert', text)
        self.assertNotIn('hat sich nicht gemeldet', text)

    def setUp(self):
        super().setUp()
        clock, self.looks = programm.Clock(), 0

        def sleep(seconds):  # an hour of looking, then somebody presses Ctrl+C
            self.looks += 1
            if self.looks > 1200:
                raise KeyboardInterrupt
            clock.sleep(seconds)
        patcher = mock.patch.object(shows, 'time', types.SimpleNamespace(time=clock.time, sleep=sleep))
        patcher.start()
        self.addCleanup(patcher.stop)

    def test_a_show_in_android_is_not_told_to_be_unplugged(self):
        self.state_is(writing=True, installed=False, bootloader='unsafe')
        self.cable([show('device')], looks=30, later=[show()])
        code, text = self.run_program(typed=ANSWERS.replace('j\n', '\nj\n', 1))
        self.assertEqual(code, 0, text)
        self.held(text[:text.index('Weitermachen')])

    def test_ctrl_c_while_writing(self):
        self.goes_wrong(breaks='interrupt')
        code, text = self.run_program(typed=ANSWERS)
        self.assertEqual(code, 130, text)
        after = text[text.index('Lösche die Benutzerdaten'):]
        self.assertIn('Lass den Strom dran', after)
        self.assertNotIn('nichts', after)

    def test_the_first_ctrl_c_says_it_too(self):
        said = []
        guard = shows.Guard(types.SimpleNamespace(say=said.append, put=said.append), lambda: 'keep the power')
        guard.pressed_once()
        self.assertEqual(said, ['do_not_stop', 'keep the power'])
        with self.assertRaises(KeyboardInterrupt):
            guard.pressed_once()

    def test_another_stop_does_not_say_untouched(self):
        self.state_is(writing=True, installed=False, bootloader='unsafe')
        self.cable([show(), show(serial='G090FAKE00000002')])
        code, text = self.run_program(typed='\n')
        self.assertEqual(code, 1, text)
        self.assertIn('mehrere Geräte', text)
        self.assertNotIn('nichts geändert', text)
        self.assertIn('Lass den Strom dran', text)


class Unfinished(WithStandIn):
    """A run that stopped after the first write, and the next start."""

    def stops(self, how):
        self.goes_wrong(breaks=how)
        code, text = self.run_program(typed=ANSWERS)
        self.assertEqual(code, 1, text)
        self.assertIn('Starte ihn nicht neu', text)
        self.assertIn(self.unit_folder(), text)
        self.assertIn(os.path.join(self.dir, 'home', 'logs'), text)
        after = text[text.index('Lösche die Benutzerdaten'):]
        self.assertNotIn('nichts geändert', after)
        self.assertNotIn('nichts verändert', after)
        self.assertEqual(self.saved_state(), {'writing': True, 'installed': False})
        return text

    def test_the_installers_words_are_passed_on(self):
        self.assertIn('Schritt „Kopiere Reverbox …“ ist auf dem Show fehlgeschlagen. Programm einfach erneut starten.',
                      self.stops('fail'))

    def test_a_disk_error_after_writing(self):
        self.assertIn('No space left on device', self.stops('disk'))

    def test_a_bug_after_writing(self):
        self.assertIn('Etwas ist schiefgegangen', self.stops('bug'))

    def test_the_next_start_offers_to_carry_on_first(self):
        self.state_is(writing=True, installed=False)
        code, text = self.run_program(typed='\n' + ANSWERS)
        self.assertEqual(code, 0, text)
        self.assertLess(text.index('1  Weitermachen   <- Enter'), text.index('2  Altes System (Fire OS) zurückspielen'))
        self.assertIn('install', self.calls())
        self.assertNotIn('restore', self.calls())

    def test_or_to_restore(self):
        self.state_is(writing=True, installed=False)
        code, text = self.run_program(typed='2\nj\n')
        self.assertEqual(code, 0, text)
        self.assertEqual(self.calls(), ['new', 'restore'])
        self.assertEqual(self.saved_state(), {'writing': False, 'installed': False, 'bootloader': 'ok'})

    def test_a_way_back_that_stopped_is_gone_on_with_as_one(self):
        self.state_is(writing=True, installed=False, stage='restore')
        code, text = self.run_program(typed='\nj\n')
        self.assertEqual(code, 0, text)
        self.assertEqual(self.calls(), ['new', 'restore'])

    def test_saying_no_then_does_not_claim_the_show_is_untouched(self):
        self.state_is(writing=True, installed=False)
        for typed in ('\nn\n', '2\nn\n', '\n', '\nj\n'):
            code, text = self.run_program(typed=typed)
            self.assertIn('nicht neu', text, (typed, text))
            self.assertNotIn('nichts geändert', text, typed)
            self.assertNotIn('nichts verändert', text, typed)

    def test_an_installed_show_is_not_erased_by_enter(self):
        self.state_is(writing=True, installed=True)
        code, text = self.run_program(typed='\n')
        self.assertEqual(code, 0, text)
        self.assertIn('Reverbox neu aufspielen', text)
        self.assertEqual(self.calls(), [])

    def test_with_no_show_in_sight_it_is_asked_about(self):
        self.state_is(writing=True, installed=False)
        self.cable([], looks=3, later=[show()])
        code, text = self.run_program(typed='\n\n' + ANSWERS)
        self.assertIn('angefangen und nicht beendet', text)
        self.assertLess(text.index('Zeigt der Show noch TWRP'), text.index('1. Zieh das Netzteil ab'))
        self.assertEqual(code, 0, text)
        self.assertIn('install', self.calls())

    def test_and_somebody_who_came_for_an_echo_can_say_no(self):
        self.state_is(writing=True, installed=False)
        self.cable([])
        code, text = self.run_program(typed='n\n0\n')
        self.assertEqual(code, 0, text)
        self.assertIn('Keinen Echo gefunden', text)
        self.assertEqual(self.calls(), [])


class OwnRelease(WithStandIn):
    """A folder "packages" beside the starter."""

    def release(self, key_of_the_program=True, signature=True, raw=b'{"version": "v1"}'):
        folder = os.path.join(self.dir, 'start', 'packages')
        os.makedirs(folder, exist_ok=True)
        public, signed = sign(os.urandom(32), raw)
        with open(os.path.join(folder, 'manifest.json'), 'wb') as f:
            f.write(raw)
        if signature:
            with open(os.path.join(folder, 'manifest.json.sig'), 'wb') as f:
                f.write(base64.b64encode(signed))
        if key_of_the_program:
            patcher = mock.patch.dict(reverboxlib.RELEASE_KEYS, {'kewe87/reverbox': base64.b64encode(public).decode()})
            patcher.start()
            self.addCleanup(patcher.stop)
        return folder

    def test_taken_instead_of_github_and_said(self):
        folder = self.release()
        code, text = self.run_program(typed=ANSWERS)
        self.assertEqual(code, 0, text)
        self.assertIn('Ich nehme das Release aus dem Ordner %s statt von GitHub' % folder, text)
        self.assertEqual(self.calls('new')[0][3], folder)

    def test_a_foreign_signature_stops_before_anything(self):
        self.release(key_of_the_program=False)
        code, text = self.run_program(typed=ANSWERS)
        self.assertEqual(code, 1, text)
        self.assertIn('nicht mit dem Schlüssel von Reverbox signiert', text)
        self.assertEqual(self.calls(), [])

    def test_without_its_signature(self):
        self.release(signature=False)
        code, text = self.run_program(typed=ANSWERS)
        self.assertEqual(code, 1, text)
        self.assertEqual(self.calls(), [])

    def test_a_release_for_shows_alone_goes_straight_to_the_show(self):
        self.release(raw=b'{"version": "v1", "rootfs": {"arm-checkers618": {}}}')
        with mock.patch.object(shows, 'usb_interfaces', lambda ctx: [('adb', False, True, '18d1:d001')]):
            self.cable([])
            code, text = self.run_program(typed='')
        self.assertEqual(code, 1, text)
        self.assertNotIn('deinen Echo', text)
        self.assertNotIn('Ohne das Kabel', text)
        self.assertIn('Google USB Driver', text)
        self.cable([show()])
        code, text = self.run_program(typed=ANSWERS)
        self.assertEqual(code, 0, text)
        self.assertNotIn('Verbinde den Show', text)  # it is there already

    def test_a_release_with_an_echo_in_it_looks_for_echos_as_ever(self):
        self.release(raw=b'{"version": "v1", "rootfs": {"arm-checkers618": {}, "arm-radar": {}}}')
        self.cable([])
        code, text = self.run_program(typed='0\n')
        self.assertEqual(code, 0, text)
        self.assertIn('Keinen Echo gefunden', text)


class Looking(unittest.TestCase):
    """What the computer sees on USB by itself."""

    def test_windows_says_it(self):
        out = b'usb 1 0 18D1:D001\r\nusb 3 28 0BB4:0C01\r\nsomething else\r\n'
        with mock.patch.object(shows.subprocess, 'run', lambda *a, **k: types.SimpleNamespace(stdout=out)):
            self.assertEqual(shows.windows_usb(), [('adb', True, True, '18d1:d001'),
                                                   ('fastboot', False, True, '0bb4:0c01')])

    @unittest.skipUnless(os.name == 'nt', 'Windows only')
    def test_the_question_to_windows_runs(self):
        r = subprocess.run(['powershell.exe', '-NoProfile', '-NonInteractive', '-Command',
                            "$ErrorActionPreference = 'Stop'; " + shows.WINDOWS_USB],
                           stdin=subprocess.DEVNULL, capture_output=True, timeout=120)
        self.assertEqual((r.returncode, r.stderr), (0, b''))

    @unittest.skipUnless(os.name == 'posix', 'its folders are named as on Linux')
    def test_linux_is_read_from_sysfs(self):
        with tempfile.TemporaryDirectory() as tmp:
            sysfs, devfs = os.path.join(tmp, 'sys'), os.path.join(tmp, 'dev')

            def put(path, text):
                os.makedirs(os.path.dirname(path), exist_ok=True)
                with open(path, 'w') as f:
                    f.write(text + '\n')
            for name, value in (('idVendor', '18d1'), ('idProduct', 'd001'), ('busnum', '1'), ('devnum', '7')):
                put(os.path.join(sysfs, '1-2', name), value)
            for name, value in (('bInterfaceClass', 'ff'), ('bInterfaceSubClass', '42'), ('bInterfaceProtocol', '01')):
                put(os.path.join(sysfs, '1-2:1.0', name), value)
            node = os.path.join(devfs, '001', '007')
            put(node, '')
            self.assertEqual(shows.linux_usb(sysfs, devfs), [('adb', True, True, '18d1:d001')])
            os.remove(node)
            self.assertEqual(shows.linux_usb(sysfs, devfs), [('adb', True, False, '18d1:d001')])

    def test_nothing_is_asked_in_a_rehearsal(self):
        with mock.patch.dict(os.environ, {'REVERBOX_ADB': ''}):
            self.assertEqual(shows.usb_interfaces(None), [])

    def test_fastboot_is_fetched_beside_an_adb_already_there(self):
        cable = usb.Cable.__new__(usb.Cable)
        cable.adb, cable.fastboot = 'adb', 'fastboot'
        cable.fetch(both=True)  # nothing to do: no context is needed
        cable.fastboot = None
        cable.fetch()  # the Echo's way is as it was
        with self.assertRaises(AttributeError):
            cable.fetch(both=True)


class Words(unittest.TestCase):
    """install-show5.py's partition names, said as what they are."""

    def test_partitions_by_what_they_are(self):
        for said, wanted in (
                ('Spiele system zurück: 20 von 48 MB', 'Spiele das alte System zurück: 20 von 48 MB'),
                ('Putting boot back: 4 of 4 MB', 'Putting the old start-up software back: 4 of 4 MB'),
                ('Schreibe die Startpartition …', 'Schreibe die Startsoftware …'),
                ('Writing the boot partition …', 'Writing the start-up software …'),
                ('system ließ sich nicht richtig zurückspielen.', 'Das alte System ließ sich nicht richtig '
                                                                  'zurückspielen.'),
                ('boot did not come back correctly.', 'The old system did not come back correctly.')):
            self.assertEqual(shows.plain(said), wanted)

    def test_none_of_the_installers_texts_for_the_steps_keeps_one(self):
        spec = importlib.util.spec_from_file_location('show5_words', os.path.join(SHOW_TOOLS, 'install-show5.py'))
        theirs = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(theirs)
        for key in ('erase_data', 'store', 'system', 'drivers', 'settings', 'boot', 'logo', 'restoring', 'restored',
                    'restore_failed', 'boot_restored', 'boot_broken', 'space_unit'):
            for language, text in enumerate(theirs.TEXTS[key]):
                if '%' in text:
                    text = text % {'restoring': ('boot', 1, 2), 'restore_failed': 'system'}[key]
                said = shows.plain(text)
                for word in ('partition', 'Partition', 'boot zurück', 'system zurück'):
                    self.assertNotIn(word, said, (key, language))


class Counting(unittest.TestCase):
    """The one line while the Show is saved."""

    def test_megabytes_in_the_line_that_counts(self):
        theirs = {'copy_mb': ('%d von %d MB', '%d of %d MB'), 'copy_check': ('wird geprüft', 'being checked')}
        for language, during, check, done in (
                ('de', 'Sichere den Show: 12 von 16, 340 von 2048 MB', 'Sichere den Show: 12 von 16, wird geprüft',
                 'Sichere den Show: 12 von 16'),
                ('en', 'Saving the Show: 12 of 16, 340 of 2048 MB', 'Saving the Show: 12 of 16, being checked',
                 'Saving the Show: 12 of 16')):
            screen = io.StringIO()
            with contextlib.redirect_stdout(screen):
                log = mock.Mock()
                ctx = mock.Mock(ui=reverbox_ui.UI(log, language), log=log)
                count = shows.Screen(ctx, 'install', types.SimpleNamespace(TEXTS=theirs))
                count.progress(12, 16, 'x')
                for said, wanted in ((lambda: count.copying(340, 2048), during), (count.checking, check),
                                     (lambda: count.copied('p12-system', 2048, 300), done)):
                    said()
                    self.assertEqual(as_a_terminal_shows(screen.getvalue()), '  ' + wanted)
                count.end_line()
            self.assertEqual(as_a_terminal_shows(screen.getvalue()), '  %s\n' % done)
            log.write.assert_any_call('installer: saved p12-system, 2048 MB in 300 s')


class Zip(unittest.TestCase):
    def test_holds_what_the_show_needs(self):
        spec = importlib.util.spec_from_file_location('program_zip', os.path.join(HERE, 'program-zip.py'))
        zips = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(zips)
        names = {n[len('Reverbox/'):] for n in zips.entries()}
        kernel = 'show/tools/linux/mt8163/kernel/'
        wanted = {'tools/reverbox_show.py', 'show/tools/install-show5.py', 'show/tools/install-show.py',
                  'show/tools/install-cronos618.py', 'show/tools/install-athena.py', 'show/tools/techo5lib.py',
                  'show/tools/sparrow_ext4.py', 'show/tools/cronos49-pins.txt',
                  'show/tools/boot-logo/cronos-reverbox.bin', 'show/tools/boot-logo/cronos-wordmark.bin'}
        wanted |= {kernel + n for n in ('check-boot.py', 'check-hardening.py', 'pack.py', 'extract_fpga.py',
                                        'install-fpga-fw.sh', 'hardening-baseline-checkers-llvm.json')}
        self.assertEqual(wanted - names, set())


@unittest.skipUnless(os.path.isfile(os.path.join(SHOW_TOOLS, 'test_install_show5.py')), 'no install-show5.py here')
class RealInstaller(Cabled):
    """The real install-show5.py under the program, on the made-up unit of its own tests. As in those, of what
    check-boot.py says about a made-up boot image only a missing rescue loader counts."""

    def setUp(self):
        super().setUp()
        spec = importlib.util.spec_from_file_location('show5_tests',
                                                      os.path.join(SHOW_TOOLS, 'test_install_show5.py'))
        theirs = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(theirs)
        self.theirs = theirs
        self.rig = theirs.CheckTest('test_said_no')
        self.rig.setUp()
        self.addCleanup(self.rig.doCleanups)

        def installer(ui, work=None, adb=None, fastboot=None, packages=None, serial=None):
            app = self.rig.app(ui=ui, packages=packages)
            app.work = work or self.backup_home  # its own default, in the made-up user's folder
            app.serial = serial
            return app
        # Its own words name the files of its copy ("p12-system"), which the program's words never do.
        module = types.SimpleNamespace(Show5=installer, Fail=theirs.m.Fail, TEXTS=theirs.m.TEXTS,
                                       BOARDS=theirs.m.BOARDS)
        for patcher in (mock.patch.object(shows, 'load', lambda: module),
                        mock.patch.object(programm, 'JARGON', programm.re.compile(r'\b(slot|manifest|mdns)\b'))):
            patcher.start()
            self.addCleanup(patcher.stop)

    def saved(self, name):
        found = [os.path.join(self.backup_home, folder, name) for folder in os.listdir(self.backup_home)
                 if os.path.isfile(os.path.join(self.backup_home, folder, name))]
        self.assertEqual(len(found), 1, found)
        return found[0]

    def no_partition_names(self, text):
        for word in ('partition', 'Partition', 'system zurück', 'boot zurück', 'mmcblk'):
            self.assertNotIn(word, text)

    def test_saved_warned_installed_then_restored(self):
        unit, before = self.rig.unit, dict(self.rig.unit.parts)
        code, text = self.run_program(typed=ANSWERS)
        self.assertEqual(code, 0, text)
        self.assertEqual(text.count('Lies das vor dem Installieren'), 1)
        self.assertIn('Fertig. Reverbox läuft.', text)
        self.assertIn('[6/7] Schreibe die Startsoftware', text)
        self.no_partition_names(as_a_terminal_shows(text))
        self.assertTrue(unit.booted)
        with open(self.saved('p12-system.img'), 'rb') as f:
            self.assertEqual(f.read(), before['mmcblk0p12'])
        for hidden in (SERIAL, self.theirs.MAC, SSID, TYPED_WORD):
            self.assertNotIn(hidden.lower(), self.log().lower(), hidden)
        code, text = self.run_program(typed='2\nj\n')
        self.assertEqual(code, 0, text)
        self.assertIn('[3/3] Spiele das alte System zurück: 48 von 48 MB', text)
        self.assertIn('Das alte System ist bitgleich', text)
        self.no_partition_names(text)
        self.assertEqual(unit.parts['mmcblk0p12'], before['mmcblk0p12'])
        self.assertEqual(unit.parts['mmcblk0p9'], before['mmcblk0p9'])

    def test_the_cable_out_in_the_middle_of_the_logo_and_the_next_start_repairs_first(self):
        unit, stock = self.rig.unit, self.rig.unit.parts['mmcblk0p11']
        unit.torn = 'mmcblk0p11'
        code, text = self.run_program(typed=ANSWERS)
        self.assertEqual(code, 1, text)
        self.assertNotEqual(unit.parts['mmcblk0p11'], stock)
        after = text[text.index('Setze das Startlogo'):]
        self.assertIn('Lass den Strom dran, zieh ihn nicht ab', after)
        for word in PLUG:
            self.assertNotIn(word, after)
        unit.dead = False
        code, text = self.run_program(typed='\n' + ANSWERS)
        self.assertEqual(code, 0, text)
        self.assertLess(text.index('wiederhergestellt und geprüft'), text.index('Jetzt installieren?'))
        self.assertIn('Fertig. Reverbox läuft.', text)
        self.assertTrue(unit.booted)

    def test_ctrl_c_in_the_middle_of_the_logo(self):
        self.rig.unit.interrupt_on = 'of=/dev/block/mmcblk0p11'
        code, text = self.run_program(typed=ANSWERS)
        self.assertEqual(code, 130, text)
        after = text[text.index('Setze das Startlogo'):]
        self.assertIn('Lass den Strom dran, zieh ihn nicht ab', after)
        for word in PLUG:
            self.assertNotIn(word, after)

    def test_the_cable_out_after_the_first_write_and_carrying_on(self):
        unit = self.rig.unit
        unit.dead_on = 'slot618.tar.gz'
        code, text = self.run_program(typed=ANSWERS)
        self.assertEqual(code, 1, text)
        self.assertIn('Starte ihn nicht neu', text)
        self.assertNotIn('nichts geändert', text[text.index('Lösche die Benutzerdaten'):])
        unit.dead = False
        code, text = self.run_program(typed='\n' + ANSWERS)
        self.assertEqual(code, 0, text)
        self.assertIn('Weitermachen', text)
        self.assertIn('Fertig. Reverbox läuft.', text)

    def test_the_screen_says_it_for_a_layman(self):
        code, text = self.run_program(typed=ANSWERS)
        self.assertEqual(code, 0, text)
        screen = as_a_terminal_shows(text)
        self.assertEqual(screen.count('Sichere den Show:'), 1)
        self.assertRegex(screen, r'Sichere den Show: (\d+) von \1\n')
        before_the_yes = screen.split('Lies das vor dem Installieren')[0]
        for jargon in ('p12', 'p1-', 'boot0', 'expdb', ' MB)', 'Panel:', 'Revision:', 'partition', 'FPGA', 'Ergebnis:',
                       'kaeru'):
            self.assertNotIn(jargon, before_the_yes)
        for needle in ('Echo Show 5 (1. Generation): alles Nötige gefunden.', 'Bluetooth: nicht dabei',
                       'Startlogo von Reverbox: dabei', 'Bericht: ' + self.backup_home):
            self.assertIn(needle, screen)
        self.assertNotIn('Display', screen)
        self.assertEqual(screen.count('Alle Daten auf dem Show werden gelöscht'), 1)
        self.assertIn('  Jetzt installieren? [j/N] ', screen)
        self.assertIn('Sichere p12-system (48 MB)', self.log())

    def test_yes_in_words(self):
        for language, yes, question in (('de', 'ja', 'Jetzt installieren? [j/N]'),
                                        ('en', 'yes', 'Install now? [y/N]')):
            os.environ['REVERBOX_LANG'] = language
            self.rig.unit.__init__(self.theirs.Base.originals(), self.rig.unit.fw_env)
            shutil.rmtree(self.backup_home, ignore_errors=True)
            code, text = self.run_program(typed=ANSWERS.replace('j\n', yes + '\n', 1))
            self.assertEqual(code, 0, text)
            self.assertIn(question, text)
            self.assertTrue(self.rig.unit.booted)

    def test_an_untried_screen_is_pointed_out(self):
        unit = self.rig.unit
        unit.cmdline = unit.cmdline.replace(self.theirs.PANEL, 'st7701s_wsvga_dsi_vdo_checkers_other')
        code, text = self.run_program(typed='j\nn\n')  # its screen first, then the one warning
        self.assertEqual(code, 0, text)
        self.assertIn('Das Display dieses Show ist noch nicht erprobt.', text)
        self.assertEqual(text.count('Alle Daten auf dem Show werden gelöscht'), 1)
        self.assertEqual(self.rig.unit.writes, [])

    def test_what_is_lacking_in_plain_words(self):
        self.rig.patch(self.theirs.m.extract_fpga.KNOWN, 'i2s_to_spi_4ch_v193.bin', (1, '0' * 64))
        code, text = self.run_program(typed=ANSWERS)
        self.assertEqual(code, 1, text)
        for needle in ('Echo Show 5 (1. Generation): Es fehlt etwas:', '- das Steuerprogramm der Mikrofone',
                       'Der Show lässt sich so nicht einrichten. Am Gerät wurde nichts geändert.'):
            self.assertIn(needle, text)
        for jargon in ('FPGA', 'Ergebnis:', 'alles Nötige', 'Jetzt installieren?'):
            self.assertNotIn(jargon, text)
        self.assertEqual(self.rig.unit.writes, [])

    def test_a_damaged_package_file_ends_before_any_write(self):
        with open(os.path.join(self.rig.release.folder, self.rig.release.rootfs), 'ab') as f:
            f.write(b'x')
        code, text = self.run_program(typed=ANSWERS)
        self.assertEqual(code, 1, text)
        self.assertIn('fehlt oder ist beschädigt', text)
        self.assertIn('Am Gerät wurde nichts geändert.', text)
        self.assertNotIn('Jetzt installieren?', text)
        self.assertEqual(self.rig.unit.writes, [])

    def test_saying_no_writes_nothing(self):
        before = dict(self.rig.unit.parts)
        code, text = self.run_program(typed='n\n')
        self.assertEqual(code, 0, text)
        self.assertEqual((self.rig.unit.writes, self.rig.unit.parts), ([], before))


if __name__ == '__main__':
    unittest.main()
