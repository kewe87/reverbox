#!/usr/bin/env python3
"""Tests of tools/import-show.py: two repositories made here, nothing from outside them. Needs git.

    python3 tools/test_import_show.py
"""
import importlib.util
import os
import subprocess
import sys
import tempfile
import unittest

sys.dont_write_bytecode = True
HERE = os.path.dirname(os.path.abspath(__file__))
spec = importlib.util.spec_from_file_location('import_show', os.path.join(HERE, 'import-show.py'))
imp = importlib.util.module_from_spec(spec)
spec.loader.exec_module(imp)
spec = importlib.util.spec_from_file_location('import_panel', os.path.join(HERE, 'import-panel.py'))
panel = importlib.util.module_from_spec(spec)
spec.loader.exec_module(panel)


def git(repo, *args):
    env = dict(os.environ, GIT_AUTHOR_NAME='t', GIT_AUTHOR_EMAIL='t@example.invalid', GIT_COMMITTER_NAME='t',
               GIT_COMMITTER_EMAIL='t@example.invalid', GIT_CONFIG_GLOBAL=os.devnull, GIT_CONFIG_NOSYSTEM='1')
    return subprocess.run(['git', '-C', repo, '-c', 'core.autocrlf=false'] + list(args), check=True, env=env,
                          stdout=subprocess.PIPE, stderr=subprocess.PIPE).stdout.decode('utf-8')


def put(repo, path, data):
    full = os.path.join(repo, *path.split('/'))
    os.makedirs(os.path.dirname(full), exist_ok=True)
    with open(full, 'wb') as f:
        f.write(data)


class TakeOver(unittest.TestCase):
    TAKE = ['one.txt', 'dir/']

    def setUp(self):
        folder = tempfile.TemporaryDirectory(ignore_cleanup_errors=True)
        self.addCleanup(folder.cleanup)
        self.source, self.repo = (os.path.join(folder.name, n) for n in ('source', 'repo'))
        for r in (self.source, self.repo):
            os.makedirs(r)
            git(r, 'init', '-q')
        put(self.source, 'one.txt', b'a\r\nb\n')
        put(self.source, 'dir/run.sh', b'#!/bin/sh\n')
        put(self.source, 'dir/sub/data.bin', bytes(range(256)))
        put(self.source, 'left/out.txt', b'no\n')
        git(self.source, 'add', '-A')
        git(self.source, 'update-index', '--chmod=+x', 'dir/run.sh')
        git(self.source, 'commit', '-qm', 'first')
        self.first = git(self.source, 'rev-parse', 'HEAD').strip()
        put(self.repo, '.gitattributes', b'* text=auto\nshow/** -text\n')

    def index(self):
        return git(self.repo, 'ls-files', '-s', '--', 'show/')

    def read(self, path):
        with open(os.path.join(self.repo, *path.split('/')), 'rb') as f:
            return f.read()

    def test_takes_what_is_named_byte_for_byte_with_its_mode(self):
        sha, taken, removed = imp.take_over(self.repo, self.source, self.first, self.TAKE)
        self.assertEqual((sha, taken, removed), (self.first, 3, 0))
        self.assertEqual(self.read('show/one.txt'), b'a\r\nb\n')
        self.assertIn(self.first.encode(), self.read('show/SOURCE'))
        self.assertFalse(os.path.exists(os.path.join(self.repo, 'show', 'left')))
        theirs = git(self.source, 'ls-tree', '-r', self.first, 'one.txt', 'dir').splitlines()
        want = sorted('%s %s 0\tshow/%s' % (l.split()[0], l.split()[2], l.split('\t')[1]) for l in theirs)
        self.assertEqual(sorted(l for l in self.index().splitlines() if not l.endswith('show/SOURCE')), want)
        self.assertIn('100755', self.index())

    def test_a_second_run_changes_nothing_and_the_working_tree_is_not_read(self):
        imp.take_over(self.repo, self.source, self.first, self.TAKE)
        before = self.index()
        put(self.source, 'one.txt', b'not committed\n')
        imp.take_over(self.repo, self.source, self.first, self.TAKE)
        self.assertEqual(self.index(), before)
        self.assertEqual(self.read('show/one.txt'), b'a\r\nb\n')

    def test_what_the_next_commit_no_longer_has_goes(self):
        imp.take_over(self.repo, self.source, self.first, self.TAKE)
        git(self.source, 'rm', '-q', 'dir/sub/data.bin')
        git(self.source, 'commit', '-qm', 'second')
        _, taken, removed = imp.take_over(self.repo, self.source, 'HEAD', self.TAKE)
        self.assertEqual((taken, removed), (2, 1))
        self.assertNotIn('data.bin', self.index())
        self.assertFalse(os.path.exists(os.path.join(self.repo, 'show', 'dir', 'sub', 'data.bin')))

    def test_an_entry_the_commit_does_not_have_stops_before_anything_is_written(self):
        with self.assertRaisesRegex(imp.Problem, 'not in the commit: gone/'):
            imp.take_over(self.repo, self.source, self.first, self.TAKE + ['gone/'])
        self.assertFalse(os.path.exists(os.path.join(self.repo, 'show')))

    def test_without_the_attribute_nothing_is_taken(self):
        put(self.repo, '.gitattributes', b'* text=auto\n')
        with self.assertRaisesRegex(imp.Problem, 'show/'):
            imp.take_over(self.repo, self.source, self.first, self.TAKE)
        self.assertEqual(self.index(), '')

    def test_the_app_goes_into_panel_and_leaves_show_alone(self):
        put(self.repo, '.gitattributes', b'* text=auto\nshow/** -text\npanel/** -text\n')
        imp.take_over(self.repo, self.source, self.first, self.TAKE)
        shows = self.index()
        sha, taken, removed = imp.take_over(self.repo, self.source, self.first, ['one.txt'], panel.PREFIX, panel.stamp)
        self.assertEqual((sha, taken, removed), (self.first, 1, 0))
        self.assertEqual(self.read('panel/one.txt'), b'a\r\nb\n')
        self.assertIn(self.first.encode(), self.read('panel/SOURCE'))
        self.assertIn(panel.UPSTREAM.encode(), self.read('panel/SOURCE'))
        self.assertEqual(self.index(), shows)

    def test_the_panel_stamp_names_the_upstream_commit_the_source_knows(self):
        self.assertNotIn('its commit', panel.stamp(self.source, self.first))
        git(self.source, 'update-ref', 'refs/remotes/origin/main', self.first)
        self.assertIn('on top of its commit %s' % self.first, panel.stamp(self.source, self.first))

    def test_without_the_panel_attribute_the_app_is_not_taken(self):
        with self.assertRaisesRegex(imp.Problem, 'panel/'):
            imp.take_over(self.repo, self.source, self.first, ['one.txt'], panel.PREFIX, panel.stamp)
        self.assertFalse(os.path.exists(os.path.join(self.repo, 'panel')))

    def test_every_entry_of_the_list_is_named_once_and_covers_no_other(self):
        for take in (imp.TAKE, panel.TAKE):
            self.assertEqual(len(take), len(set(take)))
            for entry in take:
                self.assertEqual([d for d in take if d.endswith('/') and d != entry and entry.startswith(d)], [], entry)


if __name__ == '__main__':
    unittest.main()
