#!/usr/bin/env python3
"""The release steps of the GitHub workflows (.github/workflows/build.yml and release.yml), and the
comparison of two builds.

    python3 tools/ci-release.py compare DIR OTHER       # OTHER: a folder, or a release tag such as v2026.12.3
    python3 tools/ci-release.py settings                # version and TECHO5 base from tools/release.env
    python3 tools/ci-release.py gate --tag TAG          # may this tag be released?
    python3 tools/ci-release.py rehearse --dir DIR --mkmanifest BIN --mkrescue BIN
                                                        # sign with a throwaway key, publish nothing
    python3 tools/ci-release.py sign|sign-panel|verify|publish ...
                                                        # the release workflow's last job; publishes a pre-release
    python3 tools/ci-release.py promote --tag TAG       # by the maintainer: release that pre-release to everyone

Every release carries the tablet app, signed in sign-panel with its own key; publish and promote refuse a
release without it.

compare prints one line per file and, for archives that differ, the members that do. It needs Python 3
only; the other commands also use git, gh or openssl, as they say. The tablet app's steps use apksigner and
aapt2 of the Android SDK (ANDROID_SDK_ROOT), and a rehearsal keytool.
"""
import argparse
import base64
import gzip
import hashlib
import json
import os
import re
import secrets
import subprocess
import sys
import tarfile
import tempfile
import zipfile

sys.dont_write_bytecode = True
HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(HERE)
sys.path.insert(0, HERE)
import reverboxlib  # noqa: E402

REPO = 'kewe87/reverbox'
VERSION = re.compile(r'v20\d\d\.([1-9]|1[0-2])\.[1-9]\d*')
# tools/release.ps1 -ManifestExpires; tools/test_ci_release.py keeps the two the same.
EXPIRES = '4320h'
# The files the signed manifest names, besides the daemon and the root filesystem (release.ps1).
ASSETS = ('reverbox-kernel-618.zImage-dtb', 'reverbox-kernel-61.zImage-dtb',
          'reverbox-rescue-apks.tar', 'reverbox-rescue-arm')
# Attached by the workflow besides what release.ps1 builds (tools/ci-build.sh), not named in the manifest.
NOTICES = ('NOTICE', 'reverbox-licenses.zip')
# The Echo Shows (tools/ci-build-show.sh): {board in the manifest's key: board the rescue package names}.
SHOWS = {'athena': 'athena', 'cronos618': 'cronos', 'checkers618': 'checkers'}
# linux-firmware's ROM patch for the MT7668, which the Show 5 1st gen's installer takes from the release, and
# MediaTek's license for it. The manifest names the first.
PR2H = 'mt7668pr2h.bin'
PR2H_LICENCE = 'LICENCE.mediatek'
# The Echo Show 8 2nd gen's installer takes these two as well, so the manifest names them. The Show 5's boot image
# is the one its root filesystem carries.
ATHENA_IMAGES = ('reverbox-system-athena-%s.img.gz', 'reverbox-boot-athena-%s.img')
# The tablet app (panel/, tools/ci-build-panel.sh). The build makes it unsigned and holds no key; the release job
# signs it with the app's own key, not the manifest's. The manifest never names it, so no Echo can take it for
# software of its own.
PANEL_APP = 'app.techo5.panel.webhome'
# sha256 of the certificate every released APK is signed with. Android updates an app only over the same
# certificate: with another one, every tablet would have to uninstall it and lose its settings.
PANEL_CERT = '3210bce95df2bdec259937dea7178538d7700f70760b5f22b5fdd115bf0c6e98'
# The app key's secrets of the environment "release": the PKCS12 keystore in base64, and its password.
PANEL_KEYSTORE = 'REVERBOX_PANEL_KEYSTORE'
PANEL_PASSWORD = 'REVERBOX_PANEL_KEYSTORE_PASSWORD'
# What no program the release job runs gets to see.
SECRETS = ('REVERBOX_SIGN_KEY', 'TECHO5_SIGN_KEY', 'GH_TOKEN', PANEL_KEYSTORE, PANEL_PASSWORD)
PANEL_NAME = re.compile(r'reverbox-panel-(v[0-9.]+?)(-unsigned)?\.apk')
# The zip entries a signature adds to an APK; the signature of schemes 2 and 3 is no entry at all.
SIGNATURE_ENTRY = re.compile(r'META-INF/([^/]+\.(SF|RSA|DSA|EC)|MANIFEST\.MF)')
# In the collapsed part of the release text, after the paragraph on the Echo 2nd gen's kernels.
SHOW_PARAGRAPH = (
    'The Echo Show 5 1st and 2nd gen and the Echo Show 8 2nd gen run Linux 6.18.71 with TECHO5\'s patches (GPL-2.0). '
    'The complete sources of their kernels are attached as reverbox-kernel-athena-618-source.tar.xz, '
    'reverbox-kernel-cronos618-source.tar.xz and reverbox-kernel-checkers618-source.tar.xz, the sources of the '
    'Show 5\'s Wi-Fi driver as reverbox-wifi-cronos618-source.tar.xz and reverbox-wifi-checkers618-source.tar.xz '
    'and those of the other programs as reverbox-show-third-party-sources.tar.gz. Their authors and licenses are '
    'in the attached `NOTICE-show`. `mt7668pr2h.bin` is MediaTek\'s firmware from linux-firmware, under the '
    'attached `LICENCE.mediatek`.')
