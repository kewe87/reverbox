#!/usr/bin/env python3
# SPDX-License-Identifier: MIT
"""Reverbox straight onto an unlocked Echo Show 5 1st gen (checkers) sitting in TWRP, without LineageOS
and without TECHO5 on 4.9 in between.

    python tools/install-show5.py --check        back the unit up and say what it has; writes nothing to it
    python tools/install-show5.py                the same check, then the install
    python tools/install-show5.py --restore      put the saved Fire OS system and boot partition back

What the unit runs on that is not ours (Wi-Fi firmware, speaker tuning, the microphone FPGA program)
comes from the unit's own partitions, read from the backup on this computer. Nothing is written before
everything has been saved, checked and evaluated here. Only the boot, system and userdata partitions
are written, and the unlock's wordmark in expdb where its bootloader is the known one.

A program with its own window uses it as a module:

    app = module.Show5(ui, work=folder, adb=path, fastboot=path, packages=None, serial=None)
    app.check(), app.backup(), app.install(), app.restore()     each raises module.Fail with text to show,
                                                                or OSError when this computer's disk fails

ui has: lang ('de' or 'en'), say(text), progress(step, steps, text), confirm(question) -> bool,
ask(question, default='') -> str, secret(question) -> str.

Only the Python standard library.
"""
import argparse
import base64
import contextlib
import copy
import getpass
import hashlib
import importlib.util
import io
import json
import os
import re
import shutil
import struct
import subprocess
import sys
import tarfile
import tempfile
import time

HERE = os.path.dirname(os.path.abspath(__file__))
PROGRAM = os.path.dirname(HERE)
sys.path.insert(0, HERE)

import techo5lib  # noqa: E402
from techo5lib import Adb, CONSOLE_TECHO5, Console, Fail, Fastboot, ed25519_verify, hash_file  # noqa: E402


def _load(name, *path):
    """A module of this folder whose file name is not one Python can import."""
    if name in sys.modules:
        return sys.modules[name]
    spec = importlib.util.spec_from_file_location(name, os.path.join(HERE, *path))
    module = importlib.util.module_from_spec(spec)
    sys.modules[name] = module
    spec.loader.exec_module(module)
    return module


cronos = _load('t5_install_cronos618', 'install-cronos618.py')
show = _load('t5_install_show', 'install-show.py')
extract_fpga = _load('t5_extract_fpga', 'linux', 'mt8163', 'kernel', 'extract_fpga.py')

REPO = 'kewe87/reverbox'
# The public half of the key Reverbox's releases are signed with: reverboxlib.RELEASE_KEYS on the release
# branch (tools/reverboxlib.py:33). techo5lib.RELEASE_KEY is another project's and is not used here.
RELEASE_KEY = 'O+W5g4l/IhZ5hn9h2ayOLbXMpSfXsNK3YzT+MhoAVDM='
RELEASE_URL = 'https://github.com/' + REPO + '/releases/latest/download/'
MANIFEST = 'manifest.json'
# linux-firmware's Bluetooth patch for the MT7668 (linux/mt8163/kernel/bench/init, PR2H_SHA). Installed
# where the release names it; without it the Show has no Bluetooth.
PR2H = 'mt7668pr2h.bin'
PR2H_SHA = '465ed634c61b46b34bb21240736f33d3d347fefec7cbfbd1cb6e63334aec4cc9'
STORE_LABEL = 'techo5-store'
STORE = '/tmp/t5-store'
WIFI_RAM_CODE = 'WIFI_RAM_CODE_MT7668.bin'
VIDEO_LIBS = ('libmtk_drvb.so', 'libvcodec_utility.so', 'libvcodecdrv.so')
UNIT_TOOLS = ('mke2fs', 'tar', 'gzip', 'sha256sum', 'dd', 'twrp')
MIB = 1048576

# What install-cronos618.py asks of a TECHO5 root filesystem and Reverbox does not carry: Spotify,
# Tailscale and Amazon's wake word engine are not part of its firmware.
NOT_IN_REVERBOX = ('usr/local/bin/techo5-librespot', 'usr/local/bin/tailscaled',
                   'usr/local/lib/techo5/pryon_stream', 'usr/local/lib/techo5/vendorwake-exec',
                   'usr/local/lib/techo5/vendorwake.wasm.gz', 'usr/local/lib/techo5/wasm_exec.js')


def _reverbox(table):
    """A board table of install-cronos618.py, as a Reverbox root filesystem has to meet it."""
    table = copy.copy(table)
    table.parts = tuple(p for p in table.parts if p not in NOT_IN_REVERBOX)
    return table


# The boards this installs, by TWRP's codename. partitions are the ones written and the number each has
# to have, so a unit laid out otherwise is left alone.
BOARDS = {
    'checkers': dict(name='Echo Show 5 (1. Gen)', table=_reverbox(cronos.CHECKERS),
                     partitions={'boot': 9, 'system': 12, 'userdata': 16},
                     rescue='reverbox-show-rescue-checkers618'),
}
OTHER_BOARDS = {'cronos': 'Echo Show 5 (2. Gen)', 'crown': 'Echo Show 8 (1. Gen)', 'athena': 'Echo Show 8 (2. Gen)'}

