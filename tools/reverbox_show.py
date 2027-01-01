"""An Echo Show on the USB cable, for tools/reverbox.py: recognises it, leads it into TWRP, and hands an unlocked Echo
Show 5 1st gen (checkers) to show/tools/install-show5.py, which saves it, checks it and writes. Nothing here writes to
a Show. Other Show models are named and left alone.

Where the copies are kept and what a run left unfinished is install-show5.py's to know: its pending() says it, and
while the bootloader of a Show is unchecked, its keep_power() is what is said here instead of anything about a plug.

A folder "packages" beside Reverbox.cmd or reverbox.sh that holds a release signed with the project's key is used in
place of the release on GitHub.
"""
import contextlib
import glob
import importlib.util
import json
import os
import re
import subprocess
import sys
import time
import types

import reverbox_update as update
import reverbox_usb as usb
import reverboxlib
from reverbox_ui import Stop, texts
from reverboxlib import IS_WINDOWS, Fail

HERE = os.path.dirname(os.path.abspath(__file__))
INSTALLER = os.path.join(os.path.dirname(HERE), 'show', 'tools', 'install-show5.py')
LOCAL = 'packages'  # the folder beside the starter with a release of one's own
GUIDE = ('https://github.com/kewe87/reverbox/blob/main/docs/install-show.de.md',
         'https://github.com/kewe87/reverbox/blob/main/docs/install-show.md')
DRIVER_PAGE = 'https://developer.android.com/studio/run/win-usb'
# The Shows by their codename, which TWRP, Android and fastboot call them by: (German, English).
NAMES = {
    'checkers': ('Echo Show 5 (1. Generation)', 'Echo Show 5 (1st gen)'),
    'cronos': ('Echo Show 5 (2. Generation)', 'Echo Show 5 (2nd gen)'),
    'crown': ('Echo Show 8 (1. Generation)', 'Echo Show 8 (1st gen)'),
    'athena': ('Echo Show 8 (2. Generation)', 'Echo Show 8 (2nd gen)'),
}
INSTALLS = 'checkers'  # the one this program sets up
BY_HAND = ('cronos', 'athena')  # those the guide installs with their own tools
WAIT, EVERY, HINT_EVERY = 20 * 60, 3, 60
NOTHING_AFTER = 60  # seconds without a Show before the usual causes are said
SYSFS, DEVFS = '/sys/bus/usb/devices', '/dev/bus/usb'
# Every USB device Windows has now with the interface of adb (protocol 1) or fastboot (3): "usb <protocol> <problem
# code of its driver> <vendor>:<product>". No double quotes: it is handed to powershell.exe as one argument.
WINDOWS_USB = (
    "Get-CimInstance Win32_PnPEntity -Filter 'PNPDeviceID LIKE ''USB%''' | ForEach-Object { "
    "if (($_.CompatibleID -join ' ') -match 'Class_ff&SubClass_42&Prot_0([13])') { $p = $matches[1]; $v = ''; "
    "if ($_.PNPDeviceID -match 'VID_([0-9A-F]{4})&PID_([0-9A-F]{4})') { $v = $matches[1] + ':' + $matches[2] }; "
    "'usb {0} {1} {2}' -f $p, $_.ConfigManagerErrorCode, $v } }"
)
KINDS = {'1': 'adb', '3': 'fastboot'}
# The USB ids an Echo Show may go by, as the starts of "vendor:product": Amazon's, MediaTek's, the one recovery's adb
# has unless its builder changed it (TWRP), and the fastboot of MediaTek's bootloader. Anything else on the cable is
# somebody's phone and none of this program's business.
SHOW_IDS = ('1949:', '0e8d:', '18d1:d001', '0bb4:0c01')
# Sentences that are not so once a Show has been written to.
UNTOUCHED = ('Am Gerät wurde nichts geändert.', 'Nothing was changed on the device.', 'Nothing was changed on it.',
             'Nothing was changed.', 'Nichts wurde geändert.', 'Am Echo wurde nichts verändert.',
             'Nothing was changed on the Echo.')
# install-show5.py names partitions, whose names tell a person nothing; these say what they are.
PLAIN = (
    ('Spiele system zurück:', 'Spiele das alte System zurück:'),
    ('Spiele boot zurück:', 'Spiele die alte Startsoftware zurück:'),
    ('Putting system back:', 'Putting the old system back:'),
    ('Putting boot back:', 'Putting the old start-up software back:'),
    (r'(?m)^(?:system|boot) ließ sich', 'Das alte System ließ sich'),
    (r'(?m)^(?:system|boot) did not come back', 'The old system did not come back'),
    ('System- und Startpartition sind', 'Das alte System ist'),
    ('The system and boot partitions are', 'The old system is'),
    ('Die Systempartition des Show ist zu klein', 'Auf dem Show ist zu wenig Platz'),
    ("The Show's system partition is too small", 'There is too little room on the Show'),
    ('Startpartition', 'Startsoftware'),
    ('The system partition', 'The Show'),
    ('The boot partition', 'The start-up software'),
    ('boot partition', 'start-up software'),
)


class Show:
    """One Show on the cable. kind: 'maintenance' (TWRP), 'android' or 'fastboot'; board: its codename. Without a
    serial number it is the one the user says is there, still to be found."""

    def __init__(self, serial=None, kind=None, board=None):
        self.serial, self.kind, self.board = serial, kind, board


def name_of(ctx, board):
    return NAMES[board][0 if ctx.ui.language == 'de' else 1]


def guide(ctx):
    return GUIDE[0 if ctx.ui.language == 'de' else 1]


# ------------------------------------------------------------------------------------------ what is on the cable

def windows_usb():
    r = subprocess.run(['powershell.exe', '-NoProfile', '-NonInteractive', '-Command', WINDOWS_USB],
                       stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, timeout=60,
                       **update.own_group())
    out = []
    for line in r.stdout.decode('utf-8', 'replace').splitlines():
        words = line.split()
        if len(words) >= 3 and words[0] == 'usb' and words[1] in KINDS:
            out.append((KINDS[words[1]], words[2] == '0', True, words[3].lower() if len(words) > 3 else ''))
    return out


