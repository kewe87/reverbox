#!/usr/bin/env python3
"""Offline tests for build-kernel-61.sh's choice of source (--source/--commit, --tree): a small local repository
stands in for the kernel fork, and only the source tarball is made, so no compiler, network or root is needed.
Linux/WSL.

    python3 tools/test_build_kernel_61.py
"""
import os
import shutil
import subprocess
import tarfile
import tempfile
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
SCRIPT = os.path.join(HERE, 'linux', 'build-kernel-61.sh')
FRAGMENT = 'arch/arm/configs/reverbox_radar.config'


@unittest.skipUnless(os.name == 'posix' and shutil.which('git') and shutil.which('xz'), 'needs Linux, git and xz')
class Source(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.tmp = tmp.name
        self.repo = os.path.join(self.tmp, 'fork')
        os.makedirs(os.path.join(self.repo, os.path.dirname(FRAGMENT)))
        self.git('init', '-q')
        self.with_fragment = self.commit(FRAGMENT, 'CONFIG_UHID=y\n')
        os.remove(os.path.join(self.repo, FRAGMENT))
        self.without_fragment = self.commit('other', 'x\n')

    def git(self, *args, env=None):
        return subprocess.run(['git', '-C', self.repo, '-c', 'user.name=t', '-c', 'user.email=t@localhost',
                               '-c', 'commit.gpgsign=false', *args], check=True, capture_output=True, text=True,
                              env={**os.environ, **(env or {})}).stdout

    def commit(self, name, text):
        with open(os.path.join(self.repo, name), 'w') as f:
            f.write(text)
        self.git('add', '--all', '.')
        self.git('commit', '-q', '-m', name)
        return self.git('rev-parse', 'HEAD').strip()

    def run_script(self, *args, env=None):
        clean = {k: v for k, v in os.environ.items() if not k.startswith(('KERNEL_', 'KBUILD_', 'REVERBOX_', 'TECHO5_'))}
        clean.update(WORK=os.path.join(self.tmp, 'work'), **(env or {}))
        self.tarball = os.path.join(self.tmp, 'source.tar.xz')
        return subprocess.run(['bash', SCRIPT, '--source-only', '--source-tarball', self.tarball, *args],
                              env=clean, cwd=self.tmp, capture_output=True, text=True)

    def check_tarball(self, commit):
        with tarfile.open(self.tarball) as t:
            names = t.getnames()
            members = t.getmembers()
            stamp = t.extractfile('reverbox-kernel-61-source/reverbox/KBUILD_BUILD_TIMESTAMP').read().decode()
            readme = t.extractfile('reverbox-kernel-61-source/reverbox/README').read().decode()
        top = 'reverbox-kernel-61-source'
        self.assertIn(f'{top}/reverbox-linux-{commit}/{FRAGMENT}', names)
        self.assertEqual(sorted(n for n in names if n.startswith(f'{top}/reverbox/')),
                         [f'{top}/reverbox/KBUILD_BUILD_TIMESTAMP', f'{top}/reverbox/README',
                          f'{top}/reverbox/build-kernel-61.sh'])
        # No account of the builder, and the date of the commit that is built.
        ours = [m for m in members if m.name == f'{top}/reverbox' or m.name.startswith(f'{top}/reverbox/')]
        self.assertEqual({(m.uname, m.uid) for m in ours}, {('', 0)})
        date = self.git('log', '-1', '--format=%ad', '--date=format-local:%a %b %e %H:%M:%S UTC %Y', commit,
                        env={'TZ': 'UTC', 'LC_ALL': 'C'})
        self.assertEqual(stamp.split(), date.split())
        self.assertIn('kewe87@reverbox, build 1,', readme)
        self.assertIn(commit, readme)
        # The local path stays out of what a release ships.
        self.assertNotIn(self.tmp, readme)

    def test_options_with_a_relative_path(self):
        r = self.run_script('--source', 'fork', '--commit', self.with_fragment)
        self.assertEqual(r.returncode, 0, r.stderr)
        self.check_tarball(self.with_fragment)

    def test_environment(self):
        r = self.run_script(env={'KERNEL_SOURCE': self.repo, 'KERNEL_COMMIT': self.with_fragment})
        self.assertEqual(r.returncode, 0, r.stderr)
        self.check_tarball(self.with_fragment)

    def test_environment_overrides_the_builder(self):
        r = self.run_script('--source', self.repo, '--commit', self.with_fragment,
                            env={'KBUILD_BUILD_USER': 'someone', 'KBUILD_BUILD_TIMESTAMP': 'then'})
        self.assertEqual(r.returncode, 0, r.stderr)
        with tarfile.open(self.tarball) as t:
            readme = t.extractfile('reverbox-kernel-61-source/reverbox/README').read().decode()
        self.assertIn('someone@reverbox, build 1, then.', readme)

    def test_refused(self):
        for args, message in (
                (('--source', self.repo), 'go together'),
                (('--commit', self.with_fragment), 'go together'),
                (('--source', self.repo, '--commit', 'HEAD'), 'full commit id'),
                (('--source', self.repo, '--commit', self.without_fragment), 'has no ' + FRAGMENT),
                (('--tree', self.repo), '--tree goes with -o only'),
                (('--probe',), '--probe goes with --linux-618'),
                (('--linux-618', '--source', self.repo, '--commit', self.with_fragment),
                 'goes without --source and --commit')):
            with self.subTest(args=args):
                r = self.run_script(*args)
                self.assertNotEqual(r.returncode, 0)
                self.assertIn(message, r.stderr)
                self.assertFalse(os.path.exists(self.tarball))


if __name__ == '__main__':
    unittest.main()