# And on the tablet app.
PANEL_PARAGRAPH = (
    'reverbox-panel-%%s.apk is the app for Android tablets ([how to install it](https://github.com/%s/blob/main/'
    'docs/install-tablet.md)): [TECHO5 Panel](https://github.com/HuskerMinion/techo5-panel) (MIT) with Reverbox\'s '
    'changes, carrying the voice software of the Echo Shows. It is signed with the app\'s own key, certificate '
    'SHA-256 `%s`; its license and NOTICE are inside, under assets/.' % (REPO, PANEL_CERT))
# And after that one.
LICENSE_PARAGRAPH = (
    'Authors and licenses of everything Reverbox carries are in the attached `NOTICE` and `reverbox-licenses.zip`. '
    'The signal tones are from [Home Assistant Voice](https://github.com/esphome/home-assistant-voice-pe/tree/dev/sounds) '
    'by Clayton Charles Tapp, licensed under [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/). '
    '`licenses/DEPENDENCIES.tsv` in the zip says where to get the source of the MPL and LGPL parts.')
FLAG = '<img src="https://raw.githubusercontent.com/%s/main/images/flag-%%s.svg" alt="%%s" height="18">' % REPO


class Problem(Exception):
    pass


def program_zip(version):
    """The program people download and double-click (tools/program-zip.py); the manifest names it too."""
    return 'Reverbox-%s.zip' % version


def assets(version):
    return ASSETS + (program_zip(version),)


def show_rootfs(board, version):
    return 'reverbox-rootfs-%s-%s.tar.gz' % (board, version)


def show_rescue(board):
    """The rescue package of a Show: what the build makes, and the manifest and signature the release job adds."""
    name = 'reverbox-show-rescue-%s' % board
    return name + '.tar.gz', name + '.manifest.json', name + '.manifest.json.sig'


def athena_images(version):
    return [n % version for n in ATHENA_IMAGES]


def show_names(version):
    """The Echo Shows' files as the build makes them."""
    return ([show_rootfs(b, version) for b in SHOWS] + athena_images(version) +
            ['reverbox-kernel-athena-618-source.tar.xz', 'reverbox-kernel-athena-618.config',
             'reverbox-kernel-cronos618-source.tar.xz', 'reverbox-kernel-cronos618.config',
             'reverbox-wifi-cronos618-source.tar.xz',
             'reverbox-kernel-checkers618-source.tar.xz', 'reverbox-kernel-checkers618.config',
             'reverbox-wifi-checkers618-source.tar.xz', PR2H, PR2H_LICENCE] +
            [show_rescue(b)[0] for b in SHOWS] +
            ['reverbox-show-third-party-sources.tar.gz', 'NOTICE-show'])


def signed_names():
    """What the release job makes and the manifest names."""
    return [n for b in SHOWS for n in show_rescue(b)[1:]]


def echo_names(version):
    """The Echo 2nd gen's files as the build makes them (tools/ci-build.sh)."""
    return ['reverbox-echod-arm', 'reverbox-rootfs-%s.tar.gz' % version,
            'reverbox-kernel-618.zImage-dtb', 'reverbox-kernel-618-source.tar.xz', 'reverbox-kernel-618.config',
            'reverbox-kernel-61.zImage-dtb', 'reverbox-kernel-61-source.tar.xz', 'reverbox-rescue-apks.tar',
            'reverbox-rescue-arm', program_zip(version), 'reverbox-third-party-sources.tar.gz'] + list(NOTICES)


def panel_apk(version):
    """The tablet app as the release carries it."""
    return 'reverbox-panel-%s.apk' % version


def panel_unsigned(version):
    """The tablet app as the build makes it (tools/ci-build-panel.sh); it stays out of the release."""
    return 'reverbox-panel-%s-unsigned.apk' % version


def panel_code(version):
    """The app's versionCode for a release, as panel/tools/build-apk.sh numbers it: year, month and count, so
    that every later release has the higher number."""
    if not VERSION.fullmatch(version):
        raise Problem('%r is not a version such as v2027.1.2' % version)
    year, month, count = (int(n) for n in version[1:].split('.'))
    if count > 999:
        raise Problem('%s: the tablet app numbers at most 999 releases a month' % version)
    return year * 100000 + month * 1000 + count


def unsigned_names(version):
    """The release's files as the build makes them, in the order SHA256SUMS lists them."""
    return echo_names(version) + show_names(version) + [panel_unsigned(version)]


def release_names(version):
    names = echo_names(version) + show_names(version)
    return (names[:2] + ['manifest.json', 'manifest.json.sig'] + names[2:] + signed_names()
            + [panel_apk(version)])


def manifest_assets(version):
    """Every file the manifest names besides the daemon and the root filesystems."""
    return list(assets(version)) + athena_images(version) + [PR2H] + [n for b in SHOWS for n in show_rescue(b)]


def read_text(path):
    with open(path, encoding='utf-8-sig') as f:
        return f.read().replace('\r\n', '\n')


def write_text(path, text):
    with open(path, 'w', encoding='utf-8', newline='\n') as f:
        f.write(text)


def sha256(path):
    h = hashlib.sha256()
    with open(path, 'rb') as f:
        for block in iter(lambda: f.read(1 << 20), b''):
            h.update(block)
    return h.hexdigest()


def parse_sums(text, where):
    out = {}
    for line in text.splitlines():
        want, name = line.split(None, 1)
        if not re.fullmatch(r'[0-9a-f]{64}', want) or os.path.basename(name) != name:
            raise Problem('unreadable line in %s: %s' % (where, line))
        out[name] = want
    return out


