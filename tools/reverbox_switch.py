"""An Echo 2nd gen that runs TECHO5 Dot becomes Reverbox over Wi-Fi, without the USB cable, for tools/reverbox.py.

An Echo takes only updates signed with its own system's key. Over SSH, as root, that does not apply: the system goes
into the spare place with the Echo's own `slotctl install`, the kernel with tools/update-boot.py. The order is the one
that always leaves a system that starts:

1. Read only: which Echo, which TECHO5 Dot, which kernel image. Anything not known stops here, with nothing written.
2. A backup to this computer: the partitions, what the recovery partition holds, the settings, the spare system.
3. Reverbox into the spare place, on trial. TECHO5 Dot's own start (the kernel stays) starts it, and goes back to
   TECHO5 Dot when it does not prove itself.
4. Rescue Mode into boot_b, tested. The test needs the system of step 3.
5. Linux 6.18. Rescue Mode takes it back when it does not come up, or when the power goes while it is written.

Steps 4 and 5 are update-boot.py, which writes 6.18 only once Rescue Mode has passed. A mark in the Echo's store says
that a change has begun, so that a run cut short is carried on with.
"""
import gzip
import os
import re
import shlex
import struct
import subprocess
import tarfile
import tempfile
import time
import zlib

import reverbox_update as update
from image import config_in, is_linux_image
from reverbox_ui import Stop, texts
from reverboxlib import hash_file

# The TECHO5 Dot releases this has been checked against (tools/testdata/techo5-dot). Others are not touched.
KNOWN_FIRST, KNOWN_LAST = (1, 0, 19), (1, 0, 119)
RELEASE = re.compile(r'techo5-dot v(\d+\.\d+\.\d+)(?: \([0-9a-f]+\))?$')
KERNELS_BEFORE = ('3.18', '6.1')  # what TECHO5 Dot runs on an Echo 2nd gen
MARK = '/store/techo5/reverbox-switch'
ROOM_AFTER = 100 * 1024 * 1024  # for Rescue Mode and the kernel images, once the new system is unpacked

# Both words start the recovery partition. TECHO5 Dot's start may leave the other one, and Rescue Mode is written only
# while this one stands there (install-rescue.py).
ASK_P12 = ('printf boot-recovery | dd of=/dev/mmcblk0p8 bs=32 count=1 conv=notrunc,sync 2>/dev/null; sync; '
           '[ "$(dd if=/dev/mmcblk0p8 bs=32 count=1 2>/dev/null | tr -cd \'a-z-\')" = boot-recovery ]')
UNMARK = 'rm -f %s && sync && [ ! -e %s ]' % (MARK, MARK)

# Reads only.
CHECK = r'''
S=/store/techo5
for n in 8 11 12; do echo p$n=$(sed -n 's/^PARTNAME=//p' /sys/class/block/mmcblk0p$n/uevent); done
echo sectors=$(cat /sys/class/block/mmcblk0p11/size)
echo loader=$(sed -n 's/.*androidboot.slot_suffix=\([^ ]*\).*/\1/p' /proc/cmdline)
echo store=$(grep -q '^/dev/mmcblk0p15 /store [^ ]* rw[ ,]' /proc/mounts && [ -e $S/.techo5-store ] && echo y)
echo data=$(grep -q '^/dev/mmcblk0p16 /data [^ ]* rw[ ,]' /proc/mounts && echo y)
echo pending=$(for f in inplace.pending migrating-618 slot-volumes-618; do [ ! -e $S/$f ] || echo $f; done)
echo linux=$(md5sum < $S/linux.img | cut -d' ' -f1)
echo flashed=$([ -s $S/linux.img ] && head -c $(stat -c %s $S/linux.img) /dev/mmcblk0p12 | md5sum | cut -d' ' -f1)
echo twrp=$([ -s $S/twrp.img ] && head -c 8 $S/twrp.img | tr -d '\000')
echo boot_b=$(head -c 8 /dev/mmcblk0p11 | tr -d '\000')
echo firmware=$([ -s $S/firmware/WIFI_RAM_CODE_8163 ] && [ -s $S/firmware/WMT_SOC.cfg ] && echo y)
[ "$(cat /run/techo5/slot 2>/dev/null)" = a ] && o=b || o=a
echo spare=$o
echo spare_kb=$([ -d $S/slots/$o ] && du -sk $S/slots/$o | cut -f1)
echo end=yes
'''