def linux_usb(sysfs, devfs):
    def read(*path):
        try:
            with open(os.path.join(*path)) as f:
                return f.read().strip()
        except OSError:
            return ''
    out = []
    for interface in sorted(glob.glob(os.path.join(glob.escape(sysfs), '*'))):
        if (read(interface, 'bInterfaceClass'), read(interface, 'bInterfaceSubClass')) != ('ff', '42'):
            continue
        kind = KINDS.get(read(interface, 'bInterfaceProtocol').lstrip('0'))
        device = os.path.join(sysfs, os.path.basename(interface).split(':')[0])
        bus, number = read(device, 'busnum'), read(device, 'devnum')
        if not kind or not bus.isdigit() or not number.isdigit():
            continue
        node = os.path.join(devfs, '%03d' % int(bus), '%03d' % int(number))
        ids = '%s:%s' % (read(device, 'idVendor'), read(device, 'idProduct'))
        out.append((kind, True, os.access(node, os.R_OK | os.W_OK), ids))
    return out


def usb_interfaces(ctx):
    """The adb and fastboot interfaces this computer sees by itself, without either program: (kind, driver there,
    access allowed, "vendor:product"). Nothing where it cannot be asked, and in a rehearsal with a stand-in for adb."""
    if os.environ.get('REVERBOX_ADB') is not None:
        return []
    try:
        if IS_WINDOWS:
            return windows_usb()
        if sys.platform.startswith('linux'):
            return linux_usb(SYSFS, DEVFS)
    except (OSError, ValueError, subprocess.TimeoutExpired) as e:
        ctx.log.write('usb: %s' % e)
    return []


def check_usb(ctx):
    """What the computer sees on the cable: (whether adb and fastboot can reach something there, the Stop that says why
    they cannot reach what may be a Show, or None)."""
    reach, blocked = False, None
    for kind, driver, access, ids in usb_interfaces(ctx):
        if driver and access:
            reach = True
        elif blocked is None and ids.startswith(SHOW_IDS):
            if not driver:
                blocked = Stop('s_driver', 's_driver_todo', '%s, %s: no driver' % (kind, ids), url=DRIVER_PAGE,
                               interface='Android %s Interface' % ('Bootloader' if kind == 'fastboot' else 'ADB'))
            else:
                blocked = Stop('s_rights', 's_rights_todo', '%s, %s: no access' % (kind, ids),
                               vendor=ids.split(':')[0])
    return reach, blocked


def without_cable(ctx, hint):
    """Says how to get at what is on the cable, and returns if the program is to go on without it."""
    ui = ctx.ui
    ctx.log.write('usb: %s' % hint.detail)
    if ctx.args.yes:
        return
    ui.say()
    said = ui.t(hint.what, **hint.values)
    ui.put(touched(said) if unfinished(ctx) else said)
    ui.say(hint.todo, **hint.values)
    ui.say()
    if not ui.yes('s_without', default=False):
        raise Stop('s_set_up_access')


def board_of(text):
    return next((word for word in text.lower().split() if word in NAMES), None)


def one_show(ctx, cable, found=None):
    """The Show among what adb and fastboot see, or None. Stops when something else is plugged in beside it."""
    if found is None:
        found = cable.scan()
    if ctx.args.serial:
        found = [f for f in found if f.serial.upper() == ctx.args.serial.upper()]
    shows = []
    for device in found:
        if device.kind == 'fastboot':
            board = board_of(cable.product(device.serial))
        else:
            board = board_of(device.what)
        if board:
            shows.append(Show(device.serial, device.kind, board))
    if shows and len(found) > 1:
        raise Stop('s_several', 's_several_todo')
    return shows[0] if shows else None


def on_the_cable(ctx):
    """A Show on the cable as the program starts, or None. adb and fastboot are fetched only when the computer sees
    something on the cable that needs them."""
    try:
        if ctx.cable is None:
            ctx.cable = usb.Cable(ctx)
        reach, blocked = check_usb(ctx)
        if blocked:
            without_cable(ctx, blocked)
            return None
        if reach:
            ctx.cable.fetch(both=True)
        found = ctx.cable.scan()
        unit = one_show(ctx, ctx.cable, found)
        if not unit:
            ctx.cable.seen = found  # the search for Echos goes on with this look, not a second one
        else:
            ctx.show = True
        return unit
    except Stop:
        ctx.show = True
        raise
    except Exception as e:  # what looks at the cable never ends the search on the network
        ctx.log.write('looking for a Show: %r' % (e,))
        return None


# ------------------------------------------------------------------------------------------ what a run left behind

def reader(ctx, module, serial=None):
    """install-show5.py for what it knows of the runs on this computer; it is asked nothing that reaches a Show."""
    screen = types.SimpleNamespace(lang='de' if ctx.ui.language == 'de' else 'en')
    return module.Show5(screen, serial=serial)


def unfinished(ctx, serial=None):
    """(install-show5.py, its pending() run) for a Show this computer has written to and not finished, or None."""
    if not os.path.isfile(INSTALLER):
        return None
    try:
        app = reader(ctx, load(), serial)
        run = app.pending()
    except Exception as e:  # never in the way of the search for an Echo
        ctx.log.write('looking for an unfinished Show: %r' % (e,))
        return None
    return (app, run) if run else None


def held(left):
    """What holds while the bootloader of a Show is unchecked, or None."""
    if left and left[1]['bootloader'] == 'unsafe':
        return left[0].keep_power(left[1])
    return None


def touched(text):
    """text without its 'nothing was changed', which is not so once a Show has been written to."""
    for sentence in UNTOUCHED:
        text = text.replace(' ' + sentence, '').replace(sentence, '')
    return text.strip()


