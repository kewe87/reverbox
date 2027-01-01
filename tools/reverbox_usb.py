"""An Echo on the USB cable, for tools/reverbox.py: a new one that still has Amazon's system, or one that changes
over from another system. Guides through the cable and the unlock, notices by itself when a step is done, brings an
Echo on Fire OS 5 to Fire OS 6, and then hands over to tools/install.py with its questions answered.

Nothing that guards a write is done here: install.py checks the device, takes its backups and verifies what it writes.
An Android device that is not an Echo 2nd gen is named and never written to. The unlock program is not part of
Reverbox and not fetched by it: the page it is offered on is opened, and the file the user downloaded there is used.

On this computer: adb and fastboot, when it has none, come from Google's platform-tools package, in the version and
with the checksum written here, into the program's folder.
"""
import collections
import glob
import os
import re
import shutil
import signal
import subprocess
import sys
import tempfile
import time
import webbrowser
import zipfile
import zlib

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import reverbox_net as net  # noqa: E402
import reverbox_update as update  # noqa: E402
import reverboxlib  # noqa: E402
from image import APKS_ASSET, board_from_product, is_linux_image  # noqa: E402
from reverbox_ui import Stop, texts  # noqa: E402
from reverboxlib import IS_MACOS, IS_WINDOWS, Adb, Fail  # noqa: E402

PLATFORM_TOOLS = '37.0.3'
PLATFORM_TOOLS_URL = 'https://dl.google.com/android/repository/platform-tools_r%s-%s.zip'
# What the files named above hold, by sys.platform: (their name's end, sha256).
PLATFORM_PACKAGES = {
    'win32': ('win', '89d108360a3bf2924d3bea837239edaccc22fd6ff5befd3787c4348a9fe4f09d'),
    'darwin': ('darwin', 'df21339b9371fef9b19264404338dc686f59a88a1dce634b963da344909001d6'),
    'linux': ('linux', '214548146cadb2ca3508143d8a1d4be4c59de5bb837253e3ede89ed74cf450d1'),
}
UNLOCK_PAGE = ('https://xdaforums.com/t/unlock-root-twrp-unbrick-amazon-echo-2nd-gen-2017-radar.4801290/')
FIREOS_PAGE = 'https://ftvdb.com/echo/firmware/com.amazon.radar.android.os/'
WIRING_GUIDE = 'https://github.com/aslater3/LibreEcho'
INSTALL_GUIDE = 'https://github.com/kewe87/reverbox/blob/main/docs/install.md'
UPDATE_FILE = 'update-kindle-radar_puffin-*.bin'
# Where a Fire OS update says what it is, and what Fire OS 6 for the Echo 2nd gen says there. Fire OS 5 for it names
# the device "radar" and another build.
UPDATE_ABOUT = 'META-INF/com/android/metadata'
UPDATE_DEVICE = 'radar_puffin'
UPDATE_BUILD = 'Amazon/radar_puffin/radar_puffin:6.'
# The version of the unlock the guide names. Its download needs an account, so no checksum of it is known here: what
# it holds is looked at, and another version only runs after a yes.
UNLOCK_VERSION = '1.0.0'
BROKEN_ZIP = (OSError, zipfile.BadZipFile, zlib.error, EOFError, RuntimeError, NotImplementedError)
# What install.py says when it ends without having seen the Echo on the network.
UNCONFIRMED = ('nothing answered on the network in time', 'Whether it started was not checked')
# What install.py says only when it has seen a healthy start and a passed test of Rescue Mode. "Done" needs both:
# nothing said against them is not enough.
PROVEN = ('The Echo started well.', 'Rescue Mode: ready')
PROBLEMS = ('gone', 'stuck', 'unseen')  # ends after which the Echo does not run as it should

# How long a step the user does by hand is waited for, how often it is looked, and how often the hint comes again.
WAIT, EVERY, HINT_EVERY = 20 * 60, 3, 60
# How long the Echo may take to start into its maintenance mode by itself.
RESTART_WAIT = 150
LOOK = 4.0  # how long the network is asked for its Echos, as net.browse does

# What install.py prints, and what that is on the screen.
PROGRESS = (
    ('== backups to', 'u_backup'),
    ('== the release', 'u_download'),
    ('== boot image into', 'u_write'),
    ('== root filesystem into', 'u_system'),
    ('== Rescue Mode', 'p_rescue'),
    ('== Linux 6.18', 'u_kernel'),
    ('== arming', 'u_restart'),
)
FAILURES = (
    ('holds no whole image', 'u_f_keep'),
    ('reads back', 'u_f_keep'),
    ('copy does not match the device', 'u_f_cable'),
    ('This is usually the USB cable', 'u_f_cable'),
    ('is not an Echo 2nd gen', 'u_f_other'),
    ('cannot be set up', 'u_f_rescue'),
    ('KB free', 'f_room'),
    ('no room for it', 'f_room'),
)

def by_name(part):
    """The start of a command in TWRP: B is the folder of the partitions' names, found by one of them."""
    return ('B=/dev/block/platform/bootdevice/by-name; [ -e $B/%s ] || for d in /dev/block/platform/*/by-name '
            '/dev/block/platform/*/*/by-name /dev/block/by-name; do [ -e $d/%s ] && { B=$d; break; }; done; '
            % (part, part))


FIREOS_VERSIONS = by_name('system_a') + (
    'mkdir -p /tmp/t5sys; for s in a b; do mount -t ext4 -o ro $B/system_$s /tmp/t5sys 2>/dev/null && { '
    "echo \"$s=$(sed -n 's/^ro.build.version.name=//p' /tmp/t5sys/system/build.prop /tmp/t5sys/build.prop 2>/dev/null "
    '| head -n 1)"; umount /tmp/t5sys 2>/dev/null; }; done; '
    'echo "now=$(getprop ro.boot.slot_suffix)"; '
    "echo \"root=$(sed -n 's/^ro.build.version.name=//p' /system_root/system/build.prop 2>/dev/null)\""
)
MOUNT_DATA = by_name('userdata') + "grep -q ' /data ' /proc/mounts || mount -t ext4 $B/userdata /data; "
SAVED = MOUNT_DATA + (
    'echo "wifi=$(sed -n "s/^[ \\t]*ssid=//p" /data/misc/wifi/wpa_supplicant.conf 2>/dev/null | head -1)"; '
    'echo "own=$(test -s /data/techo5-linux/wifi.conf && echo y)"; '
    'echo "name=$(cat /data/misc/echolocal/name 2>/dev/null)"; '
    'echo "key=$(test -s /data/misc/echolocal/psk && echo y)"'
)
# Whether Reverbox is on the Echo already, whatever starts it by now: its systems or its copy of TWRP on the cache
# partition, or Rescue Mode's mark in boot_b.
INSTALLED = by_name('cache') + (
    "grep -q ' /cache ' /proc/mounts || mount -t ext4 $B/cache /cache 2>/dev/null; "
    '{ [ -d /cache/techo5/slots ] || [ -s /cache/techo5/twrp.img ] || '
    '[ "$(dd if=$B/boot_b bs=1 skip=48 count=16 2>/dev/null | tr -d "\\000")" = TECHO5-RESCUE-1 ]; } && '
    'echo installed=y'
)
# What is free where the Fire OS update is put, and what an earlier one there takes, which is written over.
ROOM = MOUNT_DATA + 'df -k /sdcard/ | tail -n 1; echo "old=$(stat -c %s /sdcard/update.zip 2>/dev/null)"'
ROOM_SPARE_KB = 64 * 1024


def pairs(out):
    """{name: value} of lines name=value."""
    return dict((k, v.strip()) for k, _, v in (line.partition('=') for line in out.splitlines()) if _)


class Plugged:
    """One device adb or fastboot sees. kind: 'maintenance' (TWRP), 'android' (Fire OS with adb), 'fastboot',
    'unauthorized'; echo: whether it is an Echo 2nd gen (None where it cannot be asked)."""

    def __init__(self, serial, kind, echo=None, what=''):
        self.serial, self.kind, self.echo, self.what = serial, kind, echo, what
        self.name, self.address = '', 'USB'


