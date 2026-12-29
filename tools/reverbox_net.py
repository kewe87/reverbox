"""The network side of the Reverbox program (tools/reverbox.py): finding the Echos on the network, SSH with a key of
the program's own, and the clipboard. Python 3 and ssh, nothing else.

A running Reverbox announces itself as an ESPHome device (_esphomelib._tcp, port 6053). What tells an Echo from any
other ESPHome device are the announcement's platform=echolocal, and board=radar for the Echo 2nd gen.
"""
import collections
import os
import select
import socket
import subprocess
import time

from reverboxlib import IS_MACOS, IS_WINDOWS, tool

SERVICE = '_esphomelib._tcp.local'
GROUP = ('224.0.0.251', 5353)
API_PORT = 6053

Device = collections.namedtuple('Device', 'name node address port mac board')


# ------------------------------------------------------------------------------------------ mDNS

def question(name, qtype, unicast=False):
    labels = b''.join(bytes([len(p)]) + p for p in (part.encode('utf-8') for part in name.split('.')))
    return labels + b'\0' + qtype.to_bytes(2, 'big') + (b'\x80\x01' if unicast else b'\0\x01')


def query(*questions):
    return b'\0\0\0\0' + len(questions).to_bytes(2, 'big') + b'\0\0\0\0\0\0' + b''.join(questions)


def _name(msg, i, depth=0):
    """(the labels of the name at i, the offset behind it)."""
    labels = []
    while i < len(msg) and depth < 20:
        n = msg[i]
        if n == 0:
            return labels, i + 1
        if n & 0xC0 == 0xC0:
            if i + 1 >= len(msg):
                break
            rest, _ = _name(msg, ((n & 0x3F) << 8) | msg[i + 1], depth + 1)
            return labels + rest, i + 2
        labels.append(msg[i + 1:i + 1 + n].decode('utf-8', 'replace'))
        i += 1 + n
    raise ValueError('bad name')


def records(msg):
    """The records of an mDNS answer as (name as labels, type, value): PTR a list of labels, SRV (port, host as
    labels), TXT a dict, A an address. A message that is no answer, or is cut short, gives what it gave so far."""
    out = []
    try:
        if len(msg) < 12 or not msg[2] & 0x80:
            return out
        qd, an, ns, ar = (int.from_bytes(msg[k:k + 2], 'big') for k in (4, 6, 8, 10))
        i = 12
        for _ in range(qd):
            _, i = _name(msg, i)
            i += 4
        for _ in range(an + ns + ar):
            name, i = _name(msg, i)
            kind = int.from_bytes(msg[i:i + 2], 'big')
            size = int.from_bytes(msg[i + 8:i + 10], 'big')
            i += 10
            if i + size > len(msg):
                break
            if kind == 12:
                out.append((name, kind, _name(msg, i)[0]))
            elif kind == 33 and size >= 7:
                out.append((name, kind, (int.from_bytes(msg[i + 4:i + 6], 'big'), _name(msg, i + 6)[0])))
            elif kind == 16:
                txt, at = {}, i
                while at < i + size:
                    one = msg[at + 1:at + 1 + msg[at]].decode('utf-8', 'replace')
                    at += 1 + msg[at]
                    key, _, value = one.partition('=')
                    if key:
                        txt[key.lower()] = value
                out.append((name, kind, txt))
            elif kind == 1 and size == 4:
                out.append((name, kind, socket.inet_ntoa(msg[i:i + 4])))
            i += size
    except (IndexError, ValueError, OSError):
        pass
    return out


def _key(labels):
    return '.'.join(labels).lower()


def echos(answers):
    """The Echos among what was answered: answers is [(records, the sender's address)]."""
    instances, srv, txt, addresses, sender = {}, {}, {}, {}, {}
    for found, source in answers:
        for name, kind, value in found:
            if kind == 12 and _key(name) == SERVICE and value:
                instances[_key(value)] = value[0]
                sender.setdefault(_key(value), source)
            elif kind == 33:
                srv[_key(name)] = value
            elif kind == 16:
                txt[_key(name)] = value
            elif kind == 1:
                addresses[_key(name)] = value
    out = []
    for full, node in instances.items():
        about = txt.get(full, {})
        if about.get('platform') != 'echolocal':
            continue
        port, host = srv.get(full, (API_PORT, []))
        address = addresses.get(_key(host)) or addresses.get('%s.local' % node.lower()) or sender.get(full)
        out.append(Device(about.get('friendly_name') or node, node, address, port, about.get('mac', ''),
                          about.get('board', '')))
    return sorted(out, key=lambda d: (d.name.lower(), d.address or ''))