def plain(text):
    """install-show5.py's words with a partition's name said as what it is to the person."""
    for pattern, words in PLAIN:
        text = re.sub(pattern, words, text)
    return text


def say_kept_power(ctx, left):
    ctx.ui.say()
    ctx.ui.put(left[0].keep_power(left[1]))
    ctx.ui.say('see_log', path=ctx.log.path)


def after_writing(ctx, stop):
    """Says a Stop while a Show is unfinished: without 'nothing was changed', with what holds instead. False where no
    Show is, and the Stop is said as it is."""
    left = unfinished(ctx)
    if not left:
        return False
    ctx.ui.say()
    ctx.ui.put(touched(ctx.ui.t(stop.what, **stop.values)))
    if stop.todo:
        ctx.ui.put(ctx.ui.t(stop.todo, **stop.values))
    say_kept_power(ctx, left)
    return True


def interrupted(ctx):
    """Says Ctrl+C while a Show is unfinished. False where no Show is."""
    left = unfinished(ctx)
    if left:
        say_kept_power(ctx, left)
    return bool(left)


def show_only(ctx):
    """Whether the release beside the starter holds nothing but Echo Show software: then a Show is what is meant, and
    there is no Echo to look for on the network."""
    try:
        with open(os.path.join(ctx.starter, LOCAL, 'manifest.json'), 'rb') as f:
            rootfs = json.load(f)['rootfs']
        return bool(rootfs) and all('checkers' in key for key in rootfs)
    except (OSError, ValueError, KeyError, TypeError):
        return False


def left_unfinished(ctx):
    """With no Show to be seen: whether to go on with one a run left half done. Asked, so that somebody who came for
    an Echo can."""
    left = None if ctx.args.yes else unfinished(ctx)
    if not left:
        return False
    ctx.ui.say()
    if held(left):
        ctx.ui.put(held(left))
    else:
        ctx.ui.say('s_left', folder=left[1]['folder'])
    ctx.show = True
    return ctx.ui.yes('s_left_ask', default=True)


def locked(cable, serial):
    """Whether fastboot says the bootloader is locked."""
    try:
        r = subprocess.run(reverboxlib.tool(cable.fastboot) + ['-s', serial, 'getvar', 'unlock_status'],
                           stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, timeout=30,
                           **update.own_group())
    except (OSError, subprocess.TimeoutExpired):
        return False
    said = re.search(r'unlock_status:[ \t]*(\S+)', r.stdout.decode('utf-8', 'replace'))
    return bool(said) and said.group(1).lower() in ('false', 'no', 'locked')


def check_lock(ctx, cable, unit):
    if unit.kind == 'fastboot' and locked(cable, unit.serial):
        raise Stop('s_locked', 's_locked_todo', guide=guide(ctx))


def say_causes(ui):
    """The usual reasons for a Show not to be seen. Nothing here is about its plug."""
    ui.say()
    ui.say('s_no_device')
    if IS_WINDOWS:
        ui.say('s_no_device_windows', url=DRIVER_PAGE)
    else:
        ui.say('s_no_device_linux')
    ui.say('s_keeps_waiting')


def wait(ctx, cable, kinds):
    """Waits until a Show of one of these kinds is on the cable, saying what may keep it away."""
    ui = ctx.ui
    left = unfinished(ctx)  # nothing is written while this waits
    ui.say('s_waiting')
    started = hinted = time.time()
    seen, advised = False, set()
    while True:
        reach, blocked = check_usb(ctx)
        if blocked and blocked.what not in advised:  # the Show may be right there: say what keeps it away, wait on
            advised.add(blocked.what)
            ctx.log.write('usb: %s' % blocked.detail)
            said = ui.t(blocked.what, **blocked.values)
            ui.say()
            ui.put(touched(said) if left else said)
            ui.say(blocked.todo, **blocked.values)
            ui.say('s_keeps_waiting')
        if reach:
            cable.fetch(both=True)
        unit = one_show(ctx, cable)
        if unit:
            seen = True
            if unit.kind in kinds:
                return unit
            check_lock(ctx, cable, unit)
        now = time.time()
        if not seen and not advised and now - started >= NOTHING_AFTER:
            advised.add('causes')
            hinted = now
            say_causes(ui)
        elif now - hinted >= HINT_EVERY:
            hinted = now
            if held(left):
                ui.put(held(left))
            else:
                ui.say('s_still_waiting', guide=guide(ctx))
        if now - started >= WAIT and not held(left):  # an unchecked bootloader is waited for without end
            raise Stop('s_not_seen', 's_not_seen_todo', guide=guide(ctx))
        time.sleep(EVERY)


def glance(ctx, cable):
    """One look for a Show, without waiting for it."""
    if check_usb(ctx)[0]:
        cable.fetch(both=True)
    return one_show(ctx, cable)


def into_twrp(ctx):
    """How to get a Show into TWRP, which is by its plug: never while its bootloader is unchecked."""
    left = unfinished(ctx)
    ctx.ui.say()
    if held(left):
        ctx.ui.put(held(left))
        return
    if left:
        ctx.ui.say('s_if_twrp')
    ctx.ui.say('s_to_twrp')


def to_twrp(ctx, cable, unit):
    """The Show 5 1st gen in TWRP, from wherever it is. Any other model ends here, with nothing written."""
    ui = ctx.ui
    if not unit.serial:
        found = glance(ctx, cable)
        if not found:
            into_twrp(ctx)
            found = wait(ctx, cable, ('maintenance', 'android', 'fastboot'))
        unit = found
    while True:
        if unit.board != INSTALLS:
            raise Stop('s_other' if unit.board in BY_HAND else 's_none', 's_other_todo' if unit.board in BY_HAND
                       else 's_none_todo', name=name_of(ctx, unit.board), guide=guide(ctx))
        if unit.kind == 'maintenance':
            return unit
        check_lock(ctx, cable, unit)
        ui.say()
        ui.say('s_not_twrp', name=name_of(ctx, unit.board))
        into_twrp(ctx)
        unit = wait(ctx, cable, ('maintenance',))


