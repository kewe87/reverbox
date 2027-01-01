#!/usr/bin/env python3
"""The source archive a Reverbox release attaches: reverbox-third-party-sources.tar.gz.

    python3 tools/linux/reverbox-sources.py --inputs inputs --out build/reverbox-third-party-sources.tar.gz
    python3 tools/linux/reverbox-sources.py --inputs inputs --check build/reverbox-third-party-sources.tar.gz
    python3 tools/linux/reverbox-sources.py --show athena.tar.gz cronos618.tar.gz checkers618.tar.gz \\
        --out build/reverbox-show-third-party-sources.tar.gz

It holds the sources of the programs built from others' sources (FFmpeg, Shairport Sync, nqptp, with their
versions and checksums read from the build scripts in tools/linux, and bluez-alsa from build-bluealsa.sh), and, for
every Alpine package under the GPL, LGPL, AGPL or MPL in the Echo 2nd gen's root filesystem or the rescue
packages, the package's directory in Alpine's aports at the commit it was built from, plus the source
archives its APKBUILD names, checked against the sha512sums there.

The packages are read from what the image is built from: the Alpine base's own database, the .apk files the
package lists name (build-rootfs.py) and the busybox-static package busybox.static comes from. The
finished archive is read back and compared against that list; anything missing stops it. --check does only
that comparison, on an archive made earlier. APKBUILDs are read as text, never run.

With --show it makes reverbox-show-third-party-sources.tar.gz for the Echo Shows: the programs their build scripts
in show/tools name, and the packages in the databases of the finished root filesystems given.
Needs Python 3 and git.
"""
import argparse
import glob
import gzip
import hashlib
import importlib.util
import io
import os
import posixpath
import re
import subprocess
import sys
import tarfile
import urllib.error
import urllib.parse
import urllib.request

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.append(HERE)
import netfetch  # noqa: E402
REPO = os.path.dirname(os.path.dirname(HERE))
APORTS = 'https://gitlab.alpinelinux.org/alpine/aports.git'
APORTS_MIRROR = 'https://github.com/alpinelinux/aports.git'  # Alpine's own; GitLab turns some build runners away
APORTS_REMOTES = (('mirror', APORTS_MIRROR), ('origin', APORTS))  # tried in this order
DISTFILES = ('https://distfiles.alpinelinux.org/distfiles/v3.24/', 'https://distfiles.alpinelinux.org/distfiles/edge/')
COPYLEFT = re.compile(r'(?<![A-Za-z])(?:AGPL|LGPL|GPL|MPL)(?![A-Za-z])')
LIMIT = 2 * 1024 ** 3  # GitHub's largest release asset
ALPINE_MAIN = 'https://dl-cdn.alpinelinux.org/alpine/v3.24/main/armv7/'


class Problem(Exception):
    pass


def read(path):
    with open(path, 'rb') as f:
        return f.read()


def text_of(path):
    """A checkout's text file with the line endings the project publishes."""
    return read(path).replace(b'\r\n', b'\n')


def package(name, version, licence, origin, commit, where):
    if not re.fullmatch(r'[0-9a-f]{40}', commit or ''):
        raise Problem('%s %s (%s) names no aports commit' % (name, version, where))
    if not (name and version and licence and origin):
        raise Problem('%s: incomplete package data for %r' % (where, name))
    return (name, version, licence, origin, commit)


def apk_members(path):
    """An apk is concatenated gzip streams (signature, control, data), each a piece of one tar."""
    return tarfile.open(fileobj=io.BytesIO(gzip.decompress(read(path))), mode='r:', ignore_zeros=True)


def apk_info(path):
    with apk_members(path) as t:
        info = t.extractfile('.PKGINFO').read().decode('utf-8')
    f = dict(re.findall(r'^(\w+) = (.*)$', info, re.M))
    return package(f.get('pkgname'), f.get('pkgver'), f.get('license'), f.get('origin'), f.get('commit'),
                   os.path.basename(path))