def local_addresses():
    """This computer's IPv4 addresses, the one on the default route first."""
    out = []
    try:
        with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as u:
            u.connect(('192.0.2.1', 9))  # TEST-NET-1: only the route is looked up, nothing is sent
            out.append(u.getsockname()[0])
    except OSError:
        pass
    try:
        for info in socket.getaddrinfo(socket.gethostname(), None, socket.AF_INET):
            out.append(info[4][0])
    except OSError:
        pass
    return [a for i, a in enumerate(out) if a not in out[:i] and not a.startswith('127.')]


def _sockets():
    """[(socket, where to ask)]. REVERBOX_MDNS=host:port asks there and nowhere else (rehearsals and tests)."""
    asked = os.environ.get('REVERBOX_MDNS', '')
    if asked:
        host, _, port = asked.rpartition(':')
        return [(socket.socket(socket.AF_INET, socket.SOCK_DGRAM), (host, int(port)))]
    out = []
    mine = local_addresses()
    # From a port of its own on every network card: an answer to such a question comes straight back to it, which
    # a firewall lets through where it would drop what is sent to everybody.
    for address in mine or ['0.0.0.0']:
        try:
            s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
            s.bind((address, 0))
            s.setsockopt(socket.IPPROTO_IP, socket.IP_MULTICAST_IF, socket.inet_aton(address))
            out.append((s, GROUP))
        except OSError:
            continue
    # And as everybody else listens, for an answer that is sent to all.
    try:
        s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
        s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
        if hasattr(socket, 'SO_REUSEPORT'):
            s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEPORT, 1)
        s.bind(('', GROUP[1]))
        for address in mine or ['0.0.0.0']:
            try:
                s.setsockopt(socket.IPPROTO_IP, socket.IP_ADD_MEMBERSHIP,
                             socket.inet_aton(GROUP[0]) + socket.inet_aton(address))
            except OSError:
                pass
        out.append((s, None))
    except OSError:
        pass
    return out


def ask_network(payload, wait, done=None):
    """Asks by mDNS for wait seconds and returns [(records, sender's address)]. done(answers) may end it early."""
    sockets = _sockets()
    answers = []
    try:
        start = asked = time.time()
        times = 0
        while time.time() - start < wait and sockets:
            if times < 3 and time.time() >= asked + times * 0.7:
                for s, to in sockets:
                    if to:
                        try:
                            s.sendto(payload, to)
                        except OSError:
                            pass
                times += 1
            ready, _, _ = select.select([s for s, _ in sockets], [], [], 0.2)
            for s in ready:
                try:
                    data, source = s.recvfrom(9000)
                except OSError:
                    continue
                found = records(data)
                if found:
                    answers.append((found, source[0]))
                    if done and done(answers):
                        return answers
    finally:
        for s, _ in sockets:
            s.close()
    return answers


def browse(wait=4.0):
    """The Echos that announce themselves on the network."""
    return echos(ask_network(query(question(SERVICE, 12)), wait))


def reachable(address, port=API_PORT, wait=2.0):
    try:
        with socket.create_connection((address, port), timeout=wait):
            return True
    except OSError:
        return False


# ------------------------------------------------------------------------------------------ SSH

def quoted(path):
    """A path as the value of an ssh option: ssh splits at spaces and expands %."""
    return '"%s"' % path.replace('\\', '/').replace('%', '%%')


class Ssh:
    """ssh to one Echo, with the program's own list of host keys. The key of an Echo is kept under its own name,
    not its address, so another device that gets the address later is refused."""

    def __init__(self, exe, home, alias, identity=None):
        self.exe, self.identity = exe, identity
        self.known = os.path.join(home, 'known_hosts')
        self.alias = alias

    def options(self, for_tools=False):
        """for_tools: what the tools are given with --ssh-option; how long to wait for a connection is theirs to say."""
        out = [] if for_tools else ['ConnectTimeout=10']
        out += ['BatchMode=yes', 'PasswordAuthentication=no', 'StrictHostKeyChecking=accept-new',
                'UserKnownHostsFile=' + quoted(self.known), 'HostKeyAlias=' + self.alias, 'ServerAliveInterval=15']
        if self.identity:
            out += ['IdentityFile=' + quoted(self.identity), 'IdentitiesOnly=yes']
        return out

    def command(self, address):
        out = tool(self.exe)
        for option in self.options():
            out += ['-o', option]
        return out + ['root@' + address]

    def run(self, address, command, stdin=None, timeout=60, **spawn):
        """(exit code, what it printed, what went wrong). stdin: an open file, or None for none."""
        try:
            r = subprocess.run(self.command(address) + [command], stdin=stdin or subprocess.DEVNULL,
                               stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=timeout, **spawn)
        except subprocess.TimeoutExpired:
            return 255, '', 'timed out'
        except OSError as e:
            return 255, '', str(e)
        return (r.returncode, r.stdout.decode('utf-8', 'replace').replace('\r\n', '\n').strip(),
                r.stderr.decode('utf-8', 'replace').strip())


