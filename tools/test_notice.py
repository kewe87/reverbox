"""Tests that NOTICE names what the Echo 2nd gen's build carries from others, and that the license files
go into the image. Run: python3 tools/test_notice.py

licenses/DEPENDENCIES.tsv lists the Go modules (path, version, license), licenses/BUNDLED.tsv the code and
files copied into the programs or the image (path or names, license, source). Bring both up to date with the
daemon: in echod/, GOOS=linux GOARCH=arm GOARM=7 go list -tags dot,reverbox -deps ./cmd/echod and
-tags dot -deps ./cmd/techo5-rescue. The modules that only the Echo Shows' programs carry (show/echod, -tags
reverbox) are listed too, since the release's NOTICE and license archive cover all three devices."""
import importlib.util
import os
import re
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
REPO = os.path.dirname(HERE)
LICENSES = os.path.join(REPO, 'licenses')


def read(*path):
    with open(os.path.join(*path), encoding='utf-8') as f:
        return f.read()


def rows(name):
    return [line.split('\t') for line in read(LICENSES, name).splitlines() if line]


def missing(notice, modules, bundled):
    """What NOTICE leaves out: a module needs its own line, a bundled entry a paragraph (heading and the
    lines under it) with its path, license and source."""
    lines = set(line.strip() for line in notice.split('\n'))
    paragraphs = re.split(r'\n[ \t]*\n', notice)
    out = [m for m, version, license in modules if '%s %s (%s)' % (m, version, license) not in lines]
    out += [name for name, license, source in bundled
            if not any(name in p and license in p and source in p for p in paragraphs)]
    return out


class Notice(unittest.TestCase):
    def setUp(self):
        self.notice = read(REPO, 'NOTICE')
        self.modules = rows('DEPENDENCIES.tsv')
        self.bundled = rows('BUNDLED.tsv')

    def test_names_everything(self):
        self.assertTrue(self.modules and self.bundled)
        self.assertEqual(missing(self.notice, self.modules, self.bundled), [])

    def test_an_entry_left_out_is_found(self):
        module, version, license = self.modules[0]
        line = '  %s %s (%s)\n' % (module, version, license)
        self.assertEqual(missing(self.notice.replace(line, ''), self.modules, self.bundled), [module])
        name, _, source = self.bundled[-1]
        self.assertEqual(missing(self.notice.replace(source, ''), self.modules, self.bundled), [name])

    def test_names_every_listed_package_with_its_version(self):
        # The image has no package database: NOTICE says which versions it is made of. build-rootfs.py also
        # holds the base's packages to this, which needs the inputs.
        words = set(self.notice.split())
        linux = os.path.join(HERE, 'linux')
        listed = [line.strip()[:-len('.apk')] for name in ('rescue', 'bt', 'rootfs', 'hotspot')
                  for line in read(linux, 'packages-%s.txt' % name).splitlines()
                  if line.strip().endswith('.apk') and not line.lstrip().startswith('#')]
        self.assertTrue(listed)
        self.assertEqual([p for p in listed if p not in words], [])

    def test_every_module_has_its_license_file(self):
        for module, _, _ in self.modules:
            d = os.path.join(LICENSES, 'go', *module.split('/'))
            self.assertTrue(os.path.isdir(d) and any(n.startswith(('LICENSE', 'UNLICENSE')) for n in os.listdir(d)),
                            module)

    def test_every_license_file_named_is_there(self):
        for path in re.findall(r'licenses/(?:texts|go/[\w.]+)/[\w./-]*\w', self.notice):
            self.assertTrue(os.path.exists(os.path.join(REPO, *path.split('/'))), path)

    def test_the_license_files_go_in(self):
        spec = importlib.util.spec_from_file_location('build_rootfs', os.path.join(HERE, 'linux', 'build-rootfs.py'))
        build = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(build)
        args = build.licenses_data()
        dests = set(a.rsplit('=', 1)[1] for a in args[1::2])
        self.assertEqual(set(args[0::2]), {'--data'})
        want = set()
        for d, _, files in os.walk(LICENSES):
            for f in files:
                if not f.startswith('.'):
                    rel = os.path.relpath(os.path.join(d, f), LICENSES).replace(os.sep, '/')
                    want.add('/usr/share/licenses/reverbox/licenses/' + rel)
        self.assertEqual(dests, want)
        self.assertIn('cmd += licenses_data()', read(HERE, 'linux', 'build-rootfs.py'))


if __name__ == '__main__':
    unittest.main()
