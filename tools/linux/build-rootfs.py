#!/usr/bin/env python3
"""Build Reverbox's root filesystem tarball: what a unit installs into a slot.

    python3 tools/linux/build-rootfs.py --daemon bin/reverbox-echod-arm --release v0.0.0-test --out build/rootfs.tar.gz

Nothing of any one unit goes in: no firmware (each unit adopts its own into the store), no keys, no Wi-Fi,
no Home Assistant identity, so it can be published. The boot image is not in it: the installer builds that
per unit. Inputs (docs/building.md): the Alpine base, busybox.static, apks-dot/, apks-bt-dot/,
apks-rootfs-dot/ and apks-hotspot-dot/ in REVERBOX_INPUTS (default inputs/), and bin/wmtup,
build/bluealsa/bluealsa, wpa_supplicant, wpa_cli and wpa_passphrase in build/wpa_supplicant-radar
(build-wpa-supplicant.sh; they take the place of the package's), build/shairport-classic/shairport-sync
(build-shairport-classic.sh) and the vendor-wake helpers (pryon_stream and vendorwake-exec, built by TECHO5's
tools/vendorwake/build.sh with the Android NDK); bin/techo5-shairport-sync and bin/techo5-nqptp (AirPlay 2)
when both are. packages.sha256 names the sha256 of every package and of busybox.static.

btbridge is echod itself: /usr/local/bin/btbridge is a hard link to /usr/local/bin/echod, which runs as the
program it is named for (TECHO5's echod/cmd/internal/multicall), so the image carries one Go runtime rather
than two (#1073, techo5-dot#113). The daemon must be one that carries it (MULTICALL).
The image leaves out what its packages bring that nothing on the unit uses (DROP_UNUSED), and has one
busybox: /bin/busybox is a hard link to /bin/busybox.static. After the build, check_image() reads the
tarball back: every library a program needs is there, nothing left in it names a library left out, and
the links are links.

Windows, Linux and macOS alike; needs Python 3.
"""
import argparse
import glob
import hashlib
import os
import subprocess
import sys
import tarfile

HERE = os.path.dirname(os.path.abspath(__file__))
REPO = os.path.dirname(os.path.dirname(HERE))
sys.path.insert(0, os.path.dirname(HERE))
from image import wpa_fixed  # noqa: E402


def btbridge_text(path):
    """Which btbridge a build takes: its path, sha256, and whether it knows -legacy-advertising."""
    with open(path, 'rb') as f:
        data = f.read()
    return '%s (sha256 %s, %s -legacy-advertising)' % (path, hashlib.sha256(data).hexdigest(),
                                                       'with' if b'legacy-advertising' in data else 'without')


# The programs echod is too (TECHO5 echod/cmd/internal/multicall), found in it by package path: a daemon
# built before they were folded in has none of them.
MULTICALL = {'btbridge': b'echod/cmd/internal/btbridge'}


def multicall_links(daemon, names):
    """mkrootfs.py --link arguments for the programs in names, each a hard link to /usr/local/bin/echod,
    after checking the daemon carries them; and the btbridge one's -legacy-advertising."""
    with open(daemon, 'rb') as f:
        data = f.read()
    missing = [n for n in names if MULTICALL[n] not in data]
    if missing:
        sys.exit('%s does not carry %s: build echod from TECHO5 with echod/cmd/internal/multicall '
                 '(-tags dot), which the image runs them from' % (daemon, ', '.join(missing)))
    if 'btbridge' in names and b'legacy-advertising' not in data:
        sys.exit("%s's btbridge has no -legacy-advertising" % daemon)
    out = []
    for n in names:
        out += ['--link', '/usr/local/bin/%s=/usr/local/bin/echod' % n]
    return out


