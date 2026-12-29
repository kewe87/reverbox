"""A running Reverbox over Wi-Fi, for tools/reverbox.py: what is on it, and what can be done to it.

Nothing that guards a write is done again here. The boot image and Rescue Mode go on through update-boot.py and
install-rescue.py, the backups through backup.py, as they are. The system itself goes on the way the Echo's own
update takes: the signed release's root filesystem, checked here and on the Echo, then `slotctl install`, a restart,
and the wait for a healthy start; slotctl keeps the old system until the new one has proved itself.
"""
import importlib.util
import json
import os
import queue
import re
import signal
import subprocess
import sys
import tempfile
import threading
import time
import zlib

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
from image import BOARD_TYPE_IDS, KERNEL_61_ASSETS, KERNEL_618_ASSETS, REPO, RESCUE_PROGRAM_ASSET, ROOTFS_KEYS  # noqa: E402
from image import config_in  # noqa: E402
import reverboxlib  # noqa: E402
from reverboxlib import IS_WINDOWS, Fail  # noqa: E402
from reverbox_ui import Stop, texts  # noqa: E402

_spec = importlib.util.spec_from_file_location('install_rescue', os.path.join(HERE, 'install-rescue.py'))
install_rescue = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(install_rescue)
build_rescue = install_rescue.build_rescue

BOARD = 'radar'
UPLOAD = '/store/techo5/reverbox-update.tar.gz'
P11 = '/dev/mmcblk0p11'
REBOOT = 'sync; (sleep 2; reboot) >/dev/null 2>&1 &'
# How long a start may take to count as healthy, and a start on trial to be kept.
HEALTHY_WAIT, COMMIT_WAIT = 10 * 60, 5 * 60
ROOM_TO_SPARE = 5 * 1024 * 1024

PROBE = r'''
val() { tr -d '\000\r' | head -n 1; }
echo type=$({ cat /proc/idme/device_type_id || cat /proc/device-tree/idme/device_type_id/value; } 2>/dev/null | val)
echo serial=$(''' + install_rescue.SERIAL + r''')
echo kernel=$(uname -r)
echo banner=$(val < /proc/version)
echo release=$(val < /etc/techo5-release)
echo booted=$(cat /run/techo5/slot 2>/dev/null)
echo active=$(cat /store/techo5/active 2>/dev/null)
echo state_a=$(cat /store/techo5/slots/a.state 2>/dev/null)
echo state_b=$(cat /store/techo5/slots/b.state 2>/dev/null)
echo release_a=$(cat /store/techo5/slots/a/etc/techo5-release 2>/dev/null | val)
echo release_b=$(cat /store/techo5/slots/b/etc/techo5-release 2>/dev/null | val)
echo fixed=$([ -e /store/techo5/rescue-fixed ] && echo y)
echo boot_id=$(cat /proc/sys/kernel/random/boot_id)
echo free=$(df -k /store 2>/dev/null | awk 'END { print $(NF-2) }')
echo switch=$(val < /store/techo5/reverbox-switch 2>/dev/null)
echo healthy=$(dd if=/dev/mmcblk0p8 bs=512 skip=14 count=1 2>/dev/null | tr -d '\000' | grep -q healthy && echo y)
echo end=yes
'''

# What a tool prints, and what that is on the screen. Each is text the tool really prints (test_reverbox_programm.py).
PROGRESS = (
    ('== backups to', 'p_backup'),
    ('== boot image', 'p_boot'),
    ('== Rescue Mode', 'p_rescue'),
    ('it is written and tested before anything else', 'p_rescue_write'),
    ('the unit restarts, tests the rescue system', 'p_rescue_test'),
    ('passed its test; the unit counts on it', 'p_rescue_ok'),
    ('== flashing', 'p_flash'),
    ('rebooting into the new image', 'p_restart'),
)
# Why a tool stopped, from what it said.
FAILURES = (
    ('did not pass its test', 'f_rescue_test'),
    ('did not report the test of the rescue system', 'f_rescue_test'),
    ('has not reported itself healthy', 'f_young'),
    ('put the previous one back', 'f_rolled_back'),
    ('did not report a healthy boot', 'f_no_start'),
    ('too old to test a rescue system', 'f_too_old'),
    ('another unit answers', 'f_other'),
    ('KB free', 'f_room'),
    ('no saved TWRP copy', 'f_no_twrp'),
)


