"""An Echo in Rescue Mode: found, and repaired through the page it serves (tools/reverbox.py).

It is found on the computer's network (the page of its own Wi-Fi at 192.168.77.1, or its name rescue-mode.local on the
home Wi-Fi), or, after asking, by the name of its own Wi-Fi. Only what the page itself offers is used: signing in,
sending a signed release, installing it, going back to the system or the start files from before, another Wi-Fi,
restarting. REVERBOX_RESCUE_AP names another address in place of 192.168.77.1 (rehearsals and tests).

Everything from the internet is downloaded and checked before the computer leaves its Wi-Fi, and it goes back to it
whatever happens.
"""
import glob
import html.parser
import http.client
import os
import re
import shutil
import time
import urllib.parse

import reverbox_net as net
import reverbox_update as update
import reverbox_wifi as wifi
import reverboxlib
from reverbox_ui import Stop, texts
from reverboxlib import Fail

# The names of an Echo's own network in Rescue Mode: today's, with a password, and the coming one, open, where a button
# on the Echo confirms. Whole names only; nothing that merely looks alike is touched.
PASSWORD_SSID = re.compile(r'Rescue-Mode-[0-9A-F]{4}')
BUTTON_SSID = re.compile(r'Reverbox Rescue Mode [0-9]{4}')
AP_ADDRESS = '192.168.77.1'
HOME_NAME = 'rescue-mode.local'
COOKIE = 'techo5_rescue'

LOGIN_TRIES = 4       # of saved passwords: the page makes an address wait after five wrong ones
JOB_WAIT = 30 * 60
BACK_WAIT = 6 * 60    # until the repaired Echo is on the network again
BUTTON_WAIT = 5 * 60
EVERY = 3


def is_rescue_ssid(name):
    return bool(PASSWORD_SSID.fullmatch(name) or BUTTON_SSID.fullmatch(name))


def ap_address():
    return os.environ.get('REVERBOX_RESCUE_AP') or AP_ADDRESS


class Found:
    """An Echo in Rescue Mode. via: 'ap' (this computer is on its Wi-Fi), 'home' (both on the home Wi-Fi), 'scan'
    (its Wi-Fi is in the air) or 'hand' (the user joins that Wi-Fi). address: where its page is or will be."""

    def __init__(self, via, address='', ssid=''):
        self.via, self.address, self.ssid = via, address or ap_address(), ssid


# ------------------------------------------------------------------------------------------ the page

class View(html.parser.HTMLParser):
    """What one answer of the page says. forms: action, fields, the number of the card it is in."""

    def __init__(self, text, status=200):
        super().__init__(convert_charrefs=True)
        self.status, self.forms, self.banners, self.rows = status, [], [], []
        self.busy = self.language_link = False
        self._card, self._form, self._into, self._banner, self._term = -1, None, None, None, ''
        self.feed(text)

    def handle_starttag(self, tag, attrs):
        a = dict(attrs)
        classes = (a.get('class') or '').split()
        if tag == 'section' and 'press' not in classes:
            self._card += 1
        elif tag == 'form':
            self._form = {'action': a.get('action', ''), 'fields': {}, 'card': self._card}
            self.forms.append(self._form)
        elif tag == 'input' and self._form is not None and a.get('name'):
            self._form['fields'][a['name']] = a.get('value') or ''
        elif tag == 'a' and (a.get('href') or '').startswith('/?lang='):
            self.language_link = True
        elif tag == 'div' and 'banner' in classes:
            self._banner = 'bad' if 'bad' in classes else 'good' if 'good' in classes else 'job'
            self.busy = self.busy or self._banner == 'job'
        elif tag == 'meta' and a.get('http-equiv') == 'refresh' and a.get('content') == '3':
            self.busy = True
        elif tag == 'p' and self._banner:
            self._into = ['p', self._banner, '']
        elif tag in ('dt', 'dd'):
            self._into = [tag, '', '']

    def handle_endtag(self, tag):
        if tag == 'form':
            self._form = None
        elif tag == 'div':
            self._banner = None
        elif self._into and tag == self._into[0]:
            if tag == 'p':
                self.banners.append((self._into[1], self._into[2].strip()))
                self._banner = None
            elif tag == 'dt':
                self._term = self._into[2].strip()
            else:
                self.rows.append((self._term, self._into[2].strip()))
            self._into = None

    def handle_data(self, data):
        if self._into:
            self._into[2] += data

    def form(self, action, card=None):
        return next((f for f in self.forms if f['action'] == action and card in (None, f['card'])), None)

    @property
    def token(self):
        return next((f['fields']['token'] for f in self.forms if 'token' in f['fields']), '')

    @property
    def signed_in(self):
        """Nothing to sign in with, and something only a signed-in page has. While the Echo is busy with something
        it shows no buttons, only that."""
        return not self.form('/login') and (bool(self.token) or self.busy)

    @property
    def said_no(self):
        return next((text for kind, text in self.banners if kind == 'bad'), '')

    def good_other_system(self):
        """The letter of the other system when the page offers it and calls it fine the last time, else ''."""
        switch = self.form('/slot')
        letter = switch['fields'].get('slot', '') if switch else ''
        for term, value in self.rows:
            if letter and term.upper().endswith(' ' + letter.upper()) and value.startswith('fine the last time'):
                return letter
        return ''