# ------------------------------------------------------------------------------------------ the install

def local_release(ctx):
    """The folder with a release beside the starter, its list signed with the project's key, or None without one."""
    folder = os.path.join(ctx.starter, LOCAL)
    if not os.path.isdir(folder):
        return None
    try:
        with open(os.path.join(folder, 'manifest.json'), 'rb') as f:
            raw = f.read()
        with open(os.path.join(folder, 'manifest.json.sig'), 'rb') as f:
            signature = f.read()
    except OSError as e:
        raise Stop('s_local_incomplete', 's_local_todo', str(e), folder=folder)
    try:
        reverboxlib.verify_manifest(raw, signature, update.REPO)
    except Fail as e:
        raise Stop('s_local_foreign', 's_local_todo', str(e), folder=folder)
    ctx.ui.say('s_local', folder=folder)
    return folder


def load():
    name = 't5_install_show5'
    module = sys.modules.get(name)
    if getattr(module, '__file__', None) == INSTALLER:
        return module
    spec = importlib.util.spec_from_file_location(name, INSTALLER)
    module = importlib.util.module_from_spec(spec)
    sys.modules[name] = module
    spec.loader.exec_module(module)
    return module


# install-show5.py's list of parts, by its text key: what to say when one the Show cannot do without is missing.
NEEDS = {'part_boot': 's_need_boot', 'part_wifi': 's_need_wifi', 'part_audio': 's_need_audio',
         'part_fpga': 's_need_fpga', 'part_video': None, 'part_bluetooth': None, 'part_package': 's_need_package'}


class Guard(update.Writing):
    """update.Writing, which also says at the first Ctrl+C what holds for a Show that is not finished."""

    def __init__(self, ui, holds):
        super().__init__(ui)
        self.holds = holds

    def pressed_once(self, *signal_args):
        super().pressed_once(*signal_args)  # the second one raises
        text = self.holds()
        if text:
            self.ui.put(text)


class Screen:
    """What install-show5.py says and asks, on the program's screen and in its log: the copy as one running line, the
    list of parts as a short account, partitions by what they are. Its question before writing is the one warning;
    from the first step after the yes the writing is guarded against Ctrl+C. module: install-show5.py, whose words
    say which line is which."""

    def __init__(self, ctx, action, module):
        self.ctx, self.action = ctx, action
        self.lang = 'de' if ctx.ui.language == 'de' else 'en'
        self.out = sys.stdout  # the window, while what the tools print goes to the log
        self.app = self.guard = None
        self.consented = self.declined = False
        self.texts, self.boards = getattr(module, 'TEXTS', {}), getattr(module, 'BOARDS', {})
        self.parts, self.logo = {}, False
        self.counting, self.width = None, 0  # (step, steps) of the line that counts, and how wide it was written
        self.running = self.untried = self.lacking = False

    def __enter__(self):
        return self

    def __exit__(self, *_):
        self.end_line()
        if self.guard:
            self.guard.__exit__()

    def theirs(self, key):
        """install-show5.py's own words for a key, or None where it has none."""
        pair = self.texts.get(key)
        return pair[0 if self.lang == 'de' else 1] if pair else None

    def end_line(self):
        if self.running:
            self.out.write('\n')
            self.out.flush()
            self.running, self.counting, self.width = False, None, 0

    def count(self, more=''):
        """The line that counts the areas of the Show being saved, written over in place."""
        step, steps = self.counting
        text = self.ctx.ui.t('s_saving', step=step, steps=steps) + (', ' + more if more else '')
        wipe = '\r' + ' ' * (self.width + 2) if len(text) < self.width else ''
        self.out.write(wipe + '\r  ' + text)
        self.out.flush()
        self.running, self.width = True, len(text)

    def copying(self, done, total):
        if self.counting:
            self.count(self.theirs('copy_mb') % (done, total))

    def checking(self):
        if self.counting:
            self.count(self.theirs('copy_check'))

    def copied(self, name, mb, seconds):
        self.ctx.log.write('installer: saved %s, %d MB in %d s' % (name, mb, seconds))
        if self.counting:
            self.count()

    def listed(self, line):
        """Whether this is a line of install-show5.py's list of parts. It is noted for a short account, which is said
        with the last of them, and kept off the screen."""
        if not self.theirs('report'):
            return False
        for key in NEEDS:
            head = self.theirs(key) + ': '
            if line.startswith(head):
                self.parts[key] = line[len(head):].startswith(self.theirs('found'))
                return True
        if line in (self.theirs('kaeru_known'), self.theirs('kaeru_unknown')):
            self.logo = line == self.theirs('kaeru_known')
            return True
        if line.startswith('Panel: '):
            self.untried = not line.endswith('(%s)' % self.theirs('panel_ok'))
            return True
        report = self.theirs('report').split('%s')[0]
        if line.startswith(report):
            self.account(line[len(report):])
            return True
        heads = ['Revision: ', self.theirs('ready'), self.theirs('not_ready').split('%s')[0],
                 self.theirs('panel_unknown')]
        return line.startswith(tuple([head for head in heads if head]
                                     + [board['name'] + '  ' for board in self.boards.values()]))

    def account(self, path):
        ui, name = self.ctx.ui, name_of(self.ctx, INSTALLS)
        needed = [need for key, need in NEEDS.items() if need and not self.parts.get(key)]
        self.lacking = bool(needed)
        ui.say()
        if needed:
            ui.say('s_lacking', name=name)
            for need in needed:
                ui.say(need)
        else:
            ui.say('s_ready', name=name)
            ui.say('s_bluetooth_yes' if self.parts.get('part_bluetooth') else 's_bluetooth_no')
            ui.say('s_logo_yes' if self.logo else 's_logo_no')
        if self.untried:
            ui.say('s_untried')
        ui.say('s_report', path=path)

    def log(self, text):
        self.ctx.log.write('installer: ' + text)

    def window(self):
        return contextlib.redirect_stdout(self.out)

    def left(self):
        run = self.app.pending() if self.app else None
        return (self.app, run) if run else None

    def given_up(self):
        """Nothing can be typed any more."""
        return Stop('s_cancelled_unfinished' if self.left() else 'cancelled_clean')

    def writing(self):
        if self.guard:
            return
        self.ctx.writing = True
        self.guard = Guard(self.ctx.ui, lambda: self.left() and self.app.keep_power(self.left()[1]))
        self.guard.__enter__()
        adb = getattr(self.app, 'adb', None)
        if adb is not None:  # out of reach of a Ctrl+C in this window
            adb.stdin, adb.spawn = subprocess.DEVNULL, update.own_group()

    def say(self, text):
        self.end_line()
        if text == self.theirs('kaeru_repair'):  # a stopped run's bootloader is written back before anything else
            self.writing()
        with self.window():
            if self.listed(text):
                self.ctx.log.write('installer: ' + text)
                return
            kept = (self.theirs('logo_kept') or '').split(' (')[0]
            if kept and text.startswith(kept):  # why is in the program's words for the logs, not for a person
                self.ctx.log.write('installer: ' + text)
                text = kept + '.'
            self.ctx.ui.put(plain(text))

    def progress(self, step, steps, text):
        if not self.consented and self.action != 'restore':  # the copy is being made: one line that counts
            self.ctx.log.write('installer: [%d/%d] %s' % (step, steps, text))
            self.counting = (step, steps)
            self.count()
            return
        if self.consented:
            self.writing()
        self.say('[%d/%d] %s' % (step, steps, text))

    def confirm(self, question):
        ui = self.ctx.ui
        self.end_line()
        *above, asked = question.split('\n')  # install-show5.py's own: before the install it holds the warning
        with self.window():
            if above:
                ui.say()
                ui.put('\n'.join(above))
            answer = ui.read('%s %s ' % (asked, ui.t('yn_no')))
        yes = answer is not None and answer.lower() in ('j', 'ja', 'y', 'yes')
        self.ctx.log.write('asked: %s -> %s' % (question, 'yes' if yes else 'no'))
        self.consented, self.declined = yes, not yes
        if yes and self.action == 'restore':  # nothing more is asked; the writing begins
            self.writing()
        return yes

    def ask(self, question, default=''):
        with self.window():
            answer = self.ctx.ui.read('%s%s: ' % (question, ' [%s]' % default if default else ''))
        if answer is None:
            raise self.given_up()
        if answer and answer != default:
            self.ctx.log.hide(answer, '<name>')
        return answer or default

    def secret(self, question):
        with self.window():
            word = self.ctx.ui.secret('%s: ' % question)
        if word is None:
            raise self.given_up()
        self.ctx.log.hide(word, '<password>')
        return word