def why_not(code, error, address, port=API_PORT):
    """Why ssh did not get through: 'ok', 'hostkey', 'denied', 'off' or 'unreachable'."""
    if code != 255:
        return 'ok'
    low = error.lower()
    if 'remote host identification has changed' in low or 'host key verification failed' in low:
        return 'hostkey'
    if 'permission denied' in low or 'too many authentication failures' in low:
        return 'denied'
    # The Echo answers, but nothing listens for SSH: it is switched off, or no key is on it yet.
    return 'off' if reachable(address, port) else 'unreachable'


def openssh_folders():
    """Where ssh is looked for: Windows' own OpenSSH first, then along PATH. An ssh on PATH may belong to another
    program's bundle (Git for Windows brings one), which need not start outside of it."""
    out = []
    if IS_WINDOWS:
        root = os.environ.get('SystemRoot', r'C:\Windows')
        # A 32-bit Python is shown the 32-bit System32; Sysnative is the system's own, and only such a one has it.
        out = [os.path.join(root, 'Sysnative', 'OpenSSH'), os.path.join(root, 'System32', 'OpenSSH')]
    return out + os.environ.get('PATH', '').split(os.pathsep)


def starts(program):
    try:
        r = subprocess.run(tool(program) + ['-?'], stdin=subprocess.DEVNULL, stdout=subprocess.PIPE,
                           stderr=subprocess.PIPE, timeout=20)
    except (OSError, subprocess.TimeoutExpired):
        return False
    return r.returncode in (0, 1, 255)  # their usage text; a missing library ends with a code of the system's


def openssh(folders=None):
    """(ssh, ssh-keygen) of the first folder where both are there and start, or ('', '')."""
    extension = '.exe' if IS_WINDOWS else ''
    for folder in openssh_folders() if folders is None else folders:
        pair = tuple(os.path.join(folder, name + extension) for name in ('ssh', 'ssh-keygen'))
        if folder and all(os.path.isfile(p) and starts(p) for p in pair):
            return pair
    return '', ''


def ssh_programs():
    """(ssh, ssh-keygen) to use. REVERBOX_SSH and REVERBOX_SSH_KEYGEN name others (rehearsals and tests)."""
    named = os.environ.get('REVERBOX_SSH', ''), os.environ.get('REVERBOX_SSH_KEYGEN', '')
    if all(named):
        return named
    found = openssh()
    return named[0] or found[0], named[1] or found[1]


def own_key(home, keygen):
    """The program's own key pair in its folder, made the first time: (private key's path, public key line)."""
    path = os.path.join(home, 'id_ed25519')
    os.makedirs(home, exist_ok=True)
    if not (os.path.exists(path) and os.path.exists(path + '.pub')):
        for old in (path, path + '.pub'):
            if os.path.exists(old):
                os.remove(old)
        r = subprocess.run(tool(keygen) + ['-q', '-t', 'ed25519', '-N', '', '-C', 'reverbox', '-f', path],
                           stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, timeout=60)
        if r.returncode != 0 or not os.path.exists(path + '.pub'):
            raise OSError('ssh-keygen: %s' % r.stdout.decode('utf-8', 'replace').strip())
    with open(path + '.pub', encoding='utf-8') as f:
        return path, f.read().strip()


def forget_host(known, alias, keygen):
    """Takes the kept host key of one Echo out of the program's own list."""
    if os.path.exists(known):
        subprocess.run(tool(keygen) + ['-R', alias, '-f', known], stdin=subprocess.DEVNULL,
                       stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=30)


def to_clipboard(text):
    """Whether text is in the clipboard now."""
    own = os.environ.get('REVERBOX_CLIP')
    if own:
        commands = [tool(own)]
    elif IS_WINDOWS:
        commands = [['clip']]
    elif IS_MACOS:
        commands = [['pbcopy']]
    else:
        commands = [['wl-copy'], ['xclip', '-selection', 'clipboard'], ['xsel', '-ib']]
    for command in commands:
        try:
            if subprocess.run(command, input=text.encode('utf-8'), stdout=subprocess.DEVNULL,
                              stderr=subprocess.DEVNULL, timeout=10).returncode == 0:
                return True
        except (OSError, subprocess.TimeoutExpired):
            continue
    return False