def read_sums(path):
    return parse_sums(read_text(path), path)


def write_sums(folder, names):
    write_text(os.path.join(folder, 'SHA256SUMS'),
               ''.join('%s  %s\n' % (sha256(os.path.join(folder, n)), n) for n in names))


def check_sums(folder, names):
    """SHA256SUMS in folder lists exactly names, and each file is what it says."""
    sums = read_sums(os.path.join(folder, 'SHA256SUMS'))
    if sorted(sums) != sorted(names):
        raise Problem('SHA256SUMS lists %s, not %s' % (', '.join(sorted(sums)), ', '.join(sorted(names))))
    for name in names:
        path = os.path.join(folder, name)
        if not os.path.isfile(path) or sha256(path) != sums[name]:
            raise Problem('%s is missing or does not match SHA256SUMS' % name)


# ------------------------------------------------------------------------------------------ settings

def settings(env_file, version=''):
    """tools/release.env, with what a run of the build was given in place of it."""
    values = dict(re.findall(r'^([A-Z0-9_]+)=(\S+)$', read_text(env_file), re.M))
    if version:
        values['VERSION'] = version
    for key, pattern in (('VERSION', VERSION), ('TECHO5_BASE', re.compile(r'v\d+\.\d+\.\d+(\.\d+)?'))):
        if not pattern.fullmatch(values.get(key, '')):
            raise Problem('%s is %r in %s or in the run\'s inputs' % (key, values.get(key, ''), env_file))
    return values


# ------------------------------------------------------------------------------------------ release text

def notes_files(root, version):
    """The release's two texts, English and German. Both have to be there and say something."""
    out = []
    for language in ('en', 'de'):
        path = os.path.join(root, 'docs', 'releases', '%s.%s.md' % (version, language))
        if not os.path.isfile(path) or not read_text(path).strip():
            raise Problem('no release text at %s' % path)
        out.append(read_text(path).strip().replace('](docs/', '](https://github.com/%s/blob/main/docs/' % REPO))
    return out


def title_of(root, version):
    """As release.ps1 names it: a beta says so in its CHANGELOG.md heading, and only there."""
    log = os.path.join(root, 'CHANGELOG.md')
    beta = os.path.isfile(log) and re.search(r'^## %s \(Beta\)' % re.escape(version[1:]), read_text(log), re.M)
    return 'Reverbox %s%s' % (version, ' (Beta)' if beta else '')


def kernel_paragraph(root):
    """The paragraph on the kernels and their sources that release.ps1 adds, taken from it."""
    script = read_text(os.path.join(root, 'tools', 'release.ps1'))
    kernels = re.search(r'^\$linux61 = "(.*)"\s*$', script, re.M)
    paragraph = re.search(r'^\s*\$Notes \+= "`n`n(This release is for the Echo 2nd gen only\..*)"\s*$', script, re.M)
    if not kernels or not paragraph:
        raise Problem("release.ps1's paragraph on the kernels was not found")
    # release.ps1 builds the Echo 2nd gen's files alone and says so; the workflow's release has the Shows' too.
    only = 'This release is for the Echo 2nd gen only. Its kernels'
    return paragraph.group(1).replace(only, 'The Echo 2nd gen\'s kernels').replace('$linux61', kernels.group(1))


def release_body(root, version):
    en, de = notes_files(root, version)
    heading = '# \U0001F50A Reverbox %s' % version[1:]
    gb, german = FLAG % ('gb', 'English'), FLAG % ('de', 'Deutsch')
    return '\n\n'.join((
        '<a id="english"></a>\n%s &nbsp; <a href="#user-content-deutsch">%s</a>' % (gb, german),
        heading, en, '---',
        '<a id="deutsch"></a>\n<a href="#user-content-english">%s</a> &nbsp; %s' % (gb, german),
        heading, de, '---',
        '<details><summary>\U0001F4C4 Sources and licenses / Quellen und Lizenzen</summary>',
        kernel_paragraph(root), SHOW_PARAGRAPH, PANEL_PARAGRAPH % version, LICENSE_PARAGRAPH,
        '</details>')) + '\n'


def manifest_notes(root, version):
    """The text the manifest carries, for the update card."""
    en, de = notes_files(root, version)
    return '%s\n\n---\n\n## \U0001F1E9\U0001F1EA Deutsch\n\n%s' % (en, de)


# ------------------------------------------------------------------------------------------ programs

def run(args, **kwargs):
    r = subprocess.run(args, stdout=subprocess.PIPE, stderr=subprocess.PIPE, **kwargs)
    if r.returncode != 0:
        raise Problem('%s failed (%d): %s' % (' '.join(args[:3]), r.returncode,
                                              r.stderr.decode('utf-8', 'replace').strip()))
    return r.stdout


def gh(*args):
    return run(['gh'] + list(args)).decode('utf-8')


def releases(repo, gh=gh):
    """Every release of the repository, drafts too as far as the token sees them."""
    out = gh('api', '--paginate', 'repos/%s/releases' % repo, '--jq', '.[] | {id, tag_name, draft, prerelease}')
    return [json.loads(line) for line in out.splitlines() if line.strip()]


def refuse_published(found, tag):
    if any(r['tag_name'] == tag and not r['draft'] for r in found):
        raise Problem('%s is published already; a published release is never written over' % tag)


def on_main(root):
    return subprocess.run(['git', '-C', root, 'merge-base', '--is-ancestor', 'HEAD', 'origin/main']).returncode == 0