# Every text a person reads, (German, English).
TEXTS = {
    'find': ('Suche den Echo Show …', 'Looking for the Echo Show …'),
    'no_unit': ('Kein Echo Show gefunden. Starten Sie den Show in TWRP (wie beim Entsperren beschrieben), '
                'verbinden Sie ihn mit einem USB-Datenkabel und starten Sie das Programm erneut.',
                'No Echo Show found. Start the Show in TWRP (as the unlock instructions say), connect it with a '
                'USB data cable and start this again.'),
    'several': ('Es sind mehrere Geräte angeschlossen. Bitte nur den Echo Show angeschlossen lassen.',
                'More than one device is connected. Leave only the Echo Show plugged in.'),
    'locked': ('Der Bootloader dieses Geräts ist gesperrt. Bitte zuerst entsperren. Am Gerät wurde nichts geändert.',
               "This unit's bootloader is locked. Unlock it first. Nothing was changed on it."),
    'in_fastboot': ('Der Show steht im Fastboot-Modus. Bitte TWRP (Wiederherstellung) starten und erneut versuchen.',
                    'The Show is in fastboot. Start TWRP (recovery) and try again.'),
    'not_twrp': ('Der Show läuft nicht in TWRP. Ohne TWRP ist er nicht entsperrt oder nicht in der Wiederherstellung.',
                 'The Show is not running TWRP. Without TWRP it is not unlocked, or not in recovery.'),
    'other_board': ('Das ist ein %s. Dieses Programm kann bisher nur den Echo Show 5 (1. Gen). Nichts wurde geändert.',
                    'This is an %s. So far this only installs the Echo Show 5 (1st gen). Nothing was changed.'),
    'unknown_board': ('Unbekanntes Gerät „%s“. Nichts wurde geändert.', 'Unknown device "%s". Nothing was changed.'),
    'layout': ('Die Aufteilung des Speichers passt nicht zu diesem Gerät (%s). Nichts wurde geändert.',
               'The storage layout does not fit this device (%s). Nothing was changed.'),
    'tools': ('In diesem TWRP fehlen Programme: %s. Nichts wurde geändert.',
              'This TWRP lacks programs: %s. Nothing was changed.'),
    'space': ('Zu wenig Platz auf diesem Computer: %d MB nötig, %d MB frei (%s).',
              'Not enough room on this computer: %d MB needed, %d MB free (%s).'),
    'space_unit': ('Die Systempartition des Show ist zu klein. Nichts wurde geändert.',
                   "The Show's system partition is too small. Nothing was changed."),
    'package': ('Das Installationspaket kann nicht verwendet werden: %s', 'The install package cannot be used: %s'),
    'package_signature': ('Die Signatur ist falsch. Das Paket wird nicht installiert.',
                          'The signature is wrong. The package is not installed.'),
    'package_file': ('Die Datei %s fehlt oder ist beschädigt.', 'The file %s is missing or damaged.'),
    'package_nothing': ('Es enthält nichts für diesen Echo Show (%s fehlt).',
                        'It holds nothing for this Echo Show (%s is missing).'),
    'reading': ('Sichere %s (%d MB) …', 'Saving %s (%d MB) …'),
    'read_bad': ('Die Sicherung von %s ist unvollständig oder fehlerhaft. Kabel prüfen und erneut starten. '
                 'Am Gerät wurde nichts geändert.',
                 'The copy of %s is incomplete or damaged. Check the cable and start again. Nothing was changed '
                 'on the unit.'),
    'backup_broken': ('Die Sicherung auf diesem Computer ist unvollständig (%s), und am Show wurde schon etwas '
                      'geändert. Es wird nichts geschrieben. Stellen Sie die Datei wieder her: %s',
                      'The backup on this computer is incomplete (%s), and the Show has already been changed. '
                      'Nothing is written. Bring the file back: %s'),
    'already': ('Auf diesem Show ist schon Reverbox, und die Sicherung des Originals liegt nicht auf diesem '
                'Computer. Bitte den Computer verwenden, mit dem zuerst installiert wurde. Nichts wurde geändert.',
                'This Show already has Reverbox, and the backup of the original is not on this computer. Use the '
                'computer the first install ran on. Nothing was changed.'),
    'comparing': ('Vergleiche %s mit der Sicherung …', 'Comparing %s with the backup …'),
    'evaluate': ('Werte die Sicherung aus …', 'Looking through the backup …'),
    'microloader': ('Dieser Show wurde mit einem alten Entsperr-Werkzeug entsperrt. Bitte zuerst auf die aktuelle '
                    'Version (amonet v2) aktualisieren.',
                    'This Show was unlocked with an old unlock tool. Update to the current one (amonet v2) first.'),
    'part_wifi': ('WLAN-Firmware', 'Wi-Fi firmware'),
    'part_audio': ('Lautsprecher-Abstimmung', 'speaker tuning'),
    'part_fpga': ('Mikrofon-Programm (FPGA)', 'microphone program (FPGA)'),
    'part_boot': ('Original-Startpartition', 'original boot partition'),
    'part_video': ('Video-Bibliotheken (ohne: Video in Software)', 'video libraries (without: video in software)'),
    'part_bluetooth': ('Bluetooth-Firmware (ohne: kein Bluetooth)', 'Bluetooth firmware (without: no Bluetooth)'),
    'part_package': ('Installationspaket', 'install package'),
    'found': ('gefunden', 'found'),
    'missing': ('fehlt', 'missing'),
    'panel_ok': ('unterstützt', 'supported'),
    'panel_untried': ('noch nie erprobt', 'never tried yet'),
    'panel_not': ('nicht unterstützt', 'not supported'),
    'kaeru_known': ('Entsperr-Werkzeug: bekannter Stand (amonet-checkers v2.0.1), das Startlogo wird gesetzt',
                    'Unlock tool: known build (amonet-checkers v2.0.1), the boot logo will be set'),
    'kaeru_unknown': ('Entsperr-Werkzeug: unbekannter Stand, das Startlogo wird ausgelassen',
                      'Unlock tool: unknown build, the boot logo will be left alone'),
    'ready': ('Ergebnis: Dieser Show kann installiert werden.', 'Result: this Show can be installed.'),
    'not_ready': ('Ergebnis: Nicht installierbar. Es fehlt: %s. Am Gerät wurde nichts geändert.',
                  'Result: cannot be installed. Missing: %s. Nothing was changed on the unit.'),
    'report': ('Bericht (ohne Seriennummer, Netzwerknamen und Kennwörter): %s',
               'Report (no serial number, network names or passwords): %s'),
    'panel_confirm': ('Das Display dieses Show wird nicht unterstützt, der Bildschirm kann dunkel bleiben. '
                      'Trotzdem installieren?',
                      "This Show's screen is not supported and may stay dark. Install anyway?"),
    'confirm': ('Jetzt installieren? Fire OS wird ersetzt, und alle Daten auf dem Show werden gelöscht.',
                'Install now? Fire OS is replaced and all data on the Show is erased.'),
    'cancelled': ('Abgebrochen. Am Gerät wurde nichts geändert.', 'Cancelled. Nothing was changed on the unit.'),
    'ask_wifi': ('Name Ihres WLANs (leer lassen, um das WLAN später am Show einzurichten)',
                 'Name of your Wi-Fi (leave empty to set Wi-Fi up on the Show later)'),
    'ask_password': ('WLAN-Kennwort', 'Wi-Fi password'),
    'wifi_bad': ('Der WLAN-Name hat höchstens 32 Zeichen, das Kennwort 8 bis 63. Bitte erneut.',
                 'A Wi-Fi name has at most 32 characters, its password 8 to 63. Again, please.'),
    'ask_name': ('Name für diesen Show (zum Beispiel Küche)', 'A name for this Show (for example Kitchen)'),
    'keep_plugged': ('Ab jetzt Strom und USB-Kabel nicht mehr abziehen.',
                     'From here on, keep the power and the USB cable plugged in.'),
    'erase_data': ('Lösche die Benutzerdaten …', 'Erasing the user data …'),
    'store': ('Richte den Speicher für Reverbox ein …', "Setting up Reverbox's storage …"),
    'system': ('Kopiere Reverbox …', 'Copying Reverbox …'),
    'drivers': ('Kopiere die Gerätetreiber …', "Copying the unit's drivers …"),
    'settings': ('Speichere die Einstellungen …', 'Saving the settings …'),
    'boot': ('Schreibe die Startpartition …', 'Writing the boot partition …'),
    'logo': ('Setze das Startlogo …', 'Setting the boot logo …'),
    'logo_done': ('Startlogo gesetzt.', 'Boot logo set.'),
    'logo_kept': ('Das Startlogo bleibt unverändert (%s).', 'The boot logo stays as it was (%s).'),
    'step_failed': ('Schritt „%s“ ist auf dem Show fehlgeschlagen. Programm einfach erneut starten, es macht '
                    'weiter. (%s)',
                    'The step "%s" failed on the Show. Just start the program again, it carries on. (%s)'),
    'boot_restored': ('Die Startpartition ließ sich nicht richtig schreiben. Die ursprüngliche wurde '
                      'zurückgespielt.',
                      'The boot partition did not write correctly. The original one was put back.'),
    'boot_broken': ('Die Startpartition ließ sich nicht schreiben und nicht zurückspielen. Den Show NICHT neu '
                    'starten, Kabel prüfen und „Zurückspielen“ ausführen.',
                    'The boot partition could not be written or put back. Do NOT restart the Show; check the '
                    'cable and run "restore".'),
    'first_boot': ('Starte den Show neu und warte auf den ersten Start (bis zu 5 Minuten) …',
                   'Restarting the Show and waiting for its first start (up to 5 minutes) …'),
    'done': ('Fertig. Reverbox läuft.', 'Done. Reverbox is running.'),
    'done_unseen': ('Installiert. Dieser Computer konnte den Start nicht bestätigen: Sehen Sie auf den Bildschirm '
                    'des Show. Bleibt er nach 10 Minuten dunkel, in TWRP starten und „Zurückspielen“ wählen.',
                    'Installed. This computer could not confirm the start: look at the Show\'s screen. If it is '
                    'still dark after 10 minutes, start TWRP and choose "restore".'),
    'no_backup': ('Keine vollständige Sicherung dieses Show auf diesem Computer (%s). Nichts wurde geändert.',
                  'No complete backup of this Show on this computer (%s). Nothing was changed.'),
    'restore_confirm': ('Fire OS zurückspielen? Alle Daten auf dem Show (auch Reverbox und seine Einstellungen) '
                        'sind danach weg.',
                        'Put Fire OS back? All data on the Show (Reverbox and its settings too) will be gone.'),
    'restoring': ('Spiele %s zurück: %d von %d MB', 'Putting %s back: %d of %d MB'),
    'restore_failed': ('%s ließ sich nicht richtig zurückspielen. Den Show nicht neu starten und erneut versuchen.',
                       '%s did not come back correctly. Do not restart the Show, and try again.'),
    'restored': ('Fire OS ist wieder da. Der Show startet neu.', 'Fire OS is back. The Show is restarting.'),
    'wait_twrp': ('TWRP ist nach dem Neustart nicht zurückgekommen. Programm erneut starten.',
                  'TWRP did not come back after the restart. Start the program again.'),
    'yes_no': ('[j/N]', '[y/N]'),
    'error': ('Fehler', 'Error'),
}