def choose(ctx, left, app):
    """What is to be done with a Show that was written to before: 'install', 'restore' or None. left: its run that did
    not finish, or None."""
    ui = ctx.ui
    ui.say()
    if left:
        if held((app, left)):
            ui.put(app.keep_power(left))
        else:
            ui.say('s_unfinished')
        first, default = 's_m_go_on', '1'
    else:
        first, default = 's_m_again', '0'
    choice = ui.menu([('1', first, {}), ('2', 's_m_restore', {}), ('0', 'm_quit', {})], default=default)
    if choice == '1':
        return left['stage'] if left else 'install'  # a way back that stopped is gone on with as one
    return 'restore' if choice == '2' else None


def act(ctx, module, unit, action):
    """install-show5.py's install, restore or check of one Show. Returns the program's exit code."""
    ui, cable = ctx.ui, ctx.cable
    packages = local_release(ctx) if action != 'restore' else None
    ui.say()
    if action != 'restore':
        ui.say('s_first_again' if unfinished(ctx, unit.serial) else 's_first')
    screen = Screen(ctx, action, module)
    try:
        screen.app = module.Show5(screen, adb=cable.adb, fastboot=cable.fastboot, packages=packages,
                                  serial=unit.serial)
        with usb.Awake(ctx), screen, ui.quiet():
            result = getattr(screen.app, action)()
    except (module.Fail, OSError) as e:
        left = screen.left()
        ctx.log.write('installer: %r' % (e,))
        said = plain(str(e))
        ui.say()
        if screen.declined:
            if held(left):
                ui.put(held(left))
            elif left:
                ui.say('s_cancelled_unfinished')
            else:
                ui.put(said)
            return 0
        if screen.guard or left:  # written to: the installer's own words, and never that nothing was changed
            ui.put(said)
            ui.say()
            if not held(left):
                ui.say('s_not_finished', folder=screen.app.folder())
            elif left[0].keep_power(left[1]) not in str(e):
                ui.put(held(left))
            ui.say('see_log', path=ctx.log.path)
            return 1
        if screen.lacking and str(e).startswith(screen.theirs('not_ready').split('%s')[0]):
            raise Stop('s_missing', '', str(e))  # what is lacking was said above, in plain words
        if isinstance(e, module.Fail) and not any(sentence in said for sentence in UNTOUCHED):
            said += '\n' + ui.t('s_untouched')  # not all of its refusals say so
        raise Stop('s_failed' if isinstance(e, module.Fail) else 's_disk', '', str(e), text=said)
    ui.say()
    if action == 'check':
        ui.say('dry_run')
        ui.say('s_keep', folder=screen.app.folder())
    else:  # where the copy is, install-show5.py has just said
        ui.say('s_private')
        if action == 'install':
            ui.say('s_home_assistant')
    ui.say('see_log', path=ctx.log.path)
    return 1 if action == 'check' and not result['ok'] else 0


