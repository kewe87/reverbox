"""An Echo on the USB cable, for tools/reverbox.py: a new one that still has Amazon's system, or one that changes
over from another system. Guides through the cable and the unlock, notices by itself when a step is done, brings an
Echo on Fire OS 5 to Fire OS 6, and then hands over to tools/install.py with its questions answered.

Nothing that guards a write is done here: install.py checks the device, takes its backups and verifies what it writes.
An Android device that is not an Echo 2nd gen is named and never written to. The unlock program is not part of
Reverbox and not fetched by it: the page it is offered on is opened, and the file the user downloaded there is used.

On this computer: adb and fastboot, when it has none, come from Google's platform-tools package, in the version and
with the checksum written here, into the program's folder.
"""
import glob
import os
import shutil
import subprocess
import sys
import tempfile
import time
import webbrowser
import zipfile

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import reverbox_net as net  # noqa: E402
import reverbox_update as update  # noqa: E402
import reverboxlib  # noqa: E402
from image import board_from_product  # noqa: E402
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

# How long a step the user does by hand is waited for, how often it is looked, and how often the hint comes again.
WAIT, EVERY, HINT_EVERY = 20 * 60, 3, 60
# How long the Echo may take to start into its maintenance mode by itself.
RESTART_WAIT = 150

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

FIREOS_VERSIONS = (
    'B=/dev/block/platform/bootdevice/by-name; [ -e $B/system_a ] || for d in /dev/block/platform/*/by-name '
    '/dev/block/platform/*/*/by-name /dev/block/by-name; do [ -e $d/system_a ] && { B=$d; break; }; done; '
    'mkdir -p /tmp/t5sys; for s in a b; do mount -t ext4 -o ro $B/system_$s /tmp/t5sys 2>/dev/null && { '
    "echo \"$s=$(sed -n 's/^ro.build.version.name=//p' /tmp/t5sys/system/build.prop /tmp/t5sys/build.prop 2>/dev/null "
    '| head -n 1)"; umount /tmp/t5sys 2>/dev/null; }; done; '
    'echo "now=$(getprop ro.boot.slot_suffix)"; '
    "echo \"root=$(sed -n 's/^ro.build.version.name=//p' /system_root/system/build.prop 2>/dev/null)\""
)
SAVED = (
    'B=/dev/block/platform/bootdevice/by-name; [ -e $B/userdata ] || for d in /dev/block/platform/*/by-name '
    '/dev/block/platform/*/*/by-name /dev/block/by-name; do [ -e $d/userdata ] && { B=$d; break; }; done; '
    "grep -q ' /data ' /proc/mounts || mount -t ext4 $B/userdata /data; "
    'echo "wifi=$(sed -n "s/^[ \\t]*ssid=//p" /data/misc/wifi/wpa_supplicant.conf 2>/dev/null | head -1)"; '
    'echo "own=$(test -s /data/techo5-linux/wifi.conf && echo y)"; '
    'echo "name=$(cat /data/misc/echolocal/name 2>/dev/null)"; '
    'echo "key=$(test -s /data/misc/echolocal/psk && echo y)"'
)
SWITCH_SLOT = 's=$(bcbtool get_active); case $s in a) bcbtool set_active b;; b) bcbtool set_active a;; esac'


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

    def fetch(self):
        """Gets Google's package when adb is missing. Kept only with the checksum written here."""
        if self.adb:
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
        for found in self.scan():
            if found.echo is False:
                if found.serial not in self.strangers:
                    self.strangers.add(found.serial)
                    self.ctx.ui.say('u_stranger', what=found.what or '?')
            elif not self.ctx.args.serial or found.serial.upper() == self.ctx.args.serial.upper():
                out.append(found)
        return out

    def wait(self, kinds, hint, seconds=None):
        """Waits for an Echo of one of these kinds, saying every minute what to do meanwhile: it, or None."""
        ui = self.ctx.ui
        ui.say('u_waiting')
        started = hinted = time.time()
        while time.time() - started < (seconds or WAIT):
            for found in self.echos():
                if found.kind in kinds:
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

