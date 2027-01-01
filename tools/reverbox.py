#!/usr/bin/env python3
"""The one program for Reverbox on an Echo 2nd gen: find the Echo, say what is on it, and do what is asked from a
menu. An Echo Show on the USB cable is handled by reverbox_show.py. Started by double click with Reverbox.cmd
(Windows) or with reverbox.sh (macOS, Linux), or directly:

    python3 tools/reverbox.py
    python3 tools/reverbox.py --update --yes --address <address>
    python3 tools/reverbox.py --setup

It first asks for the language, German or English (not with --language, --yes or REVERBOX_LANG set).

With nothing given it asks what to do. The switches take the same ways as the menu: --update (everything that is behind),
--reinstall (the software again), --reinstall-rescue (Rescue Mode again), --linux-61 (back to Linux 6.1), --backup.
--setup sets up the Echo on the USB cable (a new one, or one with another system); --for-someone-else without asking
for Wi-Fi or name.

An Echo that started into Rescue Mode is repaired through the page it serves instead (reverbox_rescue.py). One with
TECHO5 Dot on it is changed to Reverbox over Wi-Fi (reverbox_switch.py). A new one, over the USB cable, is set up by
reverbox_usb.py.

The work is done by the tools beside it, with their own checks: update-boot.py, install-rescue.py, backup.py, and
for the system the signed release's root filesystem through the Echo's own slotctl (reverbox_update.py). On this
computer it keeps, in a folder of its own, an SSH key, the host keys it has seen, downloads and a log without
passwords, keys or serial numbers.
"""
import argparse
import glob
import os
import shlex
import sys
import threading
import time
import traceback

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import reverbox_net as net  # noqa: E402
import reverbox_rescue as rescue  # noqa: E402
import reverbox_show as shows  # noqa: E402
import reverbox_switch as switch  # noqa: E402
import reverbox_update as update  # noqa: E402
import reverbox_usb as usb  # noqa: E402
import reverbox_wifi as wifi  # noqa: E402
from reverbox_ui import UI, Log, Stop, texts  # noqa: E402
from reverboxlib import IS_MACOS, IS_WINDOWS, Fail  # noqa: E402

# How long it waits for SSH to start working while somebody is in Home Assistant, and between two tries.
SSH_WAIT, SSH_WAIT_UNATTENDED, SSH_EVERY = 30 * 60, 10 * 60, 5


def home_dir():
    """The program's own folder on this computer."""
    if os.environ.get('REVERBOX_HOME'):
        return os.path.abspath(os.environ['REVERBOX_HOME'])
    if IS_WINDOWS:
        base = os.environ.get('LOCALAPPDATA') or os.path.expanduser('~')
        return os.path.join(base, 'Reverbox')
    if IS_MACOS:
        return os.path.expanduser('~/Library/Application Support/Reverbox')
    return os.path.join(os.environ.get('XDG_DATA_HOME') or os.path.expanduser('~/.local/share'), 'reverbox')


class Run:
    """What one start of the program works with."""

    def __init__(self, args):
        self.args = args
        self.home = home_dir()
        tools = HERE
        self.starter = os.path.abspath(os.environ.get('REVERBOX_STARTER_DIR') or os.path.dirname(tools))
        # A copy of the repository (the tools beside the starter) keeps backups and downloads where it always has;
        # the tools the starter fetched by itself keep them in the program's folder, where they last.
        inside = os.path.normcase(tools) == os.path.normcase(os.path.join(self.starter, 'tools'))
        base = self.starter if inside else self.home
        self.backups = os.path.abspath(os.environ.get('REVERBOX_BACKUPS') or os.path.join(base, 'backups'))
        self.work = os.path.abspath(os.environ.get('REVERBOX_WORK') or os.path.join(base, 'build' if inside else 'work'))
        self.tool_scripts = os.environ.get('REVERBOX_TOOLS') or HERE
        self.release = args.release
        stamp = time.strftime('%Y%m%d-%H%M%S')
        logs = os.path.join(self.home, 'logs')
        self.log = Log(os.path.join(logs, 'reverbox-%s.log' % stamp))
        for old in sorted(glob.glob(os.path.join(glob.escape(logs), 'reverbox-*.log')))[:-20]:
            try:
                os.remove(old)
            except OSError:
                pass
        self.ui = UI(self.log, args.language)
        self.pending = update.Pending(os.path.join(self.home, 'pending.json'))
        self.ssh = None
        self.writing = False
        self.cable = None  # usb.Cable, once it has been looked at
        self.show = False  # an Echo Show is what this run is about
        self.running = set()  # the Wi-Fi addresses of the Echos seen running

    def backups_of(self, serial):
        """The folder of backup folders that has this Echo's: the usual one, one beside the starter, or the
        program's own; the usual one when none has."""
        for folder in (self.backups, os.path.join(self.starter, 'backups'), os.path.join(self.home, 'backups')):
            if os.path.exists(os.path.join(folder, serial, 'recovery.img')):
                return folder
        return self.backups

    def is_pending(self, serial):
        return self.pending.has(serial)

    def set_pending(self, serial, waiting):
        self.pending.set(serial, waiting)