def installed_packages(minirootfs):
    """The packages the Alpine base already has, from its database."""
    with tarfile.open(minirootfs, 'r:*') as t:
        member = next((m for m in t if m.name.lstrip('./') == 'lib/apk/db/installed'), None)
        if member is None:
            raise Problem('%s has no lib/apk/db/installed' % minirootfs)
        db = t.extractfile(member).read().decode('utf-8')
    out = []
    for block in db.split('\n\n'):
        f = dict((l[0], l[2:]) for l in block.splitlines() if len(l) > 2 and l[1] == ':')
        if f:
            out.append(package(f.get('P'), f.get('V'), f.get('L'), f.get('o'), f.get('c'),
                               os.path.basename(minirootfs)))
    return out


def fetched(url):
    """What url serves, asked again while the network drops out."""
    def attempt():
        request = urllib.request.Request(url, headers={'User-Agent': 'reverbox-sources'})
        with urllib.request.urlopen(request, timeout=300) as r:
            data = io.BytesIO()
            netfetch.copy(r, data)
            return data.getvalue()
    return netfetch.retrying(url, attempt)


def busybox_package(inputs, cache, apk=None):
    """The busybox-static package inputs/busybox.static comes out of: apk when given, else the one Alpine
    serves now. Either has to hold exactly that program."""
    if apk is None:
        with tarfile.open(fileobj=io.BytesIO(fetched(ALPINE_MAIN + 'APKINDEX.tar.gz')), mode='r:gz') as t:
            index = t.extractfile('APKINDEX').read().decode('utf-8')
        version = re.search(r'^P:busybox-static\nV:(\S+)$', index, re.M)
        if not version:
            raise Problem('Alpine lists no busybox-static')
        name = 'busybox-static-%s.apk' % version.group(1)
        apk = os.path.join(cache, name)
        if not os.path.exists(apk):
            os.makedirs(cache, exist_ok=True)
            data = fetched(ALPINE_MAIN + name)
            with open(apk, 'wb') as f:
                f.write(data)
    with apk_members(apk) as t:
        program = t.extractfile('bin/busybox.static').read()
    if program != read(os.path.join(inputs, 'busybox.static')):
        raise Problem('%s does not hold inputs/busybox.static: pass --busybox-apk, the package it came from' % apk)
    return apk_info(apk)


def image_packages(inputs, busybox):
    """Every Alpine package of the Echo 2nd gen's image and of the rescue packages; busybox is
    busybox_package's answer."""
    spec = importlib.util.spec_from_file_location('build_rootfs', os.path.join(HERE, 'build-rootfs.py'))
    build = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(build)
    base = sorted(glob.glob(os.path.join(inputs, 'alpine-minirootfs-*-armv7.tar.gz')))
    if len(base) != 1:
        raise Problem('%s needs exactly one Alpine armv7 minirootfs, has %d' % (inputs, len(base)))
    found = installed_packages(base[0])
    for lst, folder in build.PACKAGE_DIRS:
        d = os.path.join(inputs, folder)
        problem = build.apkdir_problem(os.path.join(HERE, 'packages-%s.txt' % lst), d)
        if problem:
            raise Problem(problem)
        found += [apk_info(p) for p in sorted(glob.glob(os.path.join(d, '*.apk')))]
    return sorted(set(found + [busybox]))


def copyleft(packages):
    return [p for p in packages if COPYLEFT.search(p[2])]


def script_value(path, name):
    m = re.search(r'^%s=(\S+)' % name, text_of(path).decode('utf-8'), re.M)
    if not m:
        raise Problem('no %s in %s' % (name, path))
    return m.group(1)


