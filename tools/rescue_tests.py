#!/usr/bin/env python3
"""Runs the tests of the Echo 2nd gen's modelled boot chain (test_rescue_chain.py, test_rescue_writers.py), each test in
a process of its own and several beside each other: one after the other they take far longer.

    TECHO5_BUSYBOX=/path/to/busybox.static python3 tools/rescue_tests.py [--quick] [-j N] [name ...]

--quick cuts the power at only some of the places (TECHO5_SIM_QUICK), for the check of every push. A name picks the
tests with that in theirs. A test that is skipped counts as failed: this is only run where they have to run.
"""
import argparse
import concurrent.futures
import os
import subprocess
import sys
import time
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
MODULES = ('test_rescue_chain', 'test_rescue_writers')


def names(suite):
    for t in suite:
        if isinstance(t, unittest.TestSuite):
            yield from names(t)
        else:
            yield t.id()


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument('--quick', action='store_true')
    ap.add_argument('-j', type=int, default=max(2, (os.cpu_count() or 2) // 2), help='tests at once (default: half the processors)')
    ap.add_argument('names', nargs='*')
    a = ap.parse_args()
    sys.path.insert(0, HERE)
    tests = [n for n in names(unittest.defaultTestLoader.loadTestsFromNames(MODULES))
             if not a.names or any(x in n for x in a.names)]
    if not tests:
        sys.exit('no such test')
    # Each test runs its starts side by side too, but not all of the time.
    env = dict(os.environ, TECHO5_SIM_JOBS=os.environ.get('TECHO5_SIM_JOBS', '4'))
    if a.quick:
        env['TECHO5_SIM_QUICK'] = '1'

    def run(name):
        start = time.monotonic()
        r = subprocess.run([sys.executable, '-m', 'unittest', name], cwd=HERE, env=env,
                           stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, errors='replace')
        ok = r.returncode == 0 and 'skipped=' not in r.stdout
        return name, ok, time.monotonic() - start, r.stdout

    start, bad = time.monotonic(), 0
    with concurrent.futures.ThreadPoolExecutor(a.j) as pool:
        for done in concurrent.futures.as_completed([pool.submit(run, n) for n in tests]):
            name, ok, took, said = done.result()
            print('%-6s %4d s  %s' % ('ok' if ok else 'FAILED', took, name), flush=True)
            if not ok:
                bad += 1
                print(said, flush=True)
    print('%d tests, %d failed, %d s' % (len(tests), bad, time.monotonic() - start))
    sys.exit(1 if bad else 0)


if __name__ == '__main__':
    main()
