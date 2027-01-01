"""Shared by Reverbox's installer and tools: output, adb, checked downloads, and the unit's USB serial
console, on Windows, Linux and macOS with nothing but Python 3's standard library.
"""
import base64
import hashlib
import io
import json
import os
import re
import secrets
import shutil
import subprocess
import sys
import tarfile
import time
import urllib.request

sys.path.append(os.path.join(os.path.dirname(os.path.abspath(__file__)), 'linux'))
import netfetch  # noqa: E402

IS_WINDOWS = os.name == 'nt'
IS_MACOS = sys.platform == 'darwin'

# Alpine's base image, pinned: boot images' initramfs is built on it.
ALPINE_URL = 'https://dl-cdn.alpinelinux.org/alpine/v3.25/releases/armv7/alpine-minirootfs-3.25.1-armv7.tar.gz'
ALPINE_SHA256 = '8613f913a130001b88e2477f6c032da5c170eb7854aff9a5f3e25c6225235469'

# The public half of the key the releases are signed with. The installer writes a root filesystem to a
# unit, so a manifest is believed only when the key of the project it came from signed it: HTTPS alone
# would let anything that can present a certificate this computer accepts hand the installer a root
# filesystem of its own. It is the one the daemon's updater trusts (echod/internal/update/trust.go,
# releaseKey).
RELEASE_KEYS = {
    'kewe87/reverbox': 'O+W5g4l/IhZ5hn9h2ayOLbXMpSfXsNK3YzT+MhoAVDM=',
}

# The unit's USB serial console (Google ids, with the unit's serial number as the USB serial).
CONSOLE_DOT = ('18d1', '4ee7')


class Fail(Exception):
    """A reason to stop, said plainly."""


def fail(message):
    raise Fail(message)


def step(what):
    print('== ' + what, flush=True)


def note(what):
    print('   ' + what, flush=True)


def check_ssh_identity(identity, pub, otherwise='give the matching one with --identity'):
    """Stops unless ssh can use this private key without asking, and it belongs to the public key. The
    push to the unit cannot ask for a passphrase and says only "Permission denied", after the flash."""
    def same(line):
        return line.split()[:2] == pub.split()[:2]
    try:
        r = subprocess.run(['ssh-keygen', '-y', '-P', '', '-f', identity], stdin=subprocess.DEVNULL,
                           stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=20)
    except (OSError, subprocess.TimeoutExpired):
        return  # no ssh-keygen here to ask
    if r.returncode == 0:
        if not same(r.stdout.decode('utf-8', 'replace')):
            fail('%s is not the private key of the public key given; %s' % (identity, otherwise))
        return
    try:
        held = subprocess.run(['ssh-add', '-L'], stdin=subprocess.DEVNULL, stdout=subprocess.PIPE,
                              stderr=subprocess.DEVNULL, timeout=20).stdout.decode('utf-8', 'replace')
    except (OSError, subprocess.TimeoutExpired):
        held = ''
    if any(same(line) for line in held.splitlines()):
        return
    said = r.stderr.decode('utf-8', 'replace')
    if 'bad permissions' in said or 'UNPROTECTED' in said:
        fail('ssh refuses %s because others on this computer can read it; make it yours alone '
             '(chmod 600 on Linux and macOS) and start again' % identity)
    if 'passphrase' in said:
        fail('%s has a passphrase, and the copy to the unit cannot ask for it; load it first with ssh-add, '
             'or make a key without one (ssh-keygen -t ed25519) and give that as --ssh-key' % identity)
    fail('ssh cannot use %s: %s' % (identity, (said.strip().splitlines() or ['no reason given'])[-1]))


def run_main(fn):
    """Runs a tool's main, turning a Fail into one line and exit status 1."""
    try:
        fn()
    except Fail as e:
        print('error: %s' % e, file=sys.stderr, flush=True)
        sys.exit(1)
    except KeyboardInterrupt:
        print('\nstopped', file=sys.stderr)
        sys.exit(130)


def repo_root():
    return os.path.dirname(os.path.dirname(os.path.abspath(__file__)))


def env(name):
    """The setting REVERBOX_<name> from the environment, else TECHO5_<name> (what it was called before), else ''."""
    return os.environ.get('REVERBOX_' + name) or os.environ.get('TECHO5_' + name) or ''


def default_dir(setting, name):
    """A work folder: REVERBOX_<setting> (env) when set, else <repository>/<name>."""
    return os.path.abspath(env(setting) or os.path.join(repo_root(), name))


def kept_file(folder, name, earlier):
    """folder/name, or folder/earlier when only the file under its earlier name is there."""
    path, old = os.path.join(folder, name), os.path.join(folder, earlier)
    return old if not os.path.exists(path) and os.path.exists(old) else path


def tool(exe):
    """A command line for a tool: a .py path runs with this Python (used by rehearsals)."""
    if exe.endswith('.py'):
        return [sys.executable, exe]
    return [exe]


def ssh_command(exe, options=None):
    """ssh with further -o settings, each as ssh's own configuration writes it (Key=Value)."""
    out = tool(exe)
    for option in options or ():
        out += ['-o', option]
    return out


def need(exe, hint):
    if exe.endswith('.py') and os.path.exists(exe):
        return
    if not shutil.which(exe) and not os.path.exists(exe):
        fail('%s not found: %s' % (exe, hint))


def hash_file(path, algo='sha256'):
    h = hashlib.new(algo)
    with open(path, 'rb') as f:
        for chunk in iter(lambda: f.read(1 << 20), b''):
            h.update(chunk)
    return h.hexdigest()