class Page:
    """The rescue page at address, asked in English so that what it says can be read."""

    def __init__(self, address):
        self.address, self.cookie = address, ''

    def send(self, method, path, body=None, headers=None, timeout=30):
        connection = http.client.HTTPConnection(self.address, timeout=timeout)
        head = {'Accept-Language': 'en', 'Origin': 'http://' + self.address}
        if self.cookie:
            head['Cookie'] = '%s=%s' % (COOKIE, self.cookie)
        head.update(headers or {})
        try:
            connection.request(method, path, body, head)
            answer = connection.getresponse()
            data = answer.read().decode('utf-8', 'replace')
            for line in answer.headers.get_all('Set-Cookie') or ():
                m = re.match(r'%s=([^;]*)' % COOKIE, line)
                if m:
                    self.cookie = m.group(1)
            return answer.status, data
        finally:
            connection.close()

    def view(self, timeout=30):
        status, text = self.send('GET', '/', timeout=timeout)
        return View(text, status)

    def post(self, path, fields, timeout=60):
        """What the page shows after a button: the answer, or where it sends the browser."""
        status, text = self.send('POST', path, urllib.parse.urlencode(fields),
                                 {'Content-Type': 'application/x-www-form-urlencoded'}, timeout)
        return self.view() if status == 303 else View(text, status)

    def upload(self, token, files):
        """The three files of a release, the small ones first; the large one is sent as it is read."""
        boundary = 'reverbox-' + os.urandom(16).hex()
        parts = [('--%s\r\nContent-Disposition: form-data; name="token"\r\n\r\n%s\r\n' % (boundary, token)).encode()]
        for name, path in files:
            parts.append(('--%s\r\nContent-Disposition: form-data; name="files"; filename="%s"\r\n'
                          'Content-Type: application/octet-stream\r\n\r\n' % (boundary, name)).encode())
            parts.append(path)
            parts.append(b'\r\n')
        parts.append(('--%s--\r\n' % boundary).encode())
        length = sum(len(p) if isinstance(p, bytes) else os.path.getsize(p) for p in parts)

        def body():
            for part in parts:
                if isinstance(part, bytes):
                    yield part
                    continue
                with open(part, 'rb') as f:
                    yield from iter(lambda: f.read(1 << 16), b'')
        status, text = self.send('POST', '/upload', body(), {
            'Content-Type': 'multipart/form-data; boundary=' + boundary, 'Content-Length': str(length)}, timeout=600)
        return self.view() if status == 303 else View(text, status)


def rescue_page(address, timeout=4):
    """The page at address when it is a rescue page, else None."""
    page = Page(address)
    try:
        view = page.view(timeout=timeout)
    except (OSError, http.client.HTTPException, ValueError):
        return None
    login = view.form('/login')
    if view.language_link and (page.cookie or login and 'password' in login['fields']):
        return page
    return None


def home_address(wait=2.0):
    """The address of an Echo in Rescue Mode on this network, by the name it answers to, or ''."""
    def of(answers):
        return next((value for found, _ in answers for name, kind, value in found
                     if kind == 1 and '.'.join(name).lower() == HOME_NAME), '')
    return of(net.ask_network(net.query(net.question(HOME_NAME, 1)), wait, of))