# What the packages bring that nothing on the unit uses, left out of the image (mkrootfs.py --drop-unused,
# a pattern each). For a library, nothing reaches it through DT_NEEDED (tools/linux/elfdeps.py over an
# image) and no file left in the image names it, as dlopen() would; check_image() checks the second again on
# every build. The sonames are what it looks for.
DROP_UNUSED = (
    # The package database. The base image's names the base's own versions, and the packages are unpacked
    # here without apk, so it would list what is not there. Nothing on the unit reads it, and apk could not
    # install onto a read-only root.
    ('lib/apk/db/*', ()),
    # A RADIUS test client wpa_supplicant's package builds beside it; the unit joins networks with
    # wpa_supplicant, and nothing runs eapol_test.
    ('sbin/eapol_test', ()),
    # BlueZ's HCI tracer (packages-bt.txt, for the rescue Bluetooth payload); nothing on the unit runs it.
    ('usr/bin/btmon', ()),
    # BlueZ's Bluetooth mesh daemon and its tools, and json-c, which only they need: the unit does no mesh.
    ('usr/lib/bluetooth/bluetooth-meshd', ()),
    ('usr/bin/mesh-cfg*', ()),
    ('usr/share/dbus-1/system-services/org.bluez.mesh.service', ()),
    ('usr/share/dbus-1/system.d/bluetooth-mesh.conf', ()),
    ('etc/bluetooth/mesh-main.conf', ()),
    ('usr/lib/libjson-c.so*', ('libjson-c.so',)),
    # BlueZ's socket testers and its MPRIS bridge (echod answers AVRCP itself), scanelf, a developer's ELF
    # reader, and libgpg-error's error-code printer.
    ('usr/bin/isotest', ()),
    ('usr/bin/l2test', ()),
    ('usr/bin/rctest', ()),
    ('usr/bin/bluemoon', ()),
    ('usr/bin/mpris-proxy', ()),
    ('etc/xdg/autostart/mpris-proxy.desktop', ()),
    ('usr/bin/scanelf', ()),
    ('usr/bin/gpg-error', ()),
    # GLib's own command-line tools: programs use the library, and no settings schemas are in the image.
    ('usr/bin/gio', ()),
    ('usr/bin/gdbus', ()),
    ('usr/bin/gsettings', ()),
    ('usr/bin/gapplication', ()),
    ('usr/bin/glib-compile-schemas', ()),
    # GObject introspection: the typelibs and their tools are for language bindings (Python, GJS), and
    # the image has none; libgirepository is needed only by the gi-* tools.
    ('usr/bin/gi-*', ()),
    ('usr/lib/girepository-1.0/*', ()),
    ('usr/lib/libgirepository-2.0.so*', ('libgirepository-2.0.so',)),
    # libevent, and avahi's binding to it: avahi-daemon and its clients use avahi's own loop.
    ('usr/lib/libavahi-libevent.so*', ('libavahi-libevent.so',)),
    ('usr/lib/libevent*-2.1.so*', ('libevent-2.1.so', 'libevent_core-2.1.so', 'libevent_extra-2.1.so',
                                   'libevent_openssl-2.1.so', 'libevent_pthreads-2.1.so')),
    # libnl's netlink families beyond genl (which wpa_supplicant, hostapd and iw use).
    ('usr/lib/libnl-idiag-3.so*', ('libnl-idiag-3.so',)),
    ('usr/lib/libnl-nf-3.so*', ('libnl-nf-3.so',)),
    ('usr/lib/libnl-route-3.so*', ('libnl-route-3.so',)),
    ('usr/lib/libnl-xfrm-3.so*', ('libnl-xfrm-3.so',)),
    # ALSA's topology library (for alsatplg, not in the image), GLib's empty libgthread, mpg123's output
    # and signal libraries (libmpg123 alone decodes), PCRE2's POSIX wrapper, libsoxr's libsamplerate
    # interface, and e2fsprogs' libss (for debugfs, not in the image).
    ('usr/lib/libatopology.so*', ('libatopology.so',)),
    ('usr/lib/libgthread-2.0.so*', ('libgthread-2.0.so',)),
    ('usr/lib/libout123.so*', ('libout123.so',)),
    ('usr/lib/libsyn123.so*', ('libsyn123.so',)),
    ('usr/lib/libpcre2-posix.so*', ('libpcre2-posix.so',)),
    ('usr/lib/libsoxr-lsr.so*', ('libsoxr-lsr.so',)),
    ('usr/lib/libss.so*', ('libss.so',)),
    # The Alpine base's zlib, left behind by the zlib package's newer one: libz.so.1 names the newer.
    ('usr/lib/libz.so.1.3.*', ()),
)