def md5(path):
    return hash_file(path, 'md5')


def head_is_android(path):
    with open(path, 'rb') as f:
        return f.read(8) == b'ANDROID!'


# ------------------------------------------------------------------------------------------ downloads

def _open(url):
    return urllib.request.urlopen(urllib.request.Request(url, headers={'User-Agent': 'reverbox-installer'}), timeout=60)


def fetch(url):
    def attempt():
        with _open(url) as r:
            data = io.BytesIO()
            netfetch.copy(r, data)
            return data.getvalue()
    return netfetch.retrying(url, attempt)


def _transfer(url, partial):
    """url into the file partial, over again while the network drops out (netfetch)."""
    def attempt():
        with _open(url) as r, open(partial, 'wb') as f:
            netfetch.copy(r, f)
    try:
        netfetch.retrying(url, attempt)
    except BaseException:
        if os.path.exists(partial):
            os.remove(partial)
        raise


def download(url, out):
    partial = out + '.partial'
    _transfer(url, partial)
    os.replace(partial, out)


def download_checked(url, out, sha256):
    """Keeps a download only once its sha256 is the one expected; one already there and right stays.
    A download that comes out wrong is tried once more: a connection that dropped partway is the
    likeliest cause. The error says how much arrived, which tells a cut-off download from one that
    something on the way (antivirus that scans downloads, a proxy) changed."""
    if os.path.exists(out) and hash_file(out) == sha256:
        return
    partial = out + '.partial'
    for attempt in (1, 2):
        _transfer(url, partial)
        got = hash_file(partial)
        if got == sha256:
            os.replace(partial, out)
            return
        size = os.path.getsize(partial)
        os.remove(partial)
        if attempt == 1:
            print('   %s did not match its checksum (%d bytes arrived); downloading it again' % (url, size))
    fail('%s does not match its checksum (%s, wanted %s; %d bytes arrived). Compare the size with the '
         'one on the release page: fewer bytes is a connection that dropped, the same number is something '
         'on the way changing the file, such as antivirus that scans downloads or a proxy' % (url, got, sha256, size))


# ------------------------------------------------------------------------------------------ signatures