def detect():
    """The Echos in Rescue Mode this computer can reach as it is."""
    out = []
    on_it = os.environ.get('REVERBOX_RESCUE_AP') or any(a.startswith('192.168.77.') for a in net.local_addresses())
    if on_it and rescue_page(ap_address()):
        out.append(Found('ap', ap_address()))
    address = home_address()
    if address and address not in [f.address for f in out] and rescue_page(address):
        out.append(Found('home', address))
    return out


def search(ctx):
    """After asking: the Echo's own Wi-Fi in the air. A Found, or None."""
    ui = ctx.ui
    computer = wifi.backend(ctx.home)
    if computer is None or not ui.yes('scan_ask', default=True):
        return None
    ui.say('scanning')
    try:
        names = computer.networks()
    except wifi.Blocked as e:
        ctx.log.write('wifi list refused: %s' % e)
        ui.say('scan_blocked')
        return None
    found = sorted({n for n in names if is_rescue_ssid(n)})
    if not found:
        ui.say('scan_none')
        return None
    if len(found) == 1:
        return Found('scan', ssid=found[0])
    ui.say('scan_several')
    entries = [(str(i), 'm_network', dict(name=n)) for i, n in enumerate(found, 1)]
    choice = ui.menu(entries + [('0', 'm_quit', {})])
    return None if choice == '0' else Found('scan', ssid=found[int(choice) - 1])


# ------------------------------------------------------------------------------------------ the release

KEPT = ('manifest.json', 'manifest.json.sig', 'system.tar.gz')


def release_files(ctx):
    """[(name, path)] of a release for the page: its signed list, the signature, the system; all checked. They are
    kept, so that a computer already on the Echo's Wi-Fi, without internet, still has the last ones."""
    keep = os.path.join(ctx.work, 'rescue-release')
    try:
        published = update.Published(ctx.ui, ctx.release, ctx.work)
        ctx.ui.say('download_software', 2, version=update.dotted(published.version))
        rootfs, _ = published.rootfs()
        os.makedirs(keep, exist_ok=True)
        for name, data in zip(KEPT, (published.release.raw, published.release.sig)):
            with open(os.path.join(keep, name), 'wb') as f:
                f.write(data)
        shutil.copyfile(rootfs, os.path.join(keep, KEPT[2]))
    except Stop:
        if not os.path.exists(os.path.join(keep, KEPT[2])):
            raise
        ctx.ui.say('using_kept', 2)
    return checked_release(ctx, keep)


def checked_release(ctx, keep):
    """The kept release, checked again: the signature on its list, and the system against the list."""
    paths = [os.path.join(keep, n) for n in KEPT]
    try:
        with open(paths[0], 'rb') as f:
            raw = f.read()
        with open(paths[1], 'rb') as f:
            sig = f.read()
        with ctx.ui.quiet():
            manifest = update.verified_manifest(raw, sig)
        if reverboxlib.hash_file(paths[2]) != manifest['rootfs'][update.ROOTFS_KEYS[update.BOARD]]['sha256']:
            raise Fail('the kept system is not the one the list names')
    except (Fail, OSError, ValueError, KeyError) as e:
        raise Stop('download_failed', 'download_failed_todo', str(e))
    return list(zip(KEPT, paths))


def files_while_here(ctx):
    """release_files() for a computer that may already be on the Echo's Wi-Fi, without internet."""
    try:
        return release_files(ctx)
    except Stop as e:
        raise Stop('offline_here', 'offline_here_todo', e.detail)


# ------------------------------------------------------------------------------------------ signing in

def password_files(ctx):
    """[(file, password)] of the backups on this computer, the newest first, each password once."""
    found = []
    for folder in (ctx.backups, os.path.join(ctx.starter, 'backups'), os.path.join(ctx.home, 'backups')):
        for path in glob.glob(os.path.join(glob.escape(folder), '*', 'rescue-password.txt')):
            try:
                with open(path, encoding='utf-8') as f:
                    found.append((os.path.getmtime(path), path, f.read().strip()))
            except OSError:
                pass
    out, seen = [], set()
    for _, path, password in sorted(found, reverse=True):
        if password and password not in seen:
            seen.add(password)
            out.append((path, password))
    return out


def saved_passwords(ctx):
    """The rescue passwords of the backups on this computer, the newest first."""
    return [password for _, password in password_files(ctx)]