def connect(ctx, cable):
    """An Echo in its maintenance mode (TWRP), guiding there from wherever it is."""
    ui = ctx.ui
    cable.fetch()
    found = cable.echos()
    if not found:
        if ctx.args.yes:
            raise Stop('u_needs_you', 'u_needs_you_todo')
        ui.say()
        ui.say('u_wire', wiring=WIRING_GUIDE, guide=INSTALL_GUIDE)
        if ui.read(ui.t('u_enter_wired')) in (None, '0'):
            raise Stop('cancelled_clean')
        found = cable.echos()
    for _ in range(20):
        ready = [f for f in found if f.kind == 'maintenance']
        if ready:
            return ready[0]
        android = [f for f in found if f.kind == 'android']
        if android:
            ui.say('u_to_maintenance')
            cable.device(android[0].serial).reboot('recovery')
            again = cable.wait(('maintenance',), None, RESTART_WAIT)
            if again:
                return again
            ui.say('u_not_unlocked')
            unlock(ctx, cable)
        elif [f for f in found if f.kind == 'fastboot']:
            ui.say('u_plus')
            again = cable.wait(('maintenance',), 'u_plus')
            if again:
                return again
            raise Stop('u_not_seen', 'u_not_seen_todo')
        else:
            if ctx.args.yes:
                raise Stop('u_needs_you', 'u_needs_you_todo')
            ui.say()
            ui.say('u_unauthorized' if found else 'u_nothing_there')
            choice = ui.menu([('1', 'm_unlock', {}), ('2', 'm_unlocked', {}), ('3', 'm_again', {}), ('0', 'm_quit', {})],
                             default='3')
            if choice == '0':
                raise Stop('cancelled_clean')
            if choice == '1':
                unlock(ctx, cable)
            elif choice == '2':
                ui.say('u_plus')
                again = cable.wait(('maintenance',), 'u_plus')
                if again:
                    return again
        found = cable.echos()
    raise Stop('u_not_seen', 'u_not_seen_todo')


def unlock(ctx, cable):
    """Runs the unlock program the user downloaded. The only step that can ruin an Echo, so it is asked for."""
    ui = ctx.ui
    if ctx.args.yes:
        raise Stop('u_needs_you', 'u_needs_you_todo')
    ui.say()
    ui.say('u_warning')
    if not ui.yes('u_unlock_ask', default=False):
        raise Stop('cancelled_clean')
    package = get_file(ctx, ('*amonet*radar*.zip', '*radar*amonet*.zip'), UNLOCK_PAGE, 'u_get_unlock')
    os.makedirs(os.path.join(ctx.home, 'unlock'), exist_ok=True)
    into = tempfile.mkdtemp(dir=os.path.join(ctx.home, 'unlock'))
    try:
        unpack(package, into)
    except (Fail, OSError, zipfile.BadZipFile) as e:
        raise Stop('u_bad_file', 'u_bad_file_todo', str(e))
    script = 'fastbrick.ps1' if IS_WINDOWS else 'fastbrick.sh'
    scripts = sorted(glob.glob(os.path.join(glob.escape(into), '**', script), recursive=True), key=len)
    if not scripts:
        raise Stop('u_bad_file', 'u_bad_file_todo', 'no %s in %s' % (script, package))
    ui.say()
    ui.say('u_action_button')
    if not ui.confirm():
        raise Stop('cancelled_clean')
    command = (['powershell', '-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', scripts[0]] if IS_WINDOWS
               else ['sh', scripts[0]])
    ctx.log.write('unlock: %s' % ' '.join(command))
    ctx.writing = True  # from here on a stop must not say that nothing was changed
    try:
        # Its own words go to the window: it says what to do, and may ask. One Ctrl+C only warns; on Windows it
        # does not reach the program either.
        with update.Writing(ui):
            code = subprocess.call(command, cwd=os.path.dirname(scripts[0]),
                                   **(update.own_group() if IS_WINDOWS else {}))
    except OSError as e:
        raise Stop('u_unlock_failed', 'u_unlock_todo', str(e))
    ctx.log.write('unlock ended with %d' % code)
    ui.say()
    ui.say('u_green')
    if not cable.wait(('maintenance',), 'u_green'):
        raise Stop('u_unlock_failed', 'u_unlock_todo')


# ------------------------------------------------------------------------------------------ Fire OS