def drop_unused_args():
    out = []
    for pattern, _ in DROP_UNUSED:
        out += ['--drop-unused', pattern]
    return out


def check_image(path, links, symlinks=None):
    """Reads the built tarball back and stops the build when something left out was still needed: a
    library a program in it needs through DT_NEEDED that is not there, a file still naming a library
    DROP_UNUSED left out, one of links ({path: file it is a hard link to}) not a hard link to it, or one of
    symlinks ({path: what it points at}) not such a symbolic link to a file beside it."""
    import tarfile
    sys.path.insert(0, HERE)
    import elfdeps
    tree = elfdeps.read_tar(path)
    problems = []
    elfs, reached, _ = elfdeps.closure(tree)
    for p in sorted(reached):
        for n in elfs[p].needed:
            if n not in elfdeps.MUSL_BUILTIN and not any(elfdeps.resolve(tree, d + '/' + n) for d in elfdeps.LIBDIRS):
                problems.append('%s needs %s, which is not in the image' % (p, n))
    gone = [so.encode() for _, sonames in DROP_UNUSED for so in sonames]
    for p, (kind, data) in sorted(tree.items()):
        if kind != 'file':
            continue
        for so in gone:
            if so in data:
                problems.append('%s names %s, which the image leaves out (DROP_UNUSED)' % (p, so.decode()))
    with tarfile.open(path, 'r:*') as tf:
        members = {m.name.strip('/'): m for m in tf}
    for name, target in sorted(links.items()):
        m = members.get(name)
        if m is None or not m.islnk() or m.linkname.strip('/') != target:
            problems.append('%s is not a hard link to %s' % (name, target))
    for name, target in sorted((symlinks or {}).items()):
        m, beside = members.get(name), members.get('%s/%s' % (os.path.dirname(name), target))
        if m is None or not m.issym() or m.linkname != target or beside is None or not beside.isfile():
            problems.append('%s is not a link to the file %s beside it' % (name, target))
    if problems:
        sys.exit('the image is not whole:\n  ' + '\n  '.join(problems))


def notice_data():
    """mkrootfs.py's arguments that put the repository's NOTICE in the image, at
    /usr/share/licenses/reverbox/NOTICE."""
    notice = os.path.join(REPO, 'NOTICE')
    if not os.path.exists(notice):
        sys.exit('no NOTICE at %s: the image carries it' % notice)
    return ['--data', '%s=/usr/share/licenses/reverbox/NOTICE' % notice]


def licenses_data():
    """mkrootfs.py's arguments that put licenses/, the full license texts the NOTICE points at, in the image,
    at /usr/share/licenses/reverbox/licenses/."""
    top = os.path.join(REPO, 'licenses')
    if not os.path.isdir(top):
        sys.exit('no licenses/ at %s: the image carries it' % top)
    out = []
    for d, dirs, files in os.walk(top):
        dirs.sort()
        for f in sorted(files):
            if not f.startswith('.'):
                src = os.path.join(d, f)
                rel = os.path.relpath(src, top).replace(os.sep, '/')
                out += ['--data', '%s=/usr/share/licenses/reverbox/licenses/%s' % (src, rel)]
    return out


# The sandboxed Pryon wake-word helper and its launcher, installed root-owned 0755 for echod.
VENDORWAKE_DESTS = (
    ('pryon_stream', '/usr/local/lib/techo5/pryon_stream'),
    ('vendorwake-exec', '/usr/local/lib/techo5/vendorwake-exec'),
)


def default_techo5(techo5=None):
    """The TECHO5 checkout beside this repository (or TECHO5 in the environment)."""
    return techo5 or os.environ.get('TECHO5') or os.path.join(os.path.dirname(REPO), 'techo5')