def passwords(ctx):
    """The saved ones, then what the user types, until they type nothing."""
    for password in saved_passwords(ctx)[:LOGIN_TRIES]:
        ctx.log.hide(password)
        yield password
    if ctx.args.yes:
        return
    ctx.ui.say('password_where')
    for _ in range(3):
        typed = (ctx.ui.secret(ctx.ui.t('type_password')) or '').strip()
        if not typed:
            return
        ctx.log.hide(typed)
        yield typed


def sign_in(ctx, page):
    """A view of the page as somebody signed in. On the Echo's own Wi-Fi it is so at once; on the home Wi-Fi the
    password opens it, or, with the coming Rescue Mode, a button on the Echo."""
    view = page.view()
    if view.signed_in:
        return idle(ctx, page, view)
    login = view.form('/login')
    if login and 'password' in login['fields']:
        for password in passwords(ctx):
            view = page.post('/login', {'password': password})
            if view.signed_in:
                return idle(ctx, page, view)
            if view.status == 429:
                raise Stop('login_wait', 'login_wait_todo', view.said_no)
            if not ctx.args.yes:
                ctx.ui.say('password_wrong')
        raise Stop('no_login', 'no_login_todo')
    return press_button(ctx, page)


def press_button(ctx, page):
    """The coming Rescue Mode: a press on the Echo lets this computer in."""
    ctx.ui.say('press_button')
    deadline = time.time() + BUTTON_WAIT
    while time.time() < deadline:
        time.sleep(EVERY)
        view = page.view()
        if view.signed_in:
            return idle(ctx, page, view)
    raise Stop('no_login', 'no_login_todo')


# ------------------------------------------------------------------------------------------ what is done

def idle(ctx, page, view):
    """Waits for what the page is doing to end."""
    deadline, lost = time.time() + JOB_WAIT, 0
    while view.busy:
        if time.time() >= deadline:
            raise Stop('page_slow', 'retry_todo', 'the page was still busy')
        time.sleep(EVERY)
        try:
            view, lost = page.view(), 0
        except (OSError, http.client.HTTPException):
            lost += 1
            if lost > 10:  # a moment of bad Wi-Fi is not the end of an install that goes on without this computer
                raise
    return view


def finished(ctx, page, view):
    """idle(), and a stop with a sentence when the page says it went wrong."""
    view = idle(ctx, page, view)
    if view.said_no:
        raise Stop('page_said_no', 'retry_todo', view.said_no)
    return view


def press(ctx, page, view, path, **fields):
    """One button of the page, and what follows from it."""
    return finished(ctx, page, page.post(path, dict(fields, token=view.token)))


def install_offered(ctx, page, view):
    install = view.form('/install')
    if not install:
        raise Stop('page_said_no', 'retry_todo', 'the page offers nothing to install')
    ctx.ui.say('unpacking_software', 2)
    return press(ctx, page, view, '/install', sum=install['fields'].get('sum', ''))


def send_system(ctx, page, view, files):
    ctx.ui.say('sending_software', 2)
    return install_offered(ctx, page, finished(ctx, page, page.upload(view.token, files)))


def automatic(ctx, page, view, files):
    """What the page holds to be broken, mended with what is closest to hand: the start files from before, else the
    other system when it was fine, else the release again. Where it sees nothing broken, only a restart follows."""
    ui = ctx.ui
    if view.form('/restore-boot', card=0):
        ui.say('back_start_files', 2)
        return press(ctx, page, view, '/restore-boot')
    fetch = view.form('/fetch', card=0)
    if fetch and fetch['fields'].get('kind') == 'boot':
        ui.say('echo_fetches', 2)
        return install_offered(ctx, page, press(ctx, page, view, '/fetch', kind='boot'))
    if view.form('/restart', card=0):
        ui.say('nothing_broken', 2)
        return view
    other = view.good_other_system()
    if other:
        ui.say('back_system', 2)
        return press(ctx, page, view, '/slot', slot=other)
    return send_system(ctx, page, view, files or files_while_here(ctx))


def restart(ctx, page):
    view = page.view()
    answer = page.post('/restart', {'token': view.token})
    if answer.said_no:
        raise Stop('page_said_no', 'retry_todo', answer.said_no)