def fire_os(adb):
    """What the two places for Fire OS hold, and whether the Echo needs the newer one there."""
    said = pairs(adb.sh(FIREOS_VERSIONS))
    now = said.get('now', '').lstrip('_')
    current = said.get(now) or said.get('root') or ''
    versions = [v for v in (said.get('a'), said.get('b'), current) if v]
    return current, any('Fire OS 5' in v for v in versions)


def update_fire_os(ctx, cable, serial, path):
    """Fire OS 6 into both places, as docs/install.md says. The Echo's data is deleted for it."""
    ui = ctx.ui
    adb = cable.device(serial)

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
    step(SWITCH_SLOT)
    adb.reboot('recovery')
    started = time.time()
    while adb.state() == 'recovery' and time.time() - started < 30:
        time.sleep(1)
    if not cable.wait(('maintenance',), 'u_plus'):
        raise Stop('u_not_seen', 'u_not_seen_todo')
    step('twrp install /sdcard/update.zip')
    current, old = fire_os(adb)
    if old or 'Fire OS 6' not in current:
        raise Stop('u_fire_failed', 'u_fire_todo', 'after the update: %r' % (current,))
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
        if sys.stdin.isatty():
            import getpass
            word = getpass.getpass('  ' + ui.t('u_wifi_password', name=ssid))
        else:
            word = ui.read(ui.t('u_wifi_password', name=ssid))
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


def ask_name(ctx):
    ui = ctx.ui
    if ctx.args.yes:
        return 'Echo'
    while True:
        name = ui.read(ui.t('u_name'))
        if name is None:
            raise Stop('cancelled_clean')
        name = name or 'Echo'
        if len(name) <= 31:
            return name
        ui.say('u_name_long')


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
    plugged = connect(ctx, cable)
    if serial and plugged.serial.upper() != serial.upper():
        raise Stop('wrong_serial', 'wrong_serial_todo')
    ctx.log.hide(plugged.serial, '<serial>')
    adb = cable.device(plugged.serial)
    current, old = fire_os(adb)
    ui.say()
    ui.put('%-16s %s' % (ui.t('row_echo'), ui.t('v_fits_usb')), 1)
    ui.put('%-16s %s' % ('Fire OS', ui.t('v_fire_old' if old else 'v_fire_fits') if current else ui.t('v_fire_unknown')),
           1)
    if not current:
        raise Stop('u_no_fireos', 'u_no_fireos_todo')
    if not old and 'Fire OS 6' not in current:
        raise Stop('u_fire_other', 'u_no_fireos_todo', current)
    whom = choose(ctx)
    if whom is None:
        ui.say('bye')
        return 0

    update_file = None
    if old and not args.dry_run:
        ui.say()
        ui.say('u_fire_needed')
        if args.yes:
            raise Stop('u_needs_you', 'u_needs_you_todo')
        update_file = get_file(ctx, (UPDATE_FILE,), FIREOS_PAGE, 'u_get_fire')
        with open(update_file, 'rb') as f:
            if f.read(2) != b'PK':
                raise Stop('u_bad_file', 'u_bad_file_todo', '%s is no update package' % update_file)

    switches, secret = [], None
    if whom == 'gift':
        switches.append('--for-someone-else')
        ssid = None
    else:
        saved = pairs(adb.sh(SAVED))
        ssid = None
        # What Fire OS saved goes with its data, which the newer one needs deleted.
        keep = saved.get('own') == 'y' and not old
        found = saved.get('wifi', '')
        ui.say()
        if not keep and not (found and not old and (args.yes or ui.yes('u_wifi_use', name=found))):
            # A network just turned down is not offered again; one that is only asked because its data goes, is.
            ssid, secret = ask_wifi(ctx, found if old else '')
        if old or not (saved.get('name') and saved.get('key') == 'y'):
            switches += ['--name', ask_name(ctx)]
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
        with update.Writing(ui):
            ctx.writing = not args.dry_run
            if update_file:
                update_fire_os(ctx, cable, plugged.serial, update_file)
            if secret is not None:
                passfile = os.path.join(ctx.home, 'wifi-pass-%d' % os.getpid())
                reverboxlib.write_private(passfile, secret)
                switches += ['--wifi', ssid, '--wifi-passphrase-file', passfile]
            incomplete = install(ctx, cable, plugged.serial, switches)
    finally:
        if passfile and os.path.exists(passfile):
            os.remove(passfile)
    ui.say()
    if args.dry_run:
        ui.say('dry_run')
        return 0
    finished(ctx, plugged.serial, whom, incomplete)
    return 0


