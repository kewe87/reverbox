"""Tests for tools/linux/reverbox-sources.py. Run: python3 -m unittest tools/test_reverbox_sources.py"""
import contextlib
import gzip
import hashlib
import importlib.util
import io
import os
import pathlib
import tarfile
import tempfile
import unittest
import urllib.error
from unittest import mock

HERE = os.path.dirname(os.path.abspath(__file__))
spec = importlib.util.spec_from_file_location('reverbox_sources', os.path.join(HERE, 'linux', 'reverbox-sources.py'))
rs = importlib.util.module_from_spec(spec)
spec.loader.exec_module(rs)

COMMIT = 'a' * 40
SOURCE = b'the source'
APKBUILD = ('sha512sums="\n%s  tool-1.tar.gz\n"\n' % hashlib.sha512(SOURCE).hexdigest()).encode()
PACKAGES = [('tool', '1-r0', 'GPL-2.0-only', 'tool', COMMIT), ('free', '1-r0', 'MIT', 'free', COMMIT)]
BUILT = [('lib-1.tar.gz', 'unused', 'sha256', hashlib.sha256(b'lib').hexdigest())]


def archive(path, members):
    with tarfile.open(path, 'w:gz') as t:
        for name, data in members.items():
            info = tarfile.TarInfo(name)
            info.size = len(data)
            t.addfile(info, io.BytesIO(data))


class Copyleft(unittest.TestCase):
    def test_licenses(self):
        for licence in ('GPL-2.0-only', 'LGPL-2.1-or-later', 'AGPL-3.0', 'MPL-2.0', 'BSD-3-Clause OR GPL-2.0',
                        'GPL-3.0-or-later WITH GCC-exception-3.1'):
            self.assertTrue(rs.COPYLEFT.search(licence), licence)
        for licence in ('MIT', 'BSD-3-Clause AND IJG AND Zlib', 'Apache-2.0', 'public-domain'):
            self.assertFalse(rs.COPYLEFT.search(licence), licence)


class Apk(unittest.TestCase):
    def test_pkginfo_of_concatenated_streams(self):
        def part(name, data):
            info = tarfile.TarInfo(name)
            info.size = len(data)
            return gzip.compress(info.tobuf() + data + b'\0' * (-len(data) % 512))

        pkginfo = ('pkgname = tool\npkgver = 1-r0\nlicense = GPL-2.0-only\norigin = tool\ncommit = %s\n'
                   % COMMIT).encode()
        with tempfile.TemporaryDirectory() as tmp:
            path = os.path.join(tmp, 'tool-1-r0.apk')
            with open(path, 'wb') as f:
                f.write(part('.SIGN.RSA', b'sig') + part('.PKGINFO', pkginfo) + part('bin/tool', b'x'))
            self.assertEqual(rs.apk_info(path), PACKAGES[0])


class Aports(unittest.TestCase):
    """Local repositories stand in for the two servers."""

    def setUp(self):
        tmp = tempfile.TemporaryDirectory(ignore_cleanup_errors=True)
        self.addCleanup(tmp.cleanup)
        self.cache = os.path.join(tmp.name, 'cache')
        server = os.path.join(tmp.name, 'server')
        os.makedirs(os.path.join(server, 'main', 'tool'))
        with open(os.path.join(server, 'main', 'tool', 'APKBUILD'), 'wb') as f:
            f.write(APKBUILD)
        for args in (('init', '-q'), ('add', 'main'),
                     ('-c', 'user.name=t', '-c', 'user.email=t@invalid', '-c', 'commit.gpgsign=false',
                      'commit', '-q', '-m', 't'),
                     ('config', 'uploadpack.allowFilter', 'true'),
                     ('config', 'uploadpack.allowAnySHA1InWant', 'true')):
            rs.git(server, *args)
        self.commit = rs.git(server, 'rev-parse', 'HEAD').decode().strip()
        self.server = pathlib.Path(server).as_uri()
        self.dead = pathlib.Path(tmp.name, 'nothing').as_uri()
        self.addCleanup(setattr, rs, 'APORTS_REMOTES', rs.APORTS_REMOTES)

    def files(self, first, second):
        rs.APORTS_REMOTES = (('mirror', first), ('origin', second))
        return rs.aports_files(self.cache, 'tool', self.commit)

    def test_second_server_when_the_first_is_dead(self):
        self.assertEqual(self.files(self.dead, self.server), {'APKBUILD': APKBUILD})

    def test_both_dead_names_both(self):
        with self.assertRaises(rs.Problem) as caught:
            self.files(self.dead + '-a', self.dead + '-b')
        self.assertIn(self.dead + '-a', str(caught.exception))
        self.assertIn(self.dead + '-b', str(caught.exception))


class Sources(unittest.TestCase):
    """A source download while the network drops out; nothing waits and nothing leaves."""

    def get(self, *answers):
        asked = []

        def urlopen(request, timeout):
            answer = answers[min(len(asked), len(answers) - 1)]
            asked.append(request.full_url)
            if isinstance(answer, BaseException):
                raise answer
            return contextlib.closing(io.BytesIO(answer))
        with tempfile.TemporaryDirectory() as tmp, mock.patch.object(rs.netfetch, 'sleep', lambda s: None), \
                mock.patch.object(rs.urllib.request, 'urlopen', urlopen), \
                contextlib.redirect_stdout(io.StringIO()), contextlib.redirect_stderr(io.StringIO()):
            try:
                return rs.download(['https://example.invalid/s'], tmp, 's', 'sha256',
                                   hashlib.sha256(SOURCE).hexdigest()), len(asked)
            except rs.Problem as e:
                return str(e), len(asked)

    def test_two_failures_then_good(self):
        timeout = urllib.error.URLError(TimeoutError(110, 'Connection timed out'))
        self.assertEqual(self.get(timeout, timeout, SOURCE), (SOURCE, 3))

    def test_not_found_fails_at_once_and_a_dead_server_after_four(self):
        for error, tries in ((urllib.error.HTTPError('u', 404, 'no', {}, None), 1), (ConnectionResetError(), 4)):
            said, asked = self.get(error)
            self.assertIn('no source s', said)
            self.assertEqual(asked, tries)


class Check(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.path = os.path.join(tmp.name, 'sources.tar.gz')
        folder = rs.alpine_dir('tool', COMMIT)
        self.members = {
            'PACKAGES.tsv': ('head\ntool\t1-r0\tGPL-2.0-only\ttool\t%s\tx\n' % COMMIT).encode(),
            folder + '/APKBUILD': APKBUILD,
            folder + '/tool-1.tar.gz': SOURCE,
            'sources/lib-1.tar.gz': b'lib',
        }

    def check(self):
        archive(self.path, self.members)
        return rs.check_archive(self.path, PACKAGES, BUILT)

    def test_complete(self):
        self.assertEqual(self.check(), 1)

    def test_anything_missing_stops(self):
        for name in list(self.members):
            with self.subTest(name):
                data = self.members.pop(name)
                self.assertRaises(rs.Problem, self.check)
                self.members[name] = data

    def test_package_left_out_of_the_list_stops(self):
        self.members['PACKAGES.tsv'] = b'head\n'
        with self.assertRaisesRegex(rs.Problem, 'tool 1-r0 .* is not in PACKAGES.tsv'):
            self.check()

    def test_other_bytes_stop(self):
        self.members[rs.alpine_dir('tool', COMMIT) + '/tool-1.tar.gz'] = b'something else'
        self.assertRaises(rs.Problem, self.check)


if __name__ == '__main__':
    unittest.main()