def run(ctx, unit):
    """The whole way of one Show. Returns the program's exit code."""
    ui, args = ctx.ui, ctx.args
    ctx.show = True  # from here on a stop or Ctrl+C asks what holds for a Show
    ctx.log.hide(os.path.expanduser('~'), '~')  # the log may be shown to others
    if args.yes:
        raise Stop('u_needs_you', 'u_needs_you_todo')
    if ctx.cable is None:
        ctx.cable = usb.Cable(ctx)
    ctx.cable.fetch(both=True)
    unit = to_twrp(ctx, ctx.cable, unit)
    ctx.log.hide(unit.serial, '<serial>')
    ui.say()
    ui.say('s_found', name=name_of(ctx, unit.board))
    if not os.path.isfile(INSTALLER):
        raise Stop('s_no_installer', 's_no_installer_todo')
    module = load()
    app = reader(ctx, module, unit.serial)
    left = app.pending()
    action = 'check' if args.dry_run else 'install'
    if action == 'install' and 'writing' in app.state():  # written to before, finished or not
        action = choose(ctx, left, app)
        if action is None:
            ui.say('bye')
            return 0
    try:
        return act(ctx, module, unit, action)
    except (Stop, KeyboardInterrupt):
        raise  # tools/reverbox.py says these, with what holds for this Show
    except BaseException:
        left = unfinished(ctx, unit.serial)
        if left:
            ui.say()
            if held(left):
                ui.put(held(left))
            else:
                ui.say('s_not_finished', folder=left[1]['folder'])
        raise