def built_sources(techo5):
    """[(file name, url, hash name, sum)] of the programs built here from others' sources."""
    sps = os.path.join(techo5, 'tools', 'linux', 'build-shairport-sync.sh')
    ff = os.path.join(techo5, 'tools', 'linux', 'build-ffmpeg.sh')
    blue = os.path.join(HERE, 'build-bluealsa.sh')
    ffv, sv, nq = script_value(ff, 'FFVER'), script_value(sps, 'SPS_VERSION'), script_value(sps, 'NQPTP_VERSION')
    if ffv != script_value(sps, 'FF_VERSION'):
        raise Problem('build-ffmpeg.sh and build-shairport-sync.sh name different FFmpegs')
    bv = script_value(blue, 'PKGVER')
    classic = os.path.join(HERE, 'build-shairport-classic.sh')

    def ffmpeg(version, sha256):
        return ('ffmpeg-%s.tar.xz' % version, 'https://ffmpeg.org/releases/ffmpeg-%s.tar.xz' % version, 'sha256', sha256)

    def shairport(version, sha256):
        return ('shairport-sync-%s.tar.gz' % version,
                'https://github.com/mikebrady/shairport-sync/archive/refs/tags/%s.tar.gz' % version, 'sha256', sha256)

    out = [
        ffmpeg(ffv, script_value(ff, 'SHA256')),
        shairport(sv, script_value(sps, 'SPS_SHA256')),
        ('nqptp-%s.tar.gz' % nq, 'https://github.com/mikebrady/nqptp/archive/refs/tags/%s.tar.gz' % nq,
         'sha256', script_value(sps, 'NQPTP_SHA256')),
        ('bluez-alsa-%s.tar.gz' % bv, script_value(blue, 'SRC_URL').replace('$PKGVER', bv),
         'sha512', script_value(blue, 'SRC_SHA512')),
    ]
    # The classic receiver: where its versions are not the AirPlay 2 build's, their sources are carried too.
    for source in (ffmpeg(script_value(classic, 'FF_VERSION'), script_value(classic, 'FF_SHA256')),
                   shairport(script_value(classic, 'SPS_VERSION'), script_value(classic, 'SPS_SHA256'))):
        if source not in out:
            out.append(source)
    return out


def digest(data, algorithm):
    return hashlib.new(algorithm, data).hexdigest()


def download(urls, cache, name, algorithm, want):
    path = os.path.join(cache, 'files', want[:16], name)
    if os.path.exists(path):
        data = read(path)
        if digest(data, algorithm) == want:
            return data
    errors = []
    for url in urls:
        print('== %s' % url, flush=True)
        try:
            data = fetched(url)
        except (urllib.error.URLError, OSError) as e:
            errors.append('%s: %s' % (url, e))
            continue
        if digest(data, algorithm) != want:
            errors.append('%s: not the %s the build names' % (url, algorithm))
            continue
        os.makedirs(os.path.dirname(path), exist_ok=True)
        with open(path, 'wb') as f:
            f.write(data)
        return data
    raise Problem('no source %s:\n  %s' % (name, '\n  '.join(errors)))


def git(repo, *args):
    # protectNTFS: aports has names Windows does not take, which only matters for a checkout; none is made.
    # lowSpeed*: a server that says nothing is given up on, so the next one gets a turn.
    r = subprocess.run(['git', '-C', repo, '-c', 'core.autocrlf=false', '-c', 'core.eol=lf',
                        '-c', 'core.protectNTFS=false', '-c', 'http.lowSpeedLimit=1000',
                        '-c', 'http.lowSpeedTime=60'] + list(args),
                       stdout=subprocess.PIPE, stderr=subprocess.PIPE)
    if r.returncode != 0:
        raise Problem('git %s: %s' % (' '.join(args), r.stderr.decode('utf-8', 'replace').strip()))
    return r.stdout