def version_of(text):
    """(2026, 12, 3) of 'reverbox v2026.12.3 (0123abc)' or 'v2026.12.3', or () when there is none."""
    m = re.search(r'\d+(?:\.\d+)+', text or '')
    return tuple(int(n) for n in m.group(0).split('.')) if m else ()


def dotted(version):
    return '.'.join(str(n) for n in version) if version else '?'


def own_group():
    """A process of its own group gets no Ctrl-C from this window."""
    return {'creationflags': subprocess.CREATE_NEW_PROCESS_GROUP} if IS_WINDOWS else {'start_new_session': True}


def run_tool(ctx, name, argv, progress=PROGRESS):
    """Runs a tool to its end, out of this window's Ctrl-C: (exit code, what it said). What it says goes to the log;
    the screen gets the sentence of progress whose words a line has, and now and then that it is still at work."""
    lines, said = queue.Queue(), []
    proc = subprocess.Popen(argv, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.STDOUT,
                            **own_group())

    def read():
        for raw in proc.stdout:
            lines.put(raw.decode('utf-8', 'replace').rstrip('\r\n'))
        lines.put(None)

    threading.Thread(target=read, daemon=True).start()
    started = told = time.time()
    try:
        while True:
            try:
                line = lines.get(timeout=1)
            except queue.Empty:
                if time.time() - told >= 60:
                    told = time.time()
                    ctx.ui.say('still_working', 2, minutes=int((told - started) / 60))
                continue
            if line is None:
                break
            said.append(line)
            ctx.log.write('%s: %s' % (name, line))
            for needle, key in progress:
                if needle in line:
                    ctx.ui.say(key, 2)
                    told = time.time()
                    break
        proc.wait()
    finally:
        if proc.poll() is None:
            proc.kill()
            proc.wait()
        proc.stdout.close()
    return proc.returncode, '\n'.join(said)


class Writing:
    """While something is written to the Echo: one Ctrl-C only warns, a second one stops."""

    def __init__(self, ui):
        self.ui, self.pressed, self.old = ui, 0, None

    def pressed_once(self, *_):
        self.pressed += 1
        if self.pressed > 1:
            raise KeyboardInterrupt
        self.ui.say('do_not_stop')

    def __enter__(self):
        if threading.current_thread() is threading.main_thread():
            self.old = signal.signal(signal.SIGINT, self.pressed_once)
        return self

    def __exit__(self, *_):
        if self.old is not None:
            signal.signal(signal.SIGINT, self.old)


class Published:
    """The release everything comes from: its signed list, and files downloaded and checked against it."""

    def __init__(self, ui, tag, work):
        self.ui = ui
        try:
            with ui.quiet():
                self.release = reverboxlib.Release(REPO, tag, work)
        except Fail as e:
            raise Stop('no_release', 'no_release_todo', str(e))
        self.version = version_of(self.release.version)

    def _fetch(self, get):
        try:
            with self.ui.quiet():
                return get()
        except (Fail, OSError) as e:
            raise Stop('download_failed', 'download_failed_todo', str(e))

    def rootfs(self):
        """(path of the downloaded and checked system, its sha256)."""
        entry = (self.release.manifest.get('rootfs') or {}).get(ROOTFS_KEYS[BOARD]) or {}
        path = self._fetch(lambda: self.release.rootfs(ROOTFS_KEYS[BOARD]))
        return path, entry['sha256']

    def has_618(self):
        return bool(self.release.signed(KERNEL_618_ASSETS[BOARD]))

    def kernel_618(self):
        return self._fetch(lambda: self.release.asset(KERNEL_618_ASSETS[BOARD]))

    def rescue_files(self):
        names = KERNEL_61_ASSETS[BOARD], RESCUE_PROGRAM_ASSET
        if not all(self.release.signed(n) for n in names):
            return None
        return tuple(self._fetch(lambda n=n: self.release.asset(n)) for n in names)


def verified_manifest(raw, sig):
    """A release's list of files, believed only with the release key's signature on it."""
    reverboxlib.verify_manifest(raw, sig, REPO)
    return json.loads(raw.decode('utf-8'))