class Cable:
    """adb and fastboot of this computer, and what they see."""

    def __init__(self, ctx):
        self.ctx = ctx
        self.adb = self.fastboot = None
        self.strangers = set()  # devices already said to be left alone
        self.seen = None  # what a scan just found, for the next echos() to use
        self.find()

    def folder(self):
        return os.path.join(self.ctx.home, 'platform-tools-' + PLATFORM_TOOLS)

    def find(self):
        """adb and fastboot where they are already: the program's own copy, else on PATH. REVERBOX_ADB and
        REVERBOX_FASTBOOT, when set, say it outright, and PATH is not looked at."""
        ext = '.exe' if IS_WINDOWS else ''
        for name in ('adb', 'fastboot'):
            own = os.path.join(self.folder(), 'platform-tools', name + ext)
            said = os.environ.get('REVERBOX_' + name.upper())
            if said is not None:
                path = said or (own if os.path.exists(own) else None)
            else:
                path = own if os.path.exists(own) else shutil.which(name)
            setattr(self, name, path)

    def fetch(self, both=False):
        """Gets Google's package when adb is missing, or with both when fastboot is. Kept only with the checksum
        written here."""
        if self.adb and (self.fastboot or not both):
            return
        ui = self.ctx.ui
        system = 'linux' if sys.platform.startswith('linux') else sys.platform
        if system not in PLATFORM_PACKAGES:
            raise Stop('u_no_adb', 'u_no_adb_todo')
        end, wanted = PLATFORM_PACKAGES[system]
        ui.say('u_fetching')
        os.makedirs(self.ctx.home, exist_ok=True)
        package = os.path.join(self.ctx.home, 'platform-tools-%s.zip' % PLATFORM_TOOLS)
        try:
            with ui.quiet():
                reverboxlib.download_checked(PLATFORM_TOOLS_URL % (PLATFORM_TOOLS, end), package, wanted)
        except (Fail, OSError) as e:
            raise Stop('u_fetch_failed', 'u_fetch_todo', str(e))
        fresh = tempfile.mkdtemp(dir=self.ctx.home, prefix='unpack-')
        try:
            unpack(package, fresh)
            shutil.rmtree(self.folder(), ignore_errors=True)
            os.replace(fresh, self.folder())
        finally:
            shutil.rmtree(fresh, ignore_errors=True)
        if not IS_WINDOWS:
            for name in ('adb', 'fastboot'):
                os.chmod(os.path.join(self.folder(), 'platform-tools', name), 0o755)
        os.remove(package)
        self.find()
        if not self.adb:
            raise Stop('u_fetch_failed', 'u_fetch_todo', 'adb is not in the package')

    def lines(self, exe, *args):
        try:
            r = subprocess.run(reverboxlib.tool(exe) + list(args), stdin=subprocess.DEVNULL, stdout=subprocess.PIPE,
                               stderr=subprocess.PIPE, timeout=30, **update.own_group())
        except (OSError, subprocess.TimeoutExpired) as e:
            self.ctx.log.write('%s: %s' % (os.path.basename(exe), e))
            return []
        return r.stdout.decode('utf-8', 'replace').splitlines()

    def device(self, serial):
        adb = Adb(serial, self.adb)
        adb.stdin, adb.spawn = subprocess.DEVNULL, update.own_group()
        return adb

    def scan(self):
        """Everything on the cable, as Plugged."""
        out = []
        for line in self.lines(self.adb, 'devices')[1:] if self.adb else []:
            fields = line.split()
            if len(fields) < 2 or fields[0].startswith('*'):
                continue
            serial, state = fields[0], fields[1]
            self.ctx.log.hide(serial, '<serial>')
            if state in ('recovery', 'device'):
                product = self.device(serial).sh('getprop ro.product.device; getprop ro.build.product')
                out.append(Plugged(serial, 'maintenance' if state == 'recovery' else 'android',
                                   bool(board_from_product(product)), product.split('\n')[0]))
            elif state == 'unauthorized':
                out.append(Plugged(serial, 'unauthorized'))
        for line in self.lines(self.fastboot, 'devices') if self.fastboot else []:
            fields = line.split()
            if len(fields) >= 2 and fields[1] == 'fastboot':
                self.ctx.log.hide(fields[0], '<serial>')
                out.append(Plugged(fields[0], 'fastboot'))
        return out

    def echos(self):
        """(what may be an Echo 2nd gen on the cable). Another Android device is named once and left alone."""
        out = []
        seen, self.seen = self.seen, None
        for found in self.scan() if seen is None else seen:
            if found.echo is False:
                if found.serial not in self.strangers:
                    self.strangers.add(found.serial)
                    self.ctx.ui.say('u_stranger', what=found.what or '?')
            elif not self.ctx.args.serial or found.serial.upper() == self.ctx.args.serial.upper():
                out.append(found)
        return out

    def product(self, serial):
        """What fastboot says the device is ('' when it says nothing). It answers on stderr."""
        try:
            r = subprocess.run(reverboxlib.tool(self.fastboot) + ['-s', serial, 'getvar', 'product'],
                               stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, timeout=30,
                               **update.own_group())
        except (OSError, subprocess.TimeoutExpired) as e:
            self.ctx.log.write('fastboot getvar: %s' % e)
            return ''
        m = re.search(r'^(?:\(bootloader\) )?product:[ \t]*(\S+)', r.stdout.decode('utf-8', 'replace'), re.M)
        return m.group(1) if m else ''

    def flash(self, serial, partition, image):
        """fastboot flash: whether it says it worked."""
        try:
            r = subprocess.run(reverboxlib.tool(self.fastboot) + ['-s', serial, 'flash', partition, image],
                               stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, timeout=600,
                               **update.own_group())
        except (OSError, subprocess.TimeoutExpired) as e:
            self.ctx.log.write('fastboot flash: %s' % e)
            return False
        self.ctx.log.write('fastboot flash %s: %s' % (partition, r.stdout.decode('utf-8', 'replace')))
        return r.returncode == 0

    def wait(self, kinds, hint, seconds=None, serial=None):
        """Waits for an Echo of one of these kinds (and with this serial number, when one is given), saying every
        minute what to do meanwhile: it, or None."""
        ui = self.ctx.ui
        ui.say('u_waiting')
        started = hinted = time.time()
        while time.time() - started < (seconds or WAIT):
            for found in self.echos():
                if found.kind in kinds and (not serial or found.serial.upper() == serial.upper()):
                    ui.say('u_seen', 2)
                    return found
            if time.time() - hinted >= HINT_EVERY:
                hinted = time.time()
                if hint:
                    ui.say(hint)
                else:
                    ui.say('u_still_waiting', 2)
            time.sleep(EVERY)
        return None


def unpack(path, into):
    """A zip into a folder of its own, refusing a name that leads out of it."""
    with zipfile.ZipFile(path) as z:
        for name in z.namelist():
            parts = name.replace('\\', '/').split('/')
            if name.startswith(('/', '\\')) or '..' in parts or ':' in parts[0]:
                raise Fail('%s names a file outside its folder: %s' % (os.path.basename(path), name))
        z.extractall(into)


def downloads_folder():
    """Where this computer keeps downloads. REVERBOX_DOWNLOADS says it outright."""
    if os.environ.get('REVERBOX_DOWNLOADS'):
        return os.environ['REVERBOX_DOWNLOADS']
    if IS_WINDOWS:
        try:
            import winreg
            with winreg.OpenKey(winreg.HKEY_CURRENT_USER,
                                r'Software\Microsoft\Windows\CurrentVersion\Explorer\User Shell Folders') as key:
                value = winreg.QueryValueEx(key, '{374DE290-123F-4565-9164-39C4925E467B}')[0]
            return os.path.expandvars(value)
        except OSError:
            pass
    return os.path.join(os.path.expanduser('~'), 'Downloads')


def downloaded(patterns):
    """The newest file in the downloads folder that fits one of these patterns, whatever the case, or None."""
    folder = downloads_folder()
    found = []
    try:
        names = os.listdir(folder)
    except OSError:
        return None
    import fnmatch
    for name in names:
        if any(fnmatch.fnmatch(name.lower(), p.lower()) for p in patterns):
            path = os.path.join(folder, name)
            if os.path.isfile(path):
                found.append(path)
    return max(found, key=os.path.getmtime) if found else None


def open_page(ctx, url):
    ctx.ui.say('u_page', url=url)
    own = os.environ.get('REVERBOX_BROWSER')
    try:
        if own:
            subprocess.run(reverboxlib.tool(own) + [url], timeout=30)
        else:
            webbrowser.open(url)
    except (OSError, subprocess.TimeoutExpired, webbrowser.Error) as e:
        ctx.log.write('browser: %s' % e)


def get_file(ctx, patterns, page, what):
    """The file the user downloads from page: found in the downloads folder, else dragged into the window."""
    ui = ctx.ui
    path = downloaded(patterns)
    if path:
        ui.say('u_have_file', name=os.path.basename(path))
        return path
    open_page(ctx, page)
    ui.say(what)
    while True:
        typed = ui.read(ui.t('u_drag'))
        if typed is None or typed == '0':
            raise Stop('cancelled_clean')
        if not typed:
            path = downloaded(patterns)
        else:
            path = typed.strip().strip('"\'')
            path = path if os.path.isfile(path) else path.replace('\\ ', ' ')
        if path and os.path.isfile(path):
            return path
        ui.say('u_not_there', folder=downloads_folder())


# ------------------------------------------------------------------------------------------ to the maintenance mode

def tail(ctx, serial):
    """The end of a serial number, to tell two Echos on the cable apart on the screen; not for the log."""
    end = (serial or '')[-4:]
    ctx.log.hide('…' + end, '<serial>')
    return end


def one_of(ctx, ready):
    """The Echo to set up, when several on the cable could be it."""
    if len(ready) == 1:
        return ready[0]
    ui = ctx.ui
    if ctx.args.yes:
        raise Stop('several', 'several_todo')
    ui.say()
    ui.say('several')
    choice = ui.menu([(str(i), 'm_device_usb', dict(tail=tail(ctx, f.serial))) for i, f in enumerate(ready, 1)]
                     + [('0', 'm_quit', {})])
    if choice == '0':
        raise Stop('cancelled_clean')
    return ready[int(choice) - 1]


def backups_for(ctx):
    """{SERIAL: the TWRP image of its backup} for the backups on this computer that have a usable one: an Android boot
    image that is not one of Reverbox's Linux."""
    out = {}
    for folder in (ctx.backups, os.path.join(ctx.starter, 'backups'), os.path.join(ctx.home, 'backups')):
        for path in sorted(glob.glob(os.path.join(glob.escape(folder), '*', 'recovery.img'))):
            try:
                with open(path, 'rb') as f:
                    if f.read(8) != b'ANDROID!':
                        continue
                if is_linux_image(path):
                    continue
            except OSError:
                continue
            out.setdefault(os.path.basename(os.path.dirname(path)).upper(), path)
    return out


def restore(ctx, cable, serial=None):
    """The way back after a setup that was cut short once the Linux image was in the recovery partition: the Echo's own
    TWRP, from the backup taken of this very unit, written over fastboot. Returns the Echo in its maintenance mode, or
    None when a dry run ends here."""
    ui = ctx.ui
    if ctx.args.dry_run:
        ui.say('u_dry_restore')
        return None
    if ctx.args.yes:
        raise Stop('u_needs_you', 'u_needs_you_todo')
    def in_fastboot():
        return [f for f in cable.echos() if f.kind == 'fastboot' and (not serial or f.serial.upper() == serial.upper())]
    there = in_fastboot()
    if not there:
        ui.say()
        ui.say('u_minus')
        seen = cable.wait(('fastboot',), 'u_minus', serial=serial)
        if not seen:
            raise Stop('u_not_seen', 'u_not_seen_todo')
        there = in_fastboot() or [seen]
    found = one_of(ctx, there)  # which of two is meant is asked, never taken as the first
    image = backups_for(ctx).get(found.serial.upper())
    if not image:
        raise Stop('u_no_backup', 'u_no_backup_todo')
    product = cable.product(found.serial)
    if not board_from_product(product.lower()):
        raise Stop('u_f_other', 'retry_todo', 'fastboot names the product %r' % product)
    ui.say()
    ui.say('u_restore_plan')
    if not ui.confirm():
        raise Stop('cancelled_clean')
    ctx.writing = True
    with update.Writing(ui), Awake(ctx):
        if not cable.flash(found.serial, 'recovery', image):
            raise Stop('u_restore_failed', 'u_restore_todo')
    ui.say('u_restored')
    again = cable.wait(('maintenance',), 'u_plus', serial=found.serial)
    if not again:
        raise Stop('u_not_seen', 'u_not_seen_todo')
    return again