def resolve_vendorwake(pryon_stream=None, vendorwake_exec=None, techo5=None, build_missing=True):
    """Find pryon_stream and vendorwake-exec in bin/ or <techo5>/tools/vendorwake/out/, building them
    from <techo5>/tools/vendorwake/build.sh on Linux when neither location has them yet. Explicit
    paths are used as given without running build.sh."""
    j = os.path.join
    t5 = default_techo5(techo5)
    t5_out = j(t5, 'tools', 'vendorwake', 'out')

    def pick(given, name):
        if given is not None:
            return given
        in_bin = j(REPO, 'bin', name)
        if os.path.exists(in_bin):
            return in_bin
        in_t5 = j(t5_out, name)
        if os.path.exists(in_t5):
            return in_t5
        return in_bin

    ps = pick(pryon_stream, 'pryon_stream')
    ve = pick(vendorwake_exec, 'vendorwake-exec')
    need_build = ((pryon_stream is None and not os.path.exists(ps)) or
                  (vendorwake_exec is None and not os.path.exists(ve)))
    if need_build and build_missing and sys.platform.startswith('linux'):
        build_sh = j(t5, 'tools', 'vendorwake', 'build.sh')
        if os.path.exists(build_sh):
            rc = subprocess.run(['bash', build_sh]).returncode
            if rc != 0:
                sys.exit('building vendor-wake helpers failed (%s): Android NDK is required '
                         '(set NDK=/path/to/ndk)' % build_sh)
            if pryon_stream is None:
                ps = j(t5_out, 'pryon_stream')
            if vendorwake_exec is None:
                ve = j(t5_out, 'vendorwake-exec')
    return ps, ve


# The setup page's reader (TECHO5 cmd/vendorwake-wasm and Go's loader for it), served from beside the
# helpers: a Fire OS file is read on the owner's computer instead of the unit (0644).
VENDORWAKE_READER = ('vendorwake.wasm.gz', 'wasm_exec.js')


def vendorwake_reader_data(pryon_stream):
    """mkrootfs.py --data arguments for the setup page's reader, from beside pryon_stream (build.sh
    writes them there). A build without them still works: the page reads files on the unit instead."""
    out = []
    for name in VENDORWAKE_READER:
        src = os.path.join(os.path.dirname(os.path.abspath(pryon_stream)), name)
        if os.path.isfile(src):
            out += ['--data', '%s=/usr/local/lib/techo5/%s' % (src, name)]
    return out


def vendorwake_adds(pryon_stream, vendorwake_exec):
    """mkrootfs.py --add arguments (mode 0755, root-owned) for pryon_stream and vendorwake-exec.
    Stops the build with a clear message if either helper binary is missing."""
    pairs = ((pryon_stream, VENDORWAKE_DESTS[0][1]), (vendorwake_exec, VENDORWAKE_DESTS[1][1]))
    missing = [src for src, _ in pairs if not src or not os.path.isfile(src)]
    if missing:
        sys.exit('missing vendor-wake helper(s): %s\n'
                 'Build them from TECHO5 with tools/vendorwake/build.sh (requires Android NDK; '
                 'set NDK=/path/to/ndk) and copy to bin/, or pass --pryon-stream and --vendorwake-exec.'
                 % ', '.join(missing))
    out = []
    for src, dest in pairs:
        out += ['--add', '%s=%s' % (src, dest)]
    return out


# Each package list and the inputs folder that holds it.
PACKAGE_DIRS = (('rescue', 'apks-dot'), ('bt', 'apks-bt-dot'), ('rootfs', 'apks-rootfs-dot'),
                # The sign-in hotspot's dnsmasq.
                ('hotspot', 'apks-hotspot-dot'))


def apk_list(path):
    """The package files a list names (packages-*.txt): one a line, comments and blank lines aside."""
    with open(path) as f:
        return [l.strip() for l in f if l.strip().endswith('.apk') and not l.lstrip().startswith('#')]