def same_kernel(banner, path):
    """Whether the kernel that says banner is the one in the file path; None when the file cannot be read that far."""
    with open(path, 'rb') as f:
        data = f.read()
    at = data.find(b'\x1f\x8b\x08')
    if at >= 0:
        try:
            unpacked = zlib.decompressobj(31).decompress(data[at:])
        except zlib.error:
            unpacked = b''
        if b'Linux version ' in unpacked:
            return banner.strip().encode('utf-8') in unpacked
    header = re.search(rb'^# Linux/\S+ (\d+\.\d+\.\d+) ', config_in(data) or b'', re.M)
    if not header:
        return None
    return re.search(r'Linux version %s\b' % re.escape(header.group(1).decode()), banner) is not None


class Echo:
    """One running Echo over SSH: what it is, and what is done to it. ctx is reverbox.py's Run."""

    def __init__(self, ctx, address, info):
        self.ctx, self.address, self.info = ctx, address, info

    # -------------------------------------------------------------------------------- reading

    @staticmethod
    def parse(out):
        kv = dict(line.split('=', 1) for line in out.splitlines() if '=' in line)
        return kv if kv.get('end') == 'yes' else None

    def refresh(self):
        code, out, err = self.ctx.ssh.run(self.address, PROBE)
        info = self.parse(out)
        if info is None:
            self.ctx.log.write('probe failed: %s %s' % (code, err or out))
            raise Stop('lost', 'lost_todo', err or out)
        self.info = info
        return info

    @property
    def serial(self):
        return self.info.get('serial', '')

    @property
    def radar(self):
        return BOARD_TYPE_IDS.get(self.info.get('type', '')) == BOARD

    @property
    def is_reverbox(self):
        return self.info.get('release', '').lower().startswith('reverbox')

    @property
    def series(self):
        return '.'.join(self.info.get('kernel', '').split('.')[:2])

    def rescue_state(self, published):
        """'ready', 'outdated' or 'missing'."""
        if self.info.get('fixed') != 'y':
            return 'missing'
        files = published.rescue_files()
        if not files:
            return 'ready'
        os.makedirs(self.ctx.work, exist_ok=True)
        with tempfile.TemporaryDirectory(dir=self.ctx.work) as tmp:  # the image holds the rescue password
            image = os.path.join(tmp, 'boot_b.img')
            with open(image, 'wb') as f:
                r = subprocess.run(self.ctx.ssh.command(self.address) + ['cat ' + P11], stdin=subprocess.DEVNULL,
                                   stdout=f, stderr=subprocess.DEVNULL, timeout=600)
            if r.returncode != 0:
                raise Stop('lost', 'lost_todo', 'reading the second boot partition failed')
            try:
                with self.ctx.ui.quiet():
                    kernel, inside = build_rescue.read_image(image)
            except Fail as e:
                self.ctx.log.write('the rescue system cannot be read: %s' % e)
                return 'outdated'
        with open(files[0], 'rb') as f:
            want_kernel = f.read()
        with open(files[1], 'rb') as f:
            want_program = f.read()
        with open(os.path.join(HERE, 'linux', 'init-rescue'), 'rb') as f:
            want_init = f.read().replace(b'\r\n', b'\n')
        same = (kernel == want_kernel and inside.get('usr/local/bin/techo5-rescue', (0, b''))[1] == want_program
                and inside.get('init', (0, b''))[1] == want_init)
        return 'ready' if same else 'outdated'

    def assess(self, published):
        """What of this Echo is behind the release: a dict for the status card and the menu."""
        current = version_of(self.info.get('release'))
        newest = published.version
        software_old = not current or current < newest
        if published.has_618():
            kernel_old = self.series != '6.18' or same_kernel(self.info.get('banner', ''), published.kernel_618()) is False
            kernel_new = '6.18'
        else:
            kernel_old, kernel_new = self.series not in ('6.1', '6.18'), '6.1'
        return dict(current=current, newest=newest, software_old=software_old, kernel_old=kernel_old,
                    kernel_new=kernel_new, rescue=self.rescue_state(published), pending=self.ctx.is_pending(self.serial))

    # -------------------------------------------------------------------------------- tools

    def tool(self, name, *args):
        """Runs one of the tools on this Echo. Its own words go to the log; the screen says where it is."""
        argv = [sys.executable, '-u', '-X', 'utf8', os.path.join(self.ctx.tool_scripts, name)] + list(args)
        argv += ['--address', self.address, '--backups', self.ctx.backups_of(self.serial), '--ssh', self.ctx.ssh.exe]
        for option in self.ctx.ssh.options(for_tools=True):
            argv += ['--ssh-option', option]
        self.ctx.log.write('run: %s %s' % (name, ' '.join(args)))
        code, text = run_tool(self.ctx, name, argv)
        if code != 0:
            key = next((key for needle, key in FAILURES if needle in text), 'f_tool')
            raise Stop(key, 'retry_todo', '%s ended with %d' % (name, code))

    def backup(self):
        self.tool('backup.py', '--serial', self.serial)

    def make_sure_of_backup(self):
        """Without the Echo's own backup nothing that replaces its boot images is started."""
        if os.path.exists(os.path.join(self.ctx.backups_of(self.serial), self.serial, 'recovery.img')):
            return
        self.ctx.ui.say('backup_first', 2)
        self.backup()

    def boot_image(self, *args):
        self.tool('update-boot.py', '--serial', self.serial, '--release', self.ctx.release, '--work', self.ctx.work, *args)

    def rescue(self, force):
        args = ['ensure', '--serial', self.serial, '--release', self.ctx.release, '--work', self.ctx.work]
        self.tool('install-rescue.py', *(args + (['--force'] if force else [])))

    # -------------------------------------------------------------------------------- the system

    def guarded(self, command):
        """command, run only where the Echo still is the one that was looked at."""
        return install_rescue.on_unit(self.serial, [('', command, None)])[0][1]

    def on_echo(self, command, stdin=None, timeout=120, key='f_tool'):
        code, out, err = self.ctx.ssh.run(self.address, self.guarded(command), stdin=stdin, timeout=timeout,
                                          **own_group())
        self.ctx.log.write('echo: %s -> %d %s %s' % (command.split('\n')[0][:80], code, out, err))
        if code != 0:
            said = out + err
            key = next((k for needle, k in FAILURES if needle in said), key)
            raise Stop(key, 'retry_todo', said)
        return out

    def state(self, slot):
        return self.info.get('state_' + slot, '')

    def wait_until(self, test, seconds, every=10):
        """Asks the Echo every few seconds until test(info) says something, or returns None when the time is up."""
        deadline, told = time.time() + seconds, time.time()
        while time.time() < deadline:
            time.sleep(every)
            _, out, _ = self.ctx.ssh.run(self.address, PROBE, timeout=30, **own_group())
            info = self.parse(out)
            if info is not None:
                said = test(info)
                if said is not None:
                    self.info = info
                    return said
            if time.time() - told >= 60:
                told = time.time()
                self.ctx.ui.say('still_waiting', 2)
        return None

    def settle(self):
        """Before the other system is written over: what runs now has to have proved itself, and an update that was
        written and not started yet is started first."""
        booted, active = self.info.get('booted'), self.info.get('active')
        if booted not in ('a', 'b'):
            raise Stop('not_stable', 'not_stable_todo', 'no system slot is booted')
        if active != booted and self.state(active).startswith('trial'):
            self.ctx.ui.say('finish_pending', 2)
            before = self.info.get('boot_id')
            self.on_echo(REBOOT)
            if self.wait_until(lambda i: True if i.get('boot_id') != before else None, HEALTHY_WAIT) is None:
                raise Stop('f_no_start', 'retry_todo')
            booted = self.info.get('booted')
        if self.state(booted).startswith('trial'):
            self.ctx.ui.say('wait_settle', 2)
            if self.wait_until(lambda i: True if i.get('state_' + booted) == 'good' else None, COMMIT_WAIT) is None:
                raise Stop('not_stable', 'not_stable_todo', 'the running system was not committed')

    def install_software(self, published, again=True):
        """The release's system into the Echo's spare place, then a restart into it and the wait for a healthy
        start. The settings stay where they are. again False: not when it turns out to run by now."""
        ui = self.ctx.ui
        ui.say('download_software', 2, version=dotted(published.version))
        path, want = published.rootfs()
        self.settle()
        if not again and version_of(self.info.get('release')) >= published.version:
            ui.say('software_on', 2, version=dotted(version_of(self.info.get('release'))))
            return
        self.on_echo('rm -f %s; sync' % UPLOAD)
        free = self.refresh().get('free', '')
        if not free.isdigit() or int(free) * 1024 < os.path.getsize(path) + ROOM_TO_SPARE:
            raise Stop('f_room', 'retry_todo', 'free: %s KB' % free)
        ui.say('sending_software', 2)
        try:
            with open(path, 'rb') as f:
                self.on_echo('cat > %s && sync' % UPLOAD, stdin=f, timeout=1800, key='f_send')
            got = self.on_echo('sha256sum < %s' % UPLOAD).split(' ')[0]
            if got != want:
                raise Stop('f_send', 'retry_todo', 'sha256 on the Echo is %s, wanted %s' % (got, want))
            ui.say('unpacking_software', 2)
            said = self.on_echo('slotctl install %s; rc=$?; rm -f %s; sync; exit $rc' % (UPLOAD, UPLOAD),
                                timeout=1800, key='f_unpack')
        except Stop:
            self.ctx.ssh.run(self.address, self.guarded('rm -f %s; sync' % UPLOAD), timeout=60)
            raise
        m = re.search(r'^slotctl: slot ([ab]): ', said, re.M)
        if not m:
            raise Stop('f_unpack', 'retry_todo', said)
        target, before = m.group(1), self.info.get('boot_id')
        ui.say('p_restart', 2)
        self.on_echo(REBOOT)

        def started(info):
            if info.get('boot_id') == before:
                return None
            if info.get('booted') != target:
                return 'back'
            return 'ok' if info.get('state_' + target) == 'good' else None

        how = self.wait_until(started, HEALTHY_WAIT)
        if how == 'back':
            raise Stop('f_rolled_back', 'retry_todo', 'the Echo went back to the previous system')
        if how is None:
            raise Stop('f_no_start', 'no_start_todo')
        ui.say('software_on', 2, version=dotted(version_of(self.info.get('release'))))

    # -------------------------------------------------------------------------------- the actions

    def update_all(self, published, found):
        """System, then boot image (which brings Rescue Mode along) or Rescue Mode alone, whichever is behind."""
        if found['software_old'] or found['kernel_old'] or found['pending'] or found['rescue'] != 'ready':
            self.make_sure_of_backup()
        if found['software_old']:
            # A new release may bring a new boot image too: noted, so that a run cut short still writes it.
            self.ctx.set_pending(self.serial, True)
            self.install_software(published, again=False)
        if found['software_old'] or found['kernel_old'] or found['pending']:
            self.boot_image()
        elif found['rescue'] != 'ready':
            self.rescue(False)
        self.ctx.set_pending(self.serial, False)