# ------------------------------------------------------------------------------------------ finding

def wifi_only(args):
    """A switch that only a running Echo can do."""
    return bool(args.update or args.reinstall or args.reinstall_rescue or args.backup)


def on_the_cable(ctx):
    """What may be an Echo on the USB cable, as far as this computer can look without fetching anything."""
    if wifi_only(ctx.args) or ctx.args.linux_61:
        return []
    try:
        if ctx.cable is None:
            ctx.cable = usb.Cable(ctx)
        return [f for f in ctx.cable.echos() if f.kind != 'unauthorized']
    except Exception:  # what looks at the cable never ends the search on the network
        ctx.log.write(traceback.format_exc())
        return []


def look(ctx):
    """(the Echos that run, the Echos in Rescue Mode, those on the cable). Other Echo models are named and left
    alone."""
    rescued = []

    def seek():
        try:
            rescued.extend(rescue.detect())
        except Exception:  # what looks for Rescue Mode never ends the search for running Echos
            ctx.log.write(traceback.format_exc())
    beside = threading.Thread(target=seek, daemon=True)
    beside.start()
    plugged = on_the_cable(ctx)
    found = net.browse()
    beside.join()
    for other in found:
        if other.board != 'radar':
            ctx.ui.say('other_echo', name=other.name)
    running = [d for d in found if d.board == 'radar' and d.address]
    ctx.running = {d.mac.replace(':', '').upper() for d in running}
    return running, rescued, plugged


def find(ctx):
    """The Echo to work on (net.Device, rescue.Found for one in Rescue Mode, usb.Plugged for one on the cable), or
    None when the user gives up."""
    ui, args = ctx.ui, ctx.args
    if args.setup:
        return usb.Plugged(None, 'new')
    if args.address:
        ui.say('looking')
        for device in net.browse():
            if device.address == args.address:
                return device
        if not net.reachable(args.address) and rescue.rescue_page(args.address):
            return rescue.Found('ap' if args.address == rescue.ap_address() else 'home', args.address)
        return net.Device('', '', args.address, net.API_PORT, '', 'radar')
    if not (wifi_only(args) or args.linux_61):
        if shows.show_only(ctx):
            return shows.Show()
        show = shows.on_the_cable(ctx)
        if show:
            return show
        if shows.left_unfinished(ctx):
            return shows.Show()
    while True:
        ui.say('looking')
        running, rescued, plugged = look(ctx)
        found = running + rescued + plugged
        if len(found) == 1:
            return found[0]
        if found:
            return pick(ctx, found)
        ui.say()
        ui.say('none_found')
        if args.yes:
            raise Stop('none_found_short', 'none_found_todo')
        in_the_air = rescue.search(ctx)
        if in_the_air:
            return in_the_air
        choice = ui.menu(nothing_menu(ctx), default='1')
        if choice == '0':
            return None
        if choice == '2':
            address = ui.read(ui.t('type_address'))
            if address:
                return net.Device('', '', address, net.API_PORT, '', 'radar')
        if choice == '3':
            return rescue.Found('hand')
        if choice == '4':
            return usb.Plugged(None, 'new')
        if choice == '5':
            return shows.Show()


def nothing_menu(ctx):
    return [('1', 'm_again', {}), ('2', 'm_address', {}), ('3', 'm_rescue_hand', {}),
            ('4', 'm_setup_again' if usb.backups_for(ctx) else 'm_setup', {}), ('5', 'm_show', {}),
            ('0', 'm_quit', {})]


def pick(ctx, devices):
    ui = ctx.ui
    if ctx.args.yes:
        raise Stop('several', 'several_todo')
    ui.say()
    ui.say('several')
    entries = [(str(i), 'm_device_rescue' if isinstance(d, rescue.Found) else
                'm_device_usb' if isinstance(d, usb.Plugged) else 'm_device',
                dict(name=getattr(d, 'name', ''), address=d.address,
                     tail=usb.tail(ctx, d.serial) if isinstance(d, usb.Plugged) else ''))
               for i, d in enumerate(devices, 1)]
    choice = ui.menu(entries + [('0', 'm_quit', {})])
    return None if choice == '0' else devices[int(choice) - 1]


# ------------------------------------------------------------------------------------------ getting in

