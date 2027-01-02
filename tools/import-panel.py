#!/usr/bin/env python3
"""Takes the tablet app's source into panel/, as a snapshot of one commit.

    python3 tools/import-panel.py --source <repository> --commit <commit>

The app is TECHO5 Panel (https://github.com/HuskerMinion/techo5-panel, MIT) with Reverbox's changes; panel/
carries its LICENSE and NOTICE. What is taken is what building and testing the APK needs, named below. As
tools/import-show.py does for show/: every file comes from the commit itself, never from a working tree, byte for
byte and with its mode; files of an earlier run that the commit no longer has are removed; the result is staged,
not committed; and nothing in panel/ is edited by hand. The voice software the APK carries is not here: it is
show/echod, built with the tags panel,reverbox.
"""
import argparse
import importlib.util
import os
import sys

sys.dont_write_bytecode = True
HERE = os.path.dirname(os.path.abspath(__file__))
spec = importlib.util.spec_from_file_location('import_show', os.path.join(HERE, 'import-show.py'))
show = importlib.util.module_from_spec(spec)
spec.loader.exec_module(show)

PREFIX = 'panel/'
UPSTREAM = 'https://github.com/HuskerMinion/techo5-panel'
TAKE = """
LICENSE
NOTICE
app/
tools/build-apk.sh
tools/check-apk.sh
tools/test.sh
""".split()


def stamp(source, sha):
    """panel/SOURCE: the commit taken, and the upstream commit Reverbox's changes sit on, where the source
    knows its upstream (origin/main)."""
    try:
        base = show.git(source, 'merge-base', sha, 'origin/main').decode('ascii').strip()
    except show.Problem:
        base = ''
    on = ', with Reverbox\'s changes on top of its commit %s' % base if base else ', with Reverbox\'s changes'
    return ('The tablet app\'s source, a snapshot of commit %s.\n'
            'TECHO5 Panel, %s (MIT, LICENSE and NOTICE beside this file)%s.\n'
            'Taken by tools/import-panel.py. Nothing here is edited by hand.\n' % (sha, UPSTREAM, on))


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument('--source', required=True, help='the repository that has the app\'s source')
    ap.add_argument('--commit', required=True)
    a = ap.parse_args(argv)
    try:
        sha, taken, removed = show.take_over(show.ROOT, a.source, a.commit, TAKE, PREFIX, stamp)
    except (show.Problem, OSError) as e:
        sys.exit('import-panel: %s' % e)
    print('panel/: %d files of commit %s, each with its blob id and mode, and SOURCE; %d removed'
          % (taken, sha, removed))


if __name__ == '__main__':
    main()
