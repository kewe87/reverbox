#!/usr/bin/env python3
"""The tests of the Echo Shows' tools (show/tools/test_*.py), each in a process of its own.

    python3 tools/test_show.py

show/ has no other devices' files (tools/import-show.py), so the few tests that compare with one are left out
here, each by name. A name that no longer exists, or a file that is there after all, fails the run.
"""
import glob
import importlib.util
import os
import subprocess
import sys
import unittest

sys.dont_write_bytecode = True
TOOLS = os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), 'show', 'tools')
# module: {test: the file of another device it reads, from show/tools/}
LEFT_OUT = {
    'test_install_show': {'MdevConfParity.test_builders_clear_dev_after_apk': 'linux/build-image.sh',
                          'MdevConfParity.test_mdev_conf_and_shared_devices': 'linux/skylight/mkstore.sh'},
    'test_rescue_now': {'Package.test_another_device_is_refused':
                        'linux/checkers618/overlay/etc/techo5/device.conf'},
}


def one(name):
    """Runs show/tools/<name>.py with its left-out tests skipped."""
    spec = importlib.util.spec_from_file_location(name, os.path.join(TOOLS, name + '.py'))
    module = importlib.util.module_from_spec(spec)
    sys.modules[name] = module
    sys.path.insert(0, TOOLS)
    spec.loader.exec_module(module)
    for test, needs in LEFT_OUT.get(name, {}).items():
        case, method = test.split('.')
        if os.path.exists(os.path.join(TOOLS, needs)):
            sys.exit('tools/test_show.py leaves out %s.%s, but show/tools/%s is there' % (name, test, needs))
        cls = getattr(module, case)
        setattr(cls, method, unittest.skip('needs %s, another device\'s' % needs)(getattr(cls, method)))
    unittest.main(module=module, argv=[name])


def main():
    if len(sys.argv) > 1:
        one(sys.argv[1])
    names = sorted(os.path.basename(p)[:-3] for p in glob.glob(os.path.join(TOOLS, 'test_*.py')))
    gone = sorted(set(LEFT_OUT) - set(names))
    if not names or gone:
        sys.exit('no tests in show/tools, or gone: %s' % ', '.join(gone))
    failed = []
    for name in names:
        print('== show/tools/%s.py' % name, flush=True)
        if subprocess.run([sys.executable, '-B', os.path.abspath(__file__), name]).returncode:
            failed.append(name)
    if failed:
        sys.exit('failed: %s' % ', '.join(failed))


if __name__ == '__main__':
    main()