def system_language():
    """'de' on a German computer, else 'en'. REVERBOX_LANG overrides."""
    lang = os.environ.get('REVERBOX_LANG', '')
    if not lang and os.name == 'nt':
        try:
            import ctypes
            return 'de' if ctypes.windll.kernel32.GetUserDefaultUILanguage() & 0x3ff == 0x07 else 'en'
        except (OSError, AttributeError):
            pass
    lang = lang or os.environ.get('LC_ALL') or os.environ.get('LC_MESSAGES') or os.environ.get('LANG') or ''
    return 'de' if lang.lower().startswith('de') else 'en'


class ConsoleUI:
    """The interface at a terminal; a program with a window passes its own with the same methods."""

    def __init__(self, lang=None, yes=False, name=None, wifi=None):
        self.lang, self.yes, self.given = lang or system_language(), yes, {'name': name, 'wifi': wifi}

    def say(self, text):
        print(text, flush=True)

    def progress(self, step, steps, text):
        print('[%d/%d] %s' % (step, steps, text), flush=True)

    def confirm(self, question):
        if self.yes:
            return True
        if not sys.stdin.isatty():
            return False
        return input('%s %s ' % (question, TEXTS['yes_no'][self.lang != 'de'])).strip().lower() in ('j', 'ja', 'y', 'yes')

    def ask(self, question, default=''):
        if not sys.stdin.isatty():
            return default
        return input('%s: ' % question).strip() or default

    def secret(self, question):
        return getpass.getpass('%s: ' % question) if sys.stdin.isatty() else ''


# ------------------------------------------------------------------------------------- reading ext4

class Ext4:
    """The files of an ext2/3/4 image on this computer, read without mounting it: paths from the root,
    without a leading slash."""

    def __init__(self, path):
        self.path = path
        self.f = open(path, 'rb')
        try:
            sb = self._at(1024, 1024)
            if len(sb) < 1024 or sb[56:58] != b'\x53\xef':
                raise Fail('%s is not an ext4 file system' % os.path.basename(path))
            self.bs = 1024 << struct.unpack_from('<I', sb, 24)[0]
            self.first = struct.unpack_from('<I', sb, 20)[0]
            self.per_group = struct.unpack_from('<I', sb, 40)[0]
            self.inode_size = struct.unpack_from('<H', sb, 88)[0] if struct.unpack_from('<I', sb, 76)[0] else 128
            wide = struct.unpack_from('<I', sb, 96)[0] & 0x80
            self.desc = max(32, struct.unpack_from('<H', sb, 254)[0]) if wide else 32
            self.entries = {}
            self._walk()
        except (struct.error, IndexError, ZeroDivisionError, MemoryError):
            self.close()
            raise Fail('%s cannot be read as an ext4 file system' % os.path.basename(path))
        except Fail:
            self.close()
            raise

    def close(self):
        self.f.close()

    def _at(self, offset, n):
        if self.f.closed:
            self.f = open(self.path, 'rb')
        self.f.seek(offset)
        return self.f.read(n)

    def _inode(self, n):
        group, index = divmod(n - 1, self.per_group)
        desc = self._at((self.first + 1) * self.bs + group * self.desc, self.desc)
        table = struct.unpack_from('<I', desc, 8)[0]
        if self.desc >= 64:
            table |= struct.unpack_from('<I', desc, 40)[0] << 32
        return self._at(table * self.bs + index * self.inode_size, 128)

    def _extents(self, node, depth=0):
        magic, count, _, levels = struct.unpack_from('<4H', node, 0)
        if magic != 0xf30a or depth > 6:
            raise Fail('a broken extent tree in the file system')
        for i in range(count):
            at = 12 + 12 * i
            if levels:
                low, high = struct.unpack_from('<IH', node, at + 4)
                yield from self._extents(self._at((low | high << 32) * self.bs, self.bs), depth + 1)
            else:
                logical, length, high, low = struct.unpack_from('<IHHI', node, at)
                if length <= 32768:     # a longer one is allocated and never written: zeros
                    yield logical, low | high << 32, length

    def _mapped(self, inode):
        """The block map of a file without extents."""
        words = struct.unpack_from('<15I', inode, 40)
        per = self.bs // 4

        def walk(block, level):
            if level == 0:
                yield block
            elif block:
                for w in struct.unpack('<%dI' % per, self._at(block * self.bs, self.bs)):
                    yield from walk(w, level - 1)
            else:
                for _ in range(per ** level):
                    yield 0
        logical = 0
        for level, block in [(0, w) for w in words[:12]] + [(1, words[12]), (2, words[13]), (3, words[14])]:
            if level and not block:
                return
            for physical in walk(block, level):
                if physical:
                    yield logical, physical, 1
                logical += 1

    def _data(self, inode):
        mode = struct.unpack_from('<H', inode, 0)[0]
        size = struct.unpack_from('<I', inode, 4)[0] | struct.unpack_from('<I', inode, 108)[0] << 32
        flags = struct.unpack_from('<I', inode, 32)[0]
        if mode & 0xf000 == 0xa000 and size < 60 and not flags & 0x80000:
            return inode[40:40 + size]
        if flags & 0x10000000:
            if size > 60:
                raise Fail('a file kept inside its inode, which this reader does not follow')
            return inode[40:40 + size]
        if size > 512 * MIB:
            raise Fail('a file of %d bytes, too large to be a driver' % size)
        out = bytearray(size)
        runs = self._extents(inode[40:100]) if flags & 0x80000 else self._mapped(inode)
        for logical, physical, length in runs:
            start = logical * self.bs
            if start < size:
                piece = self._at(physical * self.bs, min(length * self.bs, size - start))
                out[start:start + len(piece)] = piece
        return bytes(out)

    def _walk(self):
        todo, seen = [('', 2)], {2}
        while todo:
            folder, number = todo.pop()
            data = self._data(self._inode(number))
            at = 0
            while at + 8 <= len(data):
                child, length, name_len = struct.unpack_from('<IHB', data, at)
                if length < 8:
                    break
                name = data[at + 8:at + 8 + name_len].decode('utf-8', 'surrogateescape')
                at += length
                if not child or name in ('', '.', '..') or '/' in name:
                    continue
                path = folder + name
                inode = self._inode(child)
                mode = struct.unpack_from('<H', inode, 0)[0]
                self.entries[path] = (mode, child)
                if mode & 0xf000 == 0x4000 and child not in seen:
                    seen.add(child)
                    todo.append((path + '/', child))

    def kind(self, path):
        mode = self.entries.get(path, (0, 0))[0] & 0xf000
        return {0x4000: 'dir', 0x8000: 'file', 0xa000: 'link'}.get(mode, '')

    def mode(self, path):
        return self.entries[path][0] & 0o7777

    def size(self, path):
        inode = self._inode(self.entries[path][1])
        return struct.unpack_from('<I', inode, 4)[0]

    def read(self, path):
        return self._data(self._inode(self.entries[path][1]))

    def resolve(self, path, hops=0):
        """path with every symbolic link in it followed, or None where it leads nowhere. An absolute
        link into /system is one into this file system, whose root is what Android mounts there."""
        done = ''
        names = [n for n in path.split('/') if n not in ('', '.')]
        for i, name in enumerate(names):
            if name == '..':
                done = done.rpartition('/')[0]
                continue
            here = done + '/' + name if done else name
            if self.kind(here) == 'link':
                if hops > 16:
                    return None
                target = self.read(here).decode('utf-8', 'surrogateescape')
                rest = '/'.join(names[i + 1:])
                if not target.startswith('/'):
                    return self.resolve('/'.join(x for x in (done, target, rest) if x), hops + 1)
                for t in (target[1:], target[8:] if target.startswith('/system/') else None):
                    found = self.resolve('/'.join(x for x in (t, rest) if x), hops + 1) if t else None
                    if found is not None:
                        return found
                return None
            if here not in self.entries:
                return None
            done = here
        return done


