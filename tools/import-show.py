#!/usr/bin/env python3
"""Takes the Echo Show source into show/, as a snapshot of one commit.

    python3 tools/import-show.py --source <repository> --commit <commit>

What it takes is named below: what building, installing and documenting the Echo Show 5 1st gen (checkers) and 2nd
gen (cronos), both on Linux 6.18, and the Echo Show 8 2nd gen (athena) need. Every file is taken from the commit itself, never from a working
tree, byte for byte and with its mode; files of an earlier run that the commit no longer has are removed. The
result is staged, not committed. Running it twice with the same commit changes nothing. Nothing in show/ is
edited by hand: a change belongs in the source, and then this script runs again.
"""
import argparse
import os
import subprocess
import sys

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
PREFIX = 'show/'

# A directory ends in "/" and is taken whole; anything else is one file. Each has to be in the commit.
TAKE = """
LICENSE
NOTICE
go.mod
go.sum
cmd/
internal/
echod/

docs/athena-details.md
docs/building.md
docs/install.md
docs/install-athena.md
docs/rescue-show.md
docs/reverbox.md
docs/show-quick-start.md

logo/reverbox/

tools/aec/
tools/boot-logo/
tools/build-rescue-show.py
tools/cronos49-pins.py
tools/cronos49-pins.txt
tools/fetch-inputs.py
tools/gpu/
tools/install-athena.py
tools/install-cronos618.py
tools/install-show.py
tools/install-show5.py
tools/jpeg/
tools/repack_show.py
tools/rescue_rootfs.py
tools/reverbox_rootfs.py
tools/show-wifi.py
tools/sparrow_ext4.py
tools/techo5lib.py
tools/vdec/

tools/linux/athena/init
tools/linux/athena/kernel/
tools/linux/athena/mkstore.sh
tools/linux/athena/overlay/
tools/linux/athena/uboot/
tools/linux/athena/rescue-profile.sh
tools/linux/athena/update-init
tools/linux/bootctl
tools/linux/build-aec.sh
tools/linux/build-ffmpeg.sh
tools/linux/build-ffmpeg-arm64.sh
tools/linux/build-mesa.sh
tools/linux/build-shairport-sync.sh
tools/linux/build-wpa-supplicant-show.sh
tools/linux/checkers618/
tools/linux/cronos618/
tools/linux/deploy-rootfs.sh
tools/linux/licenses/
tools/linux/mainline/
tools/linux/mesa-armv7-cross.ini
tools/linux/mkrootfs.sh
tools/linux/mt8163/kernel/
tools/linux/nqptp-run-as-user.patch
tools/linux/packages-rootfs.txt
tools/linux/packages.txt
tools/linux/patches/mesa/
tools/linux/rescue-show/
tools/linux/rootfs/
tools/linux/shairport-sync-ssrc0-fallback.patch
tools/linux/shairport-sync-stdout-delay.patch
tools/linux/slotctl
tools/linux/techo5-lib.sh
tools/linux/wpa-show/
tools/linux/wsl-build.sh

tools/test_install_athena.py
tools/test_install_cronos618.py
tools/test_install_show.py
tools/test_install_show5.py
tools/test_rescue_now.py
tools/test_rescue_show.py
tools/test_reverbox_rootfs.py
""".split()


class Problem(Exception):
    pass