def connect(ctx, device):
    """SSH to the Echo, waiting while the user switches it on in Home Assistant: an update.Echo."""
    ui = ctx.ui
    exe, keygen = net.ssh_programs()
    if not exe or not keygen:
        raise Stop('no_ssh', 'no_ssh_todo')
    alias = 'echo-' + (device.mac.replace(':', '').lower() or device.address)
    ctx.ssh = net.Ssh(exe, ctx.home, alias)
    try:
        key, public = net.own_key(ctx.home, keygen)
    except OSError as e:
        raise Stop('no_key', 'no_key_todo', str(e), folder=ctx.home)
    shown, waited = None, time.time()
    told = waited
    limit = SSH_WAIT_UNATTENDED if ctx.args.yes else SSH_WAIT
    while True:
        # The program's own key first, then whatever this computer's ssh would use by itself.
        for identity in (key, None):
            ctx.ssh.identity = identity
            code, out, err = ctx.ssh.run(device.address, update.PROBE, timeout=40)
            cause = net.why_not(code, err, device.address, device.port)
            if cause != 'denied':
                break
        if cause == 'ok':
            info = update.Echo.parse(out)
            if info is None:
                raise Stop('lost', 'lost_todo', '%d %s %s' % (code, out, err))
            ctx.log.hide(info.get('serial', ''), '<serial>')
            if shown:
                ui.say('ssh_works')
            return update.Echo(ctx, device.address, info)
        ctx.log.write('ssh: %s: %s' % (cause, err))
        if cause == 'hostkey':
            ui.say()
            ui.say('hostkey')
            if ctx.args.yes or not ui.yes('hostkey_ask', default=False):
                raise Stop('hostkey_stop', 'hostkey_todo')
            net.forget_host(ctx.ssh.known, alias, keygen)
            continue
        if cause != shown:
            if not shown:
                ui.say('version_unknown', name=device.name or ui.t('your_echo'))
            shown = cause
            guide(ctx, device, cause, public)
        now = time.time()
        if now - waited >= limit:
            raise Stop('ssh_gave_up', 'retry_todo')
        if now - told >= 30:
            ui.say('ssh_waiting')
            told = now
        time.sleep(SSH_EVERY)


def guide(ctx, device, cause, public):
    """At most three steps for Home Assistant, for the way SSH did not work."""
    ui = ctx.ui
    name = device.name or ui.t('your_echo')
    node = device.node.replace('-', '_') if device.node else ui.t('node_unknown')
    ui.say()
    if cause == 'unreachable':
        ui.say('unreachable', name=name, address=device.address)
        ui.say('unreachable_steps', 1)
    else:
        ui.say('ssh_off' if cause == 'off' else 'ssh_denied', name=name)
        copied = net.to_clipboard(public)
        ui.say('ssh_step_switch', 1, name=name)
        ui.say('ssh_step_action', 1, node=node)
        ui.say('ssh_step_paste' if copied else 'ssh_step_type', 1)
        if not copied:
            print('     ' + public, flush=True)
        ui.say('ssh_replaces', 1)
        ui.say('ssh_key_file', 1, path=os.path.join(ctx.home, 'id_ed25519.pub'))
    ui.say()
    ui.say('ssh_checking')


# ------------------------------------------------------------------------------------------ the card and the menu

def card(ctx, echo, device, found):
    ui = ctx.ui
    rows = [('row_echo', ui.t('v_fits', name=device.name or ui.t('your_echo')))]
    software = update.dotted(found['current'])
    if found['software_old']:
        software = ui.t('v_newer', now=software, new=update.dotted(found['newest']))
    rows.append(('row_software', 'Reverbox ' + software))
    kernel = 'Linux ' + (echo.series or '?')
    if found['kernel_old'] and echo.series != found['kernel_new']:
        kernel = ui.t('v_newer', now=kernel, new=found['kernel_new'])
    elif found['kernel_old']:
        kernel = ui.t('v_newer_build', now=kernel)
    rows.append(('row_kernel', kernel))
    rows.append(('row_rescue', ui.t('v_rescue_' + found['rescue'])))
    ui.say()
    for label, value in rows:
        ui.put('%-16s %s' % (ui.t(label), value), 1)
    ui.say()
    if behind(found):
        ui.say('v_update_there')
    else:
        ui.say('v_all_current')


def behind(found):
    return bool(found['software_old'] or found['kernel_old'] or found['pending'] or found['rescue'] != 'ready')