def connect(ctx, cable, serial=None):
    """An Echo in its maintenance mode (TWRP), guiding there from wherever it is: it, or None when a dry run ends at a
    step that would write. serial: the one chosen, when several are on the cable."""
    ui = ctx.ui
    cable.fetch()

    def look():
        return [f for f in cable.echos() if not serial or f.serial.upper() == serial.upper()]
    found = look()
    if not found:
        if ctx.args.yes:
            raise Stop('u_needs_you', 'u_needs_you_todo')
        ui.say()
        ui.say('u_wire', wiring=WIRING_GUIDE, guide=INSTALL_GUIDE)
        if ui.read(ui.t('u_enter_wired')) in (None, '0'):
            raise Stop('cancelled_clean')
        found = look()
    for _ in range(20):
        ready = [f for f in found if f.kind == 'maintenance']
        if ready:
            return one_of(ctx, ready)
        android = [f for f in found if f.kind == 'android']
        fastboot = [f for f in found if f.kind == 'fastboot']
        if android:
            chosen = one_of(ctx, android)
            ui.say('u_to_maintenance')
            cable.device(chosen.serial).reboot('recovery')
            again = cable.wait(('maintenance',), None, RESTART_WAIT, chosen.serial)
            if again:
                return again
            # With a backup of it here it was unlocked before, and a write of its maintenance mode was cut short:
            # that is put back first, rather than unlocking once more.
            if chosen.serial.upper() in backups_for(ctx) and not ctx.args.yes:
                ui.say()
                ui.say('u_restore_found')
                if ui.yes('u_restore_ask', default=True):
                    return restore(ctx, cable, chosen.serial)
            ui.say('u_not_unlocked')
            if not unlock(ctx, cable):
                return None
        elif fastboot:
            chosen = one_of(ctx, fastboot)
            if chosen.serial.upper() in backups_for(ctx) and not ctx.args.yes:
                ui.say()
                ui.say('u_restore_found')
                if ui.yes('u_restore_ask', default=False):
                    return restore(ctx, cable, chosen.serial)
            ui.say('u_plus')
            again = cable.wait(('maintenance',), 'u_plus', serial=chosen.serial)
            if again:
                return again
            raise Stop('u_not_seen', 'u_not_seen_todo')
        else:
            if ctx.args.yes:
                raise Stop('u_needs_you', 'u_needs_you_todo')
            ui.say()
            ui.say('u_unauthorized' if found else 'u_nothing_there')
            entries = [('1', 'm_unlock', {}), ('2', 'm_unlocked', {}), ('3', 'm_again', {})]
            saved = backups_for(ctx)
            if saved and (not serial or serial.upper() in saved):
                entries.append(('4', 'm_restore', {}))
            choice = ui.menu(entries + [('0', 'm_quit', {})], default='3')
            if choice == '0':
                raise Stop('cancelled_clean')
            if choice == '1':
                if not unlock(ctx, cable):
                    return None
            elif choice == '2':
                ui.say('u_plus')
                again = cable.wait(('maintenance',), 'u_plus', serial=serial)
                if again:
                    return again
            elif choice == '4':
                return restore(ctx, cable, serial)
        found = look()
    raise Stop('u_not_seen', 'u_not_seen_todo')


def unlock_script(package, into):
    """The script that unlocks, from the downloaded package unpacked into a folder: whole, and for the Echo 2nd gen."""
    try:
        unpack(package, into)
    except (Fail,) + BROKEN_ZIP as e:
        raise Stop('u_bad_file', 'u_bad_file_todo', str(e))
    ext = 'ps1' if IS_WINDOWS else 'sh'
    scripts = sorted(glob.glob(os.path.join(glob.escape(into), '**', 'fastbrick.' + ext), recursive=True), key=len)
    if not scripts:
        raise Stop('u_bad_file', 'u_bad_file_todo', 'no fastbrick.%s in %s' % (ext, package))
    # The script reads the device it is for from the file beside it, and writes the images in bin.
    folder = os.path.dirname(scripts[0])
    try:
        with open(os.path.join(folder, 'profile.' + ext), 'rb') as f:
            profile = f.read().lower()
    except OSError:
        profile = b''
    if b'radar' not in profile and b'echo 2nd gen' not in profile:
        raise Stop('u_bad_file', 'u_bad_file_todo', '%s is not an unlock for the Echo 2nd gen' % package)
    if not glob.glob(os.path.join(glob.escape(folder), 'bin', '*.img')):
        raise Stop('u_bad_file', 'u_bad_file_todo', '%s holds no image to unlock with' % package)
    return scripts[0]


class Shielded(update.Writing):
    """While the unlock program writes: Ctrl+C only warns, however often. Stopping it there can ruin the Echo."""

    def pressed_once(self, *_):
        self.ui.say('u_do_not_stop')


def out_of_reach():
    """Popen options under which Ctrl+C in this window does not reach a program that writes: it can still ask and
    read in the window. On macOS and Linux it starts with that signal ignored, and so does what it starts."""
    if IS_WINDOWS:
        return update.own_group()
    return {'preexec_fn': lambda: signal.signal(signal.SIGINT, signal.SIG_IGN)}


class Awake:
    """Keeps this computer from going to sleep while something is written to the Echo. Where that cannot be asked for,
    nothing happens."""

    def __init__(self, ctx):
        self.ctx, self.helper = ctx, None

    def __enter__(self):
        try:
            if IS_WINDOWS:
                import ctypes
                ctypes.windll.kernel32.SetThreadExecutionState(0x80000001)  # continuous, system required
                return self
            if IS_MACOS:
                command = ['caffeinate', '-i', '-m', '-s', '-w', str(os.getpid())]
            else:
                command = ['systemd-inhibit', '--what=sleep:idle', '--who=Reverbox', '--why=Writing to an Echo',
                           'sh', '-c', 'while kill -0 %d 2>/dev/null; do sleep 5; done' % os.getpid()]
            if shutil.which(command[0]):
                self.helper = subprocess.Popen(command, stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL,
                                               stderr=subprocess.DEVNULL, start_new_session=True)
        except (OSError, AttributeError) as e:
            self.ctx.log.write('this computer may go to sleep: %s' % e)
        return self

    def __exit__(self, *_):
        if IS_WINDOWS:
            import ctypes
            ctypes.windll.kernel32.SetThreadExecutionState(0x80000000)
        elif self.helper:
            try:
                os.killpg(self.helper.pid, signal.SIGTERM)  # the program and what it waits with
            except OSError:
                self.helper.terminate()
            self.helper.wait()


def unlock(ctx, cable):
    """Runs the unlock program the user downloaded. The only step that can ruin an Echo, so it is asked for. False when
    a dry run ends here."""
    ui = ctx.ui
    if ctx.args.dry_run:
        ui.say()
        ui.say('u_dry_unlock')
        return False
    if ctx.args.yes:
        raise Stop('u_needs_you', 'u_needs_you_todo')
    ui.say()
    ui.say('u_warning')
    if not ui.yes('u_unlock_ask', default=False):
        raise Stop('cancelled_clean')
    package = get_file(ctx, ('*amonet*radar*.zip', '*radar*amonet*.zip'), UNLOCK_PAGE, 'u_get_unlock')
    if UNLOCK_VERSION not in os.path.basename(package):
        ui.say('u_other_version', name=os.path.basename(package), version=UNLOCK_VERSION)
        if not ui.yes('u_other_version_ask', default=False):
            raise Stop('cancelled_clean')
    os.makedirs(os.path.join(ctx.home, 'unlock'), exist_ok=True)
    into = tempfile.mkdtemp(dir=os.path.join(ctx.home, 'unlock'))
    script = unlock_script(package, into)
    ui.say()
    ui.say('u_action_button')
    if not ui.confirm():
        raise Stop('cancelled_clean')
    command = (['powershell', '-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', script] if IS_WINDOWS
               else ['sh', script])
    ctx.log.write('unlock: %s' % ' '.join(command))
    env = dict(os.environ)
    if cable.fastboot:  # the script takes fastboot from the PATH, and this computer may have only the fetched one
        env['PATH'] = os.path.dirname(cable.fastboot) + os.pathsep + env.get('PATH', '')
    ctx.writing = True  # from here on a stop must not say that nothing was changed
    try:
        # Its own words go to the window: it says what to do, and may ask. Ctrl+C does not reach it.
        with Shielded(ui), Awake(ctx):
            code = subprocess.call(command, cwd=os.path.dirname(script), env=env, **out_of_reach())
    except OSError as e:
        raise Stop('u_unlock_failed', 'u_unlock_todo', str(e))
    ctx.log.write('unlock ended with %d' % code)
    ui.say()
    ui.say('u_green')
    if not cable.wait(('maintenance',), 'u_green'):
        raise Stop('u_unlock_failed', 'u_unlock_todo')
    return True


# ------------------------------------------------------------------------------------------ Fire OS

class FireOS(collections.namedtuple('FireOS', 'current a b now')):
    """What the Echo's two places for Fire OS hold ('' where nothing can be read), the one the maintenance mode
    started from (now: 'a', 'b' or ''), and the Fire OS in use."""

    @property
    def old(self):
        return any('Fire OS 5' in v for v in (self.current, self.a, self.b))

    @property
    def half(self):
        """One place cannot be read while another can."""
        return any((self.current, self.a, self.b)) and not (self.a and self.b)

    @property
    def six_in_both(self):
        return 'Fire OS 6' in self.a and 'Fire OS 6' in self.b