class Pending:
    """Which Echos still wait for their boot image after their system was updated."""

    def __init__(self, path):
        self.path = path

    def load(self):
        try:
            with open(self.path, encoding='utf-8') as f:
                got = json.load(f)
        except (OSError, ValueError):
            return []
        return got if isinstance(got, list) else []

    def has(self, serial):
        return serial in self.load()

    def set(self, serial, waiting):
        now = [s for s in self.load() if s != serial] + ([serial] if waiting else [])
        os.makedirs(os.path.dirname(self.path), exist_ok=True)
        with open(self.path, 'w', encoding='utf-8') as f:
            json.dump(now, f)


texts({
    'do_not_stop': ('Bitte nicht abbrechen: Es wird gerade auf den Echo geschrieben. Nochmal Strg+C bricht trotzdem ab.',
                    'Please do not stop now: the Echo is being written. Ctrl+C once more stops all the same.'),
    'still_working': ('noch dabei (%(minutes)d Minuten) ...', 'still working (%(minutes)d minutes) ...'),
    'still_waiting': ('ich warte noch auf den Echo ...', 'still waiting for the Echo ...'),
    'p_backup': ('Sicherung des Echos auf diesen Computer ...', 'Backing up the Echo to this computer ...'),
    'p_boot': ('Die neue Grundlage (Kernel) wird vorbereitet ...', 'Preparing the new base (kernel) ...'),
    'p_rescue': ('Der Rettungsmodus wird geprüft ...', 'Checking Rescue Mode ...'),
    'p_rescue_write': ('Der Rettungsmodus wird aufgespielt ...', 'Writing Rescue Mode ...'),
    'p_rescue_test': ('Der Echo testet den Rettungsmodus und startet dabei neu: etwa 8 Minuten.',
                      'The Echo tests Rescue Mode and restarts for it: about 8 minutes.'),
    'p_rescue_ok': ('Rettungsmodus: Test bestanden.', 'Rescue Mode: test passed.'),
    'p_flash': ('Die neue Grundlage wird übertragen ...', 'Sending the new base ...'),
    'p_restart': ('Der Echo startet neu. Ich warte, bis er wieder gesund läuft ...',
                  'The Echo restarts. Waiting until it runs well again ...'),
    'backup_first': ('Zuerst sichere ich den Echo auf diesen Computer.', 'First the Echo is backed up to this computer.'),
    'download_software': ('Lade Reverbox %(version)s herunter und prüfe es ...',
                          'Downloading and checking Reverbox %(version)s ...'),
    'sending_software': ('Übertrage die Software zum Echo ...', 'Sending the software to the Echo ...'),
    'unpacking_software': ('Der Echo packt die Software aus (etwa 2 Minuten) ...',
                           'The Echo unpacks the software (about 2 minutes) ...'),
    'software_on': ('Reverbox %(version)s läuft.', 'Reverbox %(version)s is running.'),
    'finish_pending': ('Ein begonnenes Update wird zuerst abgeschlossen ...', 'Finishing an update that was started ...'),
    'wait_settle': ('Der Echo ist gerade erst gestartet; ich warte, bis er stabil läuft ...',
                    'The Echo only just started; waiting until it runs steadily ...'),
    'f_tool': ('Ein Schritt hat nicht geklappt.', 'A step did not work.'),
    'f_rescue_test': ('Der Test des Rettungsmodus ist nicht bestanden. Der Kernel wurde nicht geändert.',
                      'The test of Rescue Mode did not pass. The kernel was not changed.'),
    'f_young': ('Der Echo läuft noch nicht lange genug stabil.', 'The Echo has not been running steadily for long enough.'),
    'f_rolled_back': ('Die neue Fassung ist nicht gestartet; der Echo läuft wieder mit der vorherigen.',
                      'The new version did not start; the Echo runs the previous one again.'),
    'f_no_start': ('Der Echo hat sich nach dem Neustart nicht gesund gemeldet.',
                   'The Echo did not report a healthy start.'),
    'f_too_old': ('Die Software auf dem Echo ist zu alt für diesen Schritt.',
                  "The Echo's software is too old for this step."),
    'f_other': ('Unter dieser Adresse antwortet inzwischen ein anderes Gerät. Nichts wurde darauf geschrieben.',
                'Another device answers at this address now. Nothing was written to it.'),
    'f_room': ('Auf dem Echo ist zu wenig Platz.', 'There is not enough room on the Echo.'),
    'f_no_twrp': ('Die Sicherung auf dem Echo fehlt, die für diesen Schritt nötig ist.',
                  'The Echo lacks the saved copy this step needs.'),
    'f_send': ('Die Übertragung zum Echo ist nicht vollständig angekommen.', 'The transfer to the Echo did not arrive whole.'),
    'f_unpack': ('Der Echo konnte die Software nicht auspacken. Er läuft mit der bisherigen weiter.',
                 'The Echo could not unpack the software. It keeps running the one it had.'),
    'retry_todo': ('Lass den Echo am Strom und starte das Programm noch einmal; es macht dort weiter.',
                   'Leave the Echo powered and start the program again; it carries on from there.'),
    'no_start_todo': ('Warte zehn Minuten, lass ihn am Strom und starte das Programm noch einmal. Er kehrt von selbst zur '
                      'vorherigen Fassung zurück, wenn die neue nicht läuft.',
                      'Wait ten minutes with it powered, then start the program again. It goes back to the previous version '
                      'by itself if the new one does not run.'),
    'not_stable': ('Das System auf dem Echo läuft noch nicht stabil.', "The Echo's system is not running steadily yet."),
    'not_stable_todo': ('Warte fünf Minuten und starte das Programm noch einmal.',
                        'Wait five minutes and start the program again.'),
    'lost': ('Die Verbindung zum Echo ist abgerissen.', 'The connection to the Echo was lost.'),
    'lost_todo': ('Prüfe Strom und WLAN und starte das Programm noch einmal.',
                  'Check its power and the Wi-Fi, then start the program again.'),
    'no_release': ('Die neueste Version konnte nicht von GitHub geholt oder nicht geprüft werden.',
                   'The newest version could not be fetched from GitHub, or did not check out.'),
    'no_release_todo': ('Prüfe die Internetverbindung dieses Computers und starte das Programm noch einmal.',
                        "Check this computer's internet connection and start the program again."),
    'download_failed': ('Ein Download ist nicht richtig angekommen. Nichts davon wird verwendet.',
                        'A download did not arrive as it should. Nothing of it is used.'),
    'download_failed_todo': ('Starte das Programm noch einmal. Ein Virenscanner oder Proxy kann Downloads verändern.',
                             'Start the program again. A virus scanner or proxy can change downloads.'),
})