def came_back(ctx, before, suffix, ip=''):
    """The Echo, once it runs again and is on the network: (Device, whether it is surely the one repaired);
    ('rescue', True) when it is back in Rescue Mode; (None, False) when nothing of it is seen. before: the Echos that
    ran already. suffix: the end of its Wi-Fi address, if known. ip: the address its page had on this network, which
    the same Echo usually gets again. An Echo that is only new on the network may be another one."""
    ctx.ui.say('waiting_back', 2)
    started = told = time.time()
    maybe = since = None
    while time.time() - started < BACK_WAIT:
        time.sleep(EVERY)
        for d in net.browse():
            if d.board != 'radar' or not d.address or not net.reachable(d.address, d.port):
                continue
            mac = d.mac.replace(':', '').upper()
            if mac.endswith(suffix) if suffix else d.address == ip:
                return d, True
            if not suffix and mac not in before:
                maybe, since = d, since or time.time()
        if maybe and (not ip or time.time() - since > 60):
            return maybe, False
        if time.time() - started > 90 and home_address():
            return 'rescue', True
        if time.time() - told >= 60:
            told = time.time()
            ctx.ui.say('still_waiting', 2)
    return maybe, False


def suffix_on(view):
    """The end of the Echo's Wi-Fi address, where its page names its own network, or ''."""
    for _, value in view.rows:
        m = PASSWORD_SSID.search(value)
        if m:
            return m.group()[-4:]
    return ''


# ------------------------------------------------------------------------------------------ one repair

def choose(ctx):
    """'auto', 'reinstall', 'wifi', 'restart' or None."""
    args = ctx.args
    if args.reinstall:
        return 'reinstall'
    if args.yes or args.update:
        return 'auto'
    ctx.ui.say()
    choice = ctx.ui.menu([('1', 'm_auto', {}), ('2', 'm_rescue_again', {}), ('3', 'm_wifi', {}), ('4', 'm_restart', {}),
                          ('0', 'm_quit', {})], default='1')
    return {'1': 'auto', '2': 'reinstall', '3': 'wifi', '4': 'restart'}.get(choice)


def ask_wifi(ctx):
    name = ctx.ui.read(ctx.ui.t('type_wifi'))
    if not name:
        return None
    key = ctx.ui.secret(ctx.ui.t('type_wifi_key'))
    if key is None or key and len(key) < 8:
        ctx.ui.say('wifi_short')
        return None
    ctx.log.hide(key)
    return name, key


def tell_password(ctx, found):
    """Its Wi-Fi asks for the password of Rescue Mode: says where that is, and shows it when asked to, on the screen
    only, never in the log. The network with the button's name is open."""
    if found.ssid and BUTTON_SSID.fullmatch(found.ssid):
        return
    saved = password_files(ctx)
    if not saved:
        ctx.ui.say('hand_password_unknown')
        return
    ctx.ui.say('hand_password')
    for path, password in saved:
        ctx.log.hide(password)
        ctx.ui.put(path, 3)
    if not ctx.args.yes and ctx.ui.yes('hand_password_show', default=False):
        for _, password in saved:
            print('     ' + password, flush=True)


def connect_by_hand(ctx, found):
    """The user joins the Echo's Wi-Fi: waits until its page answers."""
    ctx.ui.say('join_by_hand')
    tell_password(ctx, found)
    ctx.ui.say('join_waiting')
    deadline = time.time() + BUTTON_WAIT
    while time.time() < deadline:
        time.sleep(EVERY)
        page = rescue_page(found.address)
        if page:
            return page
    raise Stop('not_joined', 'not_joined_hand_todo')


def visit(ctx, computer, found):
    """Joins the Echo's Wi-Fi and returns its page."""
    ssid = found.ssid
    candidates = [None] if BUTTON_SSID.fullmatch(ssid) else passwords(ctx)
    for password in candidates:
        ctx.ui.say('joining', 2, name=ssid)
        if computer.visit(ssid, password):
            deadline = time.time() + wifi.JOIN_WAIT
            while time.time() < deadline:
                page = rescue_page(found.address)
                if page:
                    return page
                time.sleep(EVERY)
            raise Stop('not_joined', 'not_joined_todo', 'joined, but the page does not answer')
        computer.leave()
        if password and not ctx.args.yes:
            ctx.ui.say('password_wrong')
    raise Stop('not_joined', 'not_joined_todo')