def apkdir_problem(list_path, d):
    """What is wrong with the package folder d against its list, or '': it holds exactly the files the
    list names, versions and all, and the list names each package once."""
    want = apk_list(list_path)
    names = {}
    for f in want:
        name = f[:-len('.apk')].rsplit('-', 2)[0]
        if name in names:
            return '%s names %s twice (%s and %s): one version of each package' % (list_path, name, names[name], f)
        names[name] = f
    have = set(n for n in os.listdir(d) if n.endswith('.apk')) if os.path.isdir(d) else set()
    if set(want) != have:
        return ('%s does not match %s (missing: %s; not listed: %s); tools/fetch-inputs.py in TECHO5'
                % (d, os.path.basename(list_path), ' '.join(sorted(set(want) - have)) or '-',
                   ' '.join(sorted(have - set(want))) or '-'))
    return ''


def read_checksums(path):
    """{file name: sha256} of packages.sha256 (sha256sum's format, # comments aside)."""
    if not os.path.isfile(path):
        sys.exit('no checksum list at %s' % path)
    with open(path) as f:
        return dict((l.split()[1], l.split()[0]) for l in f if l.strip() and not l.startswith('#'))


def checksum_problem(sums, paths):
    """What is wrong with the input files against the checksum list, or '': each is named in it, with the
    sha256 it has."""
    bad = []
    for p in paths:
        with open(p, 'rb') as f:
            got = hashlib.sha256(f.read()).hexdigest()
        name = os.path.basename(p)
        if sums.get(name) != got:
            bad.append('%s is %s' % (p, 'not in the checksum list' if name not in sums else 'not the file the '
                                     'checksum list names (sha256 %s)' % got))
    return '\n'.join(bad)


def unnamed_in_notice(notice, base, apks):
    """The packages the image is made of that NOTICE does not name as name-version: the base's (from its
    package database), each replaced by the file of the same name among apks. The image carries no package
    database, so NOTICE is where the versions are read."""
    def split(nv):
        return nv.rsplit('-', 2)[0], nv

    packages = {}
    with tarfile.open(base) as tf:
        for m in tf:
            if m.name.lstrip('./') == 'lib/apk/db/installed':
                for block in tf.extractfile(m).read().decode().split('\n\n'):
                    f = dict((l[0], l[2:]) for l in block.splitlines() if l[1:2] == ':')
                    if 'P' in f:
                        packages[f['P']] = '%s-%s' % (f['P'], f['V'])
    packages.update(split(os.path.basename(p)[:-len('.apk')]) for p in apks)
    with open(notice, encoding='utf-8') as f:
        named = set(f.read().split())
    return sorted(nv for nv in packages.values() if nv not in named)