def aports_files(cache, origin, commit):
    """{file name: bytes} of the origin's directory in aports at commit."""
    repo = os.path.join(cache, 'aports')
    if not os.path.isdir(os.path.join(repo, '.git')):
        os.makedirs(repo, exist_ok=True)
        git(repo, 'init', '-q')
    # Both are promisor remotes, so the files left out of a fetch can come from either one too.
    for remote, url in APORTS_REMOTES:
        git(repo, 'config', 'remote.%s.url' % remote, url)
        git(repo, 'config', 'remote.%s.promisor' % remote, 'true')
        git(repo, 'config', 'remote.%s.partialclonefilter' % remote, 'blob:none')
    # A ref marks what was fetched: asking for the commit itself would make git fetch it on its own, history
    # and all, from the promisor remotes.
    fetched = 'refs/fetched/' + commit
    if subprocess.run(['git', '-C', repo, 'rev-parse', '-q', '--verify', fetched],
                      stdout=subprocess.DEVNULL).returncode != 0:
        print('== aports %s' % commit, flush=True)
        errors = []
        for remote, url in APORTS_REMOTES:
            try:
                git(repo, 'fetch', '-q', '--depth', '1', '--filter=blob:none', remote, commit)
                git(repo, 'update-ref', fetched, commit)
                break
            except Problem as e:
                errors.append('%s: %s' % (url, e))
        else:
            raise Problem('no aports commit %s:\n  %s' % (commit, '\n  '.join(errors)))
    paths = ['%s/%s' % (r, origin) for r in ('main', 'community', 'testing')]
    have = git(repo, 'ls-tree', '-d', '--name-only', commit, *paths).decode().split()
    if len(have) != 1:
        raise Problem('aports %s has %d directories for %s' % (commit, len(have), origin))
    out, links = {}, {}
    with tarfile.open(fileobj=io.BytesIO(git(repo, 'archive', '--format=tar', commit, have[0]))) as t:
        for m in t:
            if m.isdir():
                continue
            name = m.name[len(have[0]) + 1:]
            if m.issym():
                links[name] = posixpath.normpath(posixpath.join(posixpath.dirname(name), m.linkname))
            elif m.isfile():
                out[name] = t.extractfile(m).read()
            else:
                raise Problem('%s in aports is not a file' % m.name)
    # A link to a file beside it (an install script under a second name) goes in as that file.
    for name, target in links.items():
        if target not in out:
            raise Problem('%s/%s in aports links outside its directory' % (have[0], name))
        out[name] = out[target]
    return out


def sha512sums(apkbuild):
    m = re.search(r'^sha512sums="(.*?)"', apkbuild.decode('utf-8'), re.M | re.S)
    out = {}
    for line in (m.group(1).splitlines() if m else []):
        if line.strip():
            want, name = line.split()
            if not re.fullmatch(r'[0-9a-f]{128}', want) or '/' in name or name in ('.', '..'):
                raise Problem('unreadable sha512sums line: %s' % line)
            out[name] = want
    return out


def alpine_dir(origin, commit):
    return 'alpine/%s-%s' % (origin, commit[:12])


README = """Third-party sources of the Reverbox %(version)s images (Echo 2nd gen)

The root filesystem carries programs built from the sources in sources/ by the scripts in build-scripts/,
with the patches in patches/ applied. Each source archive is the one the build script names and checks.
Their licenses are in licenses/ (bluez-alsa's, MIT, is in its archive).

- techo5-shairport-sync (/usr/local/bin): Shairport Sync, the AirPlay 2 receiver. MIT; see
  licenses/shairport-sync (its files name their own licenses). Built with FFmpeg's libraries. Changed by the
  patches/shairport-sync-*.patch files, applied in the order its build script gives.
- shairport-sync (/usr/bin): Shairport Sync, the classic AirPlay receiver, unchanged, built by
  build-scripts/build-shairport-classic.sh with FFmpeg's libraries.
- techo5-nqptp (/usr/local/bin): nqptp, the clock AirPlay 2 needs. GPL-2.0; see licenses/nqptp. Changed by
  patches/nqptp-run-as-user.patch (adds -u <user>), which is GPL-2.0 too.
- FFmpeg's libraries in both receivers: built without its GPL or nonfree parts, so under the LGPL
  2.1 or later; see licenses/ffmpeg.
- /usr/bin/bluealsa: bluez-alsa (MIT), with patches/bluealsa applied.

The root filesystem and reverbox-rescue-apks.tar also carry unmodified Alpine Linux packages. For each one
under the GPL, LGPL, AGPL or MPL, alpine/<origin>-<commit>/ holds its build files and patches from Alpine's
aports (https://gitlab.alpinelinux.org/alpine/aports, mirrored at https://github.com/alpinelinux/aports)
at the commit the package was built from, and the source archives its APKBUILD names, checked against the
sha512sums there. PACKAGES.tsv lists each package, its version, license, origin, commit and source files.

The kernels' sources are separate assets of the same release. Reverbox's own code and the rest of its
notices are in https://github.com/kewe87/reverbox (LICENSE, NOTICE).
"""