def choose(ctx, echo, found):
    """What is to be done: 'update', 'reinstall', 'rescue', 'linux61', 'backup' or None."""
    ui, args = ctx.ui, ctx.args
    for asked, action in ((args.update, 'update'), (args.reinstall, 'reinstall'), (args.reinstall_rescue, 'rescue'),
                          (args.linux_61, 'linux61'), (args.backup, 'backup')):
        if asked:
            return action
    if args.yes:
        return 'update' if behind(found) else None
    while True:
        ui.say()
        entries = [('1', 'm_update', {})] if behind(found) else []
        entries += [('2', 'm_reinstall', {}), ('3', 'm_rescue', {}), ('4', 'm_more', {}), ('0', 'm_quit', {})]
        choice = ui.menu(entries, default='1' if behind(found) else '0')
        if choice != '4':
            return {'1': 'update', '2': 'reinstall', '3': 'rescue'}.get(choice)
        action = more(ctx, echo)
        if action:
            return action


def more(ctx, echo):
    ui = ctx.ui
    ui.say()
    entries = [('1', 'm_linux61', {})] if echo.series == '6.18' else []
    entries += [('2', 'm_backup', {}), ('0', 'm_back', {})]
    return {'1': 'linux61', '2': 'backup'}.get(ui.menu(entries))


def plan(ctx, echo, found, action):
    """What happens and how long it takes, in a sentence or two."""
    ui = ctx.ui
    if action == 'update':
        steps, minutes = [], 0
        if found['software_old']:
            steps.append(ui.t('s_software', version=update.dotted(found['newest'])))
            minutes += 5
        boot = found['software_old'] or found['kernel_old'] or found['pending']
        if found['rescue'] != 'ready':
            steps.append(ui.t('s_rescue'))
            minutes += 10
        if boot:
            steps.append(ui.t('s_kernel', version=found['kernel_new']))
            minutes += 6
        ui.say('plan_update', steps=', '.join(steps), minutes=max(minutes, 5))
    elif action == 'reinstall':
        if found['current'] > found['newest']:
            ui.say('plan_older', now=update.dotted(found['current']), new=update.dotted(found['newest']))
        ui.say('plan_reinstall', version=update.dotted(found['newest']))
    elif action == 'rescue':
        ui.say('plan_rescue')
    elif action == 'linux61':
        ui.say('plan_linux61')


def act(ctx, echo, published, found, action):
    ctx.writing = action != 'backup'
    if action == 'backup':
        echo.backup()
        return
    with update.Writing(ctx.ui):
        if action == 'update':
            echo.update_all(published, found)
        elif action == 'reinstall':
            echo.install_software(published)
        elif action == 'rescue':
            echo.make_sure_of_backup()
            echo.rescue(True)
        elif action == 'linux61':
            echo.make_sure_of_backup()
            echo.boot_image('--linux-61')
            ctx.set_pending(echo.serial, False)


# ------------------------------------------------------------------------------------------ one run

def tidy_wifi(ctx):
    """A run that was closed while this computer was on an Echo's Wi-Fi: back to where it was."""
    if not os.path.exists(os.path.join(ctx.home, 'wifi-return.json')):
        return
    computer = wifi.backend(ctx.home)
    if computer:
        name, back = computer.leave()
        if name:
            ctx.ui.say('wifi_back' if back else 'wifi_not_back', name=name)


def run(ctx):
    ui = ctx.ui
    tidy_wifi(ctx)
    device = find(ctx)
    if device is None:
        ui.say('bye')
        return 0
    if isinstance(device, shows.Show):
        return shows.run(ctx, device)
    if isinstance(device, usb.Plugged):
        if wifi_only(ctx.args):
            raise Stop('needs_running', 'needs_running_todo')
        return usb.setup(ctx, device.serial)
    if isinstance(device, rescue.Found):
        if ctx.args.reinstall_rescue or ctx.args.linux_61 or ctx.args.backup:
            raise Stop('not_in_rescue', 'not_in_rescue_todo')
        return rescue.repair(ctx, device, ctx.running)
    if device.name:
        ui.say('found_one', name=device.name)
    echo = connect(ctx, device)
    if not echo.radar:
        raise Stop('wrong_device', 'wrong_device_todo', kind=echo.info.get('type') or '?')
    if ctx.args.serial and ctx.args.serial.upper() != echo.serial.upper():
        raise Stop('wrong_serial', 'wrong_serial_todo')
    if not echo.serial:
        raise Stop('no_serial', 'retry_todo')
    if not echo.is_reverbox:
        return switch_over(ctx, echo)
    if echo.info.get('switch') and not ctx.args.backup:  # a change from TECHO5 Dot that was not finished
        finished = switch.resume(ctx, echo)
        if finished is not None:
            return finished
    ui.say('checking')
    published = update.Published(ui, ctx.release, ctx.work)
    found = echo.assess(published)
    ctx.log.write('found: %r' % (found,))
    card(ctx, echo, device, found)
    action = choose(ctx, echo, found)
    if action is None:
        ui.say('bye')
        return 0
    if action == 'update' and not behind(found):
        ui.say('v_all_current')
        return 0
    if action == 'linux61' and echo.series == '6.1':
        ui.say('already_61')
        return 0
    if action != 'backup':
        ui.say()
        plan(ctx, echo, found, action)
    if ctx.args.dry_run:
        ui.say('dry_run')
        return 0
    if action != 'backup' and not ctx.args.yes and not ui.confirm():
        ui.say('cancelled_clean')
        return 0
    act(ctx, echo, published, found, action)
    ui.say()
    ui.say('done_backup' if action == 'backup' else 'done', folder=ctx.backups_of(echo.serial))
    ui.say('ssh_off_again')
    return 0