def main(argv=None):
    j = os.path.join
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument('--daemon', required=True, help='echod built with -tags dot')
    ap.add_argument('--release', required=True, help='the version this root filesystem is, e.g. v2026.1.1')
    ap.add_argument('--wmtup', default=j(REPO, 'bin', 'wmtup'))
    ap.add_argument('--techo5', default=None,
                    help='TECHO5 checkout (default: $TECHO5 or ../techo5), used to find or build the vendor-wake helpers')
    ap.add_argument('--pryon-stream', default=None,
                    help='vendor-wake Pryon helper binary (default: bin/pryon_stream, else <techo5>/tools/vendorwake/out/pryon_stream)')
    ap.add_argument('--vendorwake-exec', default=None,
                    help='vendor-wake sandbox launcher binary (default: bin/vendorwake-exec, else <techo5>/tools/vendorwake/out/vendorwake-exec)')
    ap.add_argument('--shairport', default=j(REPO, 'bin', 'techo5-shairport-sync'),
                    help="AirPlay 2's receiver (default: bin/techo5-shairport-sync): TECHO5's "
                         "tools/linux/build-shairport-sync.sh writes it as bin/techo5-shairport-sync-arm there; "
                         "with --nqptp, left out when either is missing")
    ap.add_argument('--nqptp', default=j(REPO, 'bin', 'techo5-nqptp'),
                    help="the clock AirPlay 2 needs, from the same build")
    ap.add_argument('--shairport-classic', default=os.environ.get('REVERBOX_SHAIRPORT_CLASSIC')
                    or j(REPO, 'build', 'shairport-classic', 'shairport-sync'),
                    help="the classic AirPlay receiver, build-shairport-classic.sh's")
    ap.add_argument('--checksums', default=j(HERE, 'packages.sha256'),
                    help='the sha256 every package and busybox.static must have')
    ap.add_argument('--bluealsa', default=os.environ.get('REVERBOX_BLUEALSA') or os.environ.get('TECHO5_BLUEALSA')
                    or j(REPO, 'build', 'bluealsa', 'bluealsa'))
    ap.add_argument('--wpa-supplicant', default=None,
                    help="build-wpa-supplicant.sh's (default: $REVERBOX_WPA_SUPPLICANT, else "
                         "build/wpa_supplicant-radar/wpa_supplicant), in place of the package's")
    ap.add_argument('--inputs', default=os.environ.get('REVERBOX_INPUTS') or os.environ.get('TECHO5_INPUTS')
                    or j(REPO, 'inputs'))
    ap.add_argument('--out', default=j(REPO, 'bin', 'reverbox-rootfs.tar.gz'))
    a = ap.parse_args(sys.argv[1:] if argv is None else list(argv))

    busybox = j(a.inputs, 'busybox.static')
    wpa = a.wpa_supplicant or os.environ.get('REVERBOX_WPA_SUPPLICANT') \
        or j(REPO, 'build', 'wpa_supplicant-radar', 'wpa_supplicant')
    # wpa_cli and wpa_passphrase come out of the same build, beside it.
    wpa_tools = [(j(os.path.dirname(wpa), n), '/sbin/' + n) for n in ('wpa_cli', 'wpa_passphrase')]
    for f in [a.daemon, busybox, a.bluealsa, a.wmtup, wpa, a.shairport_classic] + [f for f, _ in wpa_tools]:
        if not os.path.exists(f):
            sys.exit('missing %s (docs/building.md says how to fetch or build it)' % f)
    if not wpa_fixed(wpa):
        sys.exit("%s lacks upstream's security fixes: build it with tools/linux/build-wpa-supplicant.sh" % wpa)
    pryon_stream, vendorwake_exec = resolve_vendorwake(a.pryon_stream, a.vendorwake_exec, a.techo5)
    vw_adds = vendorwake_adds(pryon_stream, vendorwake_exec) + vendorwake_reader_data(pryon_stream)
    # btbridge: echod, through a hard link.
    programs = ['btbridge']
    links = multicall_links(a.daemon, programs)
    print('btbridge: %s' % btbridge_text(a.daemon))
    # The wake word models every unit offers: boot.sh adds any a unit is missing.
    models = [m for m in sorted(glob.glob(j(a.inputs, 'models', '*.tflite')) + glob.glob(j(a.inputs, 'models', '*.json')))
              if os.path.basename(m) not in ('terminator.tflite', 'terminator.json')]
    if not any(m.endswith('.tflite') for m in models):
        sys.exit('no wake word models in %s (tools/fetch-inputs.py in TECHO5)' % j(a.inputs, 'models'))
    alpine = sorted(glob.glob(j(a.inputs, 'alpine-minirootfs-*-armv7.tar.gz')))
    if not alpine:
        sys.exit('no Alpine armv7 minirootfs in %s (tools/fetch-inputs.py in TECHO5)' % a.inputs)
    # One base only: with an old one beside a new one, the first would be taken, and apk add does not
    # upgrade the packages a base already has.
    if len(alpine) > 1:
        sys.exit('more than one Alpine armv7 minirootfs in %s: keep only the one reverboxlib.py names' % a.inputs)
    # Every package folder holds exactly its list: mkrootfs.py unpacks whatever is there, so a package
    # never fetched would be left out without a word, and a newer one fetched beside the old would be both.
    for lst, d in PACKAGE_DIRS:
        problem = apkdir_problem(j(HERE, 'packages-%s.txt' % lst), j(a.inputs, d))
        if problem:
            sys.exit(problem)
    # And each file is the one the lists were made with.
    apks = [p for _, d in PACKAGE_DIRS for p in sorted(glob.glob(j(a.inputs, d, '*.apk')))]
    problem = checksum_problem(read_checksums(a.checksums), [busybox] + apks)
    if problem:
        sys.exit(problem)
    unnamed = unnamed_in_notice(j(REPO, 'NOTICE'), alpine[0], apks)
    if unnamed:
        sys.exit('NOTICE does not name what the image is made of: %s' % ' '.join(unnamed))
    try:
        commit = subprocess.run(['git', '-C', REPO, 'rev-parse', '--short', 'HEAD'], stdout=subprocess.PIPE).stdout.decode().strip()
    except OSError:
        commit = 'unknown'
    cmd = [sys.executable, j(HERE, 'mkrootfs.py'), '--rootfs', alpine[0]]
    for _, d in PACKAGE_DIRS:
        cmd += ['--apkdir', j(a.inputs, d)]
    cmd += ['--add', busybox + '=/bin/busybox.static', '--add', a.daemon + '=/usr/local/bin/echod'] + vw_adds + links + [
            # One busybox: the static one, which boot.sh, init and slotctl run by name, under Alpine's
            # name too, which the applet symlinks point at (it has every applet Alpine's has).
            '--link', '/bin/busybox=/bin/busybox.static',
            '--overlay', j(HERE, 'rootfs'),
            # The name a person types. The file keeps its old name: the boot images of installed units look for it
            # (tools/linux/init, "older slot").
            '--symlink', '/usr/local/sbin/reverbox-rescue-now=techo5-rescue-now',
            # avahi announces only what the AirPlay receiver registers, not SSH.
            '--drop', 'etc/avahi/services/ssh.service', '--drop', 'etc/avahi/services/sftp-ssh.service',
            ] + drop_unused_args() + [
            '--release', '%s %s (%s)' % ('reverbox', a.release, commit), '-o', a.out,
            '--add', a.bluealsa + '=/usr/bin/bluealsa', '--add', a.wmtup + '=/usr/local/bin/wmtup',
            # Added after the packages, so it takes the place of the package's.
            '--add', wpa + '=/sbin/wpa_supplicant',
            '--add', a.shairport_classic + '=/usr/bin/shairport-sync']
    for f, dest in wpa_tools:
        cmd += ['--add', f + '=' + dest]

    # Each program built from others' sources carries its licenses (tools/linux/licenses) in /usr/share/licenses.
    def licenses(name):
        for f in sorted(glob.glob(j(HERE, 'licenses', name, '*'))):
            cmd.extend(['--data', '%s=/usr/share/licenses/%s/%s' % (f, name, os.path.basename(f))])
    licenses('shairport-sync')  # both receivers
    licenses('ffmpeg')  # its decoders are linked into them
    # AirPlay 2: the daemon keeps the classic receiver where it can't run it (it also needs the loopback and
    # /dev/shm, from boot.sh, and the firewall's AirPlay 2 rules, techo5-firewall).
    if os.path.exists(a.shairport) and os.path.exists(a.nqptp):
        cmd += ['--add', a.shairport + '=/usr/local/bin/techo5-shairport-sync', '--add', a.nqptp + '=/usr/local/bin/techo5-nqptp']
        licenses('nqptp')
    else:
        print('no %s or %s: AirPlay will be the classic receiver' % (a.shairport, a.nqptp))
    for m in models:
        cmd += ['--data', '%s=/usr/share/techo5/models/%s' % (m, os.path.basename(m))]
    # The NOTICE: the open-source code, fonts, models and programs the image carries and their licenses.
    cmd += notice_data()
    cmd += licenses_data()
    if subprocess.run(cmd).returncode != 0:
        sys.exit('building the root filesystem failed')
    check_image(a.out, dict({'usr/local/bin/%s' % n: 'usr/local/bin/echod' for n in programs},
                            **{'bin/busybox': 'bin/busybox.static'}),
                {'usr/local/sbin/reverbox-rescue-now': 'techo5-rescue-now'})
    print('rootfs for release %s -> %s' % (a.release, a.out))


if __name__ == '__main__':
    main()