SHOW_README = """Third-party sources of the Reverbox %(version)s images (Echo Show 5 1st and 2nd gen, Echo Show 8 2nd gen)

The root filesystems carry programs built from the sources in sources/ by the scripts in build-scripts/, with the
patches in patches/ applied. Each source archive is the one the build script names and checks. Their licenses are
in licenses/.

- techo5-shairport-sync: Shairport Sync, the AirPlay 2 receiver. MIT, with parts under BSD and ISC licenses; with
  FFmpeg's libraries. Changed by patches/shairport-sync-*.patch.
- techo5-nqptp: nqptp. GPL-2.0. Changed by patches/nqptp-run-as-user.patch, GPL-2.0 too.
- techo5-ffmpeg and, on the Echo Show 8, techo5-ffmpeg64: FFmpeg, built under the LGPL 2.1 or later, with one
  change to libavformat/rtsp.c that build-scripts/build-ffmpeg.sh applies.
- wpa_supplicant, wpa_cli, wpa_passphrase: wpa_supplicant (BSD), with patches/wpa.
- Mesa's libraries (MIT, parts under other licenses), ready-built in TECHO5 v1.6.93
  (https://github.com/HuskerMinion/techo5), whose patches for them are in patches/mesa and patches/mesa/fixes.
- techo5-jpeg (Echo Show 8): libjpeg-turbo (IJG and modified BSD licenses) linked into Reverbox's helper, whose
  source is in show/tools/jpeg of the repository.

The root filesystems also carry unmodified Alpine Linux packages. For each one under the GPL, LGPL, AGPL or MPL,
alpine/<origin>-<commit>/ holds its build files and patches from Alpine's aports
(https://gitlab.alpinelinux.org/alpine/aports, mirrored at https://github.com/alpinelinux/aports) at the commit
the package was built from, and the source archives its APKBUILD names, checked against the sha512sums there.
PACKAGES.tsv lists each package, its version, license, origin, commit and source files.

The kernels' and the Wi-Fi driver's sources are separate assets of the same release. The rest is in
https://github.com/kewe87/reverbox (show/, LICENSE, NOTICE).
"""