def gate(root, tag, repo=REPO, gh=gh, on_main=on_main):
    """What has to hold before a tag is built and released. Returns its settings."""
    values = settings(os.path.join(root, 'tools', 'release.env'))
    if tag != values['VERSION']:
        raise Problem('the tag is %s but tools/release.env says %s' % (tag, values['VERSION']))
    panel_code(tag)  # the tablet app has to be able to number it, before hours of building
    if not on_main(root):
        raise Problem('the commit of %s is not on main' % tag)
    notes_files(root, tag)
    refuse_published(releases(repo, gh), tag)
    return values


# ------------------------------------------------------------------------------------------ signing

def manifest_command(mkmanifest, folder, root, version, key_file, repo=REPO):
    """mkmanifest as tools/release.ps1 runs it."""
    path = lambda n: os.path.join(folder, n)  # noqa: E731
    cmd = [mkmanifest, '-version', version, '-title', title_of(root, version), '-notes', manifest_notes(root, version),
           '-release-url', 'https://github.com/%s/releases/tag/%s' % (repo, version),
           '-from', 'https://github.com/%s/releases/download/%s' % (repo, version),
           '-arm-dot', path('reverbox-echod-arm'), '-rootfs-arm-dot', path('reverbox-rootfs-%s.tar.gz' % version),
           '-expires', EXPIRES]
    for board in SHOWS:  # the Shows run from slots: a root filesystem each, no program of its own
        cmd += ['-rootfs', 'arm-%s=%s' % (board, path(show_rootfs(board, version)))]
    for name in manifest_assets(version):
        cmd += ['-asset', path(name)]
    return cmd + ['-out', path('manifest.json'), '-sign-key', key_file]