def mark_command(release):
    """Writes the mark and reads it back."""
    text = shlex.quote(release)
    return ('echo %(t)s > %(m)s.new && sync && mv -f %(m)s.new %(m)s && sync && [ "$(cat %(m)s)" = %(t)s ]'
            % {'t': text, 'm': MARK})


def dot_version(release):
    """(1, 0, 119) of TECHO5 Dot's release line, or () for any other line."""
    m = RELEASE.match(release.strip())
    return update.version_of(m.group(1)) if m else ()


def image_series(path):
    """The kernel series ('3.18') of a boot image as TECHO5 Dot builds it for the Echo 2nd gen, or None."""
    build_rescue = update.build_rescue
    with open(path, 'rb') as f:
        head = f.read(2048)
    if len(head) < 2048 or not is_linux_image(path) or head[48:64].rstrip(b'\0') == build_rescue.MARK:
        return None
    try:
        _, kernel, ramdisk, _ = build_rescue.mkimage.read_bootimg(path)
        files = build_rescue.cpio_files(gzip.decompress(ramdisk))
    except (SystemExit, OSError, EOFError, ValueError, IndexError, ZeroDivisionError, struct.error, zlib.error):
        return None
    config = config_in(kernel) or b''
    series = re.search(rb'^# Linux/\S+ (\d+\.\d+)\.', config, re.M)
    init = files.get('init', (0, b''))[1]
    slotctl = files.get('usr/local/sbin/slotctl', (0, b''))[1]
    # The start of that image has to be the one that tries a new system and goes back from it.
    if (not series or not re.search(rb'^CONFIG_ARCH_MTK_PROJECT="radar"$', config, re.M)
            or b'TECHO5-DOT' not in init or b'slotctl next' not in init or b'trial' not in slotctl):
        return None
    return series.group(1).decode()


