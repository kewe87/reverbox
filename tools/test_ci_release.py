#!/usr/bin/env python3
"""Tests of tools/ci-release.py and of what the build and release workflows rest on. Nothing leaves the
machine: gh, git's answers and mkmanifest are stand-ins. Needs openssl for the throwaway key.

    python3 tools/test_ci_release.py
"""
import ast
import base64
import glob
import hashlib
import importlib.util
import io
import json
import os
import re
import secrets
import shutil
import subprocess
import sys
import tarfile
import tempfile
import unittest
import zipfile
from contextlib import redirect_stdout
from unittest import mock

sys.dont_write_bytecode = True
HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(HERE)
spec = importlib.util.spec_from_file_location('ci_release', os.path.join(HERE, 'ci-release.py'))
ci = importlib.util.module_from_spec(spec)
spec.loader.exec_module(ci)

VERSION = 'v2026.12.3'


def put(path, data):
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, 'wb') as f:
        f.write(data if isinstance(data, bytes) else data.encode('utf-8'))
    return path


def a_repo(tmp, version=VERSION, changelog='## 2026.12.3\n'):
    root = os.path.join(tmp, 'repo')
    put(os.path.join(root, 'tools', 'release.env'),
        '# c\r\nVERSION=%s\r\nTECHO5_BASE=v1.0.117\r\n' % version)
    put(os.path.join(root, 'tools', 'release.ps1'), ci.read_text(os.path.join(HERE, 'release.ps1')))
    put(os.path.join(root, 'CHANGELOG.md'), changelog)
    put(os.path.join(root, 'docs', 'releases', version + '.en.md'), 'English [here](docs/details.md#x)\n')
    put(os.path.join(root, 'docs', 'releases', version + '.de.md'), 'Deutsch\n')
    return root


def an_apk(path, members=None, signature=False):
    """An APK as far as the release tools look into it: a zip, with the entries a signature adds if signed."""
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with zipfile.ZipFile(path, 'w') as z:
        for name, data in (members or {'AndroidManifest.xml': 'm', 'classes.dex': 'd'}).items():
            z.writestr(name, data)
        if signature:
            for name in ('META-INF/MANIFEST.MF', 'META-INF/PANEL.SF', 'META-INF/PANEL.RSA'):
                z.writestr(name, 'signature')
    return path


def a_sdk(cert=ci.PANEL_CERT, package=ci.PANEL_APP, code='202612003', name='2026.12.3', more='', calls=None,
          fail=False):
    """Stands for apksigner and aapt2: says what it is told to of every APK, and signs by copying it."""
    def tool(program, args, env=None):
        seen = {'program': program, 'args': list(args), 'env': env}
        if calls is not None:
            calls.append(seen)
        if program == 'aapt2':
            return ("package: name='%s' versionCode='%s' versionName='%s' platformBuildVersionName='14'\n"
                    "sdkVersion:'24'\n%s" % (package, code, name, more))
        if args[0] == 'sign':
            key = args[args.index('--ks') + 1]
            with open(key, 'rb') as f:
                seen.update(key=f.read(), key_file=key, mode=os.stat(key).st_mode & 0o777)
            if fail:
                raise ci.Problem('apksigner failed: wrong password ' + env[ci.PANEL_PASSWORD])
            out = args[args.index('--out') + 1]
            shutil.copy(args[-1], out)
            with zipfile.ZipFile(out, 'a') as z:
                z.writestr('META-INF/PANEL.RSA', 'signature')
            return ''
        return ('Signer #1 certificate DN: CN=x\nSigner #1 certificate SHA-256 digest: %s\n'
                'Signer #1 certificate SHA-1 digest: %s\n' % (cert, 'a' * 40))
    return tool


def a_build(tmp):
    folder = os.path.join(tmp, 'dist')
    for name in ci.unsigned_names(VERSION):
        path = os.path.join(folder, name)
        an_apk(path) if name.endswith('.apk') else put(path, 'the ' + name)
    ci.write_sums(folder, ci.unsigned_names(VERSION))
    return folder


def signed(path, key_pem):
    """path + '.sig' as the Go programs write it, signed with openssl."""
    subprocess.run(['openssl', 'pkeyutl', '-sign', '-rawin', '-inkey', key_pem, '-in', path,
                    '-out', path + '.bin'], check=True)
    with open(path + '.bin', 'rb') as f:
        put(path + '.sig', base64.b64encode(f.read()))
    os.remove(path + '.bin')


def a_rescue_manifest(folder, key_pem, board, loader, change=None):
    """A rescue package's manifest and signature as mkrescue writes them, under the release's names."""
    tarball, manifest, _ = (os.path.join(folder, n) for n in ci.show_rescue(board))
    m = {'kind': 'reverbox-rescue', 'format': 1, 'version': VERSION, 'boards': [loader],
         'sha256': ci.sha256(tarball), 'size': os.path.getsize(tarball)}
    if change:
        change(m)
    signed(put(manifest, json.dumps(m)), key_pem)


def a_signed_manifest(folder, key_pem, change=None, rescue=None):
    """manifest.json and .sig as mkmanifest writes them, and the rescue packages' beside it."""
    def entry(name):
        path = os.path.join(folder, name)
        return {'url': 'https://github.com/%s/releases/download/%s/%s' % (ci.REPO, VERSION, name),
                'sha256': ci.sha256(path), 'size': os.path.getsize(path)}
    for board, loader in ci.SHOWS.items():
        a_rescue_manifest(folder, key_pem, board, loader, rescue if board == 'athena' else None)
    rootfs = {'arm-dot': entry('reverbox-rootfs-%s.tar.gz' % VERSION)}
    rootfs.update(('arm-' + b, entry(ci.show_rootfs(b, VERSION))) for b in ci.SHOWS)
    manifest = {'version': VERSION, 'binaries': {'arm-dot': entry('reverbox-echod-arm')}, 'rootfs': rootfs,
                'assets': {n: entry(n) for n in ci.manifest_assets(VERSION)}}
    if change:
        change(manifest)
    signed(put(os.path.join(folder, 'manifest.json'), json.dumps(manifest)), key_pem)


def a_signed_files(folder):
    """Stand-ins for what the release job adds to a build."""
    put(os.path.join(folder, 'manifest.json'), '{}')
    for name in ['manifest.json.sig'] + ci.signed_names():
        put(os.path.join(folder, name), 'sig')
    an_apk(os.path.join(folder, ci.panel_apk(VERSION)), signature=True)


def a_key(tmp):
    pem = os.path.join(tmp, 'key.pem')
    subprocess.run(['openssl', 'genpkey', '-algorithm', 'ed25519', '-out', pem], check=True)
    der = subprocess.run(['openssl', 'pkey', '-in', pem, '-pubout', '-outform', 'DER'], check=True,
                         stdout=subprocess.PIPE).stdout
    return pem, base64.b64encode(der[-32:]).decode()