def do(ctx, page, action, network, files):
    """action on the signed-in page. Returns what the page tells of the end of the Echo's Wi-Fi address, or ''."""
    view = sign_in(ctx, page)
    suffix = suffix_on(view)
    ctx.writing = True
    with update.Writing(ctx.ui):
        if action == 'wifi':
            view = page.post('/wifi', {'token': view.token, 'ssid': '', 'other': network[0], 'key': network[1]})
            if view.said_no:
                raise Stop('page_said_no', 'retry_todo', view.said_no)
            return suffix
        if action == 'auto':
            automatic(ctx, page, view, files)
        elif action == 'reinstall':
            send_system(ctx, page, view, files)
        restart(ctx, page)
    return suffix


def repair(ctx, found, before=()):
    """Asks, repairs, and says how it ended. Returns the exit code. before: the running Echos seen beside it."""
    ui, args = ctx.ui, ctx.args
    ui.say()
    ui.say('rescue_found')
    if found.via == 'scan':
        ui.say('rescue_leaves_wifi', name=found.ssid)
    if not args.yes and not ui.yes('rescue_ask', default=True):
        ui.say('cancelled_clean')
        return 0
    action = choose(ctx)
    if action is None:
        ui.say('bye')
        return 0
    network = None
    if action == 'wifi':
        network = ask_wifi(ctx)
        if network is None:
            ui.say('cancelled_clean')
            return 0
    if args.dry_run:
        ui.say('dry_run')
        return 0

    computer, files = None, None
    if found.via == 'scan':
        computer = wifi.backend(ctx.home)
        if computer is None:
            found = Found('hand', found.address, found.ssid)
    if action in ('auto', 'reinstall') and found.via in ('scan', 'hand'):
        files = release_files(ctx)  # while there is internet
    elif action == 'reinstall':
        files = files_while_here(ctx)

    suffix = found.ssid[-4:] if PASSWORD_SSID.fullmatch(found.ssid) else ''
    try:
        if computer:
            page = visit(ctx, computer, found)
        elif found.via == 'hand':
            page = connect_by_hand(ctx, found)
        else:
            page = Page(found.address)
        told = do(ctx, page, action, network, files)
        suffix = suffix or told
    except (OSError, http.client.HTTPException) as e:
        raise Stop('page_lost', 'retry_todo', str(e))
    finally:
        if computer:
            name, back = computer.leave()
            if name:
                ui.say('wifi_back' if back else 'wifi_not_back', name=name)
        elif found.via == 'hand':  # however it ended: this computer may still be on the Echo's Wi-Fi
            ui.say('join_home_again')

    ui.say()
    if action == 'wifi':
        ui.say('wifi_sent', name=network[0])
        return 0
    ip = found.address.rsplit(':', 1)[0] if found.via == 'home' else ''
    back, sure = came_back(ctx, set(before), suffix, ip)
    ui.say()
    if back == 'rescue':
        raise Stop('still_rescue', 'still_rescue_todo')
    if back is None:
        raise Stop('not_seen', 'not_seen_todo')
    ui.say('repaired' if sure else 'repaired_maybe', name=back.name)
    return 0