def switch_over(ctx, echo):
    """An Echo with another system (TECHO5 Dot) is changed to Reverbox over Wi-Fi, only when somebody says so."""
    ctx.ui.say()
    ctx.ui.say('other_system')
    if ctx.args.yes or wifi_only(ctx.args) or ctx.args.linux_61:
        raise Stop('not_reverbox_stop', 'not_reverbox_todo')
    return switch.start(ctx, echo)


def split_command_line(line):
    """The words of what was typed after Reverbox.cmd, split as Windows splits them."""
    if not IS_WINDOWS:
        return shlex.split(line)
    import ctypes
    from ctypes import wintypes
    split = ctypes.windll.shell32.CommandLineToArgvW
    split.restype = ctypes.POINTER(wintypes.LPWSTR)
    split.argtypes = [wintypes.LPCWSTR, ctypes.POINTER(ctypes.c_int)]
    count = ctypes.c_int()
    words = split('x ' + line, ctypes.byref(count))
    try:
        return [words[i] for i in range(1, count.value)]
    finally:
        ctypes.windll.kernel32.LocalFree(words)


def arguments(argv):
    ap = argparse.ArgumentParser(prog='Reverbox', description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    what = ap.add_mutually_exclusive_group()
    what.add_argument('--update', action='store_true', help='everything that is behind: system, Rescue Mode, kernel')
    what.add_argument('--reinstall', action='store_true', help='the software again; settings stay')
    what.add_argument('--reinstall-rescue', action='store_true', help='Rescue Mode again, with its test')
    what.add_argument('--backup', action='store_true', help='only take a backup of the Echo')
    what.add_argument('--setup', action='store_true', help='set up the Echo on the USB cable')
    ap.add_argument('--linux-61', action='store_true',
                    help='back to Linux 6.1; with --setup: set up with Linux 6.1')
    ap.add_argument('--for-someone-else', action='store_true',
                    help='with the USB cable: no Wi-Fi or name is asked for; the new owner sets the Echo up')
    ap.add_argument('--address',help="the Echo's address on your network, instead of looking for it")
    ap.add_argument('--serial', help="go on only when the Echo has this serial number")
    ap.add_argument('--release', default='latest', help='a release tag (vX.Y.Z), or latest')
    ap.add_argument('--yes', action='store_true', help='ask nothing: take what Enter would')
    ap.add_argument('--language', choices=('de', 'en'), help='the language, instead of asking for it')
    ap.add_argument('--dry-run', action='store_true', help='look and say what would be done; write nothing to the Echo')
    args = ap.parse_args(argv)
    for other in ('update', 'reinstall', 'reinstall_rescue', 'backup'):
        if args.linux_61 and getattr(args, other):
            ap.error('argument --linux-61: not allowed with argument --%s' % other.replace('_', '-'))
    return args


def main(argv=None):
    if argv is None:
        argv = sys.argv[1:] or split_command_line(os.environ.get('REVERBOX_ARGS', ''))
    args = arguments(argv)
    ctx = Run(args)
    ui = ctx.ui
    ctx.log.write('Reverbox program: python %s on %s, console %s/%s' % (
        sys.version.split()[0], sys.platform, sys.stdin.isatty(), sys.stdout.isatty()))
    try:
        if not (args.language or args.yes or os.environ.get('REVERBOX_LANG')):
            ui.ask_language()
        # For whatever reads the setting itself, here or in a tool started from here.
        os.environ['REVERBOX_LANG'] = ui.language
        ui.title('title')
        return run(ctx)
    except Stop as e:
        ctx.log.write('stopped: %s %s' % (e.what, e.detail))
        if ctx.show and shows.after_writing(ctx, e):
            return 1
        ui.say()
        ui.say(e.what, **e.values)
        if e.todo:
            ui.say(e.todo, **e.values)
    except KeyboardInterrupt:
        if ctx.show and shows.interrupted(ctx):
            return 130
        ui.say()
        ui.say('cancelled_writing' if ctx.writing else 'cancelled_clean')
        return 130
    except Exception as e:  # said in a sentence on the screen; the rest is in the log
        ctx.log.write(traceback.format_exc())
        ui.say()
        ui.say('f_tool' if isinstance(e, Fail) else 'broke')
        ui.say('retry_todo')
    ui.say('see_log', path=ctx.log.path)
    return 1


texts({
    'title': ('Reverbox: einrichten und aktualisieren', 'Reverbox: set up and update'),
    'looking': ('Ich suche deinen Echo im WLAN ...', 'Looking for your Echo on the network ...'),
    'your_echo': ('dein Echo', 'your Echo'),
    'found_one': ('Gefunden: Echo „%(name)s“.', 'Found: Echo "%(name)s".'),
    'other_echo': ('Außerdem gefunden: „%(name)s“, ein anderes Echo-Modell. Den fasse ich nicht an.',
                   'Also found: "%(name)s", another Echo model. It is left alone.'),
    'none_found': ('Keinen Echo gefunden.\nIst er am Strom und im selben WLAN wie dieser Computer (nicht im Gastnetz)?\n'
                   'Nach dem Einstecken braucht er etwa eine Minute.',
                   'No Echo found.\nIs it powered and on the same network as this computer (not the guest network)?\n'
                   'After plugging in it needs about a minute.'),
    'none_found_short': ('Keinen Echo gefunden.', 'No Echo found.'),
    'none_found_todo': ('Gib seine Adresse mit --address an.', 'Give its address with --address.'),
    'type_address': ('Adresse des Echos (zum Beispiel 192.168.1.20): ', "The Echo's address (for example 192.168.1.20): "),
    'several': ('Mehrere Echos gefunden. Welcher soll es sein?', 'Several Echos found. Which one?'),
    'several_todo': ('Gib mit --address an, welcher gemeint ist.', 'Say which one with --address.'),
    'm_device': ('„%(name)s“ (%(address)s)', '"%(name)s" (%(address)s)'),
    'm_device_rescue': ('Echo im Rettungsmodus (%(address)s)', 'Echo in Rescue Mode (%(address)s)'),
    'm_rescue_hand': ('Echo im Rettungsmodus reparieren (ich sage, wann du sein WLAN wählst)',
                      'Repair an Echo in Rescue Mode (I say when to pick its Wi-Fi)'),
    'not_in_rescue': ('Der Echo ist im Rettungsmodus: Das geht erst, wenn er wieder läuft.',
                      'The Echo is in Rescue Mode: that works once it is running again.'),
    'not_in_rescue_todo': ('Starte das Programm ohne diesen Schalter und repariere ihn zuerst.',
                           'Start the program without that switch and repair it first.'),
    'm_again': ('Nochmal suchen', 'Look again'),
    'm_address': ('Adresse selbst eingeben', 'Type in its address'),
    'm_quit': ('Beenden', 'Quit'),
    'm_back': ('Zurück', 'Back'),
    'm_update': ('Alles aktualisieren', 'Update everything'),
    'm_reinstall': ('Software neu aufspielen (Einstellungen bleiben)', 'Install the software again (settings stay)'),
    'm_rescue': ('Rettungsmodus neu aufspielen', 'Install Rescue Mode again'),
    'm_more': ('Mehr ...', 'More ...'),
    'm_linux61': ('Zurück auf den älteren Kernel (Linux 6.1)', 'Back to the older kernel (Linux 6.1)'),
    'm_backup': ('Nur eine Sicherung holen', 'Only take a backup'),
    'no_ssh': ('Auf diesem Computer fehlt das Programm „ssh“.', 'This computer lacks the program "ssh".'),
    'no_ssh_todo': ('Unter Windows: Einstellungen -> System -> Optionale Features -> „OpenSSH-Client“ hinzufügen.',
                    'On Windows: Settings -> System -> Optional features -> add "OpenSSH Client".'),
    'no_key': ('Der Schlüssel für die Verbindung konnte nicht angelegt werden.',
               'The key for the connection could not be made.'),
    'no_key_todo': ('Prüfe, ob in %(folder)s Dateien angelegt werden dürfen, und starte das Programm noch einmal.\n'
                    'Unter Windows hilft auch, den „OpenSSH-Client“ neu hinzuzufügen: Einstellungen -> System ->\n'
                    'Optionale Features.',
                    'Check that files can be made in %(folder)s, and start the program again.\n'
                    'On Windows it also helps to add the "OpenSSH Client" again: Settings -> System ->\n'
                    'Optional features.'),
    'version_unknown': ('Echo „%(name)s“: Version noch unbekannt. Dafür brauche ich erst den Zugang zum Echo.',
                        'Echo "%(name)s": version not known yet. For that, access to the Echo is needed first.'),
    'ssh_off': ('Der Zugang (SSH) am Echo „%(name)s“ ist noch nicht eingeschaltet. So geht es, in Home Assistant:',
                'Access (SSH) on the Echo "%(name)s" is not switched on yet. In Home Assistant:'),
    'ssh_denied': ('Der Echo „%(name)s“ kennt den Schlüssel dieses Computers noch nicht. So geht es, in Home Assistant:',
                   'The Echo "%(name)s" does not know this computer\'s key yet. In Home Assistant:'),
    'ssh_step_switch': ('1. Einstellungen -> Geräte & Dienste -> ESPHome -> „%(name)s“: Schalter „SSH“ einschalten.',
                        '1. Settings -> Devices & services -> ESPHome -> "%(name)s": turn on the "SSH" switch.'),
    'ssh_step_action': ('2. Entwicklerwerkzeuge -> Aktionen -> „esphome.%(node)s_ssh_keys“ wählen.',
                        '2. Developer tools -> Actions -> choose "esphome.%(node)s_ssh_keys".'),
    'ssh_step_paste': ('3. Ins Feld „keys“ einfügen (Strg+V, der Text ist schon kopiert) und „Aktion ausführen“.',
                       '3. Paste into the field "keys" (Ctrl+V, the text is copied already) and "Perform action".'),
    'ssh_step_type': ('3. Diese Zeile ins Feld „keys“ kopieren und „Aktion ausführen“:',
                      '3. Copy this line into the field "keys" and "Perform action":'),
    'ssh_replaces': ('Achtung: Das ersetzt Schlüssel, die früher dort eingetragen wurden.',
                     'Note: this replaces keys that were entered there before.'),
    'ssh_key_file': ('Der Text steht auch in %(path)s', 'The text is also in %(path)s'),
    'node_unknown': ('<name_deines_echos>', '<your_echos_name>'),
    'unreachable': ('Der Echo „%(name)s“ antwortet unter %(address)s nicht.',
                    'The Echo "%(name)s" does not answer at %(address)s.'),
    'unreachable_steps': ('1. Ist er am Strom? Nach dem Einstecken etwa eine Minute warten.\n'
                          '2. Sind Echo und Computer im selben WLAN (nicht im Gastnetz)?\n'
                          '3. Stimmt die Adresse? Sonst das Programm neu starten.',
                          '1. Is it powered? After plugging in, wait about a minute.\n'
                          '2. Are the Echo and this computer on the same network (not the guest network)?\n'
                          '3. Is the address right? Otherwise start the program again.'),
    'ssh_checking': ('Ich prüfe alle paar Sekunden selbst und mache weiter. Strg+C beendet.',
                     'I check every few seconds and carry on by myself. Ctrl+C quits.'),
    'ssh_waiting': ('ich warte noch ...', 'still waiting ...'),
    'ssh_works': ('Verbindung steht.', 'Connected.'),
    'ssh_gave_up': ('Die Verbindung zum Echo kam nicht zustande.', 'No connection to the Echo came about.'),
    'hostkey': ('Der Echo weist sich anders aus als beim letzten Mal. Das ist normal, wenn er neu aufgesetzt wurde.\n'
                'Wenn nicht, antwortet vielleicht ein anderes Gerät.',
                'The Echo identifies itself differently than last time. That is normal after it was set up anew.\n'
                'If it was not, another device may be answering.'),
    'hostkey_ask': ('Wurde der Echo neu aufgesetzt, soll ich weitermachen?', 'Was the Echo set up anew; carry on?'),
    'hostkey_stop': ('Abgebrochen, nichts wurde verändert.', 'Stopped; nothing was changed.'),
    'hostkey_todo': ('Prüfe in deinem Router, welches Gerät diese Adresse hat.',
                     'Check in your router which device has this address.'),
    'wrong_device': ('Das Gerät ist kein Echo der 2. Generation (Kennung %(kind)s). Ich fasse nichts an.',
                     'This is not an Echo 2nd generation (type %(kind)s). Nothing is touched.'),
    'wrong_device_todo': ('Dieses Programm ist nur für den Echo 2. Generation (2017).',
                          'This program is for the Echo 2nd generation (2017) only.'),
    'wrong_serial': ('Das ist nicht der Echo mit der angegebenen Seriennummer. Nichts wurde verändert.',
                     'This is not the Echo with the serial number given. Nothing was changed.'),
    'wrong_serial_todo': ('Prüfe --address und --serial.', 'Check --address and --serial.'),
    'no_serial': ('Der Echo nennt seine Seriennummer nicht.', 'The Echo does not say its serial number.'),
    'other_system': ('Auf diesem Echo läuft nicht Reverbox, sondern ein anderes System (zum Beispiel TECHO5 Dot).',
                     'This Echo does not run Reverbox but another system (for example TECHO5 Dot).'),
    'not_reverbox_stop': ('Nichts wurde verändert.', 'Nothing was changed.'),
    'not_reverbox_todo': ('Zum Wechseln das Programm ohne Schalter starten; die Anleitung steht in docs/install.md.',
                          'To change over, start the program without switches; the guide is docs/install.md.'),
    'needs_running': ('Das geht nur bei einem Echo, auf dem Reverbox schon läuft.',
                      'That works only for an Echo that runs Reverbox already.'),
    'needs_running_todo': ('Starte das Programm ohne diesen Schalter.', 'Start the program without that switch.'),
    'checking': ('Ich prüfe, was auf dem Echo läuft ...', 'Checking what runs on the Echo ...'),
    'row_echo': ('Echo', 'Echo'),
    'row_software': ('Software', 'Software'),
    'row_kernel': ('Kernel', 'Kernel'),
    'row_rescue': ('Rettungsmodus', 'Rescue Mode'),
    'v_fits': ('„%(name)s“, 2. Generation, passt', '"%(name)s", 2nd generation, fits'),
    'v_newer': ('%(now)s  ->  neu: %(new)s', '%(now)s  ->  new: %(new)s'),
    'v_newer_build': ('%(now)s  ->  neue Fassung', '%(now)s  ->  new build'),
    'v_rescue_ready': ('bereit', 'ready'),
    'v_rescue_outdated': ('veraltet', 'out of date'),
    'v_rescue_missing': ('fehlt', 'missing'),
    'v_update_there': ('Ein Update ist verfügbar.', 'An update is available.'),
    'v_all_current': ('Alles ist auf dem neuesten Stand.', 'Everything is up to date.'),
    's_software': ('Software %(version)s', 'software %(version)s'),
    's_rescue': ('Rettungsmodus', 'Rescue Mode'),
    's_kernel': ('Kernel %(version)s', 'kernel %(version)s'),
    'plan_update': ('Jetzt kommen: %(steps)s. Etwa %(minutes)d Minuten, der Echo startet dabei neu.\n'
                    'Bitte lass ihn am Strom.',
                    'Now: %(steps)s. About %(minutes)d minutes; the Echo restarts on the way.\n'
                    'Please leave it powered.'),
    'plan_reinstall': ('Reverbox %(version)s wird neu aufgespielt, deine Einstellungen bleiben. Etwa 5 Minuten, der Echo '
                       'startet neu.\nBitte lass ihn am Strom.',
                       'Reverbox %(version)s is installed again; your settings stay. About 5 minutes; the Echo restarts.\n'
                       'Please leave it powered.'),
    'plan_older': ('Achtung: Der Echo hat die neuere Version %(now)s. Sie wird durch %(new)s ersetzt.',
                   'Note: the Echo has the newer version %(now)s. It is replaced by %(new)s.'),
    'plan_rescue': ('Der Rettungsmodus wird neu aufgespielt und getestet. Etwa 10 Minuten, der Echo startet dabei neu.\n'
                    'Bitte lass ihn am Strom.',
                    'Rescue Mode is installed and tested again. About 10 minutes; the Echo restarts for it.\n'
                    'Please leave it powered.'),
    'plan_linux61': ('Der Echo bekommt wieder den Kernel Linux 6.1. Etwa 6 Minuten, er startet dabei neu.\n'
                     'Bitte lass ihn am Strom.',
                     'The Echo goes back to kernel Linux 6.1. About 6 minutes; it restarts.\nPlease leave it powered.'),
    'already_61': ('Der Echo hat schon den Kernel Linux 6.1.', 'The Echo has kernel Linux 6.1 already.'),
    'dry_run': ('Probelauf: Nichts wurde auf den Echo geschrieben.', 'Dry run: nothing was written to the Echo.'),
    'cancelled_clean': ('Abgebrochen. Am Echo wurde nichts verändert.', 'Cancelled. Nothing was changed on the Echo.'),
    'cancelled_writing': ('Abgebrochen. Starte das Programm noch einmal; es macht dort weiter, wo der Echo steht.',
                          'Stopped. Start the program again; it carries on from where the Echo is.'),
    'bye': ('Bis bald.', 'See you.'),
    'done': ('Fertig.', 'Done.'),
    'done_backup': ('Fertig. Die Sicherung liegt in %(folder)s. Bitte nicht weitergeben.',
                    'Done. The backup is in %(folder)s. Please keep it to yourself.'),
    'ssh_off_again': ('Denk daran, den Schalter „SSH“ in Home Assistant wieder auszuschalten.',
                      'Remember to turn the "SSH" switch in Home Assistant off again.'),
    'broke': ('Etwas ist schiefgegangen.', 'Something went wrong.'),
    'see_log': ('Einzelheiten stehen im Protokoll: %(path)s', 'The details are in the log: %(path)s'),
})


if __name__ == '__main__':
    sys.exit(main())