def fire_os(adb):
    said = pairs(adb.sh(FIREOS_VERSIONS))
    now = said.get('now', '').lstrip('_')
    current = said.get(now) or said.get('root') or ''
    a, b = (said.get(place) or (current if place == now else '') for place in ('a', 'b'))
    return FireOS(current, a, b, now if now in ('a', 'b') else '')


def active_slot(adb):
    """The place the Echo's next start of Fire OS comes from: 'a', 'b', or what else the command said."""
    return adb.sh('bcbtool get_active').strip().lstrip('_')


def switch_slot(ctx, adb, slot):
    """Makes slot the active one and reads it back. Nothing is assumed about who set it before: a Fire OS update may
    or may not have."""
    if active_slot(adb) != slot:
        ctx.log.write('slot: set_active %s: %s' % (slot, adb.sh('bcbtool set_active ' + slot)))
    if active_slot(adb) != slot:
        raise Stop('u_slot_failed', 'u_slot_failed_todo', 'the active slot does not read back as %s' % slot)


def restart_maintenance(ctx, cable, serial):
    adb = cable.device(serial)
    adb.reboot('recovery')
    started = time.time()
    while adb.state() == 'recovery' and time.time() - started < 30:
        time.sleep(1)
    if not cable.wait(('maintenance',), 'u_plus', serial=serial):
        raise Stop('u_not_seen', 'u_not_seen_todo')


def start_from_b(ctx, cable, serial):
    """Rescue Mode, and with it install.py, needs the Echo to start from place b. Switches there when both places
    are read as Fire OS 6, and starts the maintenance mode again so that it says so too."""
    adb = cable.device(serial)
    there = fire_os(adb)
    if there.now == 'b' and active_slot(adb) == 'b':
        return
    if not there.six_in_both:
        raise Stop('u_slot_failed', 'u_slot_failed_todo', 'Fire OS 6 is not read in both places: %r' % (there,))
    ctx.ui.say('u_slot_switch')
    switch_slot(ctx, adb, 'b')
    restart_maintenance(ctx, cable, serial)
    there = fire_os(adb)
    if there.now != 'b' or active_slot(adb) != 'b':
        raise Stop('u_slot_failed', 'u_slot_failed_todo', 'after the restart: %r' % (there,))


def check_update(path):
    """Stops unless path is a whole Fire OS 6 update for the Echo 2nd gen: every part of it reads with its checksum,
    and what it says about itself names that device and version. Looked at before anything on the Echo is deleted."""
    try:
        with zipfile.ZipFile(path) as z:
            broken = z.testzip()
            about = z.read(UPDATE_ABOUT) if UPDATE_ABOUT in z.namelist() else b''
    except BROKEN_ZIP as e:
        raise Stop('u_bad_file', 'u_bad_file_todo', '%s: %s' % (path, e))
    if broken:
        raise Stop('u_bad_file', 'u_bad_file_todo', '%s: %s is damaged' % (path, broken))
    said = pairs(about.decode('utf-8', 'replace'))
    if said.get('pre-device') != UPDATE_DEVICE or not said.get('post-build', '').startswith(UPDATE_BUILD):
        raise Stop('u_bad_file', 'u_not_six_todo', '%s: for %r, build %r'
                   % (path, said.get('pre-device'), said.get('post-build')))


def fetch_release(ctx):
    """What install.py takes from the release, downloaded and checked before anything on the Echo is deleted: an Echo
    must not be left without its data for a download that then fails. install.py finds the files where they are."""
    ctx.ui.say('u_download')
    published = update.Published(ctx.ui, ctx.release, ctx.work)
    published.rootfs()
    if not ctx.args.linux_61 and published.has_618():
        published.kernel_618()
    if published.rescue_files() is None:
        raise Stop('no_release', 'no_release_todo', 'the release lacks the files of Rescue Mode')
    published._fetch(lambda: published.release.asset(APKS_ASSET))
    published._fetch(lambda: reverboxlib.alpine(ctx.work))


