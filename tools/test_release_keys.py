"""Tests for which key a release is believed with. Run: python3 -m unittest tools/test_release_keys.py"""
import base64
import hashlib
import json
import os
import re
import sys
import tempfile
import unittest
from unittest import mock

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import image as imagelib  # noqa: E402
import reverboxlib as lib  # noqa: E402

OURS = imagelib.REPO
UPSTREAM = 'HuskerMinion/techo5-dot'


def signer(seed):
    """A signing function (ed25519, RFC 8032, 5.1.6) with a key made up here, and that key's public half, as
    the manifest.json.sig and the key constants have them."""
    h = hashlib.sha512(hashlib.sha256(seed).digest()).digest()
    a = int.from_bytes(h[:32], 'little') & ((1 << 254) - 8) | (1 << 254)

    def enc(p):
        z = pow(p[2], lib._P - 2, lib._P)
        return (p[1] * z % lib._P | (p[0] * z % lib._P & 1) << 255).to_bytes(32, 'little')

    def num(*parts):
        return int.from_bytes(hashlib.sha512(b''.join(parts)).digest(), 'little') % lib._L

    pub = enc(lib._point_mul(a, lib._G))

    def sign(msg):
        n = num(h[32:], msg)
        r = enc(lib._point_mul(n, lib._G))
        return base64.b64encode(r + ((n + num(r, pub, msg) * a) % lib._L).to_bytes(32, 'little')) + b'\n'

    return sign, base64.b64encode(pub).decode()


class ReleaseKeys(unittest.TestCase):
    """Each project's releases are believed with its own key and no other."""

    def setUp(self):
        self.ours, ours = signer(b'made up for this project')
        self.upstream, upstream = signer(b'made up for the original')
        keys = mock.patch.dict(lib.RELEASE_KEYS, {OURS: ours, UPSTREAM: upstream})
        keys.start()
        self.addCleanup(keys.stop)
        self.manifest = json.dumps({'version': 'v0.1.0'}).encode()

    def release(self, repo, manifest, sig):
        """The release repo serves as these bytes; no sig is a release without its signature."""
        served = {'manifest.json': manifest, 'manifest.json.sig': sig}

        def fetch(url):
            body = served[url.rsplit('/', 1)[-1]]
            if body is None:
                raise OSError('HTTP Error 404')
            return body

        with tempfile.TemporaryDirectory() as work, mock.patch.object(lib, 'fetch', fetch), \
                mock.patch.object(lib, 'note'):
            return lib.Release(repo, 'latest', work).version

    def refused(self, repo, manifest, sig, why):
        with self.assertRaises(lib.Fail) as cm:
            self.release(repo, manifest, sig)
        self.assertIn(why, str(cm.exception))

    def test_signed_with_the_projects_own_key(self):
        self.assertEqual(self.release(OURS, self.manifest, self.ours(self.manifest)), 'v0.1.0')
        self.assertEqual(self.release(UPSTREAM, self.manifest, self.upstream(self.manifest)), 'v0.1.0')

    def test_the_other_projects_key_is_refused(self):
        self.refused(OURS, self.manifest, self.upstream(self.manifest), 'NOT signed')
        self.refused(UPSTREAM, self.manifest, self.ours(self.manifest), 'NOT signed')

    def test_unsigned_is_refused(self):
        self.refused(OURS, self.manifest, None, 'without')
        self.refused(OURS, self.manifest, b'', 'malformed')
        self.refused(OURS, self.manifest, b'not a signature', 'malformed')

    def test_changed_is_refused(self):
        changed = self.manifest.replace(b'v0.1.0', b'v0.1.1')
        self.refused(OURS, changed, self.ours(self.manifest), 'NOT signed')

    def test_a_project_with_no_key_is_refused(self):
        self.refused('someone/else', self.manifest, self.ours(self.manifest), 'no usable release key')


class Pinned(unittest.TestCase):
    """The keys themselves."""

    def test_the_one_project_the_tools_install_from(self):
        self.assertEqual(set(lib.RELEASE_KEYS), {OURS})

    def test_ours_is_the_daemons(self):
        # Read from a TECHO5 checkout whose daemon follows this project (release.ps1 builds from one):
        # $TECHO5, else ../techo5 beside this repository.
        update = os.path.join(os.environ.get('TECHO5') or os.path.join(HERE, '..', '..', 'techo5'),
                              'echod', 'internal', 'update')
        try:
            with open(os.path.join(update, 'releases_dot.go'), encoding='utf-8') as f:
                follows = f.read()
            with open(os.path.join(update, 'trust.go'), encoding='utf-8') as f:
                trust = f.read()
        except OSError:
            self.skipTest('no TECHO5 checkout: set TECHO5')
        if 'github.com/%s/releases' % OURS not in follows:
            self.skipTest('the TECHO5 checkout follows another project: set TECHO5 to one that follows ' + OURS)
        self.assertEqual(lib.RELEASE_KEYS[OURS], re.search(r'^var releaseKey = "([^"]+)"', trust, re.M).group(1))


if __name__ == '__main__':
    unittest.main()