class Vendor:
    """What a unit's system partition holds of the files the Show needs and nobody may hand out."""

    def __init__(self, image):
        self.fs = fs = Ext4(image)
        wifi = self._best([p for p in fs.entries if p.rpartition('/')[2] == WIFI_RAM_CODE and self._file(p)],
                          'vendor/firmware')
        self.firmware = wifi.rpartition('/')[0] if wifi else None
        audio = []
        for p in fs.entries:
            folder, _, name = p.rpartition('/')
            if folder.rpartition('/')[2] == 'audio-algorithms' and self._file(p):
                audio.append(folder)
        self.audio = self._best(sorted(set(audio)), 'vendor/etc')
        self.libs = {}
        for lib in VIDEO_LIBS:
            found = self._best([p for p in fs.entries if p.rpartition('/')[2] == lib and self._file(p)
                                and '/lib64/' not in '/' + p], 'vendor/lib')
            if found:
                self.libs[lib] = found
        # The tree TECHO5 on 4.9 keeps whole in the store: the vendor folder the firmware sits in.
        self.root = self.firmware[:-len('/firmware')] if self.firmware and self.firmware.endswith('vendor/firmware') \
            else None

    def _file(self, path):
        real = self.fs.resolve(path)
        return real is not None and self.fs.kind(real) == 'file' and self.fs.size(real) > 0

    @staticmethod
    def _best(paths, preferred):
        return min(paths, key=lambda p: (preferred not in p, len(p), p)) if paths else None

    def files_under(self, folder):
        return sorted(p for p in self.fs.entries if p.startswith(folder + '/') and self._file(p))

    def write_tar(self, out, extra=()):
        """The store's vendor folder as a tar. extra: (path in it, bytes)."""
        fs, members = self.fs, {}
        if self.root:
            for p in sorted(fs.entries):
                if p.startswith(self.root + '/'):
                    name = p[len(self.root) + 1:]
                    kind = fs.kind(p)
                    if kind == 'dir':
                        members[name] = ('dir', b'', 0o755)
                    elif kind == 'file':
                        members[name] = ('file', p, fs.mode(p) or 0o644)
                    elif kind == 'link':
                        members[name] = ('link', fs.read(p).decode('utf-8', 'surrogateescape'), 0o777)
        # What the Show cannot do without goes in as files, at the places it is looked for, whatever
        # links or other folders the system partition had it in.
        needed = [('firmware/' + p[len(self.firmware) + 1:], p) for p in self.files_under(self.firmware)]
        needed += [('etc/audio-algorithms/' + p[len(self.audio) + 1:], p) for p in self.files_under(self.audio)]
        needed += [('lib/' + lib, p) for lib, p in self.libs.items()]
        for name, path in needed:
            members[name] = ('file', fs.resolve(path), 0o644)
        for name, data in extra:
            members[name] = ('data', data, 0o644)
        for name in list(members):
            parts = name.split('/')
            for i in range(1, len(parts)):
                folder = '/'.join(parts[:i])
                if members.get(folder, ('',))[0] != 'dir':
                    members[folder] = ('dir', b'', 0o755)
        total = 0
        with tarfile.open(out, 'w') as tar:
            for name in sorted(members):
                kind, value, mode = members[name]
                info = tarfile.TarInfo(name)
                info.mode = mode
                if kind == 'dir':
                    info.type = tarfile.DIRTYPE
                    tar.addfile(info)
                elif kind == 'link':
                    info.type, info.linkname = tarfile.SYMTYPE, value
                    tar.addfile(info)
                else:
                    data = value if kind == 'data' else fs.read(value)
                    info.size = len(data)
                    total += len(data)
                    tar.addfile(info, io.BytesIO(data))
        return total


# ------------------------------------------------------------------------------------- the packages

class Packages:
    """A release's signed manifest and the files it names, from a folder on this computer or from the
    release on GitHub. Nothing is handed out that the manifest's signature does not cover."""

    def __init__(self, t, key, folder, cache):
        self.t, self.key, self.folder, self.cache = t, base64.b64decode(key), folder, cache
        if folder:
            raw, sig = self._local(MANIFEST), self._local(MANIFEST + '.sig')
        else:
            raw, sig = techo5lib.fetch(RELEASE_URL + MANIFEST), techo5lib.fetch(RELEASE_URL + MANIFEST + '.sig')
        if not self.signed(raw, sig):
            raise Fail(t('package_signature'))
        self.manifest = json.loads(raw.decode('utf-8'))
        self.version = str(self.manifest.get('version', ''))

    def signed(self, raw, sig):
        try:
            sig = base64.b64decode(sig.strip(), validate=True)
        except ValueError:
            return False
        return ed25519_verify(self.key, raw, sig)

    def _local(self, name):
        try:
            with open(os.path.join(self.folder, name), 'rb') as f:
                return f.read()
        except OSError:
            raise Fail(self.t('package_file') % name)

    def get(self, group, name, needed=True):
        """The path of the file the manifest names under group ('rootfs' or 'assets'), checked."""
        entry = (self.manifest.get(group) or {}).get(name)
        if not entry:
            if needed:
                raise Fail(self.t('package_nothing') % name)
            return None
        url, sha = str(entry.get('url', '')), str(entry.get('sha256', ''))
        base = url.rsplit('/', 1)[-1]
        if not re.fullmatch(r'[A-Za-z0-9._+-]+', base) or base.startswith('.') or not re.fullmatch(r'[0-9a-f]{64}', sha):
            raise Fail(self.t('package_file') % name)
        if self.folder:
            path = os.path.join(self.folder, base)
            if not os.path.isfile(path) or hash_file(path) != sha:
                raise Fail(self.t('package_file') % base)
            return path
        if not url.startswith('https://'):
            raise Fail(self.t('package_file') % base)
        path = os.path.join(self.cache, base)
        techo5lib.download_checked(url, path, sha)
        return path


class _ImageCheck(cronos.Install):
    """install-cronos618.py's checks of a boot image and a root filesystem, with the rescue loader
    required in the boot image."""

    def __init__(self, owner, board, boot):
        super().__init__(argparse.Namespace(boot_image=boot, rootfs=None), None, board=board)
        self.owner = owner

    def check_boot(self, path):
        return self.owner.boot_check(path, self.board)


# ------------------------------------------------------------------------------------- the install