# Ed25519 verification, written out here because these tools run on whatever Python 3 the machine
# already has, with no pip install step, and the standard library has no ed25519. It is the check from
# RFC 8032 section 5.1.7 and nothing else: decompress the key and R, then compare [S]B against
# R + [h]A. Signing stays in Go (tools/release.ps1); only the maintainer's machine ever needs that.
_P = 2 ** 255 - 19                                            # the field the curve lives in
_L = 2 ** 252 + 27742317777372353535851937790883648493        # the order of the base point
_D = -121665 * pow(121666, _P - 2, _P) % _P                   # the curve constant d
_SQRT_M1 = pow(2, (_P - 1) // 4, _P)                          # a square root of -1, for recovering x


def _recover_x(y, sign):
    """The x that goes with a compressed point's y and sign bit, or None when there is no such point."""
    if y >= _P:
        return None
    x2 = (y * y - 1) * pow(_D * y * y + 1, _P - 2, _P) % _P
    if x2 == 0:
        return None if sign else 0
    x = pow(x2, (_P + 3) // 8, _P)
    if (x * x - x2) % _P != 0:
        x = x * _SQRT_M1 % _P
    if (x * x - x2) % _P != 0:
        return None
    if x & 1 != sign:
        x = _P - x
    return x


def _point_add(p, q):
    """Two points added in extended coordinates (x, y, z, t), which keeps this division-free."""
    a = (p[1] - p[0]) * (q[1] - q[0]) % _P
    b = (p[1] + p[0]) * (q[1] + q[0]) % _P
    c = 2 * p[3] * q[3] * _D % _P
    d = 2 * p[2] * q[2] % _P
    e, f, g, h = b - a, d - c, d + c, b + a
    return (e * f % _P, g * h % _P, f * g % _P, e * h % _P)


def _point_mul(n, p):
    """The point p added to itself n times, by doubling and adding."""
    out = (0, 1, 1, 0)  # the identity
    while n > 0:
        if n & 1:
            out = _point_add(out, p)
        p = _point_add(p, p)
        n >>= 1
    return out


def _point_equal(p, q):
    return (p[0] * q[2] - q[0] * p[2]) % _P == 0 and (p[1] * q[2] - q[1] * p[2]) % _P == 0


def _point_decompress(b):
    """A point back out of its 32 packed bytes, or None when those bytes are not on the curve."""
    if len(b) != 32:
        return None
    n = int.from_bytes(b, 'little')
    sign, y = n >> 255, n & ((1 << 255) - 1)
    x = _recover_x(y, sign)
    return None if x is None else (x, y, 1, x * y % _P)


_G_Y = 4 * pow(5, _P - 2, _P) % _P
_G = (_recover_x(_G_Y, 0), _G_Y, 1, _recover_x(_G_Y, 0) * _G_Y % _P)


def ed25519_verify(public_key, message, signature):
    """True when signature is public_key's ed25519 signature over message, all three as raw bytes."""
    if len(public_key) != 32 or len(signature) != 64:
        return False
    a = _point_decompress(public_key)
    r = _point_decompress(signature[:32])
    if a is None or r is None:
        return False
    s = int.from_bytes(signature[32:], 'little')
    if s >= _L:
        return False
    h = int.from_bytes(hashlib.sha512(signature[:32] + public_key + message).digest(), 'little') % _L
    return _point_equal(_point_mul(s, _G), _point_add(r, _point_mul(h, a)))


def verify_manifest(manifest, signature, repo):
    """Stops unless repo's release key signed these manifest bytes. The signature file holds base64 of the
    64-byte signature over the manifest exactly as served, which is the form the daemon's updater
    checks, so the two agree byte for byte about what was signed."""
    try:
        key = base64.b64decode(RELEASE_KEYS.get(repo, ''), validate=True)
    except Exception:
        key = b''
    if len(key) != 32:
        fail('no usable release key in this copy of the tools; do not install from it')
    try:
        raw = base64.b64decode(signature.strip(), validate=True)
    except Exception:
        raw = b''
    if len(raw) != 64:
        fail('the release signature is malformed, so the manifest cannot be trusted; stopping')
    if not ed25519_verify(key, manifest, raw):
        fail('the release manifest is NOT signed by the release key: someone between you and GitHub '
             'may have changed it. Nothing has been installed; stopping.')


class Release:
    """A published release: its signed manifest, and downloads checked against it.

    Everything this hands back is named in the manifest, and the manifest is believed only with the
    release key's signature over it. The release also publishes SHA256SUMS, and this deliberately does
    not read it: nothing signs that file, so whatever could serve a substituted manifest could serve a
    substituted SHA256SUMS and a payload to match. It is there for people to check a download by hand,
    not for an installer to trust."""

    def __init__(self, repo, tag, workdir):
        base = 'https://github.com/%s/releases' % repo
        self.repo, self.tag = repo, tag
        self.dl = base + ('/latest/download' if tag == 'latest' else '/download/' + tag)
        try:
            raw = fetch(self.dl + '/manifest.json')
        except Exception as e:
            fail('could not read the release manifest from %s: %s' % (self.dl, e))
        try:
            sig = fetch(self.dl + '/manifest.json.sig')
        except Exception as e:
            fail('could not read the release signature from %s/manifest.json.sig: %s; a release without '
                 'its signature is not installed' % (self.dl, e))
        # Checked before the manifest is parsed, the way the daemon's updater does it: until the release
        # key has vouched for them these are bytes off the network and nothing more.
        verify_manifest(raw, sig, repo)
        self.raw, self.sig = raw, sig          # as served, for a unit that checks the signature again itself
        note('release manifest signed by the project key')
        try:
            self.manifest = json.loads(raw.decode('utf-8'))
        except Exception as e:
            fail('the release manifest from %s is not readable JSON: %s' % (self.dl, e))
        self.version = self.manifest['version']
        self.dir = os.path.join(workdir, 'release-%s-%s' % (repo.split('/')[-1], self.version))
        os.makedirs(self.dir, exist_ok=True)

    def name(self):
        """How to say which release this is, in a message somebody has to act on."""
        return '%s %s (%s)' % (self.repo, self.tag, self.version)

    def rootfs(self, arch):
        entry = (self.manifest.get('rootfs') or {}).get(arch)
        if not entry:
            fail('release %s has no root filesystem for %s' % (self.version, arch))
        out = os.path.join(self.dir, entry['url'].rsplit('/', 1)[-1])
        download_checked(entry['url'], out, entry['sha256'])
        return out

    def signed(self, name):
        """The manifest's entry for one of the release's files, or None when it names none. A release
        published before the manifest covered this file answers None, and so does one that never
        carried the file at all; the caller has to tell somebody which release it was either way."""
        return (self.manifest.get('assets') or {}).get(name)

    def asset(self, name):
        """One of the release's files, downloaded and checked against the signed manifest.

        This refuses rather than falling back on SHA256SUMS. These files are a kernel and a boot image
        that go onto a unit, and a rescue bundle this computer unpacks and runs scripts out of, so an
        unsigned checksum is no check at all: it would have to come down the same connection as the
        file it vouches for."""
        entry = self.signed(name)
        if not entry:
            fail('release %s does not name %s in its signed manifest, so there is nothing to check a '
                 'download of it against. Releases made before the manifest covered this file list it '
                 'only in SHA256SUMS, which nothing signs. Install from a release that names it, or '
                 'build the file yourself and pass it in.' % (self.name(), name))
        out = os.path.join(self.dir, name)
        download_checked(entry['url'], out, entry['sha256'])
        return out


def alpine(workdir):
    out = os.path.join(workdir, ALPINE_URL.rsplit('/', 1)[-1])
    download_checked(ALPINE_URL, out, ALPINE_SHA256)
    return out


def _member(tar, name):
    for m in tar.getmembers():
        if m.name.lstrip('./') == name.lstrip('./'):
            return m
    return None


def tar_read(path, name):
    """One file's bytes out of a tarball (compressed or not), or None."""
    with tarfile.open(path, 'r:*') as t:
        m = _member(t, name)
        if m is None or not m.isfile():
            return None
        return t.extractfile(m).read()


def tar_extract_all(path, dest):
    os.makedirs(dest, exist_ok=True)
    with tarfile.open(path, 'r:*') as t:
        if hasattr(tarfile, 'data_filter'):
            t.extractall(dest, filter='data')
        else:
            for m in t.getmembers():
                if m.name.startswith('/') or '..' in m.name.split('/'):
                    fail('unsafe path in %s: %s' % (path, m.name))
            t.extractall(dest)


# ------------------------------------------------------------------------------------------ adb, fastboot

class Adb:
    def __init__(self, serial, exe='adb'):
        self.serial = serial
        self.cmd = tool(exe) + ['-s', serial]
        # What adb is started with: its stdin, and anything else Popen takes. Set while a write must not be
        # cut short by a Ctrl-C: no terminal to read it from, and on Windows a process group of its own, out
        # of the console's Ctrl-C.
        self.stdin, self.spawn = None, {}

    def run(self, *args):
        return subprocess.run(self.cmd + list(args), stdin=self.stdin, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                              **self.spawn)

    def state(self):
        r = self.run('get-state')
        return r.stdout.decode('utf-8', 'replace').strip() if r.returncode == 0 else ''

    def sh(self, command):
        r = self.run('shell', command)
        return r.stdout.decode('utf-8', 'replace').replace('\r\n', '\n').strip()

    def push(self, local, remote, tries=4, ready=None):
        """Retried: right after TWRP starts, it resets USB (MTP) and drops a push already under way
        with 'failed to read copy response: EOF'. ready, when given, is what else must be true again
        before a retry: a push to /data waits for /data to be mounted, since TWRP may have restarted
        in between, and a push before then would land in its RAM disk instead."""
        for attempt in range(1, tries + 1):
            r = self.run('push', local, remote)
            if r.returncode == 0:
                return
            said = (r.stderr or r.stdout).decode('utf-8', 'replace')
            if 'No space left on device' in said:
                # Not a dropped push: trying again only fills the same room.
                fail('adb push %s: the unit has no room for it at %s (%s)' % (local, remote, said.strip()))
            if attempt < tries:
                note('adb push %s dropped (try %d of %d); waiting and trying again' % (os.path.basename(local), attempt, tries))
                time.sleep(10)
                wait_for('adb back on the unit', 60, lambda: self.state() in ('recovery', 'device'), 3)
                if ready:
                    wait_for('the unit ready for %s again' % remote, 60, ready, 3)
        fail('adb push %s failed: %s' % (local, (r.stderr or r.stdout).decode('utf-8', 'replace').strip()))

    def pull(self, remote, local):
        r = self.run('pull', remote, local)
        return r.returncode == 0

    def exec_out_to_file(self, command, path):
        """A command's raw output into a file, byte for byte."""
        with open(path, 'wb') as f:
            return subprocess.run(self.cmd + ['exec-out', command], stdout=f, stderr=subprocess.DEVNULL).returncode

    def root(self):
        self.run('root')
        time.sleep(3)
        self.run('wait-for-device')

    def reboot(self, target=None):
        return self.run(*(['reboot'] + ([target] if target else [])))


def wait_for(what, seconds, test, every=5, hint=None):
    """Waits for test to pass, saying so every half minute: a wait that prints nothing for minutes reads
    as a hang, and gets stopped. hint, when given, says what is likely in the way, once it has been a
    while and whenever that changes; it is also on the failure when the time runs out."""
    start = time.time()
    deadline, said, told = start + seconds, start, ''
    while time.time() < deadline:
        if test():
            return
        time.sleep(every)
        now = time.time()
        if now - said >= 30:
            note('still waiting for %s (%d s of %d)' % (what, now - start, seconds))
            said = now
        if hint and now - start >= 30:
            h = hint()
            if h and h != told:
                note(h)
                told = h
    msg = 'timed out after %d s waiting for %s' % (seconds, what)
    h = hint() if hint else ''
    fail(msg + ('\n   ' + h if h else ''))


# ------------------------------------------------------------------------------------------ asking

def interactive():
    """Whether a person is at the terminal to answer. Nobody is when the output or input is piped, or
    when REVERBOX_NO_PROMPT is set, and then every question has to have been answered by a switch."""
    return not env('NO_PROMPT') and sys.stdin.isatty() and sys.stdout.isatty()


def adb_devices(exe='adb'):
    """The units adb sees now, as (serial, state, what the unit says it is)."""
    r = subprocess.run(tool(exe) + ['devices', '-l'], stdout=subprocess.PIPE, stderr=subprocess.PIPE)
    out = []
    for line in r.stdout.decode('utf-8', 'replace').splitlines()[1:]:
        f = line.split()
        if len(f) < 2 or f[0].startswith('*'):
            continue
        what = ' '.join(x.split(':', 1)[1] for x in f[2:] if x.startswith(('model:', 'device:')))
        out.append((f[0], f[1], what))
    return out


def console_hint(ids_list):
    """What to say when adb cannot see the unit but a Reverbox console is on USB: a unit that is already
    running Reverbox, or one an install left in the rescue environment. adb is gone by then, so asking for
    USB debugging, as the adb error would, sends somebody looking in the wrong place."""
    ports = [p for ids in ids_list for p, _ in list_consoles(ids)]
    if not ports:
        return ''
    return ('\n   A Reverbox console is on USB (%s): a unit already running Reverbox, or one left in the rescue\n'
            '   environment by an install that stopped partway. adb cannot see a unit in that state. On that\n'
            '   console, `STORE=/store slotctl status` says how far it got; the install guide (docs/install.md)\n'
            '   has the rest of the steps by hand.' % ', '.join(ports))


def pick_unit(given, exe, states, what, consoles=()):
    """The serial to install on: the one given; the only suitable unit connected; or, with several, the
    one a person picks from a list. states are the adb states a unit can be installed from."""
    if given:
        return given
    units = adb_devices(exe)
    ready = [u for u in units if u[1] in states]
    if len(ready) == 1:
        serial, _, desc = ready[0]
        note('using the only %s connected: %s%s' % (what, serial, ' (%s)' % desc if desc else ''))
        return serial
    if not ready:
        msg = 'no %s is connected over adb' % what
        for serial, state, _ in units:
            advice = ': accept this computer on the unit\'s screen' if state == 'unauthorized' else ''
            msg += '\n   %s is there but %s%s' % (serial, state, advice)
        fail(msg + '. Plug it in, turn on USB debugging, and check with `adb devices`.' + console_hint(consoles))
    if not interactive():
        fail('several units are connected; pass --serial with one of: %s' % ', '.join(u[0] for u in ready))
    print('   Several units are connected:')
    for i, (serial, state, desc) in enumerate(ready, 1):
        print('     %d. %s  %s%s' % (i, serial, state, '  ' + desc if desc else ''))
    while True:
        choice = input('   Which one? [1-%d]: ' % len(ready)).strip()
        if choice.isdigit() and 1 <= int(choice) <= len(ready):
            return ready[int(choice) - 1][0]


def ask_name(given, default):
    """The name Home Assistant shows: the one given, else asked for, with a default Enter accepts. The
    ESPHome API takes one line of at most 31 characters."""
    def bad(n):
        return '\n' in n or not n.strip() or len(n) > 31
    if given is not None:
        if bad(given):
            fail('the name must be one line of 1 to 31 characters')
        return given
    if not interactive():
        fail('--name is needed when nobody is at the terminal to ask')
    while True:
        n = input('   Name for this device in Home Assistant [%s]: ' % default).strip() or default
        if not bad(n):
            return n
        print('   One line of at most 31 characters, please.')


def check_gift(a, **given):
    """--for-someone-else leaves the Wi-Fi, the Home Assistant key and the name to the device's own
    first-run routine, so it cannot be combined with a switch that sets any of them. Nor with an SSH key:
    the device's first start wipes what an earlier owner left, SSH keys included. given maps each
    switch to what it was given, e.g. check_gift(a, **{'--name': a.name})."""
    if not a.for_someone_else:
        return
    clash = sorted(sw for sw, v in given.items() if v)
    if clash:
        fail("--for-someone-else leaves the name, Wi-Fi and key to the device's own setup, so it cannot be used with %s"
             % ', '.join(clash))


def serial_access_problems():
    """On Linux, what is likely to stop this user opening a unit's USB serial console. Found before
    anything is written, because an install that cannot reach the console after it has flashed leaves
    the unit waiting in rescue."""
    if IS_WINDOWS or IS_MACOS or os.geteuid() == 0:
        return []
    import grp
    groups = set()
    for g in os.getgroups():
        try:
            groups.add(grp.getgrgid(g).gr_name)
        except KeyError:
            pass
    problems = []
    if not groups & {'dialout', 'uucp'}:
        problems.append("you are not in the 'dialout' group, which owns USB serial ports on most Linux systems:\n"
                        '     sudo usermod -aG dialout $USER, then log out and back in')
    if shutil.which('systemctl') and subprocess.run(['systemctl', 'is-active', '--quiet', 'ModemManager'],
                                                    stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL).returncode == 0:
        problems.append('ModemManager is running and can take the port first: sudo systemctl stop ModemManager\n'
                        '     for the install')
    return problems


def check_serial_access(must=True):
    """Says what serial_access_problems found, before anything is written, and asks whether to go on:
    a udev rule can give the port to somebody not in dialout, so it is a question, not a refusal. With
    must false (an install that only watches the console at the end), it says so and goes on.
    REVERBOX_SKIP_SERIAL_CHECK=1 skips it."""
    if env('SKIP_SERIAL_CHECK'):
        return
    problems = serial_access_problems()
    if not problems:
        return
    note("the install uses the unit's USB serial console%s, and:" % (' once it has flashed' if must else ' to watch the first boot'))
    for p in problems:
        note('  - ' + p)
    if not must:
        note('the install goes on; only the check of the first boot may not be able to see the unit')
        return
    if not interactive():
        fail('fix that first, or set REVERBOX_SKIP_SERIAL_CHECK=1 if you know the port is yours')
    if input('   Go on anyway? [y/N]: ').strip().lower() not in ('y', 'yes'):
        fail('stopped before changing anything on the unit')


# ------------------------------------------------------------------------------------------ keys, prompts

def new_api_key():
    return base64.b64encode(secrets.token_bytes(32)).decode('ascii')


def write_private(path, text):
    """Writes a secret, text or bytes, to a file only its owner can read. The mode is set as the file is
    created, so there is no moment where it sits on disk readable by everyone else on the machine.
    Windows mostly ignores POSIX modes, where the file simply inherits the folder's permissions as
    before."""
    fd = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
    with os.fdopen(fd, 'wb' if isinstance(text, bytes) else 'w') as f:
        f.write(text)


def valid_api_key(key):
    try:
        return len(base64.b64decode(key, validate=True)) == 32
    except Exception:
        return False


def ask(prompt):
    answer = ''
    while not answer:
        answer = input('   %s: ' % prompt).strip()
    return answer


def wifi_conf(ssid, passphrase):
    """The lines a unit's wifi.conf holds: the name as hex and WPA's 256-bit key as hex, the key made the
    way wpa_passphrase makes it (PBKDF2-HMAC-SHA1, the name as salt, 4096 rounds). Only the key leaves
    this computer, never the passphrase."""
    s = ssid.encode('utf-8')
    if not 1 <= len(s) <= 32:
        fail('a Wi-Fi network name is 1 to 32 bytes')
    if not 8 <= len(passphrase) <= 63:
        fail('a WPA passphrase is 8 to 63 characters')
    psk = hashlib.pbkdf2_hmac('sha1', passphrase.encode('utf-8'), s, 4096, 32)
    return 'ssid=%s\npsk=%s\n' % (s.hex(), psk.hex())


def ask_wifi(ssid):
    # Windows asks for a hidden passphrase on its own console, which Git Bash's window (mintty) does
    # not have: the question would go to a console nobody sees and wait for ever. There, stdin is a
    # pipe rather than a console, so say how to get one instead.
    if IS_WINDOWS and not sys.stdin.isatty():
        fail("the Wi-Fi passphrase can't be asked for in this window (Git Bash has no Windows console for "
             "a hidden prompt).\n   Run the installer in Command Prompt or PowerShell, or put winpty before "
             "the command, or give the passphrase in a file (see --help).")
    import getpass
    return wifi_conf(ssid, getpass.getpass("   Passphrase for '%s': " % ssid))


# ------------------------------------------------------------------------------------------ serial ports

class ConsoleGone(OSError):
    """The console went away while a command ran on it: the unit restarted, or its USB was pulled."""


class SerialPort:
    """A serial port at 115200 8N1, raw, with non-blocking reads."""

    def __init__(self, name):
        self.name = name
        if IS_WINDOWS:
            self._open_windows(name)
        else:
            self._open_posix(name)

    # POSIX (Linux, macOS): termios.
    def _open_posix(self, name):
        import termios
        self.fd = os.open(name, os.O_RDWR | os.O_NOCTTY | os.O_NONBLOCK)
        attrs = termios.tcgetattr(self.fd)
        iflag, oflag, cflag, lflag = attrs[0], attrs[1], attrs[2], attrs[3]
        iflag &= ~(termios.IGNBRK | termios.BRKINT | termios.PARMRK | termios.ISTRIP | termios.INLCR |
                   termios.IGNCR | termios.ICRNL | termios.IXON | termios.IXOFF | termios.IXANY)
        oflag &= ~termios.OPOST
        lflag &= ~(termios.ECHO | termios.ECHONL | termios.ICANON | termios.ISIG | termios.IEXTEN)
        cflag &= ~(termios.CSIZE | termios.PARENB | termios.CSTOPB)
        cflag |= termios.CS8 | termios.CREAD | termios.CLOCAL
        if hasattr(termios, 'CRTSCTS'):
            cflag &= ~termios.CRTSCTS
        attrs[0], attrs[1], attrs[2], attrs[3] = iflag, oflag, cflag, lflag
        attrs[4] = attrs[5] = termios.B115200
        attrs[6][termios.VMIN] = 0
        attrs[6][termios.VTIME] = 0
        termios.tcsetattr(self.fd, termios.TCSANOW, attrs)

    # Windows: kernel32 through ctypes.
    def _open_windows(self, name):
        import ctypes
        from ctypes import wintypes
        k32 = ctypes.WinDLL('kernel32', use_last_error=True)
        self.k32 = k32
        k32.CreateFileW.restype = wintypes.HANDLE
        h = k32.CreateFileW('\\\\.\\' + name, 0x80000000 | 0x40000000, 0, None, 3, 0, None)
        if h is None or h == wintypes.HANDLE(-1).value:
            raise OSError('cannot open %s (error %d)' % (name, ctypes.get_last_error()))
        self.handle = h

        class DCB(ctypes.Structure):
            _fields_ = [('DCBlength', wintypes.DWORD), ('BaudRate', wintypes.DWORD), ('flags', wintypes.DWORD),
                        ('wReserved', wintypes.WORD), ('XonLim', wintypes.WORD), ('XoffLim', wintypes.WORD),
                        ('ByteSize', ctypes.c_ubyte), ('Parity', ctypes.c_ubyte), ('StopBits', ctypes.c_ubyte),
                        ('XonChar', ctypes.c_char), ('XoffChar', ctypes.c_char), ('ErrorChar', ctypes.c_char),
                        ('EofChar', ctypes.c_char), ('EvtChar', ctypes.c_char), ('wReserved1', wintypes.WORD)]

        class TIMEOUTS(ctypes.Structure):
            _fields_ = [('ReadIntervalTimeout', wintypes.DWORD), ('ReadTotalTimeoutMultiplier', wintypes.DWORD),
                        ('ReadTotalTimeoutConstant', wintypes.DWORD), ('WriteTotalTimeoutMultiplier', wintypes.DWORD),
                        ('WriteTotalTimeoutConstant', wintypes.DWORD)]

        dcb = DCB()
        dcb.DCBlength = ctypes.sizeof(DCB)
        if not k32.GetCommState(h, ctypes.byref(dcb)):
            self.close()
            raise OSError('GetCommState failed on %s' % name)
        dcb.BaudRate, dcb.ByteSize, dcb.Parity, dcb.StopBits = 115200, 8, 0, 0
        dcb.flags = 1  # binary; no flow control, DTR and RTS off (as .NET's SerialPort opens it)
        if not k32.SetCommState(h, ctypes.byref(dcb)):
            self.close()
            raise OSError('SetCommState failed on %s' % name)
        t = TIMEOUTS(0xFFFFFFFF, 0, 0, 0, 2000)  # reads return at once with what is there
        k32.SetCommTimeouts(h, ctypes.byref(t))
        self._ctypes, self._wintypes = ctypes, wintypes

    def write(self, data):
        if IS_WINDOWS:
            n = self._wintypes.DWORD()
            self.k32.WriteFile(self.handle, data, len(data), self._ctypes.byref(n), None)
        else:
            view = memoryview(data)
            while view:
                try:
                    view = view[os.write(self.fd, view):]
                except BlockingIOError:
                    time.sleep(0.01)

    def read(self):
        """What has arrived, b'' when nothing has, and also when the port has gone (see alive)."""
        if IS_WINDOWS:
            buf = self._ctypes.create_string_buffer(4096)
            n = self._wintypes.DWORD()
            # With the timeouts set at open, a read with nothing there succeeds with no bytes.
            self.read_failed = not self.k32.ReadFile(self.handle, buf, 4096, self._ctypes.byref(n), None)
            if self.read_failed:
                return b''
            return buf.raw[:n.value]
        try:
            return os.read(self.fd, 4096)
        except BlockingIOError:
            return b''
        except OSError:  # EIO and the like: hung up under us; alive says so
            return b''

    def alive(self):
        """Whether the port is still there: a unit that restarts, or a cable pulled, takes it away. A read
        can't tell on POSIX: raw with VMIN and VTIME at 0, a quiet port reads b'' just as a hung-up one
        does. A hung-up tty fails every ioctl, so its settings are asked for. On Windows, a read that
        failed with the port no longer in the system's list of serial ports."""
        if IS_WINDOWS:
            if not getattr(self, 'read_failed', False):
                return True
            import winreg
            try:
                with winreg.OpenKey(winreg.HKEY_LOCAL_MACHINE, r'HARDWARE\DEVICEMAP\SERIALCOMM') as k:
                    i = 0
                    while True:
                        try:
                            if winreg.EnumValue(k, i)[1] == self.name:
                                return True
                        except OSError:
                            return False
                        i += 1
            except OSError:
                return True  # the list can't be read: no reason to think the port is gone
        import termios
        try:
            termios.tcgetattr(self.fd)
        except (termios.error, OSError):
            return False
        return True

    def close(self):
        if IS_WINDOWS:
            if getattr(self, 'handle', None):
                self.k32.CloseHandle(self.handle)
                self.handle = None
        elif getattr(self, 'fd', None) is not None:
            os.close(self.fd)
            self.fd = None


def list_consoles(ids):
    """The serial ports with these USB ids now present, as (port, USB serial or '')."""
    vid, pid = ids
    found = []
    if IS_WINDOWS:
        import winreg
        present = set()
        try:
            with winreg.OpenKey(winreg.HKEY_LOCAL_MACHINE, r'HARDWARE\DEVICEMAP\SERIALCOMM') as k:
                i = 0
                while True:
                    try:
                        present.add(winreg.EnumValue(k, i)[1])
                    except OSError:
                        break
                    i += 1
        except OSError:
            return []
        base = r'SYSTEM\CurrentControlSet\Enum\USB'
        with winreg.OpenKey(winreg.HKEY_LOCAL_MACHINE, base) as usb:
            i = 0
            while True:
                try:
                    dev = winreg.EnumKey(usb, i)
                except OSError:
                    break
                i += 1
                if not dev.upper().startswith('VID_%s&PID_%s' % (vid.upper(), pid.upper())):
                    continue
                with winreg.OpenKey(usb, dev) as dk:
                    j = 0
                    while True:
                        try:
                            inst = winreg.EnumKey(dk, j)
                        except OSError:
                            break
                        j += 1
                        try:
                            with winreg.OpenKey(dk, inst + r'\Device Parameters') as pk:
                                port = winreg.QueryValueEx(pk, 'PortName')[0]
                        except OSError:
                            continue
                        if port in present:
                            found.append((port, '' if '&' in inst else inst))
    elif IS_MACOS:
        import glob
        for p in sorted(glob.glob('/dev/cu.usbmodem*')):
            found.append((p, p[len('/dev/cu.usbmodem'):]))
    else:
        import glob
        for tty in sorted(glob.glob('/sys/class/tty/ttyACM*')):
            d = os.path.realpath(os.path.join(tty, 'device'))
            for _ in range(3):
                d = os.path.dirname(d)
                try:
                    with open(os.path.join(d, 'idVendor')) as f:
                        v = f.read().strip()
                    with open(os.path.join(d, 'idProduct')) as f:
                        p = f.read().strip()
                except OSError:
                    continue
                if (v, p) == (vid, pid):
                    try:
                        with open(os.path.join(d, 'serial')) as f:
                            s = f.read().strip()
                    except OSError:
                        s = ''
                    found.append(('/dev/' + os.path.basename(tty), s))
                break
    return found


_ESCAPES = re.compile(r'\x1b\[[0-9;?]*[A-Za-z]')


def at_continuation(raw):
    """Whether what a console printed after a newline ends at the shell's continuation prompt (PS2,
    "> "): a line left open, a quote or a block, that the next command would only add to."""
    text = _ESCAPES.sub('', (raw or b'').decode('utf-8', 'replace')).replace('\r', '')
    return text.split('\n')[-1] == '> '


# The longest line a unit's console shell takes as typed. The rescues' shell is Alpine's BusyBox ash,
# whose line editing (FEATURE_EDITING_MAX_LEN=2048) drops what is typed past about 2 KB: the line never
# runs, and the run would only end at its wait as "no answer". Measured with inputs/busybox.static on a
# pty: 2060 bytes ran, 2062 did not (techo5-dot#119, where 2048-character base64 lines sent by hand
# failed and 1024-character ones worked). Kept below that, markers and serial guard included.
CONSOLE_LINE_MAX = 2000


def console_line(command, tag):
    """The line console_exchange types: the command between two markers printed from variables."""
    return 'b=__T5BEGIN%s__; m=__T5END%s__; echo $b; %s; echo $m\n' % (tag, tag, command)


def check_console_line(command, shown=None):
    """Stops, before anything is typed, on a command the console's shell would drop as too long. The
    message names only the first word of shown (default the command): the rest can hold a key."""
    n = len(console_line(command, '0' * 8).encode('utf-8'))
    if n > CONSOLE_LINE_MAX:
        word = ((shown or command).split(None, 1) or [''])[0].rstrip(';')[:24]
        fail('a console command (%s ...) is %d bytes on one line, more than the unit\'s console shell takes '
             '(%d); nothing was sent' % (word, n, CONSOLE_LINE_MAX))


def console_exchange(port, command, wait):
    """Runs one command on a console and returns what it printed, or None when no answer came. The
    markers are printed from variables and matched as whole lines, so the shell echoing the typed line
    (wrapped at 80 columns) never matches one."""
    check_console_line(command)
    sp = SerialPort(port)
    try:
        sp.write(b'\n')
        time.sleep(0.4)
        if at_continuation(sp.read()):
            # A run cut short (Ctrl-C in the installer) can leave its command half typed and the shell at
            # its continuation prompt, where every later command is lost (D#610): ^C ends that line. Only
            # then, so a command still running is never interrupted by the next one. On a console where ^C
            # is a SIGINT (setsid) it would be: what runs on a console has to stay safe to stop, never a
            # write.
            sp.write(b'\x03\n')
            time.sleep(0.4)
            sp.read()
        tag = secrets.token_hex(4)
        begin, end = '__T5BEGIN%s__' % tag, '__T5END%s__' % tag
        sp.write(console_line(command, tag).encode('utf-8'))
        buf = b''
        lines = []
        deadline = time.time() + wait
        checked = time.time()
        while time.time() < deadline:
            chunk = sp.read()
            if chunk:
                buf += chunk
                lines = _ESCAPES.sub('', buf.decode('utf-8', 'replace')).replace('\r', '').split('\n')
                if end in lines:
                    break
            else:
                # A unit that restarts mid-command takes the port with it: seen within seconds, rather
                # than after the whole wait (techo5-spot#11).
                if time.time() - checked >= 2:
                    checked = time.time()
                    if not sp.alive():
                        raise ConsoleGone('%s went away' % port)
                time.sleep(0.1)
        if end not in lines:
            return None
        out, started = [], False
        for line in lines:
            if started and line == end:
                break
            if started:
                out.append(line)
            elif line == begin:
                started = True
        return '\n'.join(out)
    finally:
        sp.close()


class Console:
    """A unit's USB serial console, found by its serial number: the USB serial where the device reports
    it, else the androidboot.serialno on the kernel command line. Commands only ever run on that unit."""

    def __init__(self, serial, ids):
        self.serial, self.ids, self.port = serial, ids, None
        # gone says why the last run's console went away under it (the unit restarted, or its USB was
        # pulled), empty when it did not.
        self.gone = ''
        # blocked is why the last port tried could not be opened, empty when it could. It used to be
        # dropped, so a console that was there all along but not this user's to open (Linux's dialout
        # group, or ModemManager holding it) looked the same as no console at all, for the whole wait.
        self.blocked = ''

    def _opened(self, port, e=None):
        self.blocked = '' if e is None else '%s: %s' % (port, e.strerror or e)

    def _is_unit(self, port):
        try:
            out = console_exchange(port, 'grep -q androidboot.serialno=%s /proc/cmdline && echo IS-THE-UNIT' % self.serial, 3)
        except ConsoleGone:  # it left while asked; not one that could not be opened
            return False
        except OSError as e:
            self._opened(port, e)
            return False
        self._opened(port)
        return bool(out) and 'IS-THE-UNIT' in out

    def waiting_hint(self):
        """What is likely keeping the console from answering, for somebody watching the wait."""
        if self.blocked:
            return ("the unit's console is on USB but cannot be opened (%s). On Linux that is usually the 'dialout'\n"
                    '   group or ModemManager (see docs/install.md); anywhere, another program holding the port, such as\n'
                    '   a terminal left open on it. It can be fixed while this waits.' % self.blocked)
        if not list_consoles(self.ids):
            return ('no console from the unit has appeared on USB yet (a USB serial device, %s:%s).\n'
                    '   Keep the USB cable in. In a virtual machine, pass that device (or the whole USB port)\n'
                    "   to it as well." % self.ids)
        return ''

    def find(self):
        ports = list_consoles(self.ids)
        if self.port and self.port in [p for p, _ in ports]:
            ports.sort(key=lambda ps: ps[0] != self.port)
        for port, usb_serial in ports:
            if usb_serial and usb_serial.upper().startswith(self.serial.upper()):
                self.port = port
                return port
        for port, _ in ports:
            if self._is_unit(port):
                self.port = port
                return port
        return None

    def _guarded(self, command):
        return ('if grep -q androidboot.serialno=%s /proc/cmdline; then '
                'export PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin; ( %s ); fi'
                % (self.serial, command))

    def run(self, command, wait=8):
        check_console_line(self._guarded(command), shown=command)
        sim = env('CONSOLE_SIM')
        if sim:  # installer rehearsals: the command goes to a simulated unit
            r = subprocess.run([sys.executable, sim, self.serial, command], stdout=subprocess.PIPE)
            text = r.stdout.decode('utf-8', 'replace').replace('\r\n', '\n')
            if r.returncode != 0:
                return None
            self.port = 'SIM'
            return text.rstrip('\n')
        port = self.port or self.find()
        if not port:
            return None
        self.gone = ''
        try:
            out = console_exchange(port, self._guarded(command), wait)
        except ConsoleGone as e:
            # Not a port we could not open: it went while the command ran. Said apart from no answer,
            # since what the command did on the unit before it went is not known.
            self.gone = str(e)
            self.port = None
            return None
        except OSError as e:
            self._opened(port, e)
            self.port = None
            return None
        self._opened(port)
        return out