class Temp(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.tmp = folder.name


class Settings(Temp):
    def test_file_and_overrides(self):
        env = os.path.join(a_repo(self.tmp), 'tools', 'release.env')
        self.assertEqual(ci.settings(env)['TECHO5_BASE'], 'v1.0.117')
        self.assertEqual(ci.settings(env, 'v2027.1.2')['VERSION'], 'v2027.1.2')

    def test_refuses_what_is_not_a_version(self):
        env = os.path.join(a_repo(self.tmp), 'tools', 'release.env')
        for version in ('v1.2.3', 'v2026.13.1', 'v2026.12.3\nX=1'):
            with self.assertRaises(ci.Problem, msg=version):
                ci.settings(env, version)

    def test_refuses_a_file_without_the_base(self):
        env = put(os.path.join(self.tmp, 'release.env'), 'VERSION=%s\n' % VERSION)
        with self.assertRaises(ci.Problem):
            ci.settings(env)

    def test_the_repository_names_a_version_and_base(self):
        ci.settings(os.path.join(HERE, 'release.env'))

    def test_nothing_that_builds_names_another_source_of_the_voice_software(self):
        for name in ('release.ps1', 'ci-build.sh', 'ci-build-show.sh', 'ci-build-panel.sh', 'ci-release.py',
                     'linux/reverbox-sources.py', 'release.env',
                     '../.github/workflows/build.yml', '../.github/workflows/release.yml',
                     '../.github/workflows/check.yml'):
            text = ci.read_text(os.path.join(HERE, name))
            self.assertIsNone(re.search(r'kewe87/techo5|TECHO5_COMMIT|techo5_commit', text), name)

    def test_without_the_voice_software_the_package_step_stops(self):
        bash = shutil.which('bash')
        if os.name == 'nt' or not bash:
            self.skipTest('runs on Linux')
        tools = os.path.join(self.tmp, 'repo', 'tools')
        os.makedirs(tools)
        shutil.copy(os.path.join(HERE, 'ci-build.sh'), tools)
        done = subprocess.run([bash, os.path.join(tools, 'ci-build.sh'), 'package'], stdout=subprocess.PIPE,
                              stderr=subprocess.STDOUT, universal_newlines=True, timeout=60)
        self.assertNotEqual(done.returncode, 0)
        self.assertIn('no voice software', done.stdout)
        self.assertNotIn('fetching', done.stdout)
        self.assertFalse(os.path.exists(os.path.join(self.tmp, 'repo', 'build')), 'it fetched or built something')


class Gate(Temp):
    def gate(self, root, tag=VERSION, published=(), on_main=True):
        lines = ''.join(json.dumps({'id': i, 'tag_name': t, 'draft': d}) + '\n' for i, t, d in published)
        return ci.gate(root, tag, gh=lambda *a: lines, on_main=lambda _: on_main)

    def test_passes(self):
        self.assertEqual(self.gate(a_repo(self.tmp), published=[(1, VERSION, True)])['VERSION'], VERSION)

    def test_stops(self):
        root = a_repo(self.tmp)
        for kwargs, why in (({'tag': 'v2026.12.4'}, 'release.env says'), ({'on_main': False}, 'not on main'),
                            ({'published': [(1, VERSION, False)]}, 'published already')):
            with self.assertRaisesRegex(ci.Problem, why):
                self.gate(root, **kwargs)

    def test_stops_without_either_release_text(self):
        for language in ('en', 'de'):
            root = a_repo(os.path.join(self.tmp, language))
            os.remove(os.path.join(root, 'docs', 'releases', '%s.%s.md' % (VERSION, language)))
            with self.assertRaisesRegex(ci.Problem, 'no release text'):
                self.gate(root)


class Text(Temp):
    def test_body(self):
        body = ci.release_body(a_repo(self.tmp), VERSION)
        order = ['<a id="english"></a>', '# \U0001F50A Reverbox 2026.12.3', 'English [here]', '<a id="deutsch"></a>',
                 'Deutsch\n', '<details>', "The Echo 2nd gen's kernels", 'LibreEcho-Linux, commit a3a6',
                 'The Echo Show 5 1st and 2nd gen and the Echo Show 8 2nd gen run Linux 6.18.71', '`NOTICE-show`',
                 '`LICENCE.mediatek`', 'reverbox-panel-v2026.12.3.apk', ci.PANEL_CERT,
                 'in the attached `NOTICE` and `reverbox-licenses.zip`', 'CC BY 4.0', '</details>']
        places = [body.index(s, body.index(order[0])) for s in order]
        self.assertEqual(places, sorted(places))
        self.assertIn('flag-gb.svg', body)
        self.assertIn('](https://github.com/kewe87/reverbox/blob/main/docs/details.md#x)', body)
        self.assertNotIn('$linux61', body)
        self.assertNotIn('2nd gen only', body)

    def test_title_says_beta_only_for_its_own_heading(self):
        root = a_repo(self.tmp, changelog='## 2026.12.3\n\n## 2026.12.2 (Beta)\n')
        self.assertEqual(ci.title_of(root, VERSION), 'Reverbox v2026.12.3')
        self.assertEqual(ci.title_of(root, 'v2026.12.2'), 'Reverbox v2026.12.2 (Beta)')

    def test_the_repository_has_the_texts_of_its_version(self):
        ci.release_body(ROOT, ci.settings(os.path.join(HERE, 'release.env'))['VERSION'])


class LikeReleaseScript(unittest.TestCase):
    """The workflow signs and lists the same as tools/release.ps1."""
    script = ci.read_text(os.path.join(HERE, 'release.ps1'))

    def test_manifest_assets_and_expiry(self):
        named = re.findall(r'''-asset \(Join-Path \$out ['"]([^'"]+)['"]\)''', self.script)
        self.assertEqual([n.replace('$Version', VERSION) for n in named], list(ci.assets(VERSION)))
        self.assertIn("[string]$ManifestExpires = '%s'" % ci.EXPIRES, self.script)

    def test_file_names_and_order(self):
        block = self.script[self.script.index('\n$names = '):self.script.index('\nif ($ThirdPartySources) {\n    Copy')]
        names = [n.replace('$Version', VERSION) for n in re.findall(r'''['"]([^'"]+)['"]''', block)]
        echo = ci.echo_names(VERSION)
        self.assertEqual(names + ['reverbox-third-party-sources.tar.gz', 'NOTICE', 'reverbox-licenses.zip'],
                         echo[:2] + ['manifest.json', 'manifest.json.sig'] + echo[2:])
        self.assertEqual(sorted(ci.release_names(VERSION)),
                         sorted(echo + ['manifest.json', 'manifest.json.sig'] + ci.show_names(VERSION)
                                + ci.signed_names() + [ci.panel_apk(VERSION)]))
        # No Echo is offered the tablet app: the manifest it updates from does not name it.
        self.assertEqual([n for n in ci.manifest_assets(VERSION) if 'panel' in n], [])
        # The two the workflow adds are made by ci-build.sh, and are not in the manifest.
        build = ci.read_text(os.path.join(HERE, 'ci-build.sh'))
        self.assertIn('sha256sum NOTICE reverbox-licenses.zip >> SHA256SUMS', build)
        self.assertEqual(set(ci.NOTICES) & set(ci.ASSETS), set())

    def test_the_shows_files_are_those_their_build_makes(self):
        build = ci.read_text(os.path.join(HERE, 'ci-build-show.sh'))
        for name in ci.show_names(VERSION):
            pattern = re.escape(name.replace(VERSION, '$VERSION'))
            pattern = re.sub(r'athena|cronos618|checkers618', r'(?:athena|cronos618|checkers618|\\$b|\\$1)', pattern)
            self.assertRegex(build, pattern, name)

    def test_the_firmware_is_the_one_the_installer_asks_for(self):
        build = ci.read_text(os.path.join(HERE, 'ci-build-show.sh'))
        installer = ci.read_text(os.path.join(ROOT, 'show', 'tools', 'install-show5.py'))
        want = re.search(r"^PR2H_SHA = '([0-9a-f]{64})'$", installer, re.M).group(1)
        self.assertIn('\nPR2H_SHA256=%s\n' % want, build)
        self.assertIn("\nPR2H = '%s'\n" % ci.PR2H, installer)
        self.assertIn(ci.PR2H, ci.manifest_assets(VERSION))
        self.assertIn(ci.PR2H_LICENCE, ci.release_names(VERSION))
        for name in (ci.PR2H, ci.PR2H_LICENCE):
            self.assertIn(name, ci.read_text(os.path.join(ROOT, 'NOTICE')))

    def test_the_shows_build_puts_the_rescue_loader_in_and_insists_on_it(self):
        build = ci.read_text(os.path.join(HERE, 'ci-build-show.sh'))
        self.assertIn('-tags reverbox -trimpath -buildvcs=false', build)
        self.assertRegex(build, r'T5R_SIGVERIFY=\$work/t5-sigverify bash "\$SHOW/tools/linux/mt8163/kernel/build.sh"')
        self.assertRegex(build, r'T5R_SIGVERIFY=\$work/t5-sigverify APK=.* bash "\$SHOW/tools/linux/athena/mkstore.sh"')
        # Every board but the Show 8, by name of the board, so that a new Show 5 is not left out.
        self.assertRegex(build, r'if \[ "\$b" != athena \]; then\n\t\tlocal c\n\t\tc=\$\(codename "\$b"\)\n'
                         r'\t\tpython3 "\$SHOW/tools/linux/mt8163/kernel/check-boot\.py" --board "\$c" '
                         r'--system --require-loader')
        self.assertIn('inst.check_rescue_loader(', build)

    def test_the_shows_build_pins_what_the_other_does(self):
        build, show = (ci.read_text(os.path.join(HERE, n)) for n in ('ci-build.sh', 'ci-build-show.sh'))
        for name in ('ZIG', 'ZIG_URL', 'ZIG_SHA256'):
            line = re.search(r'^%s=.*$' % name, build, re.M).group(0)
            self.assertIn('\n%s\n' % line, show)
        base = ci.settings(os.path.join(HERE, 'release.env'))['TECHO5_BASE']
        self.assertIn('\nBASE_RELEASE=%s\n' % base, show)

    def test_the_shows_source_archive_takes_what_the_snapshot_has(self):
        """Without the downloads: the patches and licenses are read from show/ as it is."""
        spec = importlib.util.spec_from_file_location('sources', os.path.join(HERE, 'linux', 'reverbox-sources.py'))
        sources = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(sources)
        sources.download = lambda urls, cache, name, algorithm, want: b''
        members = sources.show_members(os.path.join(os.path.dirname(HERE), 'show'), '', VERSION)
        for name in ('licenses/mesa/exceptions/Linux-Syscall-Note', 'licenses/nqptp/COPYING',
                     'patches/shairport-sync-stdout-delay.patch', 'build-scripts/build-mesa.sh',
                     'build-scripts/mesa-armv7-cross.ini', 'build-scripts/build-jpeg.sh'):
            self.assertIn(name, members)
        self.assertEqual([n for n in members if n.startswith('patches/mesa')], [])
        names = [source[0] for source in sources.show_built_sources(os.path.join(os.path.dirname(HERE), 'show'))]
        self.assertIn('mesa-26.3.3.tar.xz', names)
        self.assertIn('libjpeg-turbo-3.2.2.tar.gz', names)

    def test_the_shows_helpers_are_the_ones_built_here(self):
        build = ci.read_text(os.path.join(HERE, 'ci-build-show.sh'))
        taken = build.split('\nprebuilt() {')[1].split('\n}\n')[0]
        for name in ('techo5-gpu', 'techo5-jpeg', 'mesa'):
            self.assertNotIn(name, taken)
        self.assertIn('\thelpers_ready ||\n\t\tdie "no helpers', build)
        workflow = ci.read_text(os.path.join(ROOT, '.github', 'workflows', 'build.yml'))
        for board in ci.SHOWS:
            self.assertIn('needs: [settings, show-kernel-%s, show-native, show-programs, show-helpers]' % board,
                          workflow)
        # Nothing goes on without every board's files.
        self.assertIn('needs: [settings, %s]' % ', '.join('show-' + b for b in ('athena', 'cronos618', 'checkers618')),
                      workflow)
        self.assertIn('needs: [settings, package, show, panel]', workflow)

    def test_unsigned_asks_for_no_key_and_publishes_nothing(self):
        self.assertIn('if ($Unsigned) { $DryRun = $true }', self.script)
        self.assertIn('if (-not $Unsigned -and (-not $SignKey', self.script)


# Stands for mkrescue: records the key file it was given and writes the three files.
FAKE_MKRESCUE = """import os, sys
args = sys.argv[1:]
value = lambda name: args[args.index(name) + 1]
with open(value('-key')) as f:
    key = f.read()
os.makedirs(value('-out'))
for name, data in (('rescue.tar.gz', 'x'), ('manifest.json', value('-boards')), ('manifest.json.sig', 'sig')):
    with open(os.path.join(value('-out'), name), 'w') as f:
        f.write(data)
if key == 'bad-rescue-key':
    sys.exit('cannot sign with ' + key)
"""


# Stands for mkmanifest: records what it was run with and writes the two files.
FAKE_MKMANIFEST = """import json, os, sys
args = sys.argv[1:]
key_file, out = args[args.index('-sign-key') + 1], args[args.index('-out') + 1]
with open(key_file) as f:
    key = f.read()
with open(out + '.seen', 'w') as f:
    json.dump({'args': args, 'key': key, 'key_file': key_file,
               'env': sorted(k for k in os.environ if k in ('REVERBOX_SIGN_KEY', 'GH_TOKEN'))}, f)
open(out, 'w').close()
if key == 'bad-key':
    sys.exit('cannot sign with ' + key)
"""


class Sign(Temp):
    def sign(self, key):
        fakes = {'mkmanifest': put(os.path.join(self.tmp, 'mkmanifest.py'), FAKE_MKMANIFEST),
                 'mkrescue': put(os.path.join(self.tmp, 'mkrescue.py'), FAKE_MKRESCUE)}
        folder, root = a_build(self.tmp), a_repo(self.tmp)
        real = subprocess.run

        def run(args, **kwargs):
            return real([sys.executable, fakes[args[0]]] + args[1:] if args[0] in fakes else args, **kwargs)
        with mock.patch.object(ci.subprocess, 'run', run), \
                mock.patch.dict(os.environ, {'REVERBOX_SIGN_KEY': key or 'x', 'GH_TOKEN': 't'}):
            ci.sign('mkmanifest', 'mkrescue', folder, root, VERSION, key)
        with open(os.path.join(folder, 'manifest.json.seen')) as f:
            return json.load(f)

    def test_key_only_in_a_file_that_is_gone_afterwards(self):
        seen = self.sign('the-secret-seed\n')
        self.assertEqual(seen['key'], 'the-secret-seed')
        self.assertFalse(os.path.exists(seen['key_file']))
        self.assertNotIn('the-secret-seed', ' '.join(seen['args']))
        self.assertEqual(seen['env'], [])
        self.assertEqual([a for i, a in enumerate(seen['args']) if seen['args'][i - 1] == '-asset'],
                         [os.path.join(self.tmp, 'dist', n) for n in ci.manifest_assets(VERSION)])
        self.assertEqual([a for i, a in enumerate(seen['args']) if seen['args'][i - 1] == '-rootfs'],
                         ['arm-%s=%s' % (b, os.path.join(self.tmp, 'dist', ci.show_rootfs(b, VERSION)))
                          for b in ('athena', 'cronos618', 'checkers618')])
        for board, loader in ci.SHOWS.items():
            with open(os.path.join(self.tmp, 'dist', ci.show_rescue(board)[1])) as f:
                self.assertEqual(f.read(), loader)

    def test_an_error_does_not_show_the_key(self):
        with self.assertRaises(ci.Problem) as caught:
            self.sign('bad-key')
        self.assertIn('***', str(caught.exception))
        self.assertNotIn('bad-key', str(caught.exception))

    def test_a_rescue_package_that_is_not_signed_stops_without_showing_the_key(self):
        with self.assertRaises(ci.Problem) as caught:
            self.sign('bad-rescue-key')
        self.assertIn('mkrescue failed', str(caught.exception))
        self.assertNotIn('bad-rescue-key', str(caught.exception))
        self.assertFalse(os.path.exists(os.path.join(self.tmp, 'dist', 'manifest.json')))

    def test_no_key(self):
        with self.assertRaisesRegex(ci.Problem, 'no signing key'):
            self.sign('')


class Verify(Temp):
    def setUp(self):
        super().setUp()
        self.folder, self.root = a_build(self.tmp), a_repo(self.tmp)
        self.pem, self.public = a_key(self.tmp)
        an_apk(os.path.join(self.folder, ci.panel_apk(VERSION)), signature=True)
        sdk = mock.patch.object(ci, 'sdk_tool', a_sdk())
        sdk.start()
        self.addCleanup(sdk.stop)

    def test_good_release_gets_the_full_sums(self):
        a_signed_manifest(self.folder, self.pem)
        ci.verify(self.folder, self.root, VERSION, public_key=self.public)
        self.assertEqual(list(ci.read_sums(os.path.join(self.folder, 'SHA256SUMS'))), ci.release_names(VERSION))
        self.assertEqual(ci.read_sums(os.path.join(self.folder, 'SHA256SUMS'))[ci.panel_apk(VERSION)],
                         ci.sha256(os.path.join(self.folder, ci.panel_apk(VERSION))))

    def test_stops_without_the_tablet_app_as_the_build_made_it(self):
        apk = os.path.join(self.folder, ci.panel_apk(VERSION))
        a_signed_manifest(self.folder, self.pem)
        os.remove(apk)
        with self.assertRaisesRegex(ci.Problem, 'is missing'):
            ci.verify(self.folder, self.root, VERSION, public_key=self.public)
        an_apk(apk, {'AndroidManifest.xml': 'm', 'classes.dex': 'another'}, signature=True)
        with self.assertRaisesRegex(ci.Problem, 'something else than'):
            ci.verify(self.folder, self.root, VERSION, public_key=self.public)
        an_apk(apk, signature=True)
        with mock.patch.object(ci, 'sdk_tool', a_sdk(cert='0' * 64)):
            with self.assertRaisesRegex(ci.Problem, 'signed with the certificate'):
                ci.verify(self.folder, self.root, VERSION, public_key=self.public)

    def test_uses_the_repository_key_when_given_none(self):
        a_signed_manifest(self.folder, self.pem)
        with self.assertRaisesRegex(ci.Problem, 'not signed by the release key'):
            ci.verify(self.folder, self.root, VERSION)
        with mock.patch.dict(ci.reverboxlib.RELEASE_KEYS, {ci.REPO: self.public}):
            ci.verify(self.folder, self.root, VERSION)

    def test_stops(self):
        cases = (
            (lambda m: m.update(version='v2026.12.4'), 'manifest is for'),
            (lambda m: m['assets'].pop('reverbox-rescue-arm'), 'the manifest names'),
            (lambda m: m['binaries']['arm-dot'].update(url='https://example.invalid/reverbox-echod-arm'), 'sends'),
            (lambda m: m['rootfs']['arm-dot'].update(sha256='0' * 64), 'not what the manifest names'),
            (lambda m: m['rootfs'].update({'arm-athena': m['rootfs']['arm-cronos618'],
                                           'arm-cronos618': m['rootfs']['arm-athena']}), 'root filesystems are'),
            (lambda m: m['rootfs'].pop('arm-athena'), 'the manifest names'),
            (lambda m: m['rootfs'].pop('arm-checkers618'), 'the manifest names'),
            (lambda m: m['rootfs'].update({'arm-checkers618': m['rootfs']['arm-cronos618'],
                                           'arm-cronos618': m['rootfs']['arm-checkers618']}), 'root filesystems are'),
            (lambda m: m['assets'].pop('mt7668pr2h.bin'), 'the manifest names'),
            (lambda m: m['assets'].pop('reverbox-boot-athena-%s.img' % VERSION), 'the manifest names'),
            (lambda m: m['assets'].pop('reverbox-system-athena-%s.img.gz' % VERSION), 'the manifest names'),
        )
        for change, why in cases:
            a_signed_manifest(self.folder, self.pem, change)
            with self.assertRaisesRegex(ci.Problem, why):
                ci.verify(self.folder, self.root, VERSION, public_key=self.public)

    def test_stops_without_any_one_file_of_the_show_5_1st_gen(self):
        names = [n for n in ci.unsigned_names(VERSION) if 'checkers618' in n or n in (ci.PR2H, ci.PR2H_LICENCE)]
        self.assertEqual(len(names), 7, names)
        for name in names:
            a_signed_manifest(self.folder, self.pem)
            path = os.path.join(self.folder, name)
            os.rename(path, path + '.away')
            with self.assertRaises((ci.Problem, OSError), msg=name):
                ci.verify(self.folder, self.root, VERSION, public_key=self.public)
            os.rename(path + '.away', path)

    def test_stops_on_a_rescue_package_that_is_not_its_boards(self):
        for change in (lambda m: m.update(boards=['cronos']), lambda m: m.update(version='v2026.12.4'),
                       lambda m: m.update(sha256='0' * 64)):
            a_signed_manifest(self.folder, self.pem, rescue=change)
            with self.assertRaisesRegex(ci.Problem, 'does not name its package'):
                ci.verify(self.folder, self.root, VERSION, public_key=self.public)

        def stale(m):  # signed by the right key, listed by the manifest, but changed after it was signed
            path = os.path.join(self.folder, ci.show_rescue('athena')[1])
            with open(path, 'ab') as f:
                f.write(b' ')
            name = os.path.basename(path)
            m['assets'][name].update(sha256=ci.sha256(path), size=os.path.getsize(path))
        a_signed_manifest(self.folder, self.pem, stale)
        with self.assertRaisesRegex(ci.Problem, 'is not signed by'):
            ci.verify(self.folder, self.root, VERSION, public_key=self.public)

    def test_stops_on_a_changed_manifest_or_file(self):
        a_signed_manifest(self.folder, self.pem)
        with open(os.path.join(self.folder, 'manifest.json'), 'ab') as f:
            f.write(b' ')
        with self.assertRaisesRegex(ci.Problem, 'not signed'):
            ci.verify(self.folder, self.root, VERSION, public_key=self.public)
        a_signed_manifest(self.folder, self.pem)
        put(os.path.join(self.folder, 'reverbox-kernel-618.config'), 'changed')  # not in the manifest
        with self.assertRaisesRegex(ci.Problem, 'SHA256SUMS of the build'):
            ci.verify(self.folder, self.root, VERSION, public_key=self.public)

    def test_stops_without_the_program_zip_or_with_a_byte_of_it_changed(self):
        a_signed_manifest(self.folder, self.pem)
        path = os.path.join(self.folder, ci.program_zip(VERSION))
        with open(path, 'rb') as f:
            data = f.read()
        put(path, data[:-1] + bytes([data[-1] ^ 1]))
        with self.assertRaisesRegex(ci.Problem, 'not what the manifest names'):
            ci.verify(self.folder, self.root, VERSION, public_key=self.public)
        os.remove(path)
        with self.assertRaisesRegex(ci.Problem, 'not what the manifest names'):
            ci.verify(self.folder, self.root, VERSION, public_key=self.public)

    def test_throwaway_key_signs_for_openssl(self):
        seed, public = ci.throwaway_key(self.tmp)
        self.assertEqual((len(base64.b64decode(seed)), len(base64.b64decode(public))), (32, 32))
        self.assertEqual(glob.glob(os.path.join(self.tmp, 'throwaway*')), [])


class Panel(Temp):
    def check(self, **sdk):
        apk = an_apk(os.path.join(self.tmp, ci.panel_apk(VERSION)), signature=True)
        ci.check_panel(apk, VERSION, tool=a_sdk(**sdk))

    def test_a_good_app_passes(self):
        self.check()

    def test_stops_without_the_app(self):
        with self.assertRaisesRegex(ci.Problem, 'reverbox-panel-v2026.12.3.apk is missing'):
            ci.check_panel(os.path.join(self.tmp, ci.panel_apk(VERSION)), VERSION, tool=a_sdk())

    def test_stops_on_another_certificate(self):
        second = '%s\nSigner #2 certificate SHA-256 digest: %s' % (ci.PANEL_CERT, '1' * 64)
        for cert in ('0' * 64, second, 'none'):
            with self.assertRaisesRegex(ci.Problem, 'signed with the certificate', msg=cert):
                self.check(cert=cert)
        self.assertEqual(ci.PANEL_CERT, '3210bce95df2bdec259937dea7178538d7700f70760b5f22b5fdd115bf0c6e98')

    def test_stops_on_another_package_version_code_or_name(self):
        for sdk, why in (({'package': 'app.techo5.panel'}, 'has the package name app.techo5.panel,'),
                         ({'code': '528136'}, 'has the versionCode 528136, not 202612003'),
                         ({'code': '202612004'}, 'versionCode'),
                         ({'name': '0.1.528136'}, 'has the versionName 0.1.528136, not 2026.12.3'),
                         ({'name': 'v2026.12.3'}, 'versionName'),
                         ({'more': 'application-debuggable\n'}, 'debug build')):
            with self.assertRaisesRegex(ci.Problem, why, msg=sdk):
                self.check(**sdk)

    def test_the_version_code_rises_over_months_and_years(self):
        releases = ['v2026.12.999', 'v2027.1.1', 'v2027.1.3', 'v2027.1.999', 'v2027.2.1', 'v2027.9.999',
                    'v2027.10.1', 'v2027.12.999', 'v2028.1.1']
        codes = [ci.panel_code(v) for v in releases]
        self.assertEqual(codes, sorted(set(codes)))
        self.assertEqual(ci.panel_code('v2027.1.3'), 202701003)
        self.assertGreater(ci.panel_code('v2027.1.1'), 528136)  # the app tablets have had until now
        self.assertLess(ci.panel_code('v2099.12.999'), 2100000000)  # Android's highest
        with self.assertRaisesRegex(ci.Problem, 'at most 999'):
            ci.panel_code('v2027.1.1000')

    def test_the_build_script_numbers_the_app_the_same(self):
        sh = shutil.which('sh')
        if not sh:
            self.skipTest('no sh')
        for version in ('v2026.12.999', 'v2027.1.3', 'v2027.10.1'):
            done = subprocess.run([sh, 'panel/tools/build-apk.sh'], cwd=ROOT, capture_output=True, text=True,
                                  env=dict(os.environ, RELEASE_VERSION=version, PRINT_VERSION='1'))
            self.assertEqual(done.stdout.split(), [str(ci.panel_code(version)), version[1:]], done.stderr)

    def test_the_build_makes_the_app_the_release_wants(self):
        script = ci.read_text(os.path.join(HERE, 'ci-build-panel.sh'))
        self.assertIn('\nPANEL_APP=%s\n' % ci.PANEL_APP, script)
        self.assertIn('PANEL_APP_ID=$PANEL_APP ', script)
        self.assertIn('UNSIGNED=1 ', script)
        self.assertIn('"$CI_OUT/%s"' % ci.panel_unsigned('$VERSION'), script)
        build = ci.read_text(os.path.join(ROOT, '.github', 'workflows', 'build.yml'))
        self.assertIn('bash tools/ci-build-panel.sh', build)
        self.assertIn('go test -tags panel,reverbox ./...',
                      ci.read_text(os.path.join(ROOT, '.github', 'workflows', 'check.yml')))

    def test_a_release_without_a_version_the_app_can_number_does_not_start(self):
        with self.assertRaisesRegex(ci.Problem, 'at most 999'):
            ci.gate(a_repo(self.tmp, version='v2027.1.1000'), 'v2027.1.1000', gh=lambda *a: '',
                    on_main=lambda _: True)


class SignPanel(Temp):
    KEYSTORE = base64.b64encode(b'a keystore').decode()

    def setUp(self):
        super().setUp()
        self.folder = a_build(self.tmp)
        self.out = os.path.join(self.folder, ci.panel_apk(VERSION))
        self.calls = []
        self.word = secrets.token_hex(16)

    def sign(self, keystore=KEYSTORE, word=None, **sdk):
        word = self.word if word is None else word
        private = os.path.join(self.tmp, 'runner')
        os.makedirs(private, exist_ok=True)
        others = {name: 'x' for name in ci.SECRETS}
        with mock.patch.dict(os.environ, dict(others, RUNNER_TEMP=private)):
            try:
                ci.sign_panel(self.folder, VERSION, keystore, word, tool=a_sdk(calls=self.calls, **sdk))
            finally:
                self.assertEqual(os.listdir(private), [], 'the keystore was left behind')

    def test_signs_with_the_key_only_in_a_file_that_is_gone_afterwards(self):
        self.sign(keystore=self.KEYSTORE[:8] + '\n' + self.KEYSTORE[8:])
        seen = self.calls[0]
        self.assertEqual(seen['key'], b'a keystore')
        self.assertFalse(os.path.exists(seen['key_file']))
        self.assertEqual(os.path.dirname(os.path.dirname(seen['key_file'])), os.path.join(self.tmp, 'runner'))
        if os.name == 'posix':
            self.assertEqual(seen['mode'], 0o600)
        self.assertNotIn(self.word, ' '.join(seen['args']))
        self.assertIn('env:' + ci.PANEL_PASSWORD, seen['args'])
        self.assertEqual(sorted(set(seen['env']) & set(ci.SECRETS)), [ci.PANEL_PASSWORD])
        self.assertEqual(ci.app_members(self.out), ci.app_members(
            os.path.join(self.folder, ci.panel_unsigned(VERSION))))

    def test_without_either_secret_it_says_which_to_set(self):
        for keystore, word in (('', None), (self.KEYSTORE, ''), ('\n', None)):
            with self.assertRaisesRegex(ci.Problem, 'REVERBOX_PANEL_KEYSTORE .*REVERBOX_PANEL_KEYSTORE_PASSWORD'):
                self.sign(keystore, word)
        self.assertEqual((self.calls, os.path.exists(self.out)), ([], False))

    def test_stops_on_a_keystore_that_is_not_base64(self):
        with self.assertRaisesRegex(ci.Problem, 'is not base64'):
            self.sign(keystore='not base64!')
        self.assertEqual(self.calls, [])

    def test_an_error_does_not_show_the_password(self):
        with self.assertRaises(ci.Problem) as caught:
            self.sign(fail=True)
        self.assertIn('***', str(caught.exception))
        self.assertNotIn(self.word, str(caught.exception))

    def test_an_app_that_does_not_pass_is_not_left_in_the_folder(self):
        for sdk in ({'cert': '0' * 64}, {'code': '5'}, {'name': '1'}):
            with self.assertRaises(ci.Problem, msg=sdk):
                self.sign(**sdk)
            self.assertFalse(os.path.exists(self.out), sdk)

    def test_signs_only_the_app_the_build_made(self):
        an_apk(os.path.join(self.folder, ci.panel_unsigned(VERSION)), {'classes.dex': 'put there later'})
        with self.assertRaisesRegex(ci.Problem, 'does not match SHA256SUMS'):
            self.sign()
        self.assertEqual(self.calls, [])

    def test_a_rehearsals_keystore_comes_from_keytool(self):
        if not shutil.which('keytool'):
            self.skipTest('no keytool')
        keystore, word, cert = ci.throwaway_keystore(self.tmp)
        self.assertGreater(len(base64.b64decode(keystore)), 1000)
        self.assertRegex(cert, r'^[0-9a-f]{64}$')
        self.assertNotEqual(cert, ci.PANEL_CERT)
        self.assertEqual(glob.glob(os.path.join(self.tmp, 'throwaway*')), [])


class FakeGitHub:
    def __init__(self, found=((1, 'dev', False),), dev='v2026.12.2', latest='v2026.12.2', wrong=''):
        self.found, self.dev, self.latest, self.wrong = list(found), dev, latest, wrong
        self.calls, self.assets, self.body, self.sums = [], {}, '', ''

    def __call__(self, *args):
        self.calls.append(' '.join(args))
        if args[:2] == ('api', '--paginate') and args[2].endswith('/releases'):
            return ''.join(json.dumps({'id': r[0], 'tag_name': r[1], 'draft': r[2], 'prerelease': any(r[3:])}) + '\n'
                           for r in self.found)
        if args[:2] == ('api', '--paginate'):
            return ''.join(json.dumps({'name': n, 'digest': 'sha256:0' if n == self.wrong else d}) + '\n'
                           for n, d in self.assets.items())
        if args[:3] == ('api', '-X', 'POST'):
            self.body = ci.read_text([a for a in args if a.startswith('body=@')][0][6:])
            return '{"id": 7}'
        if args[:2] == ('release', 'upload') and args[2] != 'dev':
            for path in args[3:-2]:
                with open(path, 'rb') as f:
                    self.assets[os.path.basename(path)] = 'sha256:' + hashlib.sha256(f.read()).hexdigest()
        if args[0] == 'api' and args[1].endswith('/releases/latest'):
            return self.latest + '\n'
        if args[:2] == ('release', 'download'):
            return self.sums if 'SHA256SUMS' in args else json.dumps({'version': self.dev})
        return ''

    def did(self, word):
        return [c for c in self.calls if word in c]


class Publish(Temp):
    def publish(self, github):
        folder, root = a_build(self.tmp), a_repo(self.tmp)
        a_signed_files(folder)
        ci.write_sums(folder, ci.release_names(VERSION))
        with redirect_stdout(io.StringIO()):
            ci.publish(folder, root, VERSION, gh=github)

    def test_draft_then_digests_then_published_then_dev(self):
        g = FakeGitHub()
        self.publish(g)
        order = [next(i for i, c in enumerate(g.calls) if w in c)
                 for w in ('draft=true', 'release upload %s' % VERSION, '/releases/7/assets', 'draft=false',
                           'release upload dev')]
        self.assertEqual(order, sorted(order))
        self.assertIn('prerelease=true', g.did('draft=false')[0])
        self.assertIn('make_latest=false', g.did('draft=false')[0])
        self.assertEqual(g.did('releases/latest'), [])
        self.assertEqual(sorted(g.assets), sorted(ci.release_names(VERSION) + ['SHA256SUMS']))
        self.assertIn('<details>', g.body)

    def test_nothing_is_published_without_the_program_zip_as_built(self):
        for name, change in (('changed', lambda p: put(p, 'the Reverbox-%s.zi!' % VERSION)), ('gone', os.remove)):
            g = FakeGitHub()
            folder, root = a_build(os.path.join(self.tmp, name)), a_repo(os.path.join(self.tmp, name))
            a_signed_files(folder)
            ci.write_sums(folder, ci.release_names(VERSION))
            change(os.path.join(folder, ci.program_zip(VERSION)))
            with self.assertRaisesRegex(ci.Problem, 'missing or does not match'):
                ci.publish(folder, root, VERSION, gh=g)
            self.assertEqual(g.calls, [])

    def test_nothing_is_published_without_the_tablet_app(self):
        g = FakeGitHub()
        folder, root = a_build(self.tmp), a_repo(self.tmp)
        a_signed_files(folder)
        ci.write_sums(folder, ci.release_names(VERSION))
        os.remove(os.path.join(folder, ci.panel_apk(VERSION)))
        with self.assertRaisesRegex(ci.Problem, 'the tablet app reverbox-panel-v2026.12.3.apk is missing'):
            ci.publish(folder, root, VERSION, gh=g)
        self.assertEqual(g.calls, [])

    def test_published_release_is_left_alone(self):
        g = FakeGitHub(found=[(1, 'dev', False), (2, VERSION, False)])
        with self.assertRaisesRegex(ci.Problem, 'published already'):
            self.publish(g)
        self.assertEqual(len(g.calls), 1)

    def test_no_dev_release_publishes_nothing(self):
        g = FakeGitHub(found=[])
        with self.assertRaisesRegex(ci.Problem, "no 'dev' release"):
            self.publish(g)
        self.assertEqual(len(g.calls), 1)

    def test_wrong_digest_stays_a_draft(self):
        g = FakeGitHub(wrong='reverbox-echod-arm')
        with self.assertRaisesRegex(ci.Problem, 'stays a draft'):
            self.publish(g)
        self.assertEqual(g.did('draft=false') + g.did('upload dev'), [])

    def test_an_old_draft_is_replaced_and_dev_does_not_move_back(self):
        g = FakeGitHub(found=[(1, 'dev', False), (5, VERSION, True)], dev='v2026.12.4')
        self.publish(g)
        self.assertEqual(len(g.did('DELETE repos/kewe87/reverbox/releases/5')), 1)
        self.assertEqual(g.did('upload dev'), [])

    def test_a_published_pre_release_is_left_alone(self):
        g = FakeGitHub(found=[(1, 'dev', False), (2, VERSION, False, True)])
        with self.assertRaisesRegex(ci.Problem, 'published already'):
            self.publish(g)
        self.assertEqual(len(g.calls), 1)

    def test_version_order(self):
        self.assertTrue(ci.newer('v2026.12.10', 'v2026.12.9'))
        self.assertTrue(ci.newer('v2027.1.1', 'v2026.12.9'))
        self.assertFalse(ci.newer('v2026.12.3', 'v2026.12.3'))


def released(**github):
    """A GitHub with the pre-release of VERSION, its tablet app and its SHA256SUMS."""
    g = FakeGitHub(found=[(5, VERSION, False, True)], **github)
    g.assets = {ci.panel_apk(VERSION): 'sha256:' + '1' * 64, 'SHA256SUMS': 'sha256:' + '2' * 64}
    g.sums = '%s  %s\n' % ('1' * 64, ci.panel_apk(VERSION))
    return g


class Promote(Temp):
    def promote(self, github, tag=VERSION):
        with redirect_stdout(io.StringIO()):
            ci.promote(tag, gh=github)

    def test_releases_the_pre_release_to_everyone_and_changes_no_file(self):
        g = released()
        self.promote(g)
        patch = g.did('PATCH')
        self.assertEqual(patch, ['api -X PATCH repos/kewe87/reverbox/releases/5 -F prerelease=false '
                                 '-f make_latest=true'])
        self.assertEqual(g.did('upload') + g.did('POST') + g.did('DELETE'), [])
        self.assertEqual(g.did('release download'),
                         ['release download v2026.12.3 --repo kewe87/reverbox -p SHA256SUMS -O -'])

    def test_stops_without_the_tablet_app(self):
        apk = ci.panel_apk(VERSION)
        for change in (lambda g: g.assets.pop(apk), lambda g: g.assets.update({apk: 'sha256:' + '3' * 64}),
                       lambda g: setattr(g, 'sums', '%s  reverbox-echod-arm\n' % ('1' * 64)),
                       lambda g: g.assets.pop('SHA256SUMS')):
            g = released()
            change(g)
            with self.assertRaisesRegex(ci.Problem, 'no tablet app %s' % apk):
                self.promote(g)
            self.assertEqual(g.did('PATCH'), [])

    def test_an_older_version_does_not_become_latest(self):
        g = released(latest='v2027.1.1')
        self.promote(g)
        self.assertIn('prerelease=false', g.did('PATCH')[0])
        self.assertIn('make_latest=false', g.did('PATCH')[0])

    def test_stops(self):
        for found, tag, why in (((), VERSION, 'there is no release'),
                                (((5, VERSION, True),), VERSION, 'is a draft'),
                                (((5, VERSION, True, True),), VERSION, 'is a draft'),
                                (((5, VERSION, False),), VERSION, 'released to everyone already'),
                                (((1, 'dev', False, True),), 'dev', 'is not a version')):
            g = FakeGitHub(found=found)
            with self.assertRaisesRegex(ci.Problem, why):
                self.promote(g, tag)
            self.assertEqual(g.did('PATCH'), [])


def a_tar(path, members, mtime=0):
    with tarfile.open(path, 'w:gz') as t:
        for name, data in members.items():
            info = tarfile.TarInfo(name)
            info.size, info.mtime = len(data), mtime
            t.addfile(info, io.BytesIO(data))


class Compare(Temp):
    def compare(self, first, second):
        lines = []
        return ci.compare(first, second, out=lines.append), '\n'.join(lines)

    def test_says_what_differs(self):
        import gzip
        a, b = os.path.join(self.tmp, 'a'), os.path.join(self.tmp, 'b')
        for folder, mtime, level in ((a, 1, 1), (b, 2, 9)):
            os.makedirs(folder)
            put(os.path.join(folder, 'same'), 'x')
            put(os.path.join(folder, 'other'), folder)
            a_tar(os.path.join(folder, 'times.tar.gz'), {'f': b'1'}, mtime)
            a_tar(os.path.join(folder, 'root.tar.gz'),
                  {'w.gz': gzip.compress(b'w' * 999 + b'abc' * 99, level, mtime=0), folder[-1]: b'',
                   'c': folder.encode()}, mtime)
        put(os.path.join(a, 'manifest.json'), 'left out')
        bad, out = self.compare(a, b)
        self.assertEqual(bad, 3, out)
        self.assertRegex(out, r'same +identical')
        self.assertRegex(out, r'other +DIFFERS')
        self.assertIn('only times, owners, order or compression', out)
        self.assertIn('c: content differs', out)
        self.assertIn('w.gz: compressed differently, same content', out)
        self.assertIn('only in the first: a', out)
        self.assertNotIn('manifest.json', out)

    def test_looks_into_a_zip(self):
        a, b = os.path.join(self.tmp, 'a'), os.path.join(self.tmp, 'b')
        for folder, text in ((a, 'one'), (b, 'two')):
            os.makedirs(folder)
            with zipfile.ZipFile(os.path.join(folder, 'l.zip'), 'w') as z:
                z.writestr('NOTICE', text)
        self.assertIn('NOTICE: content differs', self.compare(a, b)[1])

    def test_the_tablet_app_may_differ_by_its_signature_only(self):
        release, build = os.path.join(self.tmp, 'release'), os.path.join(self.tmp, 'build')
        unsigned = ci.panel_unsigned(VERSION)
        an_apk(os.path.join(release, ci.panel_apk(VERSION)), signature=True)
        an_apk(os.path.join(build, unsigned))
        bad, out = self.compare(build, release)
        self.assertEqual(bad, 0, out)
        self.assertIn('identical but for the signature', out)
        self.assertEqual(self.compare(release, build)[0], 0)
        an_apk(os.path.join(build, unsigned), {'AndroidManifest.xml': 'm', 'classes.dex': 'other'})
        bad, out = self.compare(build, release)
        self.assertEqual(bad, 1, out)
        self.assertIn('classes.dex: content differs', out)
        self.assertNotIn('META-INF', out)

    def test_identical_and_missing(self):
        a, b = os.path.join(self.tmp, 'a'), os.path.join(self.tmp, 'b')
        put(os.path.join(a, 'f'), '1')
        put(os.path.join(b, 'f'), '1')
        self.assertEqual(self.compare(a, b)[0], 0)
        put(os.path.join(b, 'g'), '1')
        self.assertEqual(self.compare(a, b)[0], 1)


class Fetch(Temp):
    """A release file asked for while the network drops out; nothing waits and nothing leaves."""

    def test_two_failures_then_good(self):
        asked = []

        def urlopen(request, timeout):
            asked.append(timeout)
            if len(asked) < 3:
                raise ConnectionResetError('gone')
            return io.BytesIO(b'sums')
        net = ci.reverboxlib.netfetch
        with mock.patch.object(net, 'sleep', lambda s: None), mock.patch.object(net, 'notice', lambda *a: None), \
                mock.patch.object(net.urllib.request, 'urlopen', urlopen):
            path = ci.fetch_release(VERSION, 'SHA256SUMS', self.tmp)
        with open(path, 'rb') as f:
            self.assertEqual((f.read(), asked), (b'sums', [600, 600, 600]))


class Reproducible(Temp):
    def test_root_filesystem_bytes_with_source_date_epoch(self):
        sys.path.insert(0, os.path.join(HERE, 'linux'))
        import mkrootfs

        def build(folder):
            root = mkrootfs.Root()
            root.file('etc/x', b'1')
            path = put(os.path.join(self.tmp, folder, 'r.tar.gz'), b'')
            root.finish(path)
            with open(path, 'rb') as f:
                return f.read()

        with mock.patch.dict(os.environ, {'SOURCE_DATE_EPOCH': '1000'}):
            first = build('1')
            with mock.patch.object(mkrootfs.time, 'time', lambda: 5e8):
                self.assertEqual(build('2'), first)
            with tarfile.open(fileobj=io.BytesIO(first), mode='r:gz') as t:
                self.assertEqual({m.mtime for m in t}, {1000})


class ProgramZip(Temp):
    """tools/program-zip.py, from the files of the commit checked out."""

    @classmethod
    def setUpClass(cls):
        spec = importlib.util.spec_from_file_location('program_zip', os.path.join(HERE, 'program-zip.py'))
        cls.zips = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(cls.zips)
        cls.files = cls.zips.entries()

    def zip(self, name, epoch):
        path = os.path.join(self.tmp, name)
        self.zips.write(path, self.files, epoch)
        with open(path, 'rb') as f:
            return path, f.read()

    def test_the_same_commit_and_time_give_the_same_bytes(self):
        first = self.zip('1.zip', 1000000000)[1]
        self.assertEqual(self.zip('2.zip', 1000000000)[1], first)
        self.assertNotEqual(self.zip('3.zip', 1100000000)[1], first)
        with zipfile.ZipFile(os.path.join(self.tmp, '1.zip')) as z:
            self.assertEqual(z.namelist(), sorted(z.namelist()))
            self.assertEqual({i.date_time for i in z.infolist()}, {(2001, 9, 9, 1, 46, 40)})

    def test_line_endings_are_those_of_the_system_that_reads_the_file(self):
        for name in ('Reverbox.cmd', 'START-HERE.txt'):
            data = self.files['Reverbox/' + name]
            self.assertEqual(data.count(b'\r\n'), data.count(b'\n'), name)
        for name, data in self.files.items():
            if not name.endswith(('.cmd', '.txt', '.bin')):     # the Shows' logo pictures are not text
                self.assertNotIn(b'\r\n', data, name)

    def test_holds_what_the_program_loads_and_no_tests(self):
        names = {n[len('Reverbox/'):] for n in self.files}
        self.assertTrue({'LICENSE', 'NOTICE', 'START-HERE.txt', 'Reverbox.cmd', 'reverbox.sh'} <= names)
        self.assertEqual([n for n in names if 'test' in os.path.basename(n)], [])
        for name in sorted(n for n in names if n.endswith('.py')):
            tree = ast.parse(self.files['Reverbox/' + name])
            used = set()
            for node in ast.walk(tree):
                if isinstance(node, ast.Import):
                    used.update(a.name + '.py' for a in node.names)
                elif isinstance(node, ast.ImportFrom):
                    used.add(node.module + '.py')
                elif isinstance(node, ast.Constant) and isinstance(node.value, str):
                    if re.fullmatch(r'[\w-]+(\.py|\.sh)?', node.value):
                        used.add(node.value)
            # image.py's release_618 reads the kernel's build script: release.ps1's check, not the program's.
            # The Shows' tools find theirs under show/; 'bootctl' is what install-athena.py calls an answer of the
            # unit's, not a file it reads.
            folders = ('show/tools', 'show/tools/linux', 'show/tools/linux/mt8163/kernel',
                       'show/tools/linux/athena/uboot') if name.startswith('show/') else ('tools', 'tools/linux')
            for other in used - {'build-kernel-61.sh'} - ({'bootctl'} if name.startswith('show/') else set()):
                for folder in folders:
                    if os.path.isfile(os.path.join(ROOT, folder, other)):
                        self.assertIn('%s/%s' % (folder, other), names, '%s loads %s' % (name, other))

    def test_every_tool_starts_from_an_unpacked_folder(self):
        path = self.zip('r.zip', 1000000000)[0]
        folder = os.path.join(self.tmp, 'a # folder')
        with zipfile.ZipFile(path) as z:
            z.extractall(folder)
        tools = ['tools/%s.py' % n for n in ('reverbox', 'install', 'update-boot', 'backup', 'install-rescue',
                                              'build-rescue', 'set-wifi')]
        tools += ['show/tools/%s.py' % n for n in ('install-show', 'install-athena', 'install-cronos618')]
        for tool in tools:
            r = subprocess.run([sys.executable, '-B', os.path.join(folder, 'Reverbox', *tool.split('/')), '--help'],
                               capture_output=True, cwd=self.tmp)
            self.assertEqual(r.returncode, 0, (tool, r.stderr))


@unittest.skipUnless(os.name == 'posix', 'ci-build.sh runs on Linux')
class BuildScript(Temp):
    def script(self, *args, tools=HERE):
        env = {k: v for k, v in os.environ.items() if k != 'VERSION'}
        return subprocess.run(['bash', os.path.join(tools, 'ci-build.sh')] + list(args), capture_output=True,
                              text=True, env=env)

    def test_a_kernel_is_cached_for_its_own_inputs(self):
        tools = os.path.join(self.tmp, 'tools')
        shutil.copytree(os.path.join(HERE, 'linux'), os.path.join(tools, 'linux'))
        shutil.copy(os.path.join(HERE, 'ci-build.sh'), tools)

        def keys():
            return [self.script('kernel-key', n, tools=tools).stdout.strip() for n in ('61', '618')]
        before = keys()
        self.assertEqual([len(k) for k in before], [64, 64])
        self.assertNotEqual(before[0], before[1])
        put(os.path.join(tools, 'linux', 'kernel-618-patches', 'zzz.patch'), 'x')
        after = keys()
        self.assertEqual(after[0], before[0])
        self.assertNotEqual(after[1], before[1])

    def test_refuses_what_it_cannot_do(self):
        for args, why in ((('kernel-key', '7'), '61 or 618'), (('package',), 'VERSION is not set'), ((), 'usage')):
            r = self.script(*args)
            self.assertNotEqual(r.returncode, 0, args)
            self.assertIn(why, r.stderr)


class ShowBuildScript(unittest.TestCase):
    def script(self, *args):
        return subprocess.run(['bash', os.path.join(HERE, 'ci-build-show.sh')] + list(args), capture_output=True,
                              text=True)

    def test_each_board_has_a_kernel_key_of_its_own(self):
        keys = {b: self.script('kernel-key', b).stdout.strip() for b in ci.SHOWS}
        self.assertEqual([len(k) for k in keys.values()], [64] * 3)
        self.assertEqual(len(set(keys.values())), 3)

    def test_a_kernel_is_cached_for_the_kernels_part_of_the_script(self):
        with tempfile.TemporaryDirectory() as root:
            show = os.path.join(root, 'show')
            for name in ('tools/linux/mainline/m', 'tools/linux/athena/kernel/k', 'tools/linux/mt8163/kernel/k',
                         'tools/linux/rescue-show/loader.sh', 'echod/cmd/t5-sigverify/main.go', 'echod/go.mod'):
                put(os.path.join(show, *name.split('/')), 'x')
            put(os.path.join(show, 'tools', 'fetch-inputs.py'), "'busybox-static-1-r0.apk'\n")
            original = ci.read_text(os.path.join(HERE, 'ci-build-show.sh')).replace('\r\n', '\n')

            def keys(old='', new=''):
                self.assertIn(old, original)
                script = put(os.path.join(root, 'tools', 'ci-build-show.sh'), original.replace(old, new, 1))
                return [subprocess.run(['bash', script, 'kernel-key', b], check=True, capture_output=True,
                                       text=True).stdout.strip() for b in ('athena', 'cronos618')]

            before = keys()
            for old, new in (('grep -aq "Mesa $version"', 'grep -a "Mesa $version"'),
                             ("programs = {'usr/local/bin/techo5-aec'", "programs = {'usr/local/bin/other'"),
                             ('\nATHENA_ROOTFS_SHA256=', '\nATHENA_ROOTFS_SHA256=0'),
                             ('# rootfs BOARD OUT WORK', '# changed')):
                self.assertEqual(keys(old, new), before, old)
            for old, new in (('RUSTC=no-rustc', 'RUSTC=other'), ('\nWIFI_TREE_SHA256=', '\nWIFI_TREE_SHA256=0'),
                             ('BOARD=$c LLVM=1', 'BOARD=$c LLVM=2'), ('\nCOMMIT_ABBREV=9', '\nCOMMIT_ABBREV=10')):
                after = keys(old, new)
                self.assertNotEqual(after[0], before[0], old)
                self.assertNotEqual(after[1], before[1], old)

    def test_the_kernel_key_names_everything_set_above_that_a_kernel_uses(self):
        text = ci.read_text(os.path.join(HERE, 'ci-build-show.sh')).replace('\r\n', '\n')
        recipe = re.search(r'^kernel_recipe\(\) \{\n(.*?)\n\}', text, re.M | re.S).group(1)
        functions = re.search(r'declare -f (.*)', recipe).group(1).split()
        bodies = ''
        for name in functions:
            found = re.search(r'^%s\(\) \{(?:[^\n]*\}$|.*?^\})' % name, text, re.M | re.S)
            self.assertIsNotNone(found, name)
            bodies += found.group(0) + '\n'
        assigned = set(re.findall(r'^([A-Z][A-Z0-9_]*)=', text, re.M))
        used = assigned & set(re.findall(r'\$\{?([A-Z][A-Z0-9_]*)', bodies))
        # Paths, which the key is not to depend on.
        used -= {'HERE', 'ROOT', 'SHOW', 'CI_WORK'}
        listed = set(re.findall(r'\$\{?([A-Z][A-Z0-9_]*)', recipe))
        self.assertEqual(used - listed, set())

    def test_refuses_a_board_it_does_not_build(self):
        r = self.script('kernel-key', 'crown618')
        self.assertNotEqual(r.returncode, 0)
        self.assertIn("checkers618, not 'crown618'", r.stderr)

    def test_the_shows_files_are_not_put_together_without_every_board(self):
        with tempfile.TemporaryDirectory() as root:
            script = put(os.path.join(root, 'tools', 'ci-build-show.sh'),
                         ci.read_text(os.path.join(HERE, 'ci-build-show.sh')).replace('\r\n', '\n'))
            for name in ('go.mod', 'cmd/echod/main.go'):
                put(os.path.join(root, 'show', 'echod', name), '')
            base = ci.settings(os.path.join(HERE, 'release.env'))['TECHO5_BASE']
            env = dict(os.environ, VERSION=VERSION, TECHO5_BASE=base, SOURCE_DATE_EPOCH='1',
                       CI_WORK=os.path.join(root, 'work'), CI_OUT=os.path.join(root, 'out'))
            for missing in ci.SHOWS:
                shutil.rmtree(os.path.join(root, 'build'), ignore_errors=True)
                for board in ci.SHOWS:
                    if board != missing:
                        put(os.path.join(root, 'build', 'show-board-' + board, 'NOTICE'), 'n')
                        put(os.path.join(root, 'build', 'show-board-' + board, 'release',
                                         ci.show_rootfs(board, VERSION)), 'r')
                r = subprocess.run(['bash', script, 'package'], capture_output=True, text=True, env=env)
                self.assertNotEqual(r.returncode, 0, missing)
                self.assertIn('nothing of the %s in' % missing, r.stderr)
                self.assertFalse(os.path.exists(os.path.join(root, 'out')), missing)


class ShowProgramKeys(Temp):
    """A cache of the Shows' programs is used only while everything they are built from is the same."""

    # Stands for netfetch.py: the index at an address is the address, and what the environment adds to it.
    NETFETCH = ('import os, sys\n'
                'added = os.environ.get("INDEX_ADDED", "")\n'
                'open(sys.argv[2], "w").write(sys.argv[1] + (added if os.environ.get("INDEX_OF", "") in sys.argv[1]'
                ' else ""))\n')
    # Stands for fetch-inputs.py: Alpine's base image with the repositories it names.
    INPUTS = ('import io, os, sys, tarfile\n'
              'out = sys.argv[sys.argv.index("--out") + 1]\n'
              'os.makedirs(out, exist_ok=True)\n'
              'data = b"https://example.invalid/v3.25/main\\nhttps://example.invalid/v3.25/community\\n"\n'
              'info = tarfile.TarInfo("./etc/apk/repositories")\n'
              'info.size = len(data)\n'
              'with tarfile.open(os.path.join(out, "alpine-minirootfs-3-armv7.tar.gz"), "w:gz") as t:\n'
              '    t.addfile(info, io.BytesIO(data))\n'
              'print("== fetched")\n')
    NATIVE = ('build-ffmpeg.sh', 'build-wpa-supplicant-show.sh', 'wpa-show/alpine-config', 'wpa-show/0004-x.patch')
    CROSS = ('build-shairport-sync.sh', 'build-ffmpeg.sh', 'build-ffmpeg-arm64.sh', 'nqptp-run-as-user.patch',
             'shairport-sync-stdout-delay.patch')

    def setUp(self):
        super().setUp()
        self.root = os.path.join(self.tmp, 'tree')
        self.script = ci.read_text(os.path.join(HERE, 'ci-build-show.sh')).replace('\r\n', '\n')
        put(os.path.join(self.root, 'tools', 'ci-build-show.sh'), self.script)
        put(os.path.join(self.root, 'tools', 'linux', 'netfetch.py'), self.NETFETCH)
        for name in ('go.mod', 'cmd/echod/main.go'):
            put(os.path.join(self.root, 'show', 'echod', name), '')
        put(os.path.join(self.root, 'show', 'tools', 'fetch-inputs.py'), self.INPUTS)
        put(os.path.join(self.root, 'show', 'tools', 'techo5lib.py'), '# lib\n')
        for name in set(self.NATIVE + self.CROSS):
            put(os.path.join(self.root, 'show', 'tools', 'linux', name), 'ALPINE=3.25.1\n')

    COMMANDS = (['native-key', 'ffmpeg'], ['native-key', 'wpa'], ['cross-key'])

    def keys(self, **env):
        """The keys of ffmpeg, wpa_supplicant and the cross built programs."""
        out = []
        for command in self.COMMANDS:
            r = subprocess.run(['bash', os.path.join(self.root, 'tools', 'ci-build-show.sh')] + command, check=True,
                               capture_output=True, text=True,
                               env=dict(os.environ, CI_WORK=os.path.join(self.tmp, 'work'), **env))
            self.assertRegex(r.stdout, r'^[0-9a-f]{64}\n$')
            out.append(r.stdout.strip())
        return out

    def test_every_input_changes_the_key_of_what_is_built_from_it(self):
        before = self.keys()
        self.assertEqual(self.keys(), before)
        self.assertEqual(len(set(before)), 3)

        def changed(**env):
            return tuple(a != b for a, b in zip(self.keys(**env), before))

        files = {('tools', 'linux', n): (n == 'build-ffmpeg.sh', n in self.NATIVE and n != 'build-ffmpeg.sh',
                                         n in self.CROSS) for n in self.NATIVE + self.CROSS}
        files[('tools', 'fetch-inputs.py')] = files[('tools', 'techo5lib.py')] = (True, True, True)
        for name, used in files.items():
            path = os.path.join(self.root, 'show', *name)
            original = ci.read_text(path)
            put(path, original + '# changed\n')
            self.assertEqual(changed(), used, name)
            put(path, original)
        # The daemons are built every time, so their source is in no key.
        put(os.path.join(self.root, 'show', 'echod', 'cmd', 'echod', 'main.go'), 'package main\n')
        self.assertEqual(changed(), (False, False, False))
        # Alpine's packages, and the runner's image.
        self.assertEqual(changed(INDEX_ADDED='new'), (True, True, True))
        self.assertEqual(changed(INDEX_ADDED='new', INDEX_OF='aarch64'), (False, False, True))
        self.assertEqual(changed(ImageVersion='20990101.1'), (True, True, True))
        # The recipe in the script itself, and what it pins.
        for old, new, used in (('WPA_SDK="$CI_WORK/show-wpa"', 'WPA_SDK="$CI_WORK/other"', (True, True, False)),
                               ('\nZIG_SHA256=', '\nZIG_SHA256=0', (False, False, True))):
            self.assertIn(old, self.script)
            put(os.path.join(self.root, 'tools', 'ci-build-show.sh'), self.script.replace(old, new, 1))
            self.assertEqual(changed(), used, old)

    def test_no_key_without_alpines_index(self):
        put(os.path.join(self.root, 'tools', 'linux', 'netfetch.py'), 'import sys\nsys.exit("no network")\n')
        for command in self.COMMANDS:
            r = subprocess.run(['bash', os.path.join(self.root, 'tools', 'ci-build-show.sh')] + command,
                               capture_output=True, text=True,
                               env=dict(os.environ, CI_WORK=os.path.join(self.tmp, 'work')))
            self.assertNotEqual(r.returncode, 0, command)
            self.assertEqual(r.stdout, '', command)

    def test_a_release_takes_nothing_from_a_cache(self):
        build = ci.read_text(os.path.join(ROOT, '.github', 'workflows', 'build.yml'))
        steps = [s for s in build.split('\n      - ') if 'uses: actions/cache@' in s]
        self.assertEqual(len(steps), 5)
        for step in steps:
            self.assertIn('if: ${{ inputs.no_cache != true }}', step)
        self.assertIn('no_cache: true', ci.read_text(os.path.join(ROOT, '.github', 'workflows', 'release.yml')))


class SameEverywhere(Temp):
    """What a build must not take from the machine: git's length of a short commit and a Rust compiler."""

    def test_both_scripts_give_nine_characters_also_to_what_they_call(self):
        repo = os.path.join(self.tmp, 'repo')
        put(os.path.join(repo, 'file'), 'x')
        for args in (['init', '-q'], ['add', 'file'],
                     ['-c', 'user.name=t', '-c', 'user.email=t@example.invalid', 'commit', '-qm', 't']):
            subprocess.run(['git', '-C', repo] + args, check=True)
        env = {k: v for k, v in os.environ.items() if not k.startswith('GIT_CONFIG')}
        env.update(GIT_CONFIG_GLOBAL=os.devnull, GIT_CONFIG_NOSYSTEM='1')
        ask = 'git -C "$repo" rev-parse --short HEAD'

        def short(command, script):
            return subprocess.run(['bash', '-c', command, script], env=dict(env, repo=repo), check=True,
                                  capture_output=True, text=True).stdout.strip()

        self.assertEqual(len(short(ask, 'bash')), 7)  # what git says of a small clone on its own
        for name, key in (('ci-build-show.sh', 'athena'), ('ci-build.sh', '61')):
            command = '. "$0" kernel-key %s >/dev/null; %s' % (key, ask)
            self.assertEqual(len(short(command, os.path.join(HERE, name))), 9, name)
        self.assertIn('rev-parse --short=9 HEAD)', ci.read_text(os.path.join(HERE, 'ci-build-show.sh')))

    def test_the_shows_kernel_recipes_are_told_to_look_for_no_rust_compiler(self):
        root = os.path.join(self.tmp, 'tree')
        script = put(os.path.join(root, 'tools', 'ci-build-show.sh'),
                     ci.read_text(os.path.join(HERE, 'ci-build-show.sh')).replace('\r\n', '\n'))
        for name in ('go.mod', 'cmd/echod/main.go'):
            put(os.path.join(root, 'show', 'echod', name), '')
        # A stand-in for the Show 8's recipe: what its make would be handed becomes its kernel.config.
        put(os.path.join(root, 'show', 'tools', 'linux', 'athena', 'kernel', 'build.sh'),
            'mkdir -p "$OUT"; cd "$OUT"; printf %s "${MAKEFLAGS-}" > kernel.config\n'
            'touch boot-athena.img linux-0-techo5-athena-source.tar.xz\n')
        subprocess.run(['bash', script, 'kernel', 'athena'], check=True, capture_output=True,
                       env=dict(os.environ, CI_WORK=os.path.join(root, 'work'), MAKEFLAGS=''))
        got = ci.read_text(os.path.join(root, 'build', 'kernel-athena', 'reverbox-kernel-athena-618.config'))
        self.assertEqual(got.split(), ['RUSTC=no-rustc', 'BINDGEN=no-bindgen'])


class Workflows(unittest.TestCase):
    def test_the_show_5_kernels_are_built_with_clang(self):
        with open(os.path.join(HERE, 'ci-build-show.sh'), encoding='utf-8') as f:
            self.assertIn('BOARD=$c LLVM=1 ', f.read())
        build = self.read('build.yml')
        for board in ('cronos618', 'checkers618'):
            job = build.split('\n  show-kernel-%s:\n' % board)[1].split('\n\n')[0]
            self.assertIn('runs-on: ubuntu-26.04\n', job)
            self.assertIn('BOARD: %s\n' % board, job)
            self.assertRegex(job, r'COMPILER: [^\n]*clang-21 lld-21 llvm-21\b')
            self.assertIn('steps: *show-kernel-steps', job)
        self.assertIn('path: build/kernel-${{ env.BOARD }}', build)

    def read(self, name):
        return ci.read_text(os.path.join(ROOT, '.github', 'workflows', name))

    def test_actions_are_githubs_own_at_a_commit(self):
        for name in ('build.yml', 'release.yml', 'check.yml'):
            for used in re.findall(r'uses:\s*(\S+)', self.read(name)):
                if not used.startswith('./'):
                    self.assertRegex(used, r'^actions/[\w-]+@[0-9a-f]{40}$', name)

    def test_only_the_step_that_signs_with_a_key_sees_it(self):
        release = self.read('release.yml')
        self.assertEqual(release.count('secrets.'), 3)
        before, after = release.split('\n  sign:\n')
        self.assertNotIn('secrets.', before)
        self.assertIn('environment: release', after)
        app, manifests = [s for s in after.split('\n      - ') if 'secrets.' in s]
        self.assertIn('ci-release.py sign-panel ', app)
        self.assertEqual(re.findall(r'secrets\.(\w+)', app), [ci.PANEL_KEYSTORE, ci.PANEL_PASSWORD])
        self.assertIn('ci-release.py sign ', manifests)
        self.assertEqual(re.findall(r'secrets\.(\w+)', manifests), ['REVERBOX_SIGN_KEY'])
        self.assertLess(after.index('ci-release.py sign-panel '), after.index('ci-release.py publish '))
        self.assertNotIn('actions/cache', release)
        self.assertNotIn('pull_request', release)
        self.assertIn("tags: ['v*']", release)

    def test_the_build_holds_no_secret_and_writes_nothing(self):
        build = self.read('build.yml')
        self.assertNotIn('secrets', build)
        self.assertNotIn('contents: write', build)


if __name__ == '__main__':
    unittest.main()
