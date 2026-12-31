"""The Reverbox edition's root filesystem: a Show's rootfs without the programs the edition does not carry.

usage: python3 -B reverbox_rootfs.py <rootfs.tar.gz> <out.tar.gz>

Spotify Connect (librespot) and Tailscale (tailscaled) go, with their license folders, and their entries
leave the NOTICE. The NOTICE gains the entry for the Jarvis pictures the daemon carries, taken from the
repository's own NOTICE. Snapcast and Google Cast have no program of their own in the image: the daemon built with
the reverbox tag does not start them. The helpers of Amazon's wake engine, and the setup page's reader for
them, go where the rootfs carries them: a Show image built without them has none. Every other member is copied
unchanged, with its mode, owner and mtime, in the same order. The output is read back and compared with the input; anything else that differs
fails and leaves no output file.

The daemon goes in separately, the way a package is made, built with `-tags reverbox`.
"""
import gzip
import hashlib
import io
import os
import sys
import tarfile

NOTICE = './usr/share/licenses/techo5/NOTICE'
PROGRAMS = ['./usr/local/bin/techo5-librespot', './usr/local/bin/tailscaled']
LICENSES = ['./usr/share/licenses/librespot', './usr/share/licenses/tailscale']
# Amazon's wake engine's helpers and the setup page's reader (mkrootfs.sh): not every Show image has them.
WAKE_ENGINE = ['./usr/local/lib/techo5/' + n
               for n in ('pryon_stream', 'vendorwake-exec', 'vendorwake.wasm.gz', 'wasm_exec.js')]
# The NOTICE's entries that go, each from its first line to the blank line that ends it.
ENTRIES = ['librespot, https://', 'Tailscale, https://']
# The release's sources paragraph names librespot among what the archives hold.
SOURCES = ('FFmpeg, Shairport Sync, nqptp, librespot, Mesa', 'FFmpeg, Shairport Sync, nqptp, Mesa')


# The entry that is added, read from the repository's NOTICE, and the entry it goes before.
ADDED = 'Jarvis skin and turn screen pictures'
BEFORE = 'Icon font (embedded in the daemon)'
REPO_NOTICE = os.path.join(os.path.dirname(os.path.abspath(__file__)), '..', 'NOTICE')


def die(msg):
    sys.exit('reverbox_rootfs: ' + msg)


def add_entry(text):
    if '\n' + ADDED in text:
        return text
    with open(REPO_NOTICE, encoding='utf-8') as f:
        repo = f.read()
    start = repo.find('\n' + ADDED)
    end = repo.find('\n\n', start + 1)
    if start < 0 or end < 0:
        die('the repository NOTICE has no entry "%s"' % ADDED)
    at = text.find('\n' + BEFORE)
    if at < 0:
        die('NOTICE has no entry "%s"' % BEFORE)
    return text[:at] + repo[start:end] + '\n' + text[at:]


def trim_notice(data):
    text = data.decode('utf-8')
    for first in ENTRIES:
        start = text.find('\n' + first)
        if start < 0:
            die('NOTICE has no entry "%s"' % first)
        end = text.find('\n\n', start + 1)
        if end < 0:
            die('NOTICE entry "%s" does not end' % first)
        text = text[:start] + text[end + 1:]
    if SOURCES[0] not in text:
        die('NOTICE has no sources paragraph naming librespot')
    return add_entry(text.replace(SOURCES[0], SOURCES[1])).encode('utf-8')


def removed(name):
    return name in PROGRAMS or name in WAKE_ENGINE or any(name == d or name.startswith(d + '/') for d in LICENSES)


def index(path):
    out, order = {}, []
    with tarfile.open(path, 'r:gz') as t:
        for m in t:
            h = hashlib.sha256(t.extractfile(m).read()).hexdigest() if m.isfile() else None
            if m.name in out:
                die('member twice: ' + m.name)
            out[m.name] = ((m.type, m.mode, m.uid, m.gid, m.uname, m.gname, m.linkname, m.mtime), h, m.size)
            order.append(m.name)
    return out, order


def main(argv):
    if len(argv) != 2:
        die('usage: reverbox_rootfs.py <rootfs.tar.gz> <out.tar.gz>')
    src, out = argv
    if os.path.exists(out):
        die(out + ' exists')
    with gzip.open(src, 'rb') as g:
        magic = g.read(512)[257:265]
    fmt = tarfile.GNU_FORMAT if magic == b'ustar  \0' else tarfile.PAX_FORMAT
    a, a_order = index(src)
    missing = [n for n in PROGRAMS + LICENSES + [NOTICE] if n not in a]
    if missing:
        die('not in the rootfs: %s' % ', '.join(missing))
    part = out + '.part'
    try:
        with tarfile.open(src, 'r:gz') as t, open(part, 'wb') as raw:
            with gzip.GzipFile(filename='', fileobj=raw, mode='wb', compresslevel=9, mtime=0) as gz:
                with tarfile.open(fileobj=gz, mode='w', format=fmt) as o:
                    for m in t:
                        if removed(m.name):
                            continue
                        if m.islnk() and removed('./' + m.linkname.lstrip('./')):
                            die('hard link %s points at a removed file' % m.name)
                        if m.name == NOTICE:
                            data = trim_notice(t.extractfile(m).read())
                            m.size = len(data)
                            m.pax_headers.pop('size', None)
                            o.addfile(m, io.BytesIO(data))
                        elif m.isfile():
                            o.addfile(m, t.extractfile(m))
                        else:
                            o.addfile(m)
        b, b_order = index(part)
        if b_order != [n for n in a_order if not removed(n)]:
            die('member list or order differs')
        changed = [n for n in b_order if a[n] != b[n]]
        if changed != [NOTICE] or a[NOTICE][0] != b[NOTICE][0]:
            die('changed %s' % changed)
        os.replace(part, out)
    finally:
        if os.path.exists(part):
            os.remove(part)
    gone = [n for n in a_order if removed(n)]
    for n in gone:
        print('removed %s (%d bytes)' % (n, a[n][2]))
    print('changed %s' % NOTICE)
    before, after = sum(v[2] for v in a.values()), sum(v[2] for v in b.values())
    print('members %d -> %d' % (len(a_order), len(b_order)))
    print('unpacked %d -> %d bytes' % (before, after))
    print('package %d -> %d bytes' % (os.path.getsize(src), os.path.getsize(out)))


if __name__ == '__main__':
    main(sys.argv[1:])