def show_built_sources(show):
    """[(file name, url, hash name, sum)] of the programs built from others' sources for the Echo Shows."""
    linux = os.path.join(show, 'tools', 'linux')
    ff = os.path.join(linux, 'build-ffmpeg.sh')
    sps = os.path.join(linux, 'build-shairport-sync.sh')
    wpa = os.path.join(linux, 'build-wpa-supplicant-show.sh')
    mesa = os.path.join(linux, 'build-mesa.sh')
    jpeg = os.path.join(show, 'tools', 'jpeg', 'build.sh')
    ffv, sv, nq = script_value(ff, 'FFVER'), script_value(sps, 'SPS_VERSION'), script_value(sps, 'NQPTP_VERSION')
    if ffv != script_value(sps, 'FF_VERSION'):
        raise Problem('build-ffmpeg.sh and build-shairport-sync.sh name different FFmpegs')
    wv, mv, jv = script_value(wpa, 'PKGVER'), script_value(mesa, 'VERSION'), script_value(jpeg, 'VERSION')
    return [
        ('ffmpeg-%s.tar.xz' % ffv, 'https://ffmpeg.org/releases/ffmpeg-%s.tar.xz' % ffv,
         'sha256', script_value(ff, 'SHA256')),
        ('shairport-sync-%s.tar.gz' % sv,
         'https://github.com/mikebrady/shairport-sync/archive/refs/tags/%s.tar.gz' % sv,
         'sha256', script_value(sps, 'SPS_SHA256')),
        ('nqptp-%s.tar.gz' % nq, 'https://github.com/mikebrady/nqptp/archive/refs/tags/%s.tar.gz' % nq,
         'sha256', script_value(sps, 'NQPTP_SHA256')),
        ('wpa_supplicant-%s.tar.gz' % wv, 'https://w1.fi/releases/wpa_supplicant-%s.tar.gz' % wv,
         'sha512', script_value(wpa, 'SHA512')),
        ('mesa-%s.tar.xz' % mv, 'https://mesa.freedesktop.org/archive/mesa-%s.tar.xz' % mv,
         'sha512', script_value(mesa, 'SHA512')),
        ('libjpeg-turbo-%s.tar.gz' % jv,
         'https://github.com/libjpeg-turbo/libjpeg-turbo/releases/download/%s/libjpeg-turbo-%s.tar.gz' % (jv, jv),
         'sha512', script_value(jpeg, 'SHA512')),
    ]


def show_packages(rootfs):
    """Every Alpine package the Echo Shows' finished root filesystems have, from their databases."""
    return sorted(set(p for tarball in rootfs for p in installed_packages(tarball)))


def show_members(show, cache, version):
    members = {'README.txt': (SHOW_README % {'version': version}).encode()}
    for name, url, algorithm, want in show_built_sources(show):
        members['sources/' + name] = download([url], cache, name, algorithm, want)
    linux = os.path.join(show, 'tools', 'linux')

    def put(folder, pattern):
        found = sorted(glob.glob(pattern))
        if not found:
            raise Problem('nothing in %s' % pattern)
        for f in found:
            members['%s/%s' % (folder, os.path.basename(f))] = text_of(f)

    put('patches', os.path.join(linux, 'shairport-sync-*.patch'))
    put('patches', os.path.join(linux, 'nqptp-run-as-user.patch'))
    put('patches/wpa', os.path.join(linux, 'wpa-show', '*.patch'))
    put('patches/wpa', os.path.join(linux, 'wpa-show', 'alpine-config'))
    # The patches of the release the ready-built Mesa is taken from (PREBUILT_RELEASE of tools/ci-build-show.sh).
    put('patches/mesa', os.path.join(linux, 'patches', 'mesa', '*.patch'))
    put('patches/mesa/fixes', os.path.join(linux, 'patches', 'mesa', 'fixes', '*.patch'))
    for name in ('build-ffmpeg.sh', 'build-ffmpeg-arm64.sh', 'build-shairport-sync.sh',
                 'build-wpa-supplicant-show.sh', 'build-mesa.sh'):
        put('build-scripts', os.path.join(linux, name))
    members['build-scripts/build-jpeg.sh'] = text_of(os.path.join(show, 'tools', 'jpeg', 'build.sh'))
    for name in ('ffmpeg', 'shairport-sync', 'nqptp', 'wpa_supplicant', 'mesa', 'libjpeg-turbo'):
        base = os.path.join(linux, 'licenses', name)
        files = sorted(os.path.join(d, f) for d, _, found in os.walk(base) for f in found)
        if not files:
            raise Problem('nothing in %s' % base)
        for f in files:
            members['licenses/%s/%s' % (name, os.path.relpath(f, base).replace(os.sep, '/'))] = text_of(f)
    return members


