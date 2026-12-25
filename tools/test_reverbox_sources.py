"""Tests for tools/linux/reverbox-sources.py. Run: python3 -m unittest tools/test_reverbox_sources.py"""
import gzip
import hashlib
import importlib.util
import io
import os
import tarfile
import tempfile
import unittest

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