class Show5:
    CHUNK_MB = 32           # a restore goes through TWRP's RAM disk in pieces of this size
    STORE_SPARE = 64 * MIB  # left free in the system partition beside what goes into it
    BOOT_SECONDS = 300
    BOOT_EVERY = 5
    TWRP_SECONDS = 240
    TWRP_EVERY = 3
    key = RELEASE_KEY

    def __init__(self, ui, work=None, adb='adb', fastboot='fastboot', packages=None, serial=None):
        self.ui = ui
        self.work = os.path.abspath(work or os.path.join(PROGRAM, 'reverbox-show5'))
        self.adb_exe, self.fastboot_exe = adb, fastboot
        beside = os.path.join(PROGRAM, 'packages')
        if packages is None and os.path.isfile(os.path.join(beside, MANIFEST)):
            packages = beside
        self.packages_folder = packages
        self.serial = serial
        self.adb = None
        self.board = None       # BOARDS' entry, once the unit has named itself
        self.parts = {}         # partition name -> number
        self.sizes = {}         # device name ('mmcblk0p9') -> bytes

    def t(self, key):
        return TEXTS[key][0 if self.ui.lang == 'de' else 1]

    def boot_check(self, path, table):
        """check-boot.py on a boot image, the rescue loader required: (status, output)."""
        p = subprocess.run([sys.executable, '-B', cronos.CHECK_BOOT, '--board', table.key, '--system', '--rescue',
                            '--baseline', os.path.join(cronos.KERNEL_DIR, table.baseline), path],
                           stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
        return p.returncode, p.stdout.decode('utf-8', 'replace')

    def free_bytes(self, path):
        return shutil.disk_usage(path).free

    # ------------------------------------------------------------------ the unit

    def sh(self, command):
        return self.adb.sh(command)

    def do(self, command, step):
        """A command that has to succeed."""
        out = self.sh(command + ' && echo T5-OK')
        if not out.split('\n')[-1].strip() == 'T5-OK':
            raise Fail(self.t('step_failed') % (step, (out.strip().split('\n') or [''])[-1][:200]))
        return out

    def dev(self, name):
        return '/dev/block/mmcblk0p%d' % self.parts[name]

    def unit_sha(self, path):
        return (self.sh('sha256sum %s' % path).split() or [''])[0]

    def push(self, local, remote, step):
        self.adb.push(local, remote)
        if self.unit_sha(remote) != hash_file(local):
            raise Fail(self.t('step_failed') % (step, remote))

    def mounts(self):
        return [line.split() for line in self.sh('cat /proc/mounts').split('\n') if len(line.split()) > 1]

    def _fastboot_serials(self):
        try:
            r = subprocess.run(techo5lib.tool(self.fastboot_exe) + ['devices'], stdout=subprocess.PIPE,
                               stderr=subprocess.DEVNULL, timeout=30)
        except (OSError, subprocess.TimeoutExpired):
            return []
        return [f[0] for f in (line.split() for line in r.stdout.decode('utf-8', 'replace').split('\n'))
                if len(f) > 1 and f[1] == 'fastboot']

    def connect(self):
        """Finds the one unit in TWRP and makes sure it is a board this installs. Only reads."""
        self.ui.say(self.t('find'))
        techo5lib.need(self.adb_exe, 'adb')
        units = techo5lib.adb_devices(self.adb_exe)
        if self.serial:
            units = [u for u in units if u[0] == self.serial]
        recovery = [u for u in units if u[1] == 'recovery']
        if len(recovery) > 1:
            raise Fail(self.t('several'))
        if not recovery:
            waiting = [s for s in self._fastboot_serials() if not self.serial or s == self.serial]
            if waiting:
                status = show.fastboot_getvar(Fastboot(waiting[0], self.fastboot_exe), 'unlock_status')
                raise Fail(self.t('locked' if status.lower() in ('false', 'no', 'locked') else 'in_fastboot'))
            raise Fail(self.t('not_twrp' if units else 'no_unit'))
        self.serial = recovery[0][0]
        self.adb = Adb(self.serial, self.adb_exe)
        if not self.sh('getprop ro.twrp.version'):
            raise Fail(self.t('not_twrp'))
        product = self.sh('getprop ro.product.device').strip().lower()
        if product in OTHER_BOARDS:
            raise Fail(self.t('other_board') % OTHER_BOARDS[product])
        if product not in BOARDS:
            raise Fail(self.t('unknown_board') % re.sub(r'[^a-z0-9_-]', '?', product)[:30])
        self.board = BOARDS[product]
        cmdline = self.sh('cat /proc/cmdline')
        lcm = re.search(r'(?:^|\s)lcm=(?:\d+-)?([A-Za-z0-9_]+)', cmdline)
        self.panel = lcm.group(1) if lcm else ''
        if self.panel and not self.board['table'].panel_ok(self.panel):
            raise Fail(self.t('unknown_board') % self.panel[:60])
        self.revision = self.sh('cat /proc/device-tree/version 2>/dev/null').replace('\0', '').strip()
        self._partitions()

    def _partitions(self):
        names, self.sizes = {}, {}
        for line in self.sh('grep -H . /sys/class/block/mmcblk0p*/uevent').split('\n'):
            m = re.match(r'.*/mmcblk0p(\d+)/uevent:PARTNAME=(.+)$', line.strip())
            if m:
                names[int(m.group(1))] = m.group(2)
        for line in self.sh('grep -H . /sys/class/block/mmcblk0*/size').split('\n'):
            m = re.match(r'.*/(mmcblk0[a-z0-9]*)/size:(\d+)$', line.strip())
            if m:
                self.sizes[m.group(1)] = int(m.group(2)) * 512
        self.numbers = names
        self.parts = {}
        for name, number in self.board['partitions'].items():
            found = [n for n, v in names.items() if v == name]
            if found != [number]:
                raise Fail(self.t('layout') % ('%s: %s' % (name, found)))
            self.parts[name] = number
        expdb = [n for n, v in names.items() if v == 'expdb']
        if len(expdb) != 1:
            raise Fail(self.t('layout') % ('expdb: %s' % expdb))
        self.parts['expdb'] = expdb[0]
        for need in ['mmcblk0p%d' % n for n in names] + ['mmcblk0boot0', 'mmcblk0boot1']:
            if not self.sizes.get(need):
                raise Fail(self.t('layout') % need)

    # ------------------------------------------------------------------ the backup

    def folder(self):
        return os.path.join(self.work, 'backups', re.sub(r'[^A-Za-z0-9_-]', '_', self.serial))

    def _wanted(self):
        """(file, device, bytes) of everything saved: every partition but cache and userdata, and the
        eMMC's two boot areas."""
        out = []
        for n, name in sorted(self.numbers.items()):
            if name not in ('cache', 'userdata'):
                out.append(('p%d-%s.img' % (n, re.sub(r'[^A-Za-z0-9_.-]', '_', name)),
                            '/dev/block/mmcblk0p%d' % n, self.sizes['mmcblk0p%d' % n]))
        return out + [('boot%d.img' % i, '/dev/block/mmcblk0boot%d' % i, self.sizes['mmcblk0boot%d' % i])
                      for i in (0, 1)]

    def part_file(self, name):
        return os.path.join(self.folder(), 'p%d-%s.img' % (self.parts[name], name))

    def state(self):
        try:
            with open(os.path.join(self.folder(), 'state.json'), encoding='utf-8') as f:
                return json.load(f)
        except (OSError, ValueError):
            return {}

    def set_state(self, **kw):
        state = dict(self.state(), **kw)
        path = os.path.join(self.folder(), 'state.json')
        with open(path + '.part', 'w', encoding='utf-8') as f:
            json.dump(state, f)
        os.replace(path + '.part', path)

    def _sums(self):
        out = {}
        try:
            with open(os.path.join(self.folder(), 'SHA256SUMS'), encoding='utf-8') as f:
                for line in f:
                    sha, _, name = line.rstrip('\n').partition('  ')
                    out[name] = sha
        except OSError:
            pass
        return out

    def _write_sums(self, sums):
        path = os.path.join(self.folder(), 'SHA256SUMS')
        with open(path + '.part', 'w', encoding='utf-8', newline='\n') as f:
            f.write(''.join('%s  %s\n' % (sums[n], n) for n in sorted(sums)))
        os.replace(path + '.part', path)

    def _saved(self, name, size, sums):
        path = os.path.join(self.folder(), name)
        return os.path.isfile(path) and os.path.getsize(path) == size and sums.get(name) == hash_file(path)

    def _is_store(self, data):
        """Whether the first 2 KB of a partition are a Reverbox store's."""
        return len(data) >= 2048 and data[1080:1082] == b'\x53\xef' and data[1144:1160].rstrip(b'\0') == \
            STORE_LABEL.encode()

    def _unit_is_store(self):
        os.makedirs(self.work, exist_ok=True)
        fd, path = tempfile.mkstemp(dir=self.work)
        os.close(fd)
        try:
            self.adb.exec_out_to_file('dd if=%s bs=1024 count=2 2>/dev/null' % self.dev('system'), path)
            with open(path, 'rb') as f:
                return self._is_store(f.read())
        finally:
            os.remove(path)

    def _file_is_store(self, path):
        try:
            with open(path, 'rb') as f:
                return self._is_store(f.read(2048))
        except OSError:
            return False

    def _save(self):
        """Every partition of _wanted() on this computer, checked against the unit. Once the unit has
        been written, what is saved is only checked here and never read again: the unit no longer holds
        the original."""
        wanted, sums, written = self._wanted(), self._sums(), self.state().get('writing', False)
        system = self.part_file('system')
        if written:
            for name, _, size in wanted:
                if not self._saved(name, size, sums):
                    raise Fail(self.t('backup_broken') % (name, self.folder()))
        if self._unit_is_store() and not (os.path.isfile(system) and not self._file_is_store(system)):
            raise Fail(self.t('already'))
        if written:
            return
        need = sum(size for name, _, size in wanted if not self._saved(name, size, sums)) + 1024 * MIB
        os.makedirs(self.folder(), exist_ok=True)
        free = self.free_bytes(self.folder())
        if free < need:
            raise Fail(self.t('space') % (need // MIB, free // MIB, self.folder()))
        for i, (name, device, size) in enumerate(wanted):
            path = os.path.join(self.folder(), name)
            if self._saved(name, size, sums):
                self.ui.progress(i + 1, len(wanted), self.t('comparing') % name[:-4])
                if self.unit_sha(device) == sums[name]:
                    continue
            self.ui.progress(i + 1, len(wanted), self.t('reading') % (name[:-4], size // MIB))
            for attempt in (1, 2):
                self.adb.exec_out_to_file('dd if=%s bs=1048576 2>/dev/null' % device, path + '.partial')
                got = hash_file(path + '.partial')
                if os.path.getsize(path + '.partial') == size and got == self.unit_sha(device):
                    break
                if attempt == 2:
                    os.remove(path + '.partial')
                    raise Fail(self.t('read_bad') % name[:-4])
            # An earlier copy of what a restore writes, and of the bootloader's partition, is kept beside
            # the new one: after a restore expdb still holds our logo.
            if os.path.isfile(path) and sums.get(name) != got and name in [
                    os.path.basename(self.part_file(n)) for n in ('system', 'boot', 'expdb')]:
                os.replace(path, '%s.old-%s' % (path, time.strftime('%Y%m%d-%H%M%S')))
            os.replace(path + '.partial', path)
            sums[name] = got
            self._write_sums(sums)

    def backup(self):
        """Saves the unit and returns the folder. Writes nothing to the unit."""
        self.connect()
        self._save()
        return self.folder()

    # ------------------------------------------------------------------ the check

    def _package(self):
        """What the install needs of the release, all of it checked."""
        os.makedirs(os.path.join(self.work, 'download'), exist_ok=True)
        cache = os.path.join(self.work, 'download')
        table = self.board['table']
        rel = Packages(self.t, self.key, self.packages_folder, cache)
        out = {'version': rel.version, 'rootfs': rel.get('rootfs', table.rootfs_key)}
        base = self.board['rescue']
        rescue = [rel.get('assets', base + end) for end in ('.tar.gz', '.manifest.json', '.manifest.json.sig')]
        with open(rescue[1], 'rb') as f:
            raw = f.read()
        with open(rescue[2], 'rb') as f:
            sig = f.read()
        if not rel.signed(raw, sig):
            raise Fail(self.t('package_signature'))
        said = json.loads(raw.decode('utf-8'))
        if (said.get('kind') != 'reverbox-rescue' or table.key not in said.get('boards', [])
                or said.get('sha256') != hash_file(rescue[0]) or said.get('size') != os.path.getsize(rescue[0])):
            raise Fail(self.t('package_file') % (base + '.manifest.json'))
        out['rescue'] = rescue
        pr2h = rel.get('assets', PR2H, needed=False)
        if pr2h and hash_file(pr2h) != PR2H_SHA:
            raise Fail(self.t('package_file') % PR2H)
        out['pr2h'] = pr2h
        boot = os.path.join(cache, table.boot_name)
        try:
            with tarfile.open(out['rootfs'], 'r:gz') as tar:
                members = {m.name[2:] if m.name.startswith('./') else m.name: m for m in tar.getmembers()}
                member = members.get(table.slot_boot)
                if member is None or not member.isfile() or member.size > cronos.PART_BYTES:
                    raise Fail(self.t('package_nothing') % table.slot_boot)
                with open(boot, 'wb') as f:
                    f.write(tar.extractfile(member).read())
        except (tarfile.TarError, EOFError) as e:
            raise Fail(self.t('package_file') % os.path.basename(out['rootfs'])) from e
        out['boot'], out['boot_sha'] = boot, hash_file(boot)
        check = _ImageCheck(self, table, boot)
        check.boot, check.rootfs = boot, out['rootfs']
        with contextlib.redirect_stdout(io.StringIO()):
            check.check_boot_image(out['boot_sha'])
            check.check_rootfs('')
        out['unpacked'] = check.rootfs_unpacked
        return out

    def _fpga(self):
        """(bytes, partition it came from) of the unit's own microphone program, or (None, '')."""
        want = self.board['table'].fpga_name
        for name in ('boot', 'recovery'):
            found = [n for n, v in self.numbers.items() if v == name]
            if not found:
                continue
            path = os.path.join(self.folder(), 'p%d-%s.img' % (found[0], name))
            with open(path, 'rb') as f:
                image = f.read()
            try:
                return extract_fpga.extract(image, want)[1], name
            except extract_fpga.Refused:
                pass
            try:
                athena = _load('t5_install_athena', 'install-athena.py')
                kernel = athena.kernel_image(cronos.parse_image(image)['kernel'])
                return extract_fpga.find_program(kernel, want)[1], name
            except (Fail, extract_fpga.Refused):
                pass
        return None, ''

    def _survey(self):
        """connect, the package, the backup and what the backup holds. Writes nothing to the unit."""
        self.connect()
        missing_tools = self.sh('for t in %s; do command -v $t >/dev/null || echo $t; done' % ' '.join(UNIT_TOOLS))
        if missing_tools:
            raise Fail(self.t('tools') % ', '.join(missing_tools.split()))
        s = {'package': None, 'package_error': None}
        try:
            s['package'] = self._package()
        except (Fail, OSError, ValueError, KeyError) as e:
            s['package_error'] = str(e)
        self._save()
        self.ui.say(self.t('evaluate'))
        with open(self.part_file('boot'), 'rb') as f:
            boot = f.read()
        s['microloader'] = cronos.behind_microloader(boot)
        try:
            cronos.parse_image(boot[0x400:] if s['microloader'] else boot)
            boot_ok = not s['microloader']
        except Fail:
            boot_ok = False
        try:
            s['vendor'] = Vendor(self.part_file('system'))
        except Fail:
            s['vendor'] = None
        v = s['vendor']
        s['fpga'], s['fpga_from'] = self._fpga()
        with open(self.part_file('expdb'), 'rb') as f:
            expdb = f.read()
        entries = show.kaeru_entries(self.board['table'].key)
        s['kaeru_known'] = any(show.known_kaeru(e, expdb[:e['length']]) for e in entries)
        used = expdb.rstrip(b'\0')
        s['kaeru'] = ['sha256(%d)=%s' % (e['length'], hashlib.sha256(expdb[:e['length']]).hexdigest())
                      for e in entries] + ['sha256(%d)=%s' % (len(used), hashlib.sha256(used).hexdigest())]
        # (name, found, required, what of it)
        s['parts'] = [
            ('part_boot', boot_ok, True, ''),
            ('part_wifi', bool(v and v.firmware), True,
             '%s, %d' % (v.firmware, len(v.files_under(v.firmware))) if v and v.firmware else ''),
            ('part_audio', bool(v and v.audio), True,
             '%s, %d' % (v.audio, len(v.files_under(v.audio))) if v and v.audio else ''),
            ('part_fpga', s['fpga'] is not None, True, s['fpga_from']),
            ('part_video', bool(v and len(v.libs) == len(VIDEO_LIBS)), False, ''),
            ('part_bluetooth', bool(s['package'] and s['package']['pr2h']), False, ''),
            ('part_package', s['package'] is not None, True, s['package']['version'] if s['package'] else ''),
        ]
        s['missing'] = [self.t(k) for k, found, required, _ in s['parts'] if required and not found]
        s['report'] = self._report(s)
        if v:
            v.fs.close()        # opened again when its files are wanted
        return s

    def _panel_result(self):
        table = self.board['table']
        panel, revision = table.hardware[0], table.hardware[1]
        value, result = panel.judge({'lcm': self.panel or None})
        rvalue, rresult = revision.judge({'revision': self.revision or None})
        words = {cronos.TESTED: 'panel_ok', cronos.BUILT: 'panel_untried'}
        return (value, words.get(result, 'panel_not'), rvalue, words.get(rresult, 'panel_not'),
                bool(self.panel) and result not in words)

    def _report(self, s):
        panel, pword, revision, rword, _ = self._panel_result()
        lines = ['%s  %s' % (self.board['name'], time.strftime('%Y-%m-%d %H:%M')),
                 'Panel: %s (%s)' % (panel, self.t(pword)),
                 'Revision: %s (%s)' % (revision, self.t(rword)),
                 self.t('kaeru_known' if s['kaeru_known'] else 'kaeru_unknown')]
        lines += ['  kaeru ' + k for k in s['kaeru']]
        for key, found, required, what in s['parts']:
            lines.append('%s: %s%s' % (self.t(key), self.t('found' if found else 'missing'),
                                       ' (%s)' % what if what else ''))
        verdict = self.t('not_ready') % ', '.join(s['missing']) if s['missing'] else self.t('ready')
        for line in lines + [verdict]:
            if not line.startswith('  '):
                self.ui.say(line)
        for n, name in sorted(self.numbers.items()):
            lines.append('p%d %s %d' % (n, re.sub(r'[^A-Za-z0-9_.-]', '_', name), self.sizes['mmcblk0p%d' % n]))
        lines.append(verdict)
        folder = os.path.join(self.work, 'reports')
        os.makedirs(folder, exist_ok=True)
        path = os.path.join(folder, 'show5-%s.txt' % time.strftime('%Y%m%d-%H%M%S'))
        with open(path, 'w', encoding='utf-8') as f:
            f.write('\n'.join(lines) + '\n')
        self.ui.say(self.t('report') % path)
        return path

    def check(self):
        """Saves the unit, says part by part what it has, writes the report. Nothing is written to the
        unit. Returns {'ok', 'missing', 'report'}."""
        s = self._survey()
        if s['package_error']:
            self.ui.say(self.t('package') % s['package_error'])
        return {'ok': not s['missing'], 'missing': s['missing'], 'report': s['report']}

    # ------------------------------------------------------------------ the install

    def _answers(self):
        """(name, Wi-Fi keys): asked before anything is written."""
        for _ in range(3):
            ssid = self.ui.ask(self.t('ask_wifi'), getattr(self.ui, 'given', {}).get('wifi') or '')
            if not ssid:
                return None, None
            try:
                wifi = show.wifi_keys(techo5lib.wifi_conf(ssid, self.ui.secret(self.t('ask_password'))))
                break
            except Fail:
                self.ui.say(self.t('wifi_bad'))
        else:
            raise Fail(self.t('cancelled'))
        given = getattr(self.ui, 'given', {}).get('name')
        name = given or self.ui.ask(self.t('ask_name'), 'Reverbox Show')
        return ''.join(c for c in name if c.isprintable()).strip()[:40] or 'Reverbox Show', wifi

    def install(self):
        s = self._survey()
        if s['package_error']:
            raise Fail(self.t('package') % s['package_error'])
        if s['microloader']:
            raise Fail(self.t('microloader'))
        if s['missing']:
            raise Fail(self.t('not_ready') % ', '.join(s['missing']))
        package, vendor, table = s['package'], s['vendor'], self.board['table']
        with tempfile.TemporaryDirectory(dir=self.work) as tmp:
            vendor_tar = os.path.join(tmp, 'vendor.tar')
            extra = []
            if package['pr2h']:
                with open(package['pr2h'], 'rb') as f:
                    extra.append(('firmware/mediatek/' + PR2H, f.read()))
            vendor_bytes = vendor.write_tar(vendor_tar, extra)
            vendor.fs.close()
            need = 2 * package['unpacked'] + 2 * vendor_bytes + sum(os.path.getsize(p) for p in package['rescue'])
            if need + self.STORE_SPARE > self.sizes['mmcblk0p%d' % self.parts['system']]:
                raise Fail(self.t('space_unit'))
            if self._panel_result()[4] and not self.ui.confirm(self.t('panel_confirm')):
                raise Fail(self.t('cancelled'))
            if not self.ui.confirm(self.t('confirm')):
                raise Fail(self.t('cancelled'))
            name, wifi = self._answers()
            self.ui.say(self.t('keep_plugged'))
            self.set_state(writing=True, installed=False)
            steps = 7
            self.ui.progress(1, steps, self.t('erase_data'))
            self._erase_data()
            self._store(package, vendor_tar, steps)
            self._fpga_install(s['fpga'], tmp)
            self.ui.progress(5, steps, self.t('settings'))
            self._provision(name, wifi, tmp)
            self.ui.progress(6, steps, self.t('boot'))
            self._write_boot(package['boot'])
        self.ui.progress(7, steps, self.t('logo'))
        if s['kaeru_known']:
            said = show.put_logo(self.adb, self.folder(), table.key, 'reverbox')
            self.ui.say(self.t('logo_kept') % said if said.startswith('kept') else self.t('logo_done'))
        else:
            self.ui.say(self.t('logo_kept') % self.t('kaeru_unknown'))
        self.set_state(installed=True)
        self.ui.say(self.t('first_boot'))
        self.sh('sync')
        self.adb.reboot()
        seen = self._first_boot()
        self.ui.say(self.t('done' if seen else 'done_unseen'))
        return {'confirmed': seen}

    def _reboot_twrp(self):
        self.adb.reboot('recovery')
        for _ in range(10):         # gone first, so that the old TWRP is not taken for the new one
            if self.adb.state() != 'recovery':
                break
            time.sleep(self.TWRP_EVERY)
        deadline = time.time() + self.TWRP_SECONDS
        while time.time() < deadline:
            if self.adb.state() == 'recovery' and any(m[1] == '/data' for m in self.mounts()):
                return
            time.sleep(self.TWRP_EVERY)
        raise Fail(self.t('wait_twrp'))

    def _superblock(self, device, tmp):
        path = os.path.join(tmp, 'super')
        self.adb.exec_out_to_file('dd if=%s bs=1024 count=2 2>/dev/null' % device, path)
        with open(path, 'rb') as f:
            return f.read()[1024:]

    def _erase_data(self):
        """userdata, empty and in a form the 6.18 kernel mounts (no Android encryption on it)."""
        out = self.sh('twrp format data')
        if 'Done' not in out:
            raise Fail(self.t('step_failed') % (self.t('erase_data'), out[-200:]))
        self._reboot_twrp()
        with tempfile.TemporaryDirectory(dir=self.work) as tmp:
            sb = self._superblock(self.dev('userdata'), tmp)
        # EXT4_FEATURE_INCOMPAT_ENCRYPT and _CASEFOLD
        if len(sb) < 100 or sb[56:58] != b'\x53\xef' or struct.unpack_from('<I', sb, 96)[0] & 0x30000:
            self._unmount(self.dev('userdata'), ('/data', '/sdcard'))
            self.do('mke2fs -F -t ext4 -L userdata %s' % self.dev('userdata'), self.t('erase_data'))
            self.do('mount -t ext4 %s /data' % self.dev('userdata'), self.t('erase_data'))

    def _unmount(self, device, also=()):
        number = device.rsplit('p', 1)[1]
        name = self.numbers[int(number)]
        for m in reversed(self.mounts()):
            if m[0].endswith(('/mmcblk0p' + number, '/by-name/' + name)) or m[1] in also:
                self.sh('umount %s 2>/dev/null' % m[1])

    def _store(self, package, vendor_tar, steps):
        step, device, table = self.t('store'), self.dev('system'), self.board['table']
        self.ui.progress(2, steps, step)
        self._unmount(device)
        self.do('mke2fs -F -t ext4 -L %s %s' % (STORE_LABEL, device), step)
        self.do('mkdir -p %s && mount -t ext4 %s %s' % (STORE, device, STORE), step)
        self.ui.progress(3, steps, self.t('system'))
        step = self.t('system')
        self.push(package['rootfs'], STORE + '/slot618.tar.gz', step)
        slot = STORE + '/slots/618'
        self.do('mkdir -p %(s)s.new && tar -xzf %(store)s/slot618.tar.gz -C %(s)s.new && '
                "grep -q '^T5_ROOTFS_KEY=%(key)s$' %(s)s.new/etc/techo5/device.conf && mv %(s)s.new %(s)s && "
                'rm -f %(store)s/slot618.tar.gz' % {'s': slot, 'store': STORE, 'key': table.rootfs_key}, step)
        if self.unit_sha('%s/%s' % (slot, table.slot_boot)) != package['boot_sha']:
            raise Fail(self.t('step_failed') % (step, table.slot_boot))
        self.ui.progress(4, steps, self.t('drivers'))
        step = self.t('drivers')
        self.push(vendor_tar, STORE + '/vendor.tar', step)
        self.do('mkdir -p %(s)s/vendor && tar -xf %(s)s/vendor.tar -C %(s)s/vendor && rm -f %(s)s/vendor.tar'
                % {'s': STORE}, step)
        self.do('mkdir -p %s/techo5-rescue' % STORE, step)
        for local, name in zip(package['rescue'], ('rescue.tar.gz', 'manifest.json', 'manifest.json.sig')):
            self.push(local, '%s/techo5-rescue/%s' % (STORE, name), step)
        self.do('echo good > %s.state' % slot, step)
        # The marker last: until it is there the 6.18 init does not take this for a store.
        self.do('echo %s > %s/.techo5-store' % (STORE_LABEL, STORE), step)
        self.do('sync && umount %s' % STORE, step)

    def _fpga_install(self, data, tmp):
        step, name = self.t('drivers'), self.board['table'].fpga_name
        local = os.path.join(tmp, name)
        with open(local, 'wb') as f:
            f.write(data)
        script = os.path.join(tmp, 'install-fpga-fw.sh')
        with open(cronos.INSTALL_FPGA_FW, 'rb') as f, open(script, 'wb') as g:
            g.write(f.read().replace(b'\r\n', b'\n'))
        self.push(local, '/tmp/' + name, step)
        self.push(script, '/tmp/t5-fpga.sh', step)
        self.do('sh /tmp/t5-fpga.sh --board %s /tmp/%s' % (self.board['table'].key, name), step)
        self.sh('rm -f /tmp/t5-fpga.sh /tmp/%s' % name)

    def _provision(self, name, wifi, tmp):
        """The unit's own settings, through a file: the Wi-Fi key stays out of every command line."""
        step = self.t('settings')
        if wifi:
            command = show.provision_command(False, name, '', None, wifi, let_add=True)
        else:
            command = show.provision_command(True, None, None, None, None)
        script = os.path.join(tmp, 'provision.sh')
        with open(script, 'w', encoding='utf-8', newline='\n') as f:
            f.write('set -e\n' + command + '\nsync\n')
        self.push(script, '/tmp/t5-provision.sh', step)
        out = self.sh('sh /tmp/t5-provision.sh && echo T5-OK; rm -f /tmp/t5-provision.sh')
        if 'T5-OK' not in out:
            raise Fail(self.t('step_failed') % (step, ''))

    def _write(self, image, name):
        """image (a file here) to the start of the boot or system partition, in pieces through /tmp."""
        if name not in ('boot', 'system'):
            raise Fail('%s is not a partition this writes' % name)
        device, size = self.dev(name), os.path.getsize(image)
        if size > self.sizes['mmcblk0p%d' % self.parts[name]]:
            raise Fail(self.t('layout') % name)
        piece = self.CHUNK_MB * MIB
        with open(image, 'rb') as f, tempfile.TemporaryDirectory(dir=self.work) as tmp:
            local = os.path.join(tmp, 'piece')
            for at in range(0, size, piece):
                data = f.read(piece)
                with open(local, 'wb') as g:
                    g.write(data)
                if size > piece:
                    self.ui.progress(at // piece + 1, -(-size // piece),
                                     self.t('restoring') % (name, (at + len(data)) // MIB, size // MIB))
                self.push(local, '/tmp/t5-piece', name)
                self.do('dd if=/tmp/t5-piece of=%s bs=1048576 seek=%d 2>/dev/null && rm -f /tmp/t5-piece'
                        % (device, at // MIB), name)
        self.sh('sync; echo 3 > /proc/sys/vm/drop_caches 2>/dev/null')

    def _reads_back(self, image, name, tmp):
        """Whether the partition starts with exactly this file's bytes."""
        size = os.path.getsize(image)
        if size == self.sizes['mmcblk0p%d' % self.parts[name]]:
            return self.unit_sha(self.dev(name)) == hash_file(image)
        path = os.path.join(tmp, 'readback')
        self.adb.exec_out_to_file('dd if=%s bs=1048576 2>/dev/null' % self.dev(name), path)
        with open(path, 'rb') as f:
            got = f.read(size)
        return hashlib.sha256(got).hexdigest() == hash_file(image)

    def _write_checked(self, image, name):
        with tempfile.TemporaryDirectory(dir=self.work) as tmp:
            for _ in (1, 2):
                try:
                    self._write(image, name)
                except Fail:
                    continue
                if self._reads_back(image, name, tmp):
                    return True
        return False

    def _write_boot(self, image):
        if self._write_checked(image, 'boot'):
            return
        original = self.part_file('boot')
        raise Fail(self.t('boot_restored' if self._write_checked(original, 'boot') else 'boot_broken'))

    def _first_boot(self):
        console = Console(self.serial, CONSOLE_TECHO5)
        deadline = time.time() + self.BOOT_SECONDS
        while time.time() < deadline:
            out = console.run('echo slot=$(cat /run/techo5/slot 2>/dev/null)- daemon=$(pidof techo5)-', 4) or ''
            if re.search(r'slot=618b?- daemon=\d', out):
                return True
            time.sleep(self.BOOT_EVERY)
        return False

    # ------------------------------------------------------------------ the way back

    def restore(self):
        """The saved system and boot partitions back, bit for bit; userdata empty."""
        self.connect()
        sizes, sums = {name: size for name, _, size in self._wanted()}, self._sums()
        for name in ('system', 'boot'):
            file = os.path.basename(self.part_file(name))
            if not self._saved(file, sizes[file], sums) or (name == 'system'
                                                            and self._file_is_store(self.part_file(name))):
                raise Fail(self.t('no_backup') % os.path.join(self.folder(), file))
        if not self.ui.confirm(self.t('restore_confirm')):
            raise Fail(self.t('cancelled'))
        self.ui.say(self.t('keep_plugged'))
        self.set_state(writing=True, installed=False)
        self.ui.say(self.t('erase_data'))
        out = self.sh('twrp format data')
        if 'Done' not in out:
            raise Fail(self.t('step_failed') % (self.t('erase_data'), out[-200:]))
        self._reboot_twrp()
        self._unmount(self.dev('system'))
        for name in ('system', 'boot'):     # boot last
            if not self._write_checked(self.part_file(name), name):
                raise Fail(self.t('restore_failed') % name)
        self.set_state(writing=False)
        self.ui.say(self.t('restored'))
        self.adb.reboot()


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__.split('\n\n')[0])
    what = ap.add_mutually_exclusive_group()
    what.add_argument('--check', action='store_true', help='back up and report; write nothing to the unit')
    what.add_argument('--restore', action='store_true', help='put the saved system and boot partitions back')
    ap.add_argument('--adb', default='adb', help='the adb program')
    ap.add_argument('--fastboot', default='fastboot', help='the fastboot program')
    ap.add_argument('--serial', help="the unit's serial number, with several connected")
    ap.add_argument('--work', help='where backups, reports and downloads go (default: reverbox-show5 beside tools)')
    ap.add_argument('--packages', help='a folder with a signed manifest.json and its files, instead of the release')
    ap.add_argument('--lang', choices=('de', 'en'))
    ap.add_argument('--name', help="the Show's name")
    ap.add_argument('--wifi', help='the Wi-Fi network; its password is asked for')
    ap.add_argument('--yes', action='store_true', help='do not ask before writing')
    a = ap.parse_args(argv)
    ui = ConsoleUI(a.lang, a.yes, a.name, a.wifi)
    app = Show5(ui, a.work, a.adb, a.fastboot, a.packages, a.serial)
    try:
        if a.check:
            return 0 if app.check()['ok'] else 1
        app.restore() if a.restore else app.install()
    except (Fail, OSError) as e:
        print('%s: %s' % (app.t('error'), e), file=sys.stderr, flush=True)
        return 1
    except KeyboardInterrupt:
        return 130
    return 0


if __name__ == '__main__':
    sys.exit(main())