texts({
    'm_show': ('Echo Show am USB-Kabel einrichten', 'Set up an Echo Show on the USB cable'),
    's_found': ('Gefunden: %(name)s am USB-Kabel.', 'Found: %(name)s on the USB cable.'),
    's_not_twrp': ('%(name)s am USB-Kabel gefunden, aber noch nicht in TWRP (der Wiederherstellung).',
                   '%(name)s found on the USB cable, but not in TWRP (the recovery) yet.'),
    's_to_twrp': ('Verbinde den Show mit einem USB-Datenkabel mit diesem Computer und starte ihn in TWRP:\n'
                  '1. Zieh das Netzteil ab.\n'
                  '2. Halte die Taste „Lauter“ gedrückt und steck das Netzteil wieder ein.\n'
                  '3. Lass los, wenn TWRP auf dem Bildschirm erscheint.',
                  'Connect the Show to this computer with a USB data cable and start it in TWRP:\n'
                  '1. Unplug the power adapter.\n'
                  '2. Hold the "volume up" button and plug the adapter in again.\n'
                  '3. Let go once TWRP appears on the screen.'),
    's_if_twrp': ('Zeigt der Show noch TWRP, lass ihn so und steck nur das USB-Kabel neu. Nur falls nicht:',
                  'If the Show still shows TWRP, leave it as it is and only replug the USB cable. Only if not:'),
    's_waiting': ('Ich warte auf den Show und merke selbst, wenn er da ist. Strg+C beendet.',
                  'Waiting for the Show; I notice by myself when it is there. Ctrl+C quits.'),
    's_still_waiting': ('ich warte noch ... Erscheint TWRP nie, ist der Show nicht entsperrt: %(guide)s',
                        'still waiting ... If TWRP never appears, the Show is not unlocked: %(guide)s'),
    's_not_seen': ('Der Show hat sich nicht gemeldet. Am Gerät wurde nichts geändert.',
                   'The Show did not show up. Nothing was changed on it.'),
    's_not_seen_todo': ('Prüfe das USB-Kabel (es muss Daten übertragen) und ob TWRP zu sehen ist. Ohne TWRP ist der Show '
                        'nicht entsperrt:\n%(guide)s',
                        'Check the USB cable (it has to carry data) and that TWRP shows. Without TWRP the Show is not '
                        'unlocked:\n%(guide)s'),
    's_several': ('Es sind mehrere Geräte per USB angeschlossen. Am Gerät wurde nichts geändert.',
                  'More than one device is connected by USB. Nothing was changed.'),
    's_several_todo': ('Lass nur den Echo Show angeschlossen und starte das Programm noch einmal.',
                       'Leave only the Echo Show plugged in and start the program again.'),
    's_locked': ('Der Bootloader dieses Show ist gesperrt. Am Gerät wurde nichts geändert.',
                 'The bootloader of this Show is locked. Nothing was changed on it.'),
    's_locked_todo': ('Entsperren ist ein eigener Schritt davor: %(guide)s\nStarte danach dieses Programm noch einmal.',
                      'Unlocking is a step of its own that comes first: %(guide)s\nThen start this program again.'),
    's_other': ('Das ist ein %(name)s. Dieses Programm richtet ihn noch nicht ein. Am Gerät wurde nichts geändert.',
                'This is an %(name)s. This program does not set it up yet. Nothing was changed on it.'),
    's_other_todo': ('Für dieses Modell gilt die Anleitung: %(guide)s', 'The guide for this model: %(guide)s'),
    's_none': ('Das ist ein %(name)s. Für dieses Modell gibt es Reverbox noch nicht. Am Gerät wurde nichts geändert.',
               'This is an %(name)s. There is no Reverbox for this model yet. Nothing was changed on it.'),
    's_none_todo': ('Welche Modelle gehen, steht hier: %(guide)s', 'The supported models are listed here: %(guide)s'),
    's_driver': ('Am USB-Kabel ist ein Gerät, aber Windows fehlt der Treiber dafür. Am Gerät wurde nichts geändert.',
                 'A device is on the USB cable, but Windows lacks the driver for it. Nothing was changed on it.'),
    's_driver_todo': ('Gebraucht wird der „Google USB Driver“:\n'
                      '1. Lade ihn hier herunter und entpacke ihn: %(url)s\n'
                      '2. Öffne den Geräte-Manager (Windows-Taste + X, dann „Geräte-Manager“).\n'
                      '3. Rechtsklick auf das Gerät mit dem gelben Warnzeichen, dann „Treiber aktualisieren“.\n'
                      '4. „Auf meinem Computer nach Treibern suchen“, dann „Aus einer Liste ... auswählen“,\n'
                      '   „Datenträger“ und die Datei „android_winusb.inf“ aus dem entpackten Ordner wählen.\n'
                      '5. „%(interface)s“ wählen, bestätigen und Reverbox noch einmal starten.',
                      'The "Google USB Driver" is needed:\n'
                      '1. Download it here and unpack it: %(url)s\n'
                      '2. Open the Device Manager (Windows key + X, then "Device Manager").\n'
                      '3. Right-click the device with the yellow warning sign, then "Update driver".\n'
                      '4. "Browse my computer for drivers", then "Let me pick from a list", "Have Disk", and choose\n'
                      '   the file "android_winusb.inf" in the unpacked folder.\n'
                      '5. Choose "%(interface)s", confirm, and start Reverbox again.'),
    's_rights': ('Am USB-Kabel ist ein Gerät, aber dein Benutzer darf nicht darauf zugreifen. Am Gerät wurde nichts '
                 'geändert.',
                 'A device is on the USB cable, but your user may not access it. Nothing was changed on it.'),
    's_rights_todo': ('Erlaube den Zugriff einmalig. Gib in einem Terminal diese zwei Zeilen ein:\n'
                      'echo \'SUBSYSTEM=="usb", ATTR{idVendor}=="%(vendor)s", MODE="0660", TAG+="uaccess"\' | '
                      'sudo tee /etc/udev/rules.d/51-reverbox.rules\n'
                      'sudo udevadm control --reload-rules\n'
                      'Zieh danach das USB-Kabel ab, steck es wieder ein und starte Reverbox noch einmal.',
                      'Allow the access once. Type these two lines into a terminal:\n'
                      'echo \'SUBSYSTEM=="usb", ATTR{idVendor}=="%(vendor)s", MODE="0660", TAG+="uaccess"\' | '
                      'sudo tee /etc/udev/rules.d/51-reverbox.rules\n'
                      'sudo udevadm control --reload-rules\n'
                      'Then unplug the USB cable, plug it in again and start Reverbox again.'),
    's_without': ('Ohne das Kabel weitermachen?', 'Go on without the cable?'),
    's_set_up_access': ('Richte den Zugriff wie oben beschrieben ein und starte das Programm noch einmal.',
                        'Set up the access as described above and start the program again.'),
    's_no_installer': ('Diese Fassung des Programms kann den Echo Show noch nicht einrichten. Am Gerät wurde nichts '
                       'geändert.',
                       'This version of the program cannot set up the Echo Show yet. Nothing was changed on it.'),
    's_no_installer_todo': ('Lade die neueste Reverbox-ZIP und starte sie.',
                            'Download the newest Reverbox ZIP and start that.'),
    's_local': ('Ich nehme das Release aus dem Ordner %(folder)s statt von GitHub; seine Signatur stimmt.',
                'Using the release in the folder %(folder)s instead of GitHub; its signature is right.'),
    's_local_incomplete': ('Im Ordner %(folder)s fehlt die Liste des Releases oder ihre Signatur. Am Gerät wurde nichts '
                           'geändert.',
                           'The folder %(folder)s lacks the release\'s list or its signature. Nothing was changed.'),
    's_local_foreign': ('Das Release im Ordner %(folder)s ist nicht mit dem Schlüssel von Reverbox signiert. Am Gerät '
                        'wurde nichts geändert.',
                        'The release in the folder %(folder)s is not signed with Reverbox\'s key. Nothing was changed.'),
    's_local_todo': ('Ersetze den Ordner durch das richtige Release, oder entferne ihn, um das Release von GitHub zu '
                     'nehmen.',
                     'Replace the folder with the right release, or remove it to use the release on GitHub.'),
    's_first': ('Zuerst hole ich Reverbox, sichere den Show auf diesem Computer und prüfe die Sicherung.\n'
                'Am Show wird dabei nichts geändert. Das dauert einige Minuten; lass ihn angeschlossen.',
                'First Reverbox is fetched, the Show is saved to this computer and the copy is checked.\n'
                'Nothing on the Show is changed by that. It takes some minutes; leave it connected.'),
    's_first_again': ('Zuerst hole ich Reverbox und prüfe die Sicherung des Show.\n'
                      'Das dauert einige Minuten; lass ihn angeschlossen.',
                      'First Reverbox is fetched and the backup of the Show is checked.\n'
                      'It takes some minutes; leave it connected.'),
    's_saving': ('Sichere den Show: %(step)d von %(steps)d', 'Saving the Show: %(step)d of %(steps)d'),
    's_ready': ('%(name)s: alles Nötige gefunden.', '%(name)s: everything needed was found.'),
    's_lacking': ('%(name)s: Es fehlt etwas:', '%(name)s: something is missing:'),
    's_bluetooth_yes': ('Bluetooth: dabei', 'Bluetooth: included'),
    's_bluetooth_no': ('Bluetooth: nicht dabei', 'Bluetooth: not included'),
    's_logo_yes': ('Startlogo von Reverbox: dabei', 'Reverbox boot logo: included'),
    's_logo_no': ('Startlogo von Reverbox: nicht dabei, das bisherige Logo bleibt',
                  'Reverbox boot logo: not included, the present logo stays'),
    's_untried': ('Hinweis: Das Display dieses Show ist noch nicht erprobt. Der Bildschirm kann dunkel bleiben.',
                  'Note: the screen of this Show has not been tried yet. It may stay dark.'),
    's_report': ('Bericht: %(path)s', 'Report: %(path)s'),
    's_need_boot': ('- die ursprüngliche Startsoftware von Fire OS', "- Fire OS's original start-up software"),
    's_need_wifi': ('- der WLAN-Treiber aus dem alten System', '- the Wi-Fi driver of the old system'),
    's_need_audio': ('- die Klang-Einstellungen der Lautsprecher', "- the speakers' sound settings"),
    's_need_fpga': ('- das Steuerprogramm der Mikrofone', "- the microphones' control program"),
    's_need_package': ('- das Installationspaket von Reverbox', "- Reverbox's install package"),
    's_missing': ('Der Show lässt sich so nicht einrichten. Am Gerät wurde nichts geändert.',
                  'The Show cannot be set up like this. Nothing was changed on the device.'),
    's_no_device': ('Noch kein Show zu sehen. Die üblichen Ursachen:\n'
                    '- Das USB-Kabel ist ein reines Ladekabel ohne Datenleitungen: Nimm ein Datenkabel.\n'
                    '- Der Show ist im falschen Modus: Auf seinem Bildschirm muss TWRP zu sehen sein.',
                    'No Show to be seen yet. The usual reasons:\n'
                    '- The USB cable only charges and carries no data: take a data cable.\n'
                    '- The Show is in the wrong mode: its screen has to show TWRP.'),
    's_no_device_windows': (
        '- Unter Windows fehlt der Treiber: Öffne den Geräte-Manager (Windows-Taste + X, dann „Geräte-Manager“).\n'
        '  Steht dort ein Gerät mit gelbem Warnzeichen:\n'
        '  1. Lade den „Google USB Driver“ herunter und entpacke ihn: %(url)s\n'
        '  2. Rechtsklick auf das Gerät, dann „Treiber aktualisieren“, „Auf meinem Computer nach Treibern suchen“,\n'
        '     „Aus einer Liste ... auswählen“, „Datenträger“ und die Datei „android_winusb.inf“ wählen.\n'
        '  3. „Android ADB Interface“ wählen und bestätigen.',
        '- Windows lacks the driver: open the Device Manager (Windows key + X, then "Device Manager").\n'
        '  If a device there has a yellow warning sign:\n'
        '  1. Download the "Google USB Driver" and unpack it: %(url)s\n'
        '  2. Right-click the device, then "Update driver", "Browse my computer for drivers",\n'
        '     "Let me pick from a list", "Have Disk", and choose the file "android_winusb.inf".\n'
        '  3. Choose "Android ADB Interface" and confirm.'),
    's_no_device_linux': (
        '- Unter Linux darf dein Benutzer nicht auf das USB-Gerät zugreifen. Erlaube es einmalig in einem Terminal:\n'
        'echo \'SUBSYSTEM=="usb", ATTR{idVendor}=="1949|0e8d|18d1|0bb4", MODE="0660", TAG+="uaccess"\' | '
        'sudo tee /etc/udev/rules.d/51-reverbox.rules\n'
        'sudo udevadm control --reload-rules\n'
        '  Steck danach das USB-Kabel neu ein.',
        '- On Linux your user may not access the USB device. Allow it once in a terminal:\n'
        'echo \'SUBSYSTEM=="usb", ATTR{idVendor}=="1949|0e8d|18d1|0bb4", MODE="0660", TAG+="uaccess"\' | '
        'sudo tee /etc/udev/rules.d/51-reverbox.rules\n'
        'sudo udevadm control --reload-rules\n'
        '  Then replug the USB cable.'),
    's_keeps_waiting': ('Ich warte weiter und merke selbst, wenn er da ist.',
                        'I go on waiting and notice by myself when it is there.'),
    's_private': ('Gib den Ordner mit der Sicherung nicht weiter: Er enthält Daten deines Show.',
                  'Keep the folder with the backup to yourself: it holds data of your Show.'),
    's_left': ('Die Einrichtung eines Echo Show wurde auf diesem Computer angefangen und nicht beendet.\n'
               'Die Sicherung liegt in %(folder)s.',
               'Setting up an Echo Show was started on this computer and not finished.\n'
               'The backup is in %(folder)s.'),
    's_left_ask': ('Den Echo Show jetzt weiter einrichten?', 'Go on with the Echo Show now?'),
    's_unfinished': ('Der letzte Lauf mit diesem Show wurde nicht beendet.',
                     'The last run with this Show was not finished.'),
    's_m_go_on': ('Weitermachen', 'Carry on'),
    's_m_again': ('Reverbox neu aufspielen', 'Install Reverbox again'),
    's_m_restore': ('Altes System (Fire OS) zurückspielen', 'Restore the old system (Fire OS)'),
    's_not_finished': ('Der Show ist noch nicht fertig. Starte ihn nicht neu und lass Strom und USB-Kabel dran.\n'
                       'Starte Reverbox noch einmal: Dann kannst du weitermachen oder das alte System zurückspielen.\n'
                       'Behalte den Ordner %(folder)s: Die Sicherung darin lässt sich nicht ersetzen.',
                       'The Show is not finished. Do not restart it, and leave power and USB cable connected.\n'
                       'Start Reverbox again: you can then carry on or restore the old system.\n'
                       'Keep the folder %(folder)s: the backup in it cannot be replaced.'),
    's_cancelled_unfinished': ('Abgebrochen. Der Show ist aus einem früheren Lauf noch nicht fertig: Starte ihn nicht neu,\n'
                               'sondern starte Reverbox noch einmal.',
                               'Cancelled. The Show is still unfinished from an earlier run: do not restart it,\n'
                               'start Reverbox again instead.'),
    's_failed': ('%(text)s', '%(text)s'),
    's_untouched': ('Am Gerät wurde nichts geändert.', 'Nothing was changed on the device.'),
    's_disk': ('Auf diesem Computer ist ein Fehler aufgetreten: %(text)s\nAm Gerät wurde nichts geändert.',
               'Something went wrong on this computer: %(text)s\nNothing was changed on the device.'),
    's_keep': ('Die Sicherung deines Show liegt in %(folder)s\n'
               'Behalte diesen Ordner: Sie lässt sich nicht ersetzen. Gib ihn nicht weiter.',
               'The backup of your Show is in %(folder)s\n'
               'Keep this folder: it cannot be replaced. Keep it to yourself.'),
    's_home_assistant': ('In Home Assistant: Einstellungen -> Geräte & Dienste. Der Show steht unter „Entdeckt“; klicke '
                         'auf „Hinzufügen“.',
                         'In Home Assistant: Settings -> Devices & services. The Show appears under "Discovered"; click '
                         '"Add".'),
})