texts({
    'scan_ask': ('Soll ich nachsehen, ob ein Echo im Rettungsmodus in der Nähe ist? Dein WLAN bleibt dabei verbunden.',
                 'Shall I look whether an Echo in Rescue Mode is nearby? Your Wi-Fi stays connected for that.'),
    'scanning': ('Ich suche nach dem WLAN eines Echos im Rettungsmodus ...',
                 'Looking for the Wi-Fi of an Echo in Rescue Mode ...'),
    'scan_blocked': ('Dein Computer lässt die Suche nach WLANs nicht zu (bei Windows: Standortdienste sind aus).\n'
                     'Sieh selbst in der WLAN-Liste nach einem Namen wie „Rescue-Mode-1A2B“ und wähle dann 3.',
                     'Your computer does not allow looking for Wi-Fi networks (on Windows: location services are off).\n'
                     'Look in your Wi-Fi list for a name like "Rescue-Mode-1A2B", then choose 3.'),
    'scan_none': ('Kein Echo im Rettungsmodus in der Nähe.', 'No Echo in Rescue Mode nearby.'),
    'scan_several': ('Mehrere Echos sind im Rettungsmodus. Welchen?', 'Several Echos are in Rescue Mode. Which one?'),
    'm_network': ('%(name)s', '%(name)s'),
    'rescue_found': ('Echo im Rettungsmodus gefunden.', 'Found an Echo in Rescue Mode.'),
    'rescue_leaves_wifi': ('Sein WLAN heißt „%(name)s“. Für die Reparatur wechselt dein Computer kurz dorthin\n'
                           'und kommt danach von selbst zurück. So lange hat er kein Internet.',
                           'Its Wi-Fi is called "%(name)s". For the repair your computer changes to it for a moment\n'
                           'and comes back by itself. Meanwhile it has no internet.'),
    'rescue_ask': ('Soll ich ihn reparieren?', 'Shall I repair it?'),
    'm_auto': ('Automatisch reparieren', 'Repair automatically'),
    'm_rescue_again': ('Reverbox neu aufspielen (Einstellungen bleiben)', 'Install Reverbox again (settings stay)'),
    'm_wifi': ('Anderes WLAN eintragen', 'Enter another Wi-Fi'),
    'm_restart': ('Nur neu starten', 'Just restart'),
    'type_wifi': ('Name deines WLANs: ', 'Name of your Wi-Fi: '),
    'type_wifi_key': ('Passwort deines WLANs (bleibt unsichtbar): ', 'Password of your Wi-Fi (stays invisible): '),
    'wifi_short': ('Ein WLAN-Passwort hat mindestens 8 Zeichen.', 'A Wi-Fi password has at least 8 characters.'),
    'wifi_sent': ('Der Echo verbindet sich jetzt mit „%(name)s“. Er bleibt im Rettungsmodus:\n'
                  'Starte das Programm in etwa einer Minute noch einmal, um ihn zu reparieren.',
                  'The Echo now joins "%(name)s". It stays in Rescue Mode:\n'
                  'start the program again in about a minute to repair it.'),
    'password_where': ('Das Passwort des Rettungsmodus wurde am Ende der Installation angezeigt und liegt in der\n'
                       'Sicherung in der Datei rescue-password.txt.',
                       'The password of Rescue Mode was shown at the end of the installation, and is in the\n'
                       'backup, in the file rescue-password.txt.'),
    'type_password': ('Passwort des Rettungsmodus (bleibt unsichtbar; leer lassen bricht ab): ',
                      'Password of Rescue Mode (stays invisible; empty cancels): '),
    'password_wrong': ('Damit ging es nicht.', 'That did not work.'),
    'no_login': ('Ohne das Passwort komme ich nicht in den Rettungsmodus.',
                 'Without the password there is no way into Rescue Mode.'),
    'no_login_todo': ('Such die Datei rescue-password.txt in deiner Sicherung und starte das Programm noch einmal.',
                      'Find rescue-password.txt in your backup and start the program again.'),
    'login_wait': ('Nach zu vielen falschen Passwörtern lässt der Echo eine Weile niemanden mehr probieren.',
                   'After too many wrong passwords the Echo lets nobody try for a while.'),
    'login_wait_todo': ('Warte eine Viertelstunde und starte das Programm noch einmal.',
                        'Wait a quarter of an hour and start the program again.'),
    'press_button': ('Drück die Taste mit dem Punkt am Echo.', 'Press the button with the dot on the Echo.'),
    'joining': ('Ich verbinde deinen Computer mit „%(name)s“ ...', 'Connecting your computer to "%(name)s" ...'),
    'not_joined': ('Dein Computer ist nicht in das WLAN des Echos gekommen.',
                   'Your computer did not get onto the Echo\'s Wi-Fi.'),
    'not_joined_todo': ('Stell den Computer näher an den Echo und starte das Programm noch einmal.',
                        'Move the computer closer to the Echo and start the program again.'),
    'join_by_hand': ('Verbinde deinen Computer jetzt mit dem WLAN des Echos (Name wie „Rescue-Mode-1A2B“).',
                     'Now connect your computer to the Echo\'s Wi-Fi (a name like "Rescue-Mode-1A2B").'),
    'join_waiting': ('Ich warte und mache dann selbst weiter. Strg+C beendet.',
                     'I wait and then carry on by myself. Ctrl+C quits.'),
    'hand_password': ('Das WLAN fragt nach einem Passwort: Es ist das Passwort des Rettungsmodus. Es steht in:',
                      'The Wi-Fi asks for a password: it is the password of Rescue Mode. It is in:'),
    'hand_password_show': ('Soll ich es hier anzeigen?', 'Show it here?'),
    'hand_password_unknown': ('Fragt das WLAN nach einem Passwort: Es ist das Passwort des Rettungsmodus. Es wurde am\n'
                              'Ende der Installation angezeigt und steht in deiner Sicherung in rescue-password.txt.',
                              'If the Wi-Fi asks for a password: it is the password of Rescue Mode. It was shown at\n'
                              'the end of the installation, and is in your backup, in rescue-password.txt.'),
    'not_joined_hand_todo': ('Prüfe, ob dein Computer wirklich im WLAN des Echos ist und das Passwort stimmt\n'
                             '(Datei rescue-password.txt in deiner Sicherung), und starte das Programm noch einmal.',
                             'Check that your computer really is on the Echo\'s Wi-Fi and the password is right\n'
                             '(file rescue-password.txt in your backup), and start the program again.'),
    'join_home_again': ('Verbinde deinen Computer jetzt wieder mit deinem WLAN.',
                        'Now connect your computer to your own Wi-Fi again.'),
    'wifi_back': ('Dein Computer ist wieder im WLAN „%(name)s“.', 'Your computer is back on "%(name)s".'),
    'wifi_not_back': ('Bitte verbinde deinen Computer selbst wieder mit „%(name)s“.',
                      'Please connect your computer to "%(name)s" again yourself.'),
    'using_kept': ('Kein Internet: Ich nehme die zuletzt geladene, geprüfte Fassung.',
                   'No internet: using the version downloaded and checked last.'),
    'offline_here': ('Zum Neuaufspielen fehlen die Dateien, und von hier komme ich nicht ins Internet.',
                     'The files for installing again are missing, and there is no internet from here.'),
    'offline_here_todo': ('Verbinde deinen Computer wieder mit deinem WLAN und starte das Programm noch einmal:\n'
                          'Es lädt zuerst und wechselt dann selbst zum Echo.',
                          'Connect your computer to your own Wi-Fi again and start the program once more:\n'
                          'it downloads first and then changes to the Echo by itself.'),
    'back_start_files': ('Ich hole den Stand von vor der letzten Änderung zurück ...',
                         'Putting back what was there before the last change ...'),
    'back_system': ('Ich hole die letzte gute Fassung zurück ...', 'Putting back the last good version ...'),
    'echo_fetches': ('Der Echo lädt sich die Dateien selbst aus dem Internet ...',
                     'The Echo downloads the files itself ...'),
    'nothing_broken': ('Der Echo sieht nichts Kaputtes: Ich starte ihn nur neu.',
                       'The Echo sees nothing broken: it is only restarted.'),
    'waiting_back': ('Der Echo startet neu. Ich warte, bis er wieder da ist ...',
                     'The Echo restarts. Waiting for it to be back ...'),
    'repaired': ('Fertig. Der Echo „%(name)s“ läuft wieder.', 'Done. The Echo "%(name)s" is running again.'),
    'repaired_maybe': ('Im WLAN ist jetzt der Echo „%(name)s“ zu sehen. Ob das der reparierte ist, kann ich von hier\n'
                       'nicht sicher sagen: Leuchtet dein Echo nicht mehr rot oder gelb, läuft er wieder.',
                       'The Echo "%(name)s" is on the network now. Whether it is the repaired one cannot be told\n'
                       'from here: if your Echo is no longer red or yellow, it is running again.'),
    'still_rescue': ('Der Echo ist wieder im Rettungsmodus gestartet.', 'The Echo started into Rescue Mode again.'),
    'still_rescue_todo': ('Starte das Programm noch einmal und wähle „Reverbox neu aufspielen“.',
                          'Start the program again and choose "Install Reverbox again".'),
    'not_seen': ('Ich sehe den Echo noch nicht wieder.', 'The Echo is not to be seen yet.'),
    'not_seen_todo': ('Warte ein paar Minuten und starte das Programm noch einmal. Bleibt der Ring rot oder gelb,\n'
                      'zieh einmal den Stecker.',
                      'Wait a few minutes and start the program again. If the ring stays red or yellow,\n'
                      'unplug it once.'),
    'page_said_no': ('Der Echo hat das abgelehnt. Kaputtgegangen ist dabei nichts.',
                     'The Echo refused that. Nothing was broken by it.'),
    'page_lost': ('Die Verbindung zum Echo ist abgerissen.', 'The connection to the Echo broke off.'),
    'page_slow': ('Der Echo braucht zu lange.', 'The Echo takes too long.'),
})