def git(repo, *args, data=None):
    r = subprocess.run(['git', '-C', repo] + list(args), input=data, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
    if r.returncode:
        raise Problem('git %s: %s' % (' '.join(args), r.stderr.decode('utf-8', 'replace').strip()))
    return r.stdout


def tree(source, commit):
    """{path: (mode, blob)} of the commit."""
    out = {}
    for row in git(source, 'ls-tree', '-r', '-z', '--full-tree', commit).split(b'\0'):
        if row:
            head, path = row.split(b'\t', 1)
            mode, kind, blob = head.decode('ascii').split()
            out[path.decode('utf-8')] = (mode, blob)
    return out


def chosen(files, take):
    """The files of the commit that take names; an entry that names nothing is an error."""
    out, missing = {}, []
    for entry in take:
        hit = [p for p in files if (p.startswith(entry) if entry.endswith('/') else p == entry)]
        if not hit:
            missing.append(entry)
        out.update((p, files[p]) for p in hit)
    if missing:
        raise Problem('not in the commit: %s' % ', '.join(missing))
    odd = sorted(p for p, (mode, _) in out.items() if mode not in ('100644', '100755'))
    if odd:
        raise Problem('not a plain file: %s' % ', '.join(odd))
    return out


def blobs(source, ids):
    """{blob id: bytes}."""
    ids = sorted(set(ids))
    data = git(source, 'cat-file', '--batch', data=('\n'.join(ids) + '\n').encode('ascii'))
    out, at = {}, 0
    for want in ids:
        end = data.index(b'\n', at)
        blob, kind, size = data[at:end].decode('ascii').split()
        if blob != want or kind != 'blob':
            raise Problem('no blob %s' % want)
        out[blob] = data[end + 1:end + 1 + int(size)]
        at = end + 2 + int(size)
    return out


def staged(repo, prefix=PREFIX):
    """{path: (mode, blob)} of what the index holds under prefix."""
    out = {}
    for row in git(repo, 'ls-files', '-s', '-z', '--', prefix).split(b'\0'):
        if row:
            head, path = row.split(b'\t', 1)
            mode, blob, _ = head.decode('ascii').split()
            out[path.decode('utf-8')] = (mode, blob)
    return out


def write(repo, path, data):
    full = os.path.join(repo, *path.split('/'))
    os.makedirs(os.path.dirname(full), exist_ok=True)
    with open(full, 'wb') as f:
        f.write(data)


def show_stamp(source, sha):
    return ('The Echo Show source, a snapshot of commit %s.\n'
            'Taken by tools/import-show.py. Nothing here is edited by hand.\n' % sha)


def take_over(repo, source, commit, take=TAKE, prefix=PREFIX, stamp_text=show_stamp):
    """Writes and stages prefix (show/; tools/import-panel.py gives panel/). Returns (commit id, number of
    files taken, number removed)."""
    sha = git(source, 'rev-parse', '--verify', '--end-of-options', commit + '^{commit}').decode('ascii').strip()
    mark = prefix + 'SOURCE'
    if not git(repo, 'check-attr', 'text', '--', mark).decode('utf-8').strip().endswith(': unset'):
        raise Problem('.gitattributes has to say "%s** -text": the snapshot is kept byte for byte' % prefix)
    files = chosen(tree(source, sha), take)
    content = blobs(source, [blob for _, blob in files.values()])
    stamp = stamp_text(source, sha).encode('ascii')

    before = staged(repo, prefix)
    want = {prefix + p: entry for p, entry in files.items()}
    for path, (_, blob) in sorted(files.items()):
        write(repo, prefix + path, content[blob])
    write(repo, mark, stamp)

    paths = sorted(want) + [mark]
    ids = git(repo, 'hash-object', '-w', '--no-filters', '--stdin-paths',
              data=('\n'.join(paths) + '\n').encode('utf-8')).decode('ascii').split()
    got = dict(zip(paths, ids))
    other = [p for p in want if got[p] != want[p][1]]
    if other:
        raise Problem('written differently from the commit: %s' % ', '.join(other[:5]))
    want[mark] = ('100644', got[mark])

    gone = sorted(set(before) - set(want))
    index = ''.join('0 %s\t%s\n' % ('0' * 40, p) for p in gone)
    index += ''.join('%s %s\t%s\n' % (mode, blob, path) for path, (mode, blob) in sorted(want.items()))
    git(repo, 'update-index', '--add', '--index-info', data=index.encode('utf-8'))
    for path in gone:
        full = os.path.join(repo, *path.split('/'))
        if os.path.isfile(full):
            os.remove(full)
    if staged(repo, prefix) != want:
        raise Problem('the index under %s is not what was taken' % prefix)
    return sha, len(files), len(gone)


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument('--source', required=True, help='the repository that has the Echo Show source')
    ap.add_argument('--commit', required=True)
    a = ap.parse_args(argv)
    try:
        sha, taken, removed = take_over(ROOT, a.source, a.commit)
    except (Problem, OSError) as e:
        sys.exit('import-show: %s' % e)
    print('show/: %d files of commit %s, each with its blob id and mode, and SOURCE; %d removed'
          % (taken, sha, removed))


if __name__ == '__main__':
    main()