def room_for_update(ctx, adb, path):
    """Stops unless the Fire OS update fits where it is put. Asked before the data is deleted, which only adds
    room."""
    lines = adb.sh(ROOM).splitlines()
    old = next((line[4:] for line in lines if line.startswith('old=')), '')
    fields = ' '.join(line for line in lines if not line.startswith('old=')).split()
    free = fields[-3] if len(fields) >= 5 else ''
    need = os.path.getsize(path) // 1024 + ROOM_SPARE_KB
    if not free.isdigit() or int(free) + (int(old) // 1024 if old.isdigit() else 0) < need:
        raise Stop('u_room_fire', 'retry_todo', 'free: %r KB, needed: %d KB' % (free, need))


def cut_short_marker(ctx, serial):
    """The file that says a change of Fire OS was started on this Echo and not finished."""
    return os.path.join(ctx.home, 'fireos-' + serial)


def update_fire_os(ctx, cable, serial, path):
    """Fire OS 6 into both places, as docs/install.md says. The Echo's data is deleted for it."""
    ui = ctx.ui
    adb = cable.device(serial)
    running = fire_os(adb).now or active_slot(adb)
    if running not in ('a', 'b'):
        raise Stop('u_slot_failed', 'u_slot_failed_todo', 'no slot can be read: %r' % running)
    other = 'a' if running == 'b' else 'b'  # an update is written to the place not in use
    marker = cut_short_marker(ctx, serial)
    os.makedirs(ctx.home, exist_ok=True)
    with open(marker, 'w') as f:
        f.write('Fire OS was being changed\n')

    def step(*words):
        out = adb.sh(' '.join(words))
        ctx.log.write('fire os: %s: %s' % (words[0], out))
        return out

    ui.say('u_fire_first')
    step('twrp wipe cache')
    step('twrp wipe data')
    adb.push(path, '/sdcard/update.zip')
    step('twrp install /sdcard/update.zip')
    ui.say('u_fire_second')
    switch_slot(ctx, adb, other)
    restart_maintenance(ctx, cable, serial)
    if fire_os(adb).now != other:
        raise Stop('u_slot_failed', 'u_slot_failed_todo', 'the Echo did not start from %s' % other)
    step('twrp install /sdcard/update.zip')
    there = fire_os(adb)
    if not there.six_in_both:
        raise Stop('u_fire_failed', 'u_fire_todo', 'after the update: %r' % (there,))
    os.remove(marker)
    ui.say('u_fire_done')


# ------------------------------------------------------------------------------------------ setting up

def ask_wifi(ctx, default):
    """(name, passphrase) of the network the Echo is to join, checked as install.py will check it."""
    ui = ctx.ui
    if ctx.args.yes:
        raise Stop('u_needs_you', 'u_needs_you_todo')
    while True:
        ssid = ui.read(ui.t('u_wifi_name_default', name=default) if default else ui.t('u_wifi_name'))
        if ssid is None or ssid == '0':
            raise Stop('cancelled_clean')
        ssid = ssid or default
        if not ssid:
            continue
        word = ui.secret(ui.t('u_wifi_password', name=ssid))
        if word is None:
            raise Stop('cancelled_clean')
        ctx.log.hide(word, '<password>')
        try:
            reverboxlib.wifi_conf(ssid, word)
        except (Fail, SystemExit):
            ui.say('u_wifi_bad')
            default = ssid
            continue
        return ssid, word


def node_name(name):
    """The name under which an Echo of this name is found on the network."""
    from install import node_slug  # here, so that only a setup loads the installer
    return node_slug(name)


def device_key(device):
    """What tells one Echo on the network from another of the same name."""
    return device.mac or device.address


def on_network():
    """The Echos that answer, each answer read by itself: net.browse goes by the name, and would make one Echo of two
    that have the same."""
    answers = net.ask_network(net.query(net.question(net.SERVICE, 12)), LOOK)
    return [device for answer in answers for device in net.echos([answer])]


def newly_there(node, before):
    """Whether an Echo of this name answers that did not answer before the installation: it is this one."""
    for _ in range(3):
        if any(d.node.lower() == node and device_key(d) not in before for d in on_network()):
            return True
    return False


def ask_name(ctx, taken):
    """The name for Home Assistant. taken: the names, as they are found on the network, that other devices have; the
    one suggested is free."""
    ui = ctx.ui
    free = next(n for n in ['Echo'] + ['Echo %d' % i for i in range(2, 100)] if node_name(n) not in taken)
    if free != 'Echo':
        ui.say('u_name_in_use', name=free)
    if ctx.args.yes:
        return free
    while True:
        name = ui.read(ui.t('u_name', name=free))
        if name is None:
            raise Stop('cancelled_clean')
        name = name or free
        if len(name) > 31:
            ui.say('u_name_long')
        elif node_name(name) in taken:
            ui.say('u_name_taken', name=name)
        else:
            return name


def unconfirmed_path(ctx, serial):
    """The file that says an installation's Wi-Fi has not been seen to work: 'started' or 'unseen', and the
    network's name."""
    return os.path.join(ctx.home, 'wifi-unconfirmed-' + serial)


def note_unconfirmed(ctx, serial, state, ssid=''):
    """state: 'started' before the install, 'unseen' after one that did not see the Echo, None once it was seen."""
    path = unconfirmed_path(ctx, serial)
    if state is None:
        if os.path.exists(path):
            os.remove(path)
        return
    os.makedirs(ctx.home, exist_ok=True)
    with open(path, 'w', encoding='utf-8') as f:
        f.write('%s\n%s\n' % (state, ssid))


def doubted_wifi(ctx, serial, on_echo):
    """The name of a network this computer gave the Echo, or had it keep, without ever seeing the Echo on it, else
    None. An installation that did not reach its end counts only once the network is stored on the Echo."""
    try:
        with open(unconfirmed_path(ctx, serial), encoding='utf-8') as f:
            state, ssid = (f.read().split('\n') + [''])[:2]
    except OSError:
        return None
    return ssid if state == 'unseen' or on_echo else None


def choose(ctx):
    """'mine', 'gift' or None."""
    ui = ctx.ui
    if ctx.args.for_someone_else:
        return 'gift'
    if ctx.args.yes:
        return 'mine'
    while True:
        ui.say()
        choice = ui.menu([('1', 'm_setup_now', {}), ('4', 'm_more', {}), ('0', 'm_quit', {})], default='1')
        if choice == '0':
            return None
        if choice == '1':
            return 'mine'
        ui.say()
        if ui.menu([('1', 'm_gift', {}), ('0', 'm_back', {})]) == '1':
            return 'gift'


def public_key(ctx):
    """The program's own SSH key, for install.py to put on the Echo, or None."""
    _, keygen = net.ssh_programs()
    if not keygen:
        return None
    try:
        key, _ = net.own_key(ctx.home, keygen)
    except OSError as e:
        ctx.log.write('no key: %s' % e)
        return None
    return key + '.pub'


def setup(ctx, serial=None):
    """Sets up the Echo on the cable: the whole way, from whatever it has. Returns the program's exit code."""
    ui, args = ctx.ui, ctx.args
    cable = Cable(ctx)
    for left in glob.glob(os.path.join(glob.escape(ctx.home), 'wifi-pass-*')):
        os.remove(left)  # of a run that was closed in the middle
    plugged = connect(ctx, cable, serial)
    if plugged is None:  # a dry run that got to a step which writes
        ui.say()
        ui.say('dry_run')
        return 0
    if serial and plugged.serial.upper() != serial.upper():
        raise Stop('wrong_serial', 'wrong_serial_todo')
    ctx.log.hide(plugged.serial, '<serial>')
    adb = cable.device(plugged.serial)
    there = fire_os(adb)
    installed = 'installed=y' in adb.sh(INSTALLED)
    marker = cut_short_marker(ctx, plugged.serial)
    cut = os.path.exists(marker)
    if cut and there.six_in_both:  # the change did finish: nothing to delete a second time
        cut = False
        if not args.dry_run:
            os.remove(marker)
    ui.say()
    ui.put('%-16s %s' % (ui.t('row_echo'), ui.t('v_fits_usb')), 1)
    state = ('v_fire_cut' if cut else 'v_fire_old_one' if there.old and installed else 'v_fire_old' if there.old
             else 'v_fire_half' if there.half else 'v_fire_fits' if there.current else 'v_fire_unknown')
    ui.put('%-16s %s' % ('Fire OS', ui.t(state)), 1)

    # Fire OS goes on again, deleting the data, by itself only where a change of it was cut short, or where a new
    # Echo still has the old one. Anything else is asked, and Enter leaves the Echo as it is.
    again = cut
    if not cut and (there.old or there.half):
        if there.old and not installed:
            again = True
        else:
            ui.say()
            ui.say('u_fire_odd_installed' if installed else 'u_fire_odd')
            again = not args.yes and ui.yes('u_fire_anyway', default=False)
    if not again:
        if there.old:
            raise Stop('u_fire_kept', 'u_fire_kept_todo')
        if not there.current:
            raise Stop('u_no_fireos', 'u_no_fireos_todo')
        if 'Fire OS 6' not in there.current:
            raise Stop('u_fire_other', 'u_no_fireos_todo', there.current)
    active = '' if again else active_slot(adb)
    switch = not again and not (there.now == 'b' and active == 'b')
    if switch and not there.six_in_both:
        place = (there.now if there.now != 'b' else active).upper() or '?'
        raise Stop('u_slot', 'u_slot_todo', 'not Fire OS 6 in both places: %r' % (there,), place=place,
                   guide=INSTALL_GUIDE)
    if args.dry_run and (again or switch):  # the installer would refuse the Echo as it is now
        ui.say()
        ui.say('u_dry_change' if again else 'u_dry_slot')
        ui.say('dry_run')
        return 0
    whom = choose(ctx)
    if whom is None:
        ui.say('bye')
        return 0

    update_file = None
    if again:
        ui.say()
        if cut or there.old:
            ui.say('u_fire_again' if cut else 'u_fire_needed')
        if args.yes:
            raise Stop('u_needs_you', 'u_needs_you_todo')
        update_file = get_file(ctx, (UPDATE_FILE,), FIREOS_PAGE, 'u_get_fire')
        check_update(update_file)
        fetch_release(ctx)
        room_for_update(ctx, adb, update_file)

    switches, secret = [], None
    ssid, used, node, before, twin = None, '', '', set(), False
    if whom == 'gift':
        switches.append('--for-someone-else')
    else:
        saved = pairs(adb.sh(SAVED))
        # What Fire OS saved goes with its data, which the newer one needs deleted.
        doubt = None if args.yes else doubted_wifi(ctx, plugged.serial, saved.get('own') == 'y')
        keep = saved.get('own') == 'y' and not again and doubt is None
        found = saved.get('wifi', '')
        ui.say()
        if doubt is not None:
            ui.say('u_wifi_doubt')
            ssid, secret = ask_wifi(ctx, doubt or found)
        elif not keep and not (found and not again and (args.yes or ui.yes('u_wifi_use', name=found))):
            # A network just turned down is not offered again; one that is only asked because its data goes, is.
            ssid, secret = ask_wifi(ctx, found if again else '')
        used = ssid or ('' if keep else found)
        others = on_network()
        taken = {d.node.lower() for d in others}
        before = {device_key(d) for d in others}
        if again or not (saved.get('name') and saved.get('key') == 'y'):
            name = ask_name(ctx, taken)
            switches += ['--name', name]
        else:
            name = saved['name']
        node = node_name(name)
        twin = node in taken  # another device answers to this name already
        key = public_key(ctx)
        if key:
            switches += ['--ssh-key', key]
    if args.linux_61:
        switches.append('--linux-61')
    if args.dry_run:
        switches.append('--dry-run')

    ui.say()
    if update_file:
        ui.say('u_plan_fire')
    ui.say('u_plan')
    if not args.yes and not args.dry_run and not ui.confirm():
        ui.say('cancelled_clean')
        return 0

    passfile = None
    try:
        with update.Writing(ui), Awake(ctx):
            ctx.writing = not args.dry_run
            if update_file:
                update_fire_os(ctx, cable, plugged.serial, update_file)
            if not args.dry_run:
                start_from_b(ctx, cable, plugged.serial)
                if whom == 'mine':
                    note_unconfirmed(ctx, plugged.serial, 'started', used)
            if secret is not None:
                passfile = os.path.join(ctx.home, 'wifi-pass-%d' % os.getpid())
                reverboxlib.write_private(passfile, secret)
                switches += ['--wifi', ssid, '--wifi-passphrase-file', passfile]
            ends = install(ctx, cable, plugged.serial, switches)
    finally:
        if passfile and os.path.exists(passfile):
            os.remove(passfile)
    ui.say()
    if args.dry_run:
        ui.say('dry_run')
        return 0
    if whom == 'mine':
        if twin and not ends.intersection(PROBLEMS) and not newly_there(node, before):
            ends = (ends - {'unchecked'}) | {'unseen', 'twin'}
        # An Echo that went away during the test of Rescue Mode was on the network before that: its Wi-Fi works.
        note_unconfirmed(ctx, plugged.serial, 'unseen' if 'unseen' in ends else None, used)
    return finished(ctx, plugged.serial, whom, ends)


def outcome(code, said, gift):
    """What the installer's end leaves to be said, as a set: 'gone' or 'stuck' (the Echo did not come back from the
    test of Rescue Mode, or stayed in it), 'unseen' (it was not seen on the network), 'unfinished' (Rescue Mode is not
    ready), 'unchecked' (a healthy start or the test was not seen; always so for a gift). Empty only when both were
    seen. None when the installer failed."""
    if code and 'INCOMPLETE' not in said:
        return None
    ends = set()
    if 'did not come back from it' in said:
        ends.add('gone')
    elif 'stayed in the rescue system' in said:
        ends.add('stuck')
    else:
        if 'INCOMPLETE' in said:
            ends.add('unfinished')
        if not gift and any(needle in said for needle in UNCONFIRMED):  # a gift has no network yet
            ends.add('unseen')
        elif gift or not all(needle in said for needle in PROVEN):
            ends.add('unchecked')
    return ends


def install(ctx, cable, serial, switches):
    """tools/install.py, its questions answered by switches. Returns what is left to be said (outcome)."""
    argv = [sys.executable, '-u', '-X', 'utf8', os.path.join(ctx.tool_scripts, 'install.py'), '--serial', serial,
            '--adb', cable.adb, '--backups', ctx.backups_of(serial), '--work', ctx.work, '--release', ctx.release]
    ctx.log.write('run: install.py %s' % ' '.join(s for s in switches if s.startswith('--')))
    ctx.ui.say()
    code, said = update.run_tool(ctx, 'install.py', argv + switches, PROGRESS)
    ends = outcome(code, said, '--for-someone-else' in switches)
    if ends is not None:
        return ends
    key = next((key for needle, key in FAILURES if needle in said), 'f_tool')
    raise Stop(key, 'retry_todo', 'install.py ended with %d' % code)


def finished(ctx, serial, whom, ends):
    """The last screen: done only when a healthy start and a passed test of Rescue Mode were seen; otherwise what is
    certain and what to look at. Returns the exit code."""
    ui = ctx.ui
    folder = os.path.join(ctx.backups_of(serial), serial)
    problem = next((end for end in PROBLEMS if end in ends), None)
    if problem:
        ui.say('u_' + problem)
        if 'twin' in ends:
            ui.say('u_twin')
        if 'unfinished' in ends:
            ui.say('u_rescue_missing')
    elif 'unfinished' in ends:
        ui.say('u_unfinished')
    elif 'unchecked' in ends:
        ui.say('u_sent_gift' if whom == 'gift' else 'u_unchecked')
    else:
        ui.say('u_done')
    if whom == 'gift':
        ui.say('u_done_gift', path=os.path.join(folder, 'rescue-password.txt'))
    else:
        key_file = os.path.join(folder, 'home-assistant.key')
        try:
            with open(key_file) as f:
                key = f.read().strip()
        except OSError:
            key = ''
        if key:
            ctx.log.hide(key, '<key>')
            ui.say('u_key_copied' if net.to_clipboard(key) else 'u_key_file', path=key_file)
        if problem:
            ui.say('u_once_up')
        ui.say('u_done_ha')
        if not problem and 'unchecked' in ends and 'unfinished' not in ends:
            ui.say('u_check_how')
    ui.say('u_keep', folder=folder)
    return 1 if problem else 0


texts({
    'm_setup': ('Neuen Echo mit dem USB-Kabel einrichten', 'Set up a new Echo with the USB cable'),
    'm_setup_again': ('Echo mit dem USB-Kabel einrichten (auch nach einem Abbruch)',
                      'Set up an Echo with the USB cable (also after it was cut short)'),
    'm_device_usb': ('Echo am USB-Kabel (Seriennummer endet auf …%(tail)s)',
                     'Echo on the USB cable (serial number ends in …%(tail)s)'),
    'm_restore': ('Die Einrichtung wurde unterbrochen (Stromausfall, Kabel gezogen): Echo wiederherstellen',
                  'The setup was cut short (power cut, cable pulled): restore the Echo'),
    'u_restore_found': ('Von diesem Echo liegt hier eine Sicherung. Wurde seine Einrichtung unterbrochen,\n'
                        'kann ich ihn daraus wiederherstellen.',
                        'There is a backup of this Echo here. Was its setup cut short, it can be restored\n'
                        'from that.'),
    'u_restore_ask': ('Jetzt wiederherstellen?', 'Restore it now?'),
    'u_minus': ('Zieh den Strom ab. Halte die Taste − (leiser) gedrückt und steck den Strom wieder ein.\n'
                'Lass los, wenn der Ring in Regenbogenfarben leuchtet.',
                'Unplug the power. Hold the − (quieter) button and plug the power in again.\n'
                'Let go once the ring shows rainbow colours.'),
    'u_no_backup': ('Von diesem Echo liegt keine Sicherung auf diesem Computer. Nichts wurde verändert.',
                    'There is no backup of this Echo on this computer. Nothing was changed.'),
    'u_no_backup_todo': ('Starte das Programm dort, wo du ihn eingerichtet hast (Ordner „backups“).',
                         'Start the program where you set it up (folder "backups").'),
    'u_restore_plan': ('Ich schreibe den gesicherten Wartungsmodus dieses Echos zurück. Das dauert eine Minute.\n'
                       'Danach geht die Einrichtung weiter.',
                       'The backed-up maintenance mode of this Echo is written back. That takes a minute.\n'
                       'The setup carries on after that.'),
    'u_restore_failed': ('Das Zurückschreiben hat nicht geklappt. Lass Kabel und Strom dran!',
                         'Writing it back did not work. Leave cable and power connected!'),
    'u_restore_todo': ('Starte das Programm noch einmal und wähle wieder „Echo wiederherstellen“.',
                       'Start the program again and choose "restore the Echo" once more.'),
    'u_restored': ('Zurückgeschrieben. Zieh jetzt den Strom ab, halte die Taste + gedrückt und steck ihn wieder ein.',
                   'Written back. Now unplug the power, hold the + button and plug it in again.'),
    'u_dry_unlock': ('Probelauf: Hier würde ich den Echo freischalten. Das tue ich im Probelauf nicht.',
                     'Dry run: the Echo would be unlocked here. A dry run does not do that.'),
    'u_dry_restore': ('Probelauf: Hier würde ich die Sicherung auf den Echo zurückschreiben. Das tue ich nicht.',
                      'Dry run: the backup would be written back to the Echo here. A dry run does not do that.'),
    'u_other_version': ('Die Datei %(name)s ist nicht erkennbar die Version %(version)s aus der Anleitung.',
                        'The file %(name)s is not recognisably version %(version)s named in the guide.'),
    'u_other_version_ask': ('Trotzdem benutzen?', 'Use it anyway?'),
    'm_setup_now': ('Reverbox auf diesem Echo einrichten', 'Set up Reverbox on this Echo'),
    'm_gift': ('Für jemand anderen einrichten (ohne WLAN und Namen)', 'Set up for someone else (no Wi-Fi, no name)'),
    'm_unlock': ('Diesen Echo zum ersten Mal freischalten', 'Unlock this Echo for the first time'),
    'm_unlocked': ('Er ist schon freigeschaltet: in den Wartungsmodus starten',
                   'It is unlocked already: start into maintenance mode'),
    'u_fetching': ('Für das USB-Kabel brauche ich ein kleines Programm von Google (etwa 10 MB). Ich hole es ...',
                   'For the USB cable a small program from Google is needed (about 10 MB). Fetching it ...'),
    'u_fetch_failed': ('Das Programm fürs USB-Kabel konnte nicht geholt werden.',
                       'The program for the USB cable could not be fetched.'),
    'u_fetch_todo': ('Prüfe deine Internetverbindung und starte das Programm noch einmal.',
                     'Check your internet connection and start the program again.'),
    'u_no_adb': ('Auf diesem Computer fehlt das Programm „adb“.', 'This computer lacks the program "adb".'),
    'u_no_adb_todo': ('Installiere die „Android platform-tools“ und starte das Programm noch einmal.',
                      'Install the "Android platform-tools" and start the program again.'),
    'u_stranger': ('Am USB-Kabel hängt ein anderes Gerät (%(what)s). Das fasse ich nicht an.',
                   'Another device is on the USB cable (%(what)s). It is left alone.'),
    'u_wire': ('ACHTUNG: Hier wird gelötet. Die Ersteinrichtung ist noch nicht am echten Gerät getestet.\n'
               'Ein Echo, auf dem Reverbox schon läuft, braucht kein Kabel: Er wird über WLAN aktualisiert.\n'
               '\n'
               'Schritt 1: Das USB-Kabel.\n'
               'Der Echo hat keinen USB-Anschluss außen: Er wird geöffnet, und drei Drähte werden angelötet.\n'
               'D+ an TP15, D- an TP14, Masse an TP13. Den roten Draht (5 V) NICHT anschließen.\n'
               'Aufschrauben mit Bildern: %(wiring)s\n'
               'Ganze Anleitung: %(guide)s\n'
               'Der Echo bekommt dabei Strom aus seinem eigenen Netzteil.',
               'WARNING: this takes soldering. The first setup is not yet tested on a real device.\n'
               'An Echo that already runs Reverbox needs no cable: it updates over Wi-Fi.\n'
               '\n'
               'Step 1: the USB cable.\n'
               'The Echo has no USB socket outside: it is opened and three wires are soldered on.\n'
               'D+ to TP15, D- to TP14, ground to TP13. Do NOT connect the red wire (5 V).\n'
               'Opening it, with pictures: %(wiring)s\n'
               'The whole guide: %(guide)s\n'
               'The Echo takes its power from its own power supply throughout.'),
    'u_enter_wired': ('Enter, wenn das Kabel steckt und der Echo Strom hat (0 beendet): ',
                      'Enter once the cable is in and the Echo has power (0 quits): '),
    'u_nothing_there': ('Ich sehe den Echo noch nicht am USB-Kabel. Das ist bei einem neuen Echo normal.',
                        'The Echo is not seen on the USB cable yet. For a new Echo that is normal.'),
    'u_unauthorized': ('Am Kabel ist ein Gerät, das diesen Computer nicht zulässt.',
                       'A device is on the cable that does not allow this computer.'),
    'u_to_maintenance': ('Ich starte den Echo in den Wartungsmodus ...', 'Starting the Echo into maintenance mode ...'),
    'u_not_unlocked': ('Er ist nicht in den Wartungsmodus gestartet: Er ist noch nicht freigeschaltet.',
                       'It did not start into maintenance mode: it is not unlocked yet.'),
    'u_plus': ('Zieh den Strom ab. Halte die Taste + gedrückt und steck den Strom wieder ein.\n'
               'Lass los, wenn der Ring weiß leuchtet.',
               'Unplug the power. Hold the + button and plug the power in again.\n'
               'Let go once the ring is white.'),
    'u_waiting': ('Ich warte auf den Echo und merke selbst, wenn er da ist. Strg+C beendet.',
                  'Waiting for the Echo; I notice by myself when it is there. Ctrl+C quits.'),
    'u_still_waiting': ('ich warte noch ...', 'still waiting ...'),
    'u_seen': ('Da ist er.', 'There it is.'),
    'u_not_seen': ('Der Echo hat sich nicht gemeldet.', 'The Echo did not show up.'),
    'u_not_seen_todo': ('Prüfe die drei Drähte und das Kabel und starte das Programm noch einmal.',
                        'Check the three wires and the cable, and start the program again.'),
    'u_needs_you': ('Für diesen Schritt musst du selbst dabei sein.', 'This step needs you.'),
    'u_needs_you_todo': ('Starte das Programm ohne --yes.', 'Start the program without --yes.'),
    'u_warning': ('Schritt 2: Freischalten.\n'
                  'WARNUNG: Das Freischalten nutzt eine Sicherheitslücke. Es kann den Echo unbrauchbar machen.\n'
                  'Nimm einen Echo, auf den du verzichten kannst. Während des Schreibens Kabel und Strom nie ziehen.\n'
                  'Das Freischalt-Programm ist nicht Teil von Reverbox.',
                  'Step 2: unlocking.\n'
                  'WARNING: unlocking uses a security hole. It can ruin the Echo.\n'
                  'Use one you can do without. Never pull the cable or the power while it writes.\n'
                  'The unlock program is not part of Reverbox.'),
    'u_unlock_ask': ('Soll ich den Echo freischalten?', 'Unlock the Echo?'),
    'u_page': ('Ich öffne: %(url)s', 'Opening: %(url)s'),
    'u_get_unlock': ('Lade dort die ZIP-Datei „amonet-radar“ herunter (dafür braucht es ein kostenloses XDA-Konto).',
                     'Download the ZIP "amonet-radar" there (it takes a free XDA account).'),
    'u_get_fire': ('Lade dort ein Fire OS 6 für den Echo 2 herunter (Datei „update-kindle-radar_puffin-….bin“).',
                   'Download a Fire OS 6 for the Echo 2 there (file "update-kindle-radar_puffin-….bin").'),
    'u_drag': ('Enter, wenn die Datei heruntergeladen ist, oder zieh sie in dieses Fenster (0 beendet): ',
               'Enter once it is downloaded, or drag it into this window (0 quits): '),
    'u_have_file': ('Ich nehme die heruntergeladene Datei %(name)s.', 'Using the downloaded file %(name)s.'),
    'u_not_there': ('Dort liegt die Datei noch nicht: %(folder)s', 'The file is not there yet: %(folder)s'),
    'u_bad_file': ('Diese Datei ist nicht die richtige.', 'That file is not the right one.'),
    'u_bad_file_todo': ('Lade sie noch einmal herunter und starte das Programm neu.',
                        'Download it again and start the program again.'),
    'u_not_six_todo': ('Gebraucht wird ein Fire OS 6 für den Echo 2 („radar_puffin“). Am Echo wurde nichts gelöscht.\n'
                       'Lade diese Datei herunter und starte das Programm neu.',
                       'It takes a Fire OS 6 for the Echo 2 ("radar_puffin"). Nothing on the Echo was deleted.\n'
                       'Download that file and start the program again.'),
    'u_room_fire': ('Auf dem Echo ist nicht sicher genug Platz für das Fire OS. Am Echo wurde nichts gelöscht.',
                    'The Echo does not surely have room for the Fire OS. Nothing on the Echo was deleted.'),
    'u_action_button': ('Zieh den Strom vom Echo ab. Halte die Taste mit dem Punkt gedrückt und steck den Strom wieder ein.\n'
                        'Der Ring wird blau, dann weiß. Dann drücke hier Enter.',
                        'Unplug the Echo. Hold the button with the dot and plug the power in again.\n'
                        'The ring turns blue, then white. Then press Enter here.'),
    'u_green': ('Bleibt der Ring minutenlang grün: Strom ziehen, Taste + halten, Strom wieder einstecken.',
                'Should the ring stay green for minutes: unplug, hold the + button, plug in again.'),
    'u_unlock_failed': ('Das Freischalten hat nicht geklappt.', 'Unlocking did not work.'),
    'u_unlock_todo': ('Lies Schritt 2 der Anleitung und starte das Programm noch einmal.',
                      'Read step 2 of the guide and start the program again.'),
    'v_fits_usb': ('2. Generation am USB-Kabel, passt', '2nd generation on the USB cable, fits'),
    'v_fire_fits': ('6, passt', '6, fits'),
    'v_fire_old': ('5, bekommt zuerst Fire OS 6', '5, gets Fire OS 6 first'),
    'v_fire_unknown': ('unbekannt', 'unknown'),
    'v_fire_old_one': ('5 auf einem der beiden Plätze', '5 in one of the two places'),
    'v_fire_half': ('auf einem der beiden Plätze leer oder unlesbar', 'one of the two places is empty or unreadable'),
    'v_fire_cut': ('unvollständig, Fire OS 6 wird neu aufgespielt', 'incomplete, Fire OS 6 goes on again'),
    'u_fire_odd_installed': (
        'Auf diesem Echo ist schon Reverbox. Einer der beiden Fire-OS-Plätze ist leer, unlesbar oder alt.\n'
        'Reverbox braucht das meist nicht. Ein neues Fire OS löscht Reverbox und alle Daten auf dem Echo.',
        'Reverbox is on this Echo already. One of its two places for Fire OS is empty, unreadable or old.\n'
        'Reverbox mostly does not need that. A new Fire OS deletes Reverbox and all data on the Echo.'),
    'u_fire_odd': ('Einer der beiden Fire-OS-Plätze ist leer oder unlesbar.\n'
                   'Fire OS 6 neu aufzuspielen löscht alle Daten auf dem Echo.',
                   'One of the two places for Fire OS is empty or unreadable.\n'
                   'Putting Fire OS 6 on again deletes all data on the Echo.'),
    'u_fire_anyway': ('Fire OS 6 trotzdem neu aufspielen?', 'Put Fire OS 6 on again all the same?'),
    'u_fire_kept': ('Ohne neues Fire OS geht es über das Kabel hier nicht weiter. Am Echo wurde nichts verändert.',
                    'Without a new Fire OS the cable way ends here. Nothing on the Echo was changed.'),
    'u_fire_kept_todo': ('Soll es doch neu drauf, starte das Programm noch einmal und antworte mit „j“.',
                         'Should it go on after all, start the program again and answer "y".'),
    'u_slot': ('Der Echo startet sein Fire OS von Platz %(place)s, und ein Fire OS 6 ist nicht auf beiden Plätzen zu\n'
               'lesen. Reverbox braucht Platz B. Am Echo wurde nichts verändert.',
               'The Echo starts its Fire OS from place %(place)s, and a Fire OS 6 cannot be read in both places.\n'
               'Reverbox needs place B. Nothing on the Echo was changed.'),
    'u_slot_todo': ('Spiele zuerst Fire OS 6 auf beide Plätze (Anleitung, „Coming from Fire OS 5“): %(guide)s',
                    'First put Fire OS 6 into both places (guide, "Coming from Fire OS 5"): %(guide)s'),
    'u_slot_switch': ('Ich stelle den Echo auf Platz B um und starte ihn neu ...',
                      'Switching the Echo to place B and restarting it ...'),
    'u_slot_failed': ('Der Echo ließ sich nicht sicher auf den richtigen Fire-OS-Platz umstellen.\n'
                      'Reverbox wurde nicht aufgespielt.',
                      'The Echo could not surely be switched to the right place for Fire OS.\n'
                      'Reverbox was not installed.'),
    'u_slot_failed_todo': (
        'Lass Kabel und Strom dran und starte das Programm noch einmal. Hilft das nicht, stelle von Hand um:\n'
        '„adb shell bcbtool set_active b“, dann „adb reboot recovery“, und starte das Programm wieder.',
        'Leave cable and power connected and start the program again. If that does not help, switch by hand:\n'
        '"adb shell bcbtool set_active b", then "adb reboot recovery", and start the program again.'),
    'u_dry_change': ('Probelauf: Hier würde ich zuerst Fire OS 6 aufspielen. Das tue ich nicht.',
                     'Dry run: Fire OS 6 would go on first here. A dry run does not do that.'),
    'u_dry_slot': ('Probelauf: Hier würde ich den Echo auf Fire-OS-Platz B umstellen. Das tue ich nicht.',
                   'Dry run: the Echo would be switched to place B for Fire OS here. A dry run does not do that.'),
    'u_no_fireos': ('Ich kann nicht lesen, welches Fire OS der Echo hat. Jetzt habe ich nichts verändert.',
                    'The Echo\'s Fire OS version cannot be read. Nothing was changed just now.'),
    'u_fire_other': ('Dieser Echo hat ein Fire OS, das ich nicht kenne. Jetzt habe ich nichts verändert.',
                     'This Echo has a Fire OS I do not know. Nothing was changed just now.'),
    'u_fire_again': ('Das Fire OS auf dem Echo ist unvollständig: Ein Wechsel wurde unterbrochen. Ich spiele es neu auf.',
                     'The Fire OS on the Echo is incomplete: a change of it was cut short. It goes on again.'),
    'u_no_fireos_todo': ('Melde das mit dem Protokoll im Projekt auf GitHub.',
                         'Report it, with the log, in the project on GitHub.'),
    'u_fire_needed': ('Der Echo braucht zuerst ein neueres Fire OS (Version 6).',
                      'The Echo needs a newer Fire OS (version 6) first.'),
    'u_plan_fire': ('Zuerst bekommt er Fire OS 6. Dabei werden die Daten auf dem Echo gelöscht.',
                    'It gets Fire OS 6 first. The data on the Echo is deleted for that.'),
    'u_fire_first': ('Fire OS 6 wird aufgespielt (1 von 2), das dauert ein paar Minuten ...',
                     'Installing Fire OS 6 (1 of 2); that takes a few minutes ...'),
    'u_fire_second': ('Fire OS 6, zweiter Durchgang (2 von 2) ...', 'Fire OS 6, second round (2 of 2) ...'),
    'u_fire_done': ('Fire OS 6 ist drauf.', 'Fire OS 6 is on.'),
    'u_fire_failed': ('Das neuere Fire OS ist nicht richtig angekommen. Reverbox wurde nicht aufgespielt.',
                      'The newer Fire OS did not arrive properly. Reverbox was not installed.'),
    'u_fire_todo': ('Lass Kabel und Strom dran und starte das Programm noch einmal.',
                    'Leave cable and power connected and start the program again.'),
    'u_wifi_use': ('Der Echo kennt das WLAN „%(name)s“. Soll er es benutzen?',
                   'The Echo knows the Wi-Fi "%(name)s". Use it?'),
    'u_wifi_name': ('Name deines WLANs: ', 'Name of your Wi-Fi: '),
    'u_wifi_name_default': ('Name deines WLANs [%(name)s]: ', 'Name of your Wi-Fi [%(name)s]: '),
    'u_wifi_password': ('WLAN-Passwort für „%(name)s“ (bleibt unsichtbar): ',
                        'Wi-Fi password for "%(name)s" (stays invisible): '),
    'u_wifi_bad': ('Das Passwort hat 8 bis 63 Zeichen. Bitte noch einmal.',
                   'The password has 8 to 63 characters. Please once more.'),
    'u_wifi_doubt': ('Beim letzten Mal habe ich den Echo nicht im WLAN gesehen. Gib das WLAN bitte noch einmal ein.',
                     'Last time the Echo was not seen on the network. Please enter the Wi-Fi once more.'),
    'u_name': ('Wie soll der Echo in Home Assistant heißen? [%(name)s]: ',
               'What should Home Assistant call it? [%(name)s]: '),
    'u_name_in_use': ('Im Netz gibt es schon einen „Echo“. Vorschlag für diesen: „%(name)s“.',
                      'There is an "Echo" on your network already. Suggested for this one: "%(name)s".'),
    'u_name_taken': ('Den Namen „%(name)s“ hat schon ein anderes Gerät im Netz. Bitte einen anderen.',
                     'Another device on your network has the name "%(name)s" already. Please choose another.'),
    'u_name_long': ('Höchstens 31 Zeichen, bitte.', 'At most 31 characters, please.'),
    'u_plan': ('Jetzt kommt Reverbox auf den Echo. Etwa 30 Minuten: zuerst Sicherungen, dann die Software.\n'
               'Bitte lass Strom und USB-Kabel dran.',
               'Now Reverbox goes onto the Echo. About 30 minutes: backups first, then the software.\n'
               'Please leave power and USB cable connected.'),
    'u_backup': ('Ich sichere die wichtigsten Teile des Echos (das Längste) ...',
                 'Backing up the important parts of the Echo (the longest step) ...'),
    'u_download': ('Ich lade Reverbox und prüfe es ...', 'Downloading Reverbox and checking it ...'),
    'u_write': ('Jetzt wird auf den Echo geschrieben. Kabel und Strom dran lassen!',
                'Writing to the Echo now. Leave cable and power connected!'),
    'u_system': ('Software wird aufgespielt ...', 'Installing the software ...'),
    'u_kernel': ('Neuer Kernel wird aufgespielt ...', 'Installing the new kernel ...'),
    'u_restart': ('Der Echo startet neu und testet sich. Das dauert bis zu 10 Minuten; lass ihn am Strom.\n'
                  'Bleibt er länger als fünf Minuten dunkel: Strom ziehen, Taste + halten und wieder einstecken.',
                  'The Echo restarts and tests itself. That takes up to 10 minutes; leave it powered.\n'
                  'Should it stay dark for more than five minutes: unplug, hold the + button and plug in again.'),
    'u_f_keep': ('Beim Schreiben auf den Echo ist etwas schiefgegangen. Lass Kabel und Strom dran!',
                 'Something went wrong while writing to the Echo. Leave cable and power connected!'),
    'u_f_cable': ('Die Verbindung über das USB-Kabel ist nicht zuverlässig.',
                  'The connection over the USB cable is not reliable.'),
    'u_f_other': ('Das Gerät am Kabel ist kein Echo 2. Generation. Ich fasse nichts an.',
                  'The device on the cable is not an Echo 2nd generation. Nothing is touched.'),
    'u_f_rescue': ('Der Rettungsmodus lässt sich auf diesem Echo nicht einrichten. Reverbox wurde nicht aufgespielt.',
                   'Rescue Mode cannot be set up on this Echo. Reverbox was not installed.'),
    'u_do_not_stop': ('Bitte nicht abbrechen: Der Echo wird gerade freigeschaltet. Strg+C hält das nicht an.\n'
                      'Lass Kabel und Strom dran und warte.',
                      'Please do not stop now: the Echo is being unlocked. Ctrl+C does not stop that.\n'
                      'Leave cable and power connected and wait.'),
    'u_done': ('Fertig.', 'Done.'),
    'u_unchecked': ('Aufgespielt: Die Software ist auf dem Echo, und er meldet sich im WLAN.\n'
                    'Ob er gesund läuft und der Rettungsmodus seinen Test bestanden hat, sehe ich von hier nicht.',
                    'Installed: the software is on the Echo, and it answers on your network.\n'
                    'Whether it runs well and Rescue Mode passed its test cannot be seen from here.'),
    'u_check_how': (
        'So prüfst du das: Lass den Echo zehn Minuten am Strom. Schalte dann in Home Assistant beim Echo den\n'
        'Schalter „SSH“ ein und starte dieses Programm noch einmal. Steht dort „Rettungsmodus bereit“,\n'
        'ist alles fertig.',
        'To check it: leave the Echo powered for ten minutes. Then switch "SSH" on for it in Home Assistant\n'
        'and start this program again. When it shows "Rescue Mode ready", all is done.'),
    'u_sent_gift': (
        'Aufgespielt. Ob der Echo gesund startet, kann ich hier nicht prüfen: Er hat noch kein WLAN, und der\n'
        'Rettungsmodus wird erst beim neuen Besitzer getestet.\n'
        'Schau jetzt auf den Ring: Nach etwa 45 Sekunden atmet er orange, dann pulsiert er türkis.\n'
        'Bleibt er dunkel: Strom ziehen, Taste + halten, Strom wieder einstecken.',
        'Installed. Whether the Echo starts well cannot be checked here: it has no Wi-Fi yet, and Rescue Mode\n'
        'is only tested at its new owner\'s.\n'
        'Look at the ring now: after about 45 seconds it breathes orange, then pulses teal.\n'
        'Should it stay dark: unplug, hold the + button, plug in again.'),
    'u_unfinished': (
        'Noch nicht fertig: Die Software ist aufgespielt, aber der Rettungsmodus ist noch nicht bereit.\n'
        'Starte das Programm später noch einmal und wähle „Rettungsmodus neu aufspielen“.',
        'Not done yet: the software is installed, but Rescue Mode is not ready yet.\n'
        'Start the program again later and choose "Install Rescue Mode again".'),
    'u_twin': ('Im Netz antwortet unter diesem Namen nur ein anderes Gerät.',
               'Only another device answers to this name on your network.'),
    'u_gone': ('Noch nicht fertig: Die Software ist aufgespielt, aber der Echo ist nach dem Test des Rettungsmodus\n'
               'nicht zurückgekommen.\n'
               'Zieh jetzt den Strom ab, halte die Taste + gedrückt und steck den Strom wieder ein.\n'
               'Dann läuft der Echo normal, aber ohne Rettungsmodus. Später: Programm starten und\n'
               '„Rettungsmodus neu aufspielen“ wählen.',
               'Not done yet: the software is installed, but the Echo did not come back from the test of\n'
               'Rescue Mode.\n'
               'Now unplug the power, hold the + button and plug the power in again.\n'
               'The Echo then runs as normal, but without Rescue Mode. Later: start the program and choose\n'
               '"Install Rescue Mode again".'),
    'u_stuck': ('Noch nicht fertig: Die Software ist aufgespielt, aber der Echo ist im Rettungsmodus geblieben.\n'
                'Zieh jetzt den Strom ab, halte die Taste + gedrückt und steck den Strom wieder ein.\n'
                'Dann läuft der Echo normal, aber ohne Rettungsmodus. Später: Programm starten und\n'
                '„Rettungsmodus neu aufspielen“ wählen.',
                'Not done yet: the software is installed, but the Echo stayed in Rescue Mode.\n'
                'Now unplug the power, hold the + button and plug the power in again.\n'
                'The Echo then runs as normal, but without Rescue Mode. Later: start the program and choose\n'
                '"Install Rescue Mode again".'),
    'u_unseen': ('Noch nicht fertig: Die Software ist aufgespielt, aber ich habe den Echo noch nicht im WLAN gesehen.\n'
                 'Lass ihn zehn Minuten am Strom. Bleibt er dunkel: Strom ziehen, Taste + halten, Strom wieder '
                 'einstecken.\n'
                 'Meldet er sich dann nicht, ist wahrscheinlich das WLAN-Passwort falsch. So gibst du es neu ein:\n'
                 'Lass das Kabel dran, starte das Programm noch einmal und wähle „Die Einrichtung wurde unterbrochen“.\n'
                 'Es fragt dann wieder nach dem WLAN.',
                 'Not done yet: the software is installed, but the Echo has not been seen on the network.\n'
                 'Leave it powered for ten minutes. Should it stay dark: unplug, hold the + button, plug in again.\n'
                 'If it still does not show up, the Wi-Fi password is probably wrong. To enter it again:\n'
                 'leave the cable connected, start the program again and choose "The setup was cut short".\n'
                 'It then asks for the Wi-Fi again.'),
    'u_rescue_missing': ('Der Rettungsmodus ist noch nicht bereit.', 'Rescue Mode is not ready yet.'),
    'u_once_up': ('Sobald er läuft:', 'Once it is running:'),
    'u_key_copied': ('Der Schlüssel für Home Assistant ist in der Zwischenablage. Er steht auch in %(path)s',
                     'The key for Home Assistant is in the clipboard. It is also in %(path)s'),
    'u_key_file': ('Der Schlüssel für Home Assistant steht in %(path)s', 'The key for Home Assistant is in %(path)s'),
    'u_done_ha': ('So kommt der Echo in Home Assistant:\n'
                  '1. Einstellungen -> Geräte & Dienste: Der Echo steht unter „Entdeckt“. Auf „Hinzufügen“ klicken.\n'
                  '2. Den Schlüssel einfügen (Strg+V).\n'
                  '3. Beim Gerät auf „Konfigurieren“ und „Aktionen erlauben“ einschalten.',
                  'Adding the Echo to Home Assistant:\n'
                  '1. Settings -> Devices & services: it shows up under "Discovered". Click "Add".\n'
                  '2. Paste the key (Ctrl+V).\n'
                  '3. On the device, click "Configure" and allow it to perform actions.'),
    'u_done_gift': ('Der neue Besitzer richtet ihn beim ersten Einschalten selbst ein. Lass ihn jetzt noch fünf Minuten am\n'
                    'Strom. Gib dem neuen Besitzer das Passwort für den Rettungsmodus: %(path)s',
                    'The new owner sets it up when switching it on. Leave it powered for five more minutes.\n'
                    'Give the new owner the Rescue Mode password: %(path)s'),
    'u_keep': ('Bitte bewahre den Ordner %(folder)s auf: Er ist dein Weg zurück. Nicht weitergeben.',
               'Please keep the folder %(folder)s: it is your way back. Keep it to yourself.'),
})