def install(ctx, cable, serial, switches):
    """tools/install.py, its questions answered by switches. Returns whether Rescue Mode was left unfinished."""
    argv = [sys.executable, '-u', '-X', 'utf8', os.path.join(ctx.tool_scripts, 'install.py'), '--serial', serial,
            '--adb', cable.adb, '--backups', ctx.backups_of(serial), '--work', ctx.work, '--release', ctx.release]
    ctx.log.write('run: install.py %s' % ' '.join(s for s in switches if s.startswith('--')))
    ctx.ui.say()
    code, said = update.run_tool(ctx, 'install.py', argv + switches, PROGRESS)
    if code == 0:
        return False
    if 'INCOMPLETE' in said:
        return True
    key = next((key for needle, key in FAILURES if needle in said), 'f_tool')
    raise Stop(key, 'retry_todo', 'install.py ended with %d' % code)


def finished(ctx, serial, whom, incomplete):
    ui = ctx.ui
    folder = os.path.join(ctx.backups_of(serial), serial)
    ui.say('u_done')
    if incomplete:
        ui.say('u_incomplete')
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
        ui.say('u_done_ha')
    ui.say('u_keep', folder=folder)


texts({
    'm_setup': ('Neuen Echo mit dem USB-Kabel einrichten', 'Set up a new Echo with the USB cable'),
    'm_device_usb': ('Echo am USB-Kabel', 'Echo on the USB cable'),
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
    'u_wire': ('Schritt 1: Das USB-Kabel.\n'
               'Der Echo hat keinen USB-Anschluss außen: Er wird geöffnet, und drei Drähte werden angelötet.\n'
               'D+ an TP15, D- an TP14, Masse an TP13. Den roten Draht (5 V) NICHT anschließen.\n'
               'Aufschrauben mit Bildern: %(wiring)s\n'
               'Ganze Anleitung: %(guide)s\n'
               'Der Echo bekommt dabei Strom aus seinem eigenen Netzteil.',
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
    'u_no_fireos': ('Ich kann nicht lesen, welches Fire OS der Echo hat. Nichts wurde verändert.',
                    'The Echo\'s Fire OS version cannot be read. Nothing was changed.'),
    'u_fire_other': ('Dieser Echo hat ein Fire OS, das ich nicht kenne. Nichts wurde verändert.',
                     'This Echo has a Fire OS I do not know. Nothing was changed.'),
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
    'u_name': ('Wie soll der Echo in Home Assistant heißen? [Echo]: ', 'What should Home Assistant call it? [Echo]: '),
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
    'u_restart': ('Der Echo startet neu und testet sich. Das dauert bis zu 10 Minuten; lass ihn am Strom.',
                  'The Echo restarts and tests itself. That takes up to 10 minutes; leave it powered.'),
    'u_f_keep': ('Beim Schreiben auf den Echo ist etwas schiefgegangen. Lass Kabel und Strom dran!',
                 'Something went wrong while writing to the Echo. Leave cable and power connected!'),
    'u_f_cable': ('Die Verbindung über das USB-Kabel ist nicht zuverlässig.',
                  'The connection over the USB cable is not reliable.'),
    'u_f_other': ('Das Gerät am Kabel ist kein Echo 2. Generation. Ich fasse nichts an.',
                  'The device on the cable is not an Echo 2nd generation. Nothing is touched.'),
    'u_f_rescue': ('Der Rettungsmodus lässt sich auf diesem Echo nicht einrichten. Nichts wurde verändert.',
                   'Rescue Mode cannot be set up on this Echo. Nothing was changed.'),
    'u_done': ('Fertig.', 'Done.'),
    'u_incomplete': ('Reverbox läuft, aber der Rettungsmodus ist noch nicht bereit. Starte das Programm später noch\n'
                     'einmal und wähle „Rettungsmodus neu aufspielen“.',
                     'Reverbox runs, but Rescue Mode is not ready yet. Start the program again later and choose\n'
                     '"Install Rescue Mode again".'),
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