def sign_rescue(mkrescue, folder, version, key_file, private, env):
    """Each Show's rescue package gets the manifest and signature its loader checks (show/echod/cmd/mkrescue)."""
    for board, loader in SHOWS.items():
        tarball, manifest, signature = (os.path.join(folder, n) for n in show_rescue(board))
        out = os.path.join(private, 'rescue-' + board)
        r = subprocess.run([mkrescue, '-package', tarball, '-version', version, '-boards', loader, '-key', key_file,
                            '-out', out], env=env, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        if r.returncode != 0:
            return 'mkrescue', r.stderr
        for name, path in (('manifest.json', manifest), ('manifest.json.sig', signature)):
            with open(os.path.join(out, name), 'rb') as f, open(path, 'wb') as g:
                g.write(f.read())
    return '', b''


def sign(mkmanifest, mkrescue, folder, root, version, key):
    """Writes the rescue packages' manifests, then manifest.json, each with its signature. key, the base64 seed,
    is on disk only while the two programs read it, in a folder of this user alone, and in no argument or
    environment of them."""
    if not key or not key.strip():
        raise Problem('no signing key: REVERBOX_SIGN_KEY is empty')
    check_sums(folder, unsigned_names(version))
    env = {k: v for k, v in os.environ.items() if k not in SECRETS}
    with tempfile.TemporaryDirectory() as private:  # mode 0700
        key_file = os.path.join(private, 'sign.key')
        with os.fdopen(os.open(key_file, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600), 'w') as f:
            f.write(key.strip())
        failed, said = sign_rescue(mkrescue, folder, version, key_file, private, env)
        if not failed:
            r = subprocess.run(manifest_command(mkmanifest, folder, root, version, key_file), env=env,
                               stdout=subprocess.PIPE, stderr=subprocess.PIPE)
            failed, said = ('mkmanifest', r.stderr) if r.returncode != 0 else ('', b'')
    if failed:
        said = said.decode('utf-8', 'replace').replace(key.strip(), '***')
        raise Problem('%s failed: %s' % (failed, said.strip()))


def sdk_tool(name, args, env=None):
    """What apksigner or aapt2, from the newest build-tools of the Android SDK, says."""
    sdk = os.environ.get('ANDROID_SDK_ROOT') or os.environ.get('ANDROID_HOME')
    if not sdk:
        raise Problem('no Android SDK to run %s with: set ANDROID_SDK_ROOT' % name)
    folder = os.path.join(sdk, 'build-tools')
    versions = os.listdir(folder) if os.path.isdir(folder) else []
    names = (name + '.exe', name + '.bat') if os.name == 'nt' else (name,)
    for version in sorted(versions, key=lambda v: [int(n) for n in re.findall(r'\d+', v)], reverse=True):
        for candidate in names:
            path = os.path.join(folder, version, candidate)
            if os.path.isfile(path):
                return run([path] + args, env=env).decode('utf-8', 'replace')
    raise Problem('no %s in the build-tools of %s' % (name, sdk))


def check_panel(path, version, cert=PANEL_CERT, tool=None):
    """The signed tablet app is this release's: signed with the app's certificate and no other, and under the
    package name and version every tablet updates from."""
    tool = tool or sdk_tool
    name = os.path.basename(path)
    if not os.path.isfile(path):
        raise Problem('the tablet app %s is missing; no release without it' % name)
    certs = set(re.findall(r'certificate SHA-256 digest: *([0-9a-f]{64})', tool('apksigner',
                                                                               ['verify', '--print-certs', path])))
    if certs != {cert}:
        raise Problem('%s is signed with the certificate %s, not %s: no tablet would take it'
                      % (name, ', '.join(sorted(certs)) or '(none)', cert))
    badging = tool('aapt2', ['dump', 'badging', path])
    found = re.search(r"^package: name='([^']*)' versionCode='([^']*)' versionName='([^']*)'", badging, re.M)
    if not found:
        raise Problem('aapt2 says no package and version of %s' % name)
    wanted = (PANEL_APP, str(panel_code(version)), version[1:])
    for what, got, want in zip(('package name', 'versionCode', 'versionName'), found.groups(), wanted):
        if got != want:
            raise Problem('%s has the %s %s, not %s' % (name, what, got, want))
    if re.search(r'^application-debuggable', badging, re.M):
        raise Problem('%s is a debug build' % name)


def app_members(path):
    """{name: sha256} of an APK's entries, without those a signature adds."""
    with zipfile.ZipFile(path) as z:
        return {i.filename: hashlib.sha256(z.read(i)).hexdigest() for i in z.infolist()
                if not SIGNATURE_ENTRY.fullmatch(i.filename)}


def sign_panel(folder, version, keystore, password, cert=PANEL_CERT, tool=None):
    """Signs the build's unsigned tablet app as the release's and checks the result. keystore is the PKCS12
    keystore in base64; it is on disk only while apksigner reads it, under RUNNER_TEMP where there is one, and
    its password is in no argument."""
    tool = tool or sdk_tool
    if not (keystore or '').strip() or not password:
        raise Problem('no key for the tablet app, and no release without the app: set the secrets %s (the PKCS12 '
                      'keystore, base64) and %s of the environment "release"' % (PANEL_KEYSTORE, PANEL_PASSWORD))
    try:
        data = base64.b64decode(''.join(keystore.split()), validate=True)
    except ValueError:
        raise Problem('%s is not base64' % PANEL_KEYSTORE)
    check_sums(folder, unsigned_names(version))
    env = {k: v for k, v in os.environ.items() if k not in SECRETS}
    env[PANEL_PASSWORD] = password
    out = os.path.join(folder, panel_apk(version))
    with tempfile.TemporaryDirectory(dir=os.environ.get('RUNNER_TEMP') or None) as private:  # mode 0700
        key_file = os.path.join(private, 'panel.keystore')
        with os.fdopen(os.open(key_file, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600), 'wb') as f:
            f.write(data)
        try:
            tool('apksigner', ['sign', '--ks', key_file, '--ks-pass', 'env:' + PANEL_PASSWORD,
                               '--v4-signing-enabled', 'false', '--out', out,
                               os.path.join(folder, panel_unsigned(version))], env=env)
        except Problem as e:
            raise Problem('the tablet app was not signed: %s' % str(e).replace(password, '***'))
    try:
        check_panel(out, version, cert, tool)
    except Problem:
        if os.path.isfile(out):  # nothing later is to find an app that did not pass
            os.remove(out)
        raise


def verify(folder, root, version, public_key=None, repo=REPO, cert=PANEL_CERT, tool=None):
    """The signature against the release key the repository names (or public_key, a rehearsal's), every file
    against the manifest, and the tablet app against its certificate (cert, a rehearsal's own) and the build;
    then SHA256SUMS over all files of the release."""
    with open(os.path.join(folder, 'manifest.json'), 'rb') as f:
        raw = f.read()
    with open(os.path.join(folder, 'manifest.json.sig'), 'rb') as f:
        sig = f.read()
    try:
        key = base64.b64decode(public_key or reverboxlib.RELEASE_KEYS[repo], validate=True)
        signature = base64.b64decode(sig.strip(), validate=True)
    except (KeyError, ValueError):
        raise Problem('no readable release key or signature')
    if len(key) != 32 or len(signature) != 64 or not reverboxlib.ed25519_verify(key, raw, signature):
        raise Problem('manifest.json is not signed by the %s key' % ('rehearsal' if public_key else 'release'))
    manifest = json.loads(raw.decode('utf-8'))
    if manifest.get('version') != version:
        raise Problem('the manifest is for %s, not %s' % (manifest.get('version'), version))
    named = {}
    for section in ('binaries', 'rootfs', 'assets'):
        for entry in (manifest.get(section) or {}).values():
            name = entry['url'].rsplit('/', 1)[-1]
            if entry['url'] != 'https://github.com/%s/releases/download/%s/%s' % (repo, version, name):
                raise Problem('the manifest sends %s to %s' % (name, entry['url']))
            path = os.path.join(folder, name)
            if not os.path.isfile(path) or os.path.getsize(path) != entry['size'] or sha256(path) != entry['sha256']:
                raise Problem('%s is not what the manifest names' % name)
            named[name] = True
    want = {'reverbox-echod-arm', 'reverbox-rootfs-%s.tar.gz' % version} | set(manifest_assets(version))
    want |= {show_rootfs(b, version) for b in SHOWS}
    if set(named) != want:
        raise Problem('the manifest names %s, not %s' % (', '.join(sorted(named)), ', '.join(sorted(want))))
    # Each device takes the entry under its own key: a swapped one would put one board's system on another.
    rootfs = {key: entry['url'].rsplit('/', 1)[-1] for key, entry in (manifest.get('rootfs') or {}).items()}
    keys = {'arm-dot': 'reverbox-rootfs-%s.tar.gz' % version}
    keys.update(('arm-' + b, show_rootfs(b, version)) for b in SHOWS)
    if rootfs != keys:
        raise Problem('the manifest\'s root filesystems are %s, not %s' % (rootfs, keys))
    for board, loader in SHOWS.items():
        verify_rescue(folder, board, loader, version, key)
    apk = os.path.join(folder, panel_apk(version))
    check_panel(apk, version, cert, tool)
    if app_members(apk) != app_members(os.path.join(folder, panel_unsigned(version))):
        raise Problem('%s holds something else than the app the build made' % panel_apk(version))
    before = read_sums(os.path.join(folder, 'SHA256SUMS'))
    for name in unsigned_names(version):
        if before.get(name) != sha256(os.path.join(folder, name)):
            raise Problem('%s does not match the SHA256SUMS of the build' % name)
    write_sums(folder, release_names(version))
    check_sums(folder, release_names(version))


def verify_rescue(folder, board, loader, version, key):
    """A rescue package's manifest: signed with key, naming this package, this version and this board only."""
    tarball, manifest, signature = (os.path.join(folder, n) for n in show_rescue(board))
    with open(manifest, 'rb') as f:
        raw = f.read()
    with open(signature, 'rb') as f:
        try:
            sig = base64.b64decode(f.read().strip(), validate=True)
        except ValueError:
            sig = b''
    if len(sig) != 64 or not reverboxlib.ed25519_verify(key, raw, sig):
        raise Problem('%s is not signed by the manifest\'s key' % os.path.basename(manifest))
    m = json.loads(raw.decode('utf-8'))
    want = {'kind': 'reverbox-rescue', 'format': 1, 'version': version, 'boards': [loader],
            'sha256': sha256(tarball), 'size': os.path.getsize(tarball)}
    if m != want:
        raise Problem('%s does not name its package: %s' % (os.path.basename(manifest), m))


def throwaway_key(folder):
    """(base64 seed, base64 public key) of a new ed25519 key from openssl, for a rehearsal."""
    pem = os.path.join(folder, 'throwaway.pem')
    run(['openssl', 'genpkey', '-algorithm', 'ed25519', '-out', pem])
    private = run(['openssl', 'pkey', '-in', pem, '-outform', 'DER'])
    public = run(['openssl', 'pkey', '-in', pem, '-pubout', '-outform', 'DER'])
    os.remove(pem)
    # Both DER forms end in the 32 bytes themselves.
    return base64.b64encode(private[-32:]).decode(), base64.b64encode(public[-32:]).decode()


def throwaway_keystore(folder):
    """(base64 PKCS12 keystore, its password, sha256 of its certificate) of a new app key from the JDK's
    keytool, for a rehearsal."""
    path = os.path.join(folder, 'throwaway.p12')
    password = secrets.token_urlsafe(24)
    env = dict(os.environ, **{PANEL_PASSWORD: password})
    named = ['-keystore', path, '-alias', 'panel', '-storepass:env', PANEL_PASSWORD]
    run(['keytool', '-genkeypair', '-storetype', 'PKCS12', '-keyalg', 'RSA', '-keysize', '2048', '-validity', '1',
         '-dname', 'CN=rehearsal'] + named, env=env)
    der = run(['keytool', '-exportcert'] + named, env=env)
    with open(path, 'rb') as f:
        keystore = base64.b64encode(f.read()).decode()
    os.remove(path)
    return keystore, password, hashlib.sha256(der).hexdigest()


# ------------------------------------------------------------------------------------------ publishing

def rank(version):
    m = re.fullmatch(r'v?(\d+)\.(\d+)\.(\d+)', version or '')
    return tuple(int(n) for n in m.groups()) if m else None


def newer(version, than):
    """True unless than is a version at or above version."""
    a, b = rank(version), rank(than)
    return a is None or b is None or a > b


def promote(tag, repo=REPO, gh=gh):
    """Releases a published pre-release to everyone. Builds nothing and changes no file."""
    if not VERSION.fullmatch(tag):  # the dev release, above all
        raise Problem('%s is not a version such as v2027.1.2' % tag)
    found = [r for r in releases(repo, gh) if r['tag_name'] == tag]
    if not found:
        raise Problem('there is no release %s on %s' % (tag, repo))
    published = [r for r in found if not r['draft']]
    if not published:
        raise Problem('%s is a draft; publish makes the pre-release' % tag)
    if not published[0]['prerelease']:
        raise Problem('%s is released to everyone already' % tag)
    listed = gh('api', '--paginate', 'repos/%s/releases/%d/assets' % (repo, published[0]['id']),
                '--jq', '.[] | {name, digest}')
    there = {a['name']: a['digest'] for a in (json.loads(l) for l in listed.splitlines() if l.strip())}
    app = panel_apk(tag)
    sums = parse_sums(gh('release', 'download', tag, '--repo', repo, '-p', 'SHA256SUMS', '-O', '-'),
                      'the SHA256SUMS of %s' % tag) if 'SHA256SUMS' in there else {}
    if app not in sums or there.get(app) != 'sha256:' + sums[app]:
        raise Problem('%s has no tablet app %s as its SHA256SUMS lists it; a release without it is not complete'
                      % (tag, app))
    try:
        latest =gh('api', 'repos/%s/releases/latest' % repo, '--jq', '.tag_name').strip()
    except Problem as e:
        if '404' not in str(e):
            raise
        latest = ''
    move = newer(tag, latest)
    gh('api', '-X', 'PATCH', 'repos/%s/releases/%d' % (repo, published[0]['id']), '-F', 'prerelease=false',
       '-f', 'make_latest=%s' % ('true' if move else 'false'))
    print('released %s; %s' % (tag, 'it is the latest release' if move else 'latest stays on %s' % latest))


def publish(folder, root, version, repo=REPO, gh=gh):
    """A draft with every file first; published as a pre-release only once GitHub's digests match; the dev
    channel last.
    Whatever fails before that leaves a draft."""
    names = release_names(version) + ['SHA256SUMS']
    if not os.path.isfile(os.path.join(folder, panel_apk(version))):
        raise Problem('the tablet app %s is missing; no release without it' % panel_apk(version))
    check_sums(folder, release_names(version))
    found = releases(repo, gh)
    refuse_published(found, version)
    if not any(r['tag_name'] == 'dev' and not r['draft'] for r in found):
        raise Problem("no 'dev' release on %s, so nothing was published" % repo)
    for old in [r for r in found if r['tag_name'] == version and r['draft']]:
        gh('api', '-X', 'DELETE', 'repos/%s/releases/%d' % (repo, old['id']))
    with tempfile.TemporaryDirectory() as tmp:
        body = os.path.join(tmp, 'body.md')
        write_text(body, release_body(root, version))
        made = json.loads(gh('api', '-X', 'POST', 'repos/%s/releases' % repo, '-f', 'tag_name=%s' % version,
                             '-f', 'name=%s' % title_of(root, version), '-F', 'body=@%s' % body,
                             '-F', 'draft=true'))
    gh('release', 'upload', version, *[os.path.join(folder, n) for n in names], '--repo', repo)
    listed = gh('api', '--paginate', 'repos/%s/releases/%d/assets' % (repo, made['id']),
                '--jq', '.[] | {name, digest}')
    there = {a['name']: a['digest'] for a in (json.loads(l) for l in listed.splitlines() if l.strip())}
    want = {n: 'sha256:' + sha256(os.path.join(folder, n)) for n in names}
    if there != want:
        wrong = sorted(n for n in set(there) | set(want) if there.get(n) != want.get(n))
        raise Problem('the draft is not what was built (%s); it stays a draft' % ', '.join(wrong))
    # A pre-release is never "latest", so the stable channel waits for promote.
    gh('api', '-X', 'PATCH', 'repos/%s/releases/%d' % (repo, made['id']), '-F', 'draft=false',
       '-F', 'prerelease=true', '-f', 'make_latest=false')
    # The dev channel moves forward with every release and never back (release.ps1).
    try:
        dev = json.loads(gh('release', 'download', 'dev', '--repo', repo, '-p', 'manifest.json', '-O', '-'))['version']
    except (Problem, ValueError, KeyError):
        dev = ''
    if not newer(version, dev):
        print('dev channel left on %s, which is not older than %s' % (dev, version))
        return
    try:
        gh('release', 'upload', 'dev', os.path.join(folder, 'manifest.json'),
           os.path.join(folder, 'manifest.json.sig'), '--repo', repo, '--clobber')
    except Problem as e:
        raise Problem('published, but the dev channel was not updated: upload manifest.json and '
                      'manifest.json.sig to the dev release by hand (%s)' % e)
    print('published %s; dev channel moved from %s' % (version, dev or 'nothing'))


def rehearse(mkmanifest, mkrescue, folder, root, version):
    """Everything the release job does to the files, with keys made here and nothing sent anywhere."""
    with tempfile.TemporaryDirectory() as tmp:
        seed, public = throwaway_key(tmp)
        keystore, password, cert = throwaway_keystore(tmp)
    sign_panel(folder, version, keystore, password, cert=cert)
    sign(mkmanifest, mkrescue, folder, root, version, seed)
    verify(folder, root, version, public_key=public, cert=cert)
    try:
        verify(folder, root, version)
    except Problem:
        pass
    else:
        raise Problem('the throwaway signature passed as the release key\'s')
    try:
        check_panel(os.path.join(folder, panel_apk(version)), version)
    except Problem:
        pass
    else:
        raise Problem('the throwaway certificate passed as the tablet app\'s')
    print(release_body(root, version))
    print('rehearsal: signed and verified %d files; nothing published' % len(release_names(version)))


# ------------------------------------------------------------------------------------------ comparison

def archive_members(path):
    """{name: (what it is, its content's sha256, content when gzip)} of a tar or zip, or None. An APK is a zip
    without what its signature adds."""
    out = {}
    if path.endswith('.apk'):
        return {n: (0, digest, b'') for n, digest in app_members(path).items()}
    if path.endswith('.zip'):
        with zipfile.ZipFile(path) as z:
            for i in z.infolist():
                out[i.filename] = (i.external_attr, hashlib.sha256(z.read(i)).hexdigest(), b'')
        return out
    if not re.search(r'\.tar(\.gz|\.xz)?$', path):
        return None
    with tarfile.open(path, 'r:*') as t:
        for m in t:
            data = t.extractfile(m).read() if m.isfile() else b''
            name = m.name[2:] if m.name.startswith('./') else m.name
            out[name] = ((m.type, m.linkname, m.mode), hashlib.sha256(data).hexdigest(),
                         data if name.endswith('.gz') else b'')
    return out


def member_differences(a, b):
    lines = []
    for name in sorted(set(a) | set(b)):
        if name not in b:
            lines.append('only in the first: %s' % name)
        elif name not in a:
            lines.append('only in the second: %s' % name)
        elif a[name][1] != b[name][1]:
            same = a[name][2] and b[name][2] and gzip.decompress(a[name][2]) == gzip.decompress(b[name][2])
            lines.append('%s: %s' % (name, 'compressed differently, same content' if same else 'content differs'))
        elif a[name][0] != b[name][0]:
            lines.append('%s: type, link or mode differs' % name)
    return lines


def fetch_release(tag, name, folder, repo=REPO):
    path = os.path.join(folder, name)
    url = 'https://github.com/%s/releases/download/%s/%s' % (repo, tag, name)
    try:
        reverboxlib.netfetch.fetch_file(url, path, timeout=600)
    except OSError as e:
        raise Problem('could not fetch %s: %s' % (url, e))
    return path


def by_name(files):
    """{name to compare under: (file name, sha256)}: a build's unsigned tablet app is the release's signed
    one, and the signed one counts where a folder holds both."""
    out = {}
    for name in sorted(files, key=lambda n: (PANEL_NAME.fullmatch(n) is not None and '-unsigned' not in n, n)):
        found = PANEL_NAME.fullmatch(name)
        out['reverbox-panel-%s.apk' % found.group(1) if found else name] = (name, files[name])
    return out


def compare(first, second, out=print, members_shown=20):
    """Each file of the build in first against second (a folder or a release tag). Returns how many
    differ or are missing. The tablet app counts as the same when only its signature differs."""
    with tempfile.TemporaryDirectory() as tmp:
        tag = second if VERSION.fullmatch(second) and not os.path.isdir(second) else ''
        if tag:
            theirs = read_sums(fetch_release(tag, 'SHA256SUMS', tmp))
        else:
            if not os.path.isdir(second):
                raise Problem('%s is neither a folder nor a release tag' % second)
            theirs = {n: None for n in os.listdir(second) if os.path.isfile(os.path.join(second, n))}
        ours = by_name({n: None for n in os.listdir(first) if os.path.isfile(os.path.join(first, n))})
        theirs = by_name(theirs)
        # The signature and the manifest it covers are made after the build; SHA256SUMS follows from the rest.
        skip = {'manifest.json', 'manifest.json.sig', 'SHA256SUMS', 'RELEASE-NOTES.md'}
        bad = 0
        for name in sorted((set(ours) | set(theirs)) - skip):
            if name not in ours or name not in theirs:
                out('%-42s only in the %s' % (name, 'first' if name in ours else 'second'))
                bad += 1
                continue
            a = os.path.join(first, ours[name][0])
            other, want = theirs[name]
            mine = sha256(a)
            if mine == (want or sha256(os.path.join(second, other))):
                out('%-42s identical' % name)
                continue
            b = fetch_release(tag, other, tmp) if tag else os.path.join(second, other)
            if name.endswith('.apk') and app_members(a) == app_members(b):
                out('%-42s identical but for the signature' % name)
                continue
            bad += 1
            out('%-42s DIFFERS (%d and %d bytes)' % (name, os.path.getsize(a), os.path.getsize(b)))
            x, y = archive_members(a), archive_members(b)
            if x is None:
                continue
            lines = member_differences(x, y)
            if not lines:
                out('    the same members with the same content: only times, owners, order or compression')
            for line in lines[:members_shown]:
                out('    ' + line)
            if len(lines) > members_shown:
                out('    ... and %d more' % (len(lines) - members_shown))
        return bad


# ------------------------------------------------------------------------------------------ command line

def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = ap.add_subparsers(dest='command', required=True)
    p = sub.add_parser('compare')
    p.add_argument('first')
    p.add_argument('second')
    sub.add_parser('settings')
    sub.add_parser('gate').add_argument('--tag', required=True)
    sub.add_parser('promote').add_argument('--tag', required=True)
    for name in ('rehearse', 'sign', 'sign-panel', 'verify', 'publish'):
        p = sub.add_parser(name)
        p.add_argument('--dir', required=True)
        if name in ('rehearse', 'sign'):
            p.add_argument('--mkmanifest', required=True)
            p.add_argument('--mkrescue', required=True)
    a = ap.parse_args(argv)
    if a.command == 'compare':
        return 1 if compare(a.first, a.second) else 0
    if a.command == 'promote':
        promote(a.tag)
        return 0
    if a.command in ('settings', 'gate'):
        if a.command == 'gate':
            values = gate(ROOT, a.tag)
        else:
            values = settings(os.path.join(HERE, 'release.env'), os.environ.get('INPUT_VERSION', ''))
        lines = ''.join('%s=%s\n' % (k.lower(), v) for k, v in values.items())
        print(lines, end='')
        if os.environ.get('GITHUB_OUTPUT'):
            with open(os.environ['GITHUB_OUTPUT'], 'a', encoding='utf-8') as f:
                f.write(lines)
        return 0
    version = settings(os.path.join(HERE, 'release.env'), os.environ.get('INPUT_VERSION', ''))['VERSION']
    if a.command == 'rehearse':
        rehearse(a.mkmanifest, a.mkrescue, a.dir, ROOT, version)
    elif a.command == 'sign':
        sign(a.mkmanifest, a.mkrescue, a.dir, ROOT, version, os.environ.get('REVERBOX_SIGN_KEY', ''))
        print('manifest.json signed')
    elif a.command == 'sign-panel':
        sign_panel(a.dir, version, os.environ.get(PANEL_KEYSTORE, ''), os.environ.get(PANEL_PASSWORD, ''))
        print('%s signed with the app\'s certificate, versionCode %d' % (panel_apk(version), panel_code(version)))
    elif a.command == 'verify':
        verify(a.dir, ROOT, version)
        print('the signature is the release key\'s, and all %d files match' % len(release_names(version)))
    else:
        publish(a.dir, ROOT, version)
    return 0


if __name__ == '__main__':
    for stream in (sys.stdout, sys.stderr):
        stream.reconfigure(encoding='utf-8')
    try:
        sys.exit(main())
    except Problem as e:
        sys.exit(str(e))