def build_archive(out, techo5, packages, cache, version):
    members = {'README.txt': (README % {'version': version}).encode()}
    for name, url, algorithm, want in built_sources(techo5):
        members['sources/' + name] = download([url], cache, name, algorithm, want)
    linux = os.path.join(techo5, 'tools', 'linux')
    # Which shairport-sync patches there are depends on the release that is built (5.6 needed one more than 5.9).
    patches = sorted(glob.glob(os.path.join(linux, 'shairport-sync-*.patch')))
    if not patches:
        raise Problem('no shairport-sync patches in %s' % linux)
    for p in patches + [os.path.join(linux, 'nqptp-run-as-user.patch')]:
        members['patches/' + os.path.basename(p)] = text_of(p)
    blue = sorted(glob.glob(os.path.join(HERE, 'bluealsa-patches', '*.patch')))
    if not blue:
        raise Problem('no patches in bluealsa-patches')
    for p in blue:
        members['patches/bluealsa/' + os.path.basename(p)] = text_of(p)
    for script in (os.path.join(linux, 'build-ffmpeg.sh'), os.path.join(linux, 'build-shairport-sync.sh'),
                   os.path.join(HERE, 'build-bluealsa.sh'), os.path.join(HERE, 'netfetch.py'),
                   os.path.join(HERE, 'build-shairport-classic.sh'), os.path.join(HERE, 'alpine-root.sh')):
        members['build-scripts/' + os.path.basename(script)] = text_of(script)
    for name in ('ffmpeg', 'shairport-sync', 'nqptp'):
        files = sorted(glob.glob(os.path.join(linux, 'licenses', name, '*')))
        if not files:
            raise Problem('no license files for %s in %s' % (name, linux))
        for f in files:
            members['licenses/%s/%s' % (name, os.path.basename(f))] = text_of(f)

    add_packages(members, packages, cache)
    write_archive(out, members)


def add_packages(members, packages, cache):
    """Alpine's build files and sources of every copyleft package, and PACKAGES.tsv."""
    rows = ['package\tversion\tlicense\torigin\tcommit\tsources']
    listed = {}
    for name, ver, licence, origin, commit in copyleft(packages):
        folder = alpine_dir(origin, commit)
        if folder not in listed:
            files = aports_files(cache, origin, commit)
            if 'APKBUILD' not in files:
                raise Problem('no APKBUILD for %s at %s' % (origin, commit))
            for source, want in sha512sums(files['APKBUILD']).items():
                if source not in files:
                    urls = [m + urllib.parse.quote(source) for m in DISTFILES]
                    files[source] = download(urls, cache, source, 'sha512', want)
                elif digest(files[source], 'sha512') != want:
                    raise Problem('%s/%s is not the sha512 its APKBUILD names' % (origin, source))
            for f, data in files.items():
                members['%s/%s' % (folder, f)] = data
            listed[folder] = ' '.join('%s/%s' % (folder, f) for f in sorted(files))
        rows.append('\t'.join((name, ver, licence, origin, commit, listed[folder])))
    members['PACKAGES.tsv'] = ('\n'.join(rows) + '\n').encode()


def write_archive(out, members):
    os.makedirs(os.path.dirname(os.path.abspath(out)), exist_ok=True)
    part = out + '.part'
    with open(part, 'wb') as f:
        with gzip.GzipFile(filename='', mode='wb', fileobj=f, mtime=0, compresslevel=6) as z:
            with tarfile.open(fileobj=z, mode='w', format=tarfile.GNU_FORMAT) as t:
                for name in sorted(members):
                    info = tarfile.TarInfo(name)
                    info.size, info.mode, info.mtime = len(members[name]), 0o644, 0
                    t.addfile(info, io.BytesIO(members[name]))
    os.replace(part, out)