def look(ctx, echo):
    """What of the Echo the change rests on, read and checked; nothing is written. Stops when something is not as
    expected."""
    code, out, err = ctx.ssh.run(echo.address, CHECK, timeout=120)
    kv = update.Echo.parse(out)
    ctx.log.write('switch check: %d %s %s' % (code, out, err))
    if kv is None:
        raise Stop('lost', 'lost_todo', err or out)
    if kv.get('pending'):  # TECHO5 Dot's slotctl would refuse the new system
        raise Stop('switch_unsettled', 'switch_unsettled_todo', kv['pending'])
    if kv.get('loader') == '_a':
        raise Stop('switch_place', 'switch_cable_todo')
    expected = dict(p8='misc', p11='boot_b', p12='recovery', sectors=str(update.build_rescue.MAX_SIZE // 512),
                    loader='_b', store='y', data='y', twrp='ANDROID!', boot_b='ANDROID!', firmware='y')
    for name, want in expected.items():
        if kv.get(name) != want:
            raise Stop('switch_odd', 'switch_cable_todo', '%s is %r, expected %r' % (name, kv.get(name), want))
    if not kv.get('linux') or kv.get('linux') != kv.get('flashed'):
        raise Stop('switch_image', 'switch_cable_todo', 'the recovery partition is not the image kept in the store')
    os.makedirs(ctx.work, exist_ok=True)
    with tempfile.TemporaryDirectory(dir=ctx.work) as tmp:
        image = os.path.join(tmp, 'linux.img')
        pull(ctx, echo, 'cat /store/techo5/linux.img', image)
        series = image_series(image) if hash_file(image, 'md5') == kv['linux'] else None
    if series not in KERNELS_BEFORE or series != echo.series:
        raise Stop('switch_image', 'switch_cable_todo', 'image %s, running %s' % (series, echo.series))
    return kv


def pull(ctx, echo, command, path):
    """What command writes on the Echo, into the file path, which only this user can read."""
    part = path + '.part'
    try:
        fd = os.open(part, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
        with os.fdopen(fd, 'wb') as f:
            r = subprocess.run(ctx.ssh.command(echo.address) + [echo.guarded(command)], stdin=subprocess.DEVNULL,
                               stdout=f, stderr=subprocess.DEVNULL, timeout=1800, **update.own_group())
        if r.returncode != 0:
            raise Stop('switch_copy', 'retry_todo', '%s ended with %d' % (command, r.returncode))
        os.replace(part, path)
    finally:
        if os.path.exists(part):
            os.remove(part)


def check_archive(path):
    """Reads a .tar.gz to its end; stops when it is not whole."""
    try:
        with gzip.open(path, 'rb') as f:  # the checksum is at the very end, which tarfile need not reach
            while f.read(1 << 20):
                pass
        with tarfile.open(path, 'r:gz') as t:
            if not t.getmembers():
                raise tarfile.TarError('empty')
    except (OSError, EOFError, tarfile.TarError, zlib.error) as e:
        os.remove(path)
        raise Stop('switch_copy', 'retry_todo', '%s: %s' % (os.path.basename(path), e))


def save(ctx, echo, kv):
    """Everything the change writes over, and the settings, onto this computer."""
    ctx.ui.say('switch_backup', 2)
    echo.backup()
    folder = os.path.join(ctx.backups_of(echo.serial), echo.serial)
    os.makedirs(folder, exist_ok=True)
    # backup.py's recovery.img is the Echo's TWRP, not what the recovery partition holds now.
    want = echo.on_echo('sha256sum < /dev/mmcblk0p12', timeout=600).split(' ')[0]
    image = os.path.join(folder, 'techo5-boot-%s.img' % want[:12])
    if not (os.path.exists(image) and hash_file(image) == want):
        pull(ctx, echo, 'cat /dev/mmcblk0p12', image)
        if hash_file(image) != want:
            os.remove(image)
            raise Stop('switch_copy', 'retry_todo', 'the recovery partition did not arrive whole')
    stamp = time.strftime('%Y%m%d-%H%M%S')
    settings = os.path.join(folder, 'techo5-settings-%s.tar.gz' % stamp)
    pull(ctx, echo, 'cd /data && tar -czf - $(ls -d misc/echolocal techo5-linux/*.conf 2>/dev/null)', settings)
    check_archive(settings)
    if kv.get('spare_kb'):
        spare = os.path.join(folder, 'techo5-spare-%s.tar.gz' % stamp)
        pull(ctx, echo, 'tar -C /store/techo5/slots/%s -czf - .' % ('a' if kv.get('spare') == 'a' else 'b'), spare)
        check_archive(spare)


def releases(ctx):
    published = update.Published(ctx.ui, ctx.release, ctx.work)
    if not published.has_618() or not published.rescue_files():
        raise Stop('switch_release', 'no_release_todo')
    return published


def room(echo, kv, rootfs):
    """Before anything is written: whether the store holds the new system and, after it, what comes next."""
    size = os.path.getsize(rootfs)
    with open(rootfs, 'rb') as f:
        f.seek(-4, os.SEEK_END)
        unpacked = struct.unpack('<I', f.read(4))[0]  # a gzip file ends with the size of what is in it
    free = echo.info.get('free', '')
    free = int(free) * 1024 if free.isdigit() else 0
    spare = int(kv['spare_kb']) * 1024 if kv.get('spare_kb', '').isdigit() else 0
    if free < size + update.ROOM_TO_SPARE or free + spare < unpacked + ROOM_AFTER:
        raise Stop('f_room', 'retry_todo', 'free %d, spare %d, needs %d' % (free, spare, unpacked))


def finish(ctx, echo):
    """Rescue Mode and the new kernel, on an Echo that runs the Reverbox system on TECHO5 Dot's kernel."""
    if not echo.wait_until(lambda i: True if i.get('healthy') == 'y' else None, update.COMMIT_WAIT):
        raise Stop('not_stable', 'not_stable_todo', 'no healthy start')
    echo.on_echo(ASK_P12)
    echo.boot_image()  # Rescue Mode first, written and tested; only then Linux 6.18
    echo.refresh()
    if echo.series != '6.18' or echo.info.get('fixed') != 'y':
        raise Stop('f_tool', 'retry_todo', 'kernel %s, rescue %r' % (echo.series, echo.info.get('fixed')))
    echo.on_echo(UNMARK)
    ctx.set_pending(echo.serial, False)
    ctx.ui.say()
    ctx.ui.say('switch_done', folder=ctx.backups_of(echo.serial))
    ctx.ui.say('ssh_off_again')


def start(ctx, echo):
    """An Echo with TECHO5 Dot, from the first look to Reverbox. Returns the program's exit code."""
    ui = ctx.ui
    release = echo.info.get('release', '')
    if not release.startswith('techo5-dot '):
        raise Stop('switch_unknown', 'switch_cable_todo', release)
    version = dot_version(release)
    if not KNOWN_FIRST <= version <= KNOWN_LAST:
        raise Stop('switch_version', 'switch_cable_todo', release, version=release[len('techo5-dot '):],
                   first=update.dotted(KNOWN_FIRST), last=update.dotted(KNOWN_LAST))
    ui.say('switch_checking')
    booted, active = echo.info.get('booted'), echo.info.get('active')
    if booted not in ('a', 'b') or echo.state(booted) != 'good' or active != booted:
        raise Stop('switch_unsettled', 'switch_unsettled_todo', 'booted %r, active %r' % (booted, active))
    kv = look(ctx, echo)
    published = releases(ctx)
    ui.say()
    ui.say('switch_plan', version=update.dotted(version))
    if ctx.args.dry_run:
        ui.say('dry_run')
        return 0
    if not ui.yes('switch_ask', default=False):
        ui.say('cancelled_clean')
        return 0
    ui.say('download_software', 2, version=update.dotted(published.version))
    rootfs, _ = published.rootfs()
    room(echo, kv, rootfs)
    with update.Writing(ui):
        save(ctx, echo, kv)
        ctx.writing = True
        echo.on_echo(mark_command(release))
        echo.install_software(published)
        finish(ctx, echo)
    return 0


def resume(ctx, echo):
    """An Echo with Reverbox on it and the mark of a change that was not finished. Returns the program's exit code, or
    None when only the mark was left and the Echo is an ordinary one."""
    ui = ctx.ui
    # The new kernel goes on only after Rescue Mode has passed, so with it nothing of the change is left. Whatever
    # else such an Echo needs, the program does as for any other.
    if echo.series == '6.18':
        if not ctx.args.dry_run:
            echo.on_echo(UNMARK)
        return None
    if ctx.args.linux_61:
        raise Stop('switch_finish_first', 'switch_finish_first_todo')
    ui.say()
    ui.say('switch_resume')
    kv = look(ctx, echo)
    if ctx.args.dry_run:
        ui.say('dry_run')
        return 0
    if not ctx.args.yes and not ui.yes('switch_resume_ask', default=True):
        ui.say('cancelled_clean')
        return 0
    with update.Writing(ui):
        save(ctx, echo, kv)
        ctx.writing = True
        finish(ctx, echo)
    return 0


texts({
    'switch_checking': ('Ich prüfe den Echo, ohne etwas zu ändern ...', 'Checking the Echo without changing anything ...'),
    'switch_plan': (
        'Auf diesem Echo läuft TECHO5 Dot %(version)s. Reverbox kommt über das WLAN darauf, ohne USB-Kabel.\n'
        'Zuerst sichere ich den Echo auf diesen Computer, dann kommen Software, Rettungsmodus und Kernel.\n'
        'Etwa 30 Minuten, der Echo startet dabei mehrmals neu. Name, WLAN, Home-Assistant-Schlüssel und\n'
        'Einstellungen bleiben. Bitte lass ihn am Strom. Fällt der Strom doch aus und der Echo meldet sich\n'
        'danach fünf Minuten lang nicht: Stecker ziehen und wieder einstecken. Hilft das nicht, noch einmal,\n'
        'dabei die Lauter-Taste gedrückt halten.\n'
        'Dieser Weg ist noch nicht an einem echten Gerät getestet.',
        'This Echo runs TECHO5 Dot %(version)s. Reverbox goes on over Wi-Fi, without the USB cable.\n'
        'First the Echo is backed up to this computer, then come the software, Rescue Mode and the kernel.\n'
        'About 30 minutes; the Echo restarts several times. Its name, Wi-Fi, Home Assistant key and\n'
        'settings stay. Please leave it powered. If the power does fail and the Echo does not show up for\n'
        'five minutes afterwards: unplug it and plug it in again. If that does not help, once more while\n'
        'holding volume up.\n'
        'This way has not been tested on a real device yet.'),
    'switch_ask': ('Soll ich Reverbox darauf einrichten?', 'Set up Reverbox on it?'),
    'switch_backup': ('Zuerst sichere ich den Echo auf diesen Computer (einige Minuten) ...',
                      'First the Echo is backed up to this computer (some minutes) ...'),
    'switch_done': ('Reverbox ist eingerichtet. Die Sicherung liegt in %(folder)s. Bitte nicht weitergeben.\n'
                    'Das bisherige TECHO5 Dot liegt bis zum nächsten Reverbox-Update noch auf dem Echo.',
                    'Reverbox is set up. The backup is in %(folder)s. Please keep it to yourself.\n'
                    'The TECHO5 Dot it had stays on the Echo until the next Reverbox update.'),
    'switch_resume': ('Die Umstellung dieses Echos auf Reverbox wurde begonnen und noch nicht abgeschlossen.',
                      'The change of this Echo to Reverbox was begun and is not finished yet.'),
    'switch_resume_ask': ('Jetzt fertig machen?', 'Finish it now?'),
    'switch_finish_first': ('Zuerst muss die Umstellung auf Reverbox abgeschlossen werden. Nichts wurde verändert.',
                            'The change to Reverbox has to be finished first. Nothing was changed.'),
    'switch_finish_first_todo': ('Starte das Programm ohne diesen Schalter.', 'Start the program without that switch.'),
    'switch_unknown': ('Dieses System kenne ich nicht. Nichts wurde verändert.',
                       'This system is not one the program knows. Nothing was changed.'),
    'switch_version': ('TECHO5 Dot %(version)s kenne ich nicht (geprüft: %(first)s bis %(last)s). Nichts wurde verändert.',
                       'TECHO5 Dot %(version)s is not one the program knows (checked: %(first)s to %(last)s). '
                       'Nothing was changed.'),
    'switch_place': ('Dieser Echo lässt den Rettungsmodus nicht über das WLAN zu. Nichts wurde verändert.',
                     'This Echo does not allow Rescue Mode to be set up over Wi-Fi. Nothing was changed.'),
    'switch_odd': ('Dieser Echo ist nicht so eingerichtet, wie ich es kenne. Nichts wurde verändert.',
                   'This Echo is not set up the way the program knows. Nothing was changed.'),
    'switch_image': ('Den Kernel auf diesem Echo kenne ich nicht. Nichts wurde verändert.',
                     'The kernel on this Echo is not one the program knows. Nothing was changed.'),
    'switch_cable_todo': ('Prüfe, ob es eine neuere Reverbox gibt. Sonst bleibt der Weg mit USB-Kabel: docs/install.md.',
                          'Look for a newer Reverbox. Otherwise there is the way with the USB cable: docs/install.md.'),
    'switch_unsettled': ('Auf dem Echo wartet noch ein Update, oder er ist gerade erst gestartet. Nichts wurde verändert.',
                         'An update is still waiting on the Echo, or it only just started. Nothing was changed.'),
    'switch_unsettled_todo': ('Starte den Echo neu, warte fünf Minuten und starte das Programm noch einmal.',
                              'Restart the Echo, wait five minutes and start the program again.'),
    'switch_release': ('Der neuesten Reverbox-Version fehlt etwas, das dafür nötig ist. Nichts wurde verändert.',
                       'The newest Reverbox lacks something this needs. Nothing was changed.'),
    'switch_copy': ('Die Sicherung ist nicht vollständig angekommen.', 'The backup did not arrive whole.'),
})
