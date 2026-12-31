"""reverbox_rootfs.py on a small rootfs of its own. Run: python3 -B tools/test_reverbox_rootfs.py"""
import io
import os
import tarfile
import tempfile
import unittest

import reverbox_rootfs as rr

NOTICE = """head

librespot, https://github.com/librespot-org/librespot (MIT)
  text

The source archives of FFmpeg, Shairport Sync, nqptp, librespot, Mesa and libjpeg-turbo.

Tailscale, https://github.com/tailscale/tailscale (BSD)
  text

Icon font (embedded in the daemon)
  text

tail
"""


def rootfs(path, skip=(), extra=()):
    with tarfile.open(path, 'w:gz') as t:
        for name in ['./usr/local/bin/techo5', *extra, *rr.PROGRAMS, *rr.LICENSES,
                     *(d + '/LICENSE' for d in rr.LICENSES), rr.NOTICE]:
            if name in skip:
                continue
            m = tarfile.TarInfo(name)
            if name in rr.LICENSES:
                m.type = tarfile.DIRTYPE
                t.addfile(m)
                continue
            data = (NOTICE if name == rr.NOTICE else name).encode()
            m.size, m.mode, m.mtime = len(data), 0o755, 7
            t.addfile(m, io.BytesIO(data))


class Trim(unittest.TestCase):
    def setUp(self):
        d = tempfile.TemporaryDirectory()
        self.addCleanup(d.cleanup)
        self.src = os.path.join(d.name, 'in.tar.gz')
        self.out = os.path.join(d.name, 'out.tar.gz')

    def test_only_the_named_parts_go(self):
        rootfs(self.src)
        rr.main([self.src, self.out])
        with tarfile.open(self.out) as t:
            self.assertEqual(t.getnames(), ['./usr/local/bin/techo5', rr.NOTICE])
            text = t.extractfile(rr.NOTICE).read().decode()
        head = 'head\n\nThe source archives of FFmpeg, Shairport Sync, nqptp, Mesa and libjpeg-turbo.\n'
        self.assertTrue(text.startswith(head + '\n' + rr.ADDED), text)
        self.assertIn('https://github.com/kewe87/techo5-jarvis', text)
        self.assertIn('OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE SOFTWARE.\n\n'
                      + rr.BEFORE + '\n  text\n\ntail\n', text)

    def test_the_wake_engine_goes_where_the_rootfs_has_it(self):
        engine = ['./usr/local/lib/techo5/' + n
                  for n in ('pryon_stream', 'vendorwake-exec', 'vendorwake.wasm.gz', 'wasm_exec.js')]
        rootfs(self.src, extra=[*engine, './usr/local/lib/techo5/other'])
        rr.main([self.src, self.out])
        with tarfile.open(self.out) as t:
            self.assertEqual(t.getnames(), ['./usr/local/bin/techo5', './usr/local/lib/techo5/other', rr.NOTICE])

    def test_a_rootfs_without_a_part_is_refused(self):
        rootfs(self.src, skip=rr.PROGRAMS[:1])
        with self.assertRaises(SystemExit):
            rr.main([self.src, self.out])
        self.assertFalse(os.path.exists(self.out))


if __name__ == '__main__':
    unittest.main()