def check_archive(archive, packages, built):
    """Compares the archive against the copyleft packages and built sources it has to carry. Returns the
    number of packages, or raises Problem naming everything missing."""
    want = copyleft(packages)
    size = os.path.getsize(archive)
    if size >= LIMIT:
        raise Problem('%s is %d bytes, more than a release asset may be' % (archive, size))
    sums, texts = {}, {}
    with tarfile.open(archive, 'r:gz') as t:
        for m in t:
            data = t.extractfile(m).read()
            sums[m.name] = (digest(data, 'sha256'), digest(data, 'sha512'))
            if m.name == 'PACKAGES.tsv' or m.name.endswith('/APKBUILD'):
                texts[m.name] = data
    missing = []
    rows = set(tuple(l.split('\t')[:5])
               for l in texts.get('PACKAGES.tsv', b'').decode('utf-8').splitlines()[1:])
    for name, ver, licence, origin, commit in want:
        folder = alpine_dir(origin, commit)
        label = '%s %s (%s)' % (name, ver, origin)
        if (name, ver, licence, origin, commit) not in rows:
            missing.append('%s is not in PACKAGES.tsv' % label)
        apkbuild = texts.get(folder + '/APKBUILD')
        if apkbuild is None:
            missing.append('%s has no %s/APKBUILD' % (label, folder))
            continue
        for source, wanted in sha512sums(apkbuild).items():
            path = '%s/%s' % (folder, source)
            if sums.get(path, ('', ''))[1] != wanted:
                missing.append('%s: %s is missing or not the file the APKBUILD names' % (label, path))
    for name, _, algorithm, wanted in built:
        if sums.get('sources/' + name, ('', ''))[algorithm == 'sha512'] != wanted:
            missing.append('sources/%s is missing or not the file its build script names' % name)
    if missing:
        raise Problem('%s does not carry all sources:\n  %s' % (archive, '\n  '.join(missing)))
    return len(want)


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument('--inputs', default=os.environ.get('REVERBOX_INPUTS') or os.environ.get('TECHO5_INPUTS')
                    or os.path.join(REPO, 'inputs'),
                    help='the inputs the root filesystem is built from')
    ap.add_argument('--version', default='', help="the release's version, for the README")
    ap.add_argument('--cache', default=os.path.join(REPO, 'build', 'sources-cache'), help='downloads are kept here')
    ap.add_argument('--busybox-apk', help="the busybox-static package inputs/busybox.static comes from "
                    "(default: Alpine's current one, fetched)")
    ap.add_argument('--show', nargs='+', metavar='ROOTFS',
                    help="the Echo Shows' finished root filesystems: make their archive instead")
    group = ap.add_mutually_exclusive_group()
    group.add_argument('--out', default=os.path.join(REPO, 'build', 'reverbox-third-party-sources.tar.gz'))
    group.add_argument('--check', metavar='ARCHIVE', help='only compare an archive with the inputs')
    a = ap.parse_args(argv)
    try:
        archive = a.check or a.out
        if a.show:
            show = os.path.join(REPO, 'show')
            packages = show_packages(a.show)
            if not a.check:
                members = show_members(show, a.cache, a.version)
                add_packages(members, packages, a.cache)
                write_archive(a.out, members)
            n = check_archive(archive, packages, show_built_sources(show))
            print('%s: %d bytes, sources of %d copyleft Alpine packages'
                  % (archive, os.path.getsize(archive), n))
            return
        packages = image_packages(a.inputs, busybox_package(a.inputs, a.cache, a.busybox_apk))
        if not a.check:
            build_archive(a.out, REPO, packages, a.cache, a.version)
        n = check_archive(archive, packages, built_sources(REPO))
    except Problem as e:
        sys.exit(str(e))
    print('%s: %d bytes, sources of %d copyleft Alpine packages' % (archive, os.path.getsize(archive), n))


if __name__ == '__main__':
    main()
