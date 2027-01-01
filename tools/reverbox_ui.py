"""What the Reverbox program says and asks (tools/reverbox.py): in the language picked at its start, German or
English, and a log that holds the technical output, without passwords, keys or serial numbers.

On the screen there are no words only a developer knows; the tools' own output goes to the log alone.
"""
import contextlib
import io
import os
import re
import sys
import time

import reverboxlib


def system_language():
    """'de' on a German system, else 'en'. REVERBOX_LANG says it outright."""
    asked = os.environ.get('REVERBOX_LANG', '')
    if asked:
        return 'de' if asked.lower().startswith('de') else 'en'
    if os.name == 'nt':
        try:
            import ctypes
            return 'de' if ctypes.windll.kernel32.GetUserDefaultUILanguage() & 0x3ff == 0x07 else 'en'
        except (ImportError, AttributeError, OSError):
            pass
    for name in ('LC_ALL', 'LC_MESSAGES', 'LANG'):
        value = os.environ.get(name, '')
        if value:
            return 'de' if value.lower().startswith('de') else 'en'
    return 'en'


TEXTS = {}


def texts(table):
    """Adds {key: (German, English)} to what can be said. Each part of the program brings its own."""
    TEXTS.update(table)


class Stop(Exception):
    """A reason to stop, as two sentences for the screen: what is wrong, and what to do. Both are keys of TEXTS."""

    def __init__(self, what, todo='', detail='', **values):
        super().__init__(what)
        self.what, self.todo, self.detail, self.values = what, todo, detail, values


# ------------------------------------------------------------------------------------------ the log

_PATTERNS = (
    (re.compile(r'\b(ssh-(?:ed25519|rsa)|ecdsa-sha2-[\w-]+|sk-[\w@.-]+)[ \t]+[A-Za-z0-9+/=]{20,}'), r'\1 <key>'),
    (re.compile(r'(?<![A-Za-z0-9+/])[A-Za-z0-9+/]{43}=(?![A-Za-z0-9+/=])'), '<key>'),
    (re.compile(r'\b(psk=)[0-9a-fA-F]+'), r'\1<key>'),
    (re.compile(r'(?i)\b(password|passphrase|passwort|kennwort)([ \t]*[:=][ \t]*)\S+'), r'\1\2<hidden>'),
    (re.compile(r'\bG[0-9A-Z]{15}\b'), '<serial>'),
    (re.compile(r'(androidboot\.serialno=)\S+'), r'\1<serial>'),
    (re.compile(r'\b(?:[0-9A-Fa-f]{2}[:-]){5}[0-9A-Fa-f]{2}\b'), '<mac>'),
)


class Log:
    """One file per run. What was once named secret is taken out of everything written after."""

    def __init__(self, path=None):
        self.path, self.secrets = path, {}
        if path:
            os.makedirs(os.path.dirname(path), exist_ok=True)

    def hide(self, value, as_what='<hidden>'):
        if value and len(value) >= 4:
            self.secrets[value] = as_what

    def clean(self, text):
        for value, as_what in self.secrets.items():
            text = re.sub(re.escape(value), as_what, text, flags=re.IGNORECASE)
        for pattern, with_what in _PATTERNS:
            text = pattern.sub(with_what, text)
        return text

    def write(self, text):
        if not self.path:
            return
        try:
            with open(self.path, 'a', encoding='utf-8', errors='replace') as f:
                for line in text.splitlines() or ['']:
                    f.write('%s  %s\n' % (time.strftime('%H:%M:%S'), self.clean(line)))
        except OSError:
            pass  # a log that cannot be written stops nothing


class _ToLog(io.TextIOBase):
    def __init__(self, log):
        self.log, self.rest = log, ''

    def writable(self):
        return True

    def write(self, text):
        lines = (self.rest + text).split('\n')
        self.rest = lines.pop()
        for line in lines:
            self.log.write(line)
        return len(text)


class UI:
    def __init__(self, log, language=None):
        self.log = log
        self.language = language or system_language()
        for stream in (sys.stdout, sys.stderr):
            # Into a file or a pipe Windows would write in its code page, and lose letters.
            if hasattr(stream, 'reconfigure') and not stream.isatty():
                stream.reconfigure(encoding='utf-8', errors='replace')
            elif hasattr(stream, 'reconfigure'):
                stream.reconfigure(errors='replace')

    def t(self, key, **values):
        pair = TEXTS[key]
        text = pair[0 if self.language == 'de' else 1]
        return text % values if values else text

    def say(self, key='', indent=0, **values):
        self.put(self.t(key, **values) if key else '', indent)

    def put(self, text, indent=0):
        for line in text.split('\n'):
            line = ' ' * (indent + 2) + line if line else ''
            print(line, flush=True)
            self.log.write('screen: ' + line)

    def title(self, key):
        self.put('')
        self.put(self.t(key))
        self.put('-' * len(self.t(key)))

    def read(self, prompt):
        """A line typed, or None when nothing can be typed (end of input)."""
        try:
            sys.stdout.write('  ' + prompt)
            sys.stdout.flush()
            line = sys.stdin.readline()
        except (EOFError, OSError):
            line = ''
        if not line:
            print(flush=True)
            return None
        if not sys.stdin.isatty():
            print(flush=True)
        return line.strip()

    def secret(self, prompt):
        """A password typed, not shown while it is typed: as it was typed, or None. Input that is not a keyboard
        (a pipe, a test) has nothing to show and is read as usual."""
        if not sys.stdin.isatty():
            return self.read(prompt)
        import getpass
        try:
            return getpass.getpass('  ' + prompt)
        except (EOFError, OSError):
            return None

    def ask_language(self):
        """The first thing on the screen, in both languages: which one? Enter, and no input at all, keep the
        system's (self.language as it is)."""
        default = '1' if self.language == 'de' else '2'
        self.put('Sprache / Language')
        self.put('')
        for key, name in (('1', 'Deutsch'), ('2', 'English')):
            self.put('%s  %s%s' % (key, name, '   <- Enter' if key == default else ''))
        self.put('')
        while True:
            answer = self.read('Auswahl / Choice [%s]: ' % default)
            if answer is None:
                return
            answer = answer or default
            self.log.write('typed: ' + answer[:20])
            if answer in ('1', '2'):
                self.language = 'de' if answer == '1' else 'en'
                return
            self.put('Bitte 1 oder 2. / Please type 1 or 2.')

    def menu(self, entries, default='0'):
        """entries: [(key to type, text key, values)]. Returns the key typed; Enter gives the default, and no input
        at all gives '0', which in every menu changes nothing."""
        keys = [key for key, _, _ in entries]
        for key, text, values in entries:
            mark = self.t('default_mark') if key == default else ''
            self.put('%s  %s%s' % (key, self.t(text, **values), mark))
        while True:
            answer = self.read(self.t('choose', default=default))
            if answer is None:
                return '0'
            answer = answer or default
            self.log.write('typed: ' + answer[:20])
            if answer in keys:
                return answer
            self.say('not_a_choice', keys=', '.join(keys))

    def confirm(self):
        """The one question before something is written: Enter starts, 0 does not."""
        while True:
            answer = self.read(self.t('start_or_not'))
            if answer is None or answer == '0':
                return False
            if answer == '':
                return True

    def yes(self, key, default=True, **values):
        """A yes or no question; Enter is the default, no input at all is no."""
        yes = ('j', 'ja', 'y', 'yes')
        while True:
            answer = self.read(self.t(key, **values) + ' ' + self.t('yn_yes' if default else 'yn_no') + ' ')
            if answer is None:
                return False
            answer = answer.lower()
            if not answer:
                return default
            if answer in yes:
                return True
            if answer in ('n', 'nein', 'no', '0'):
                return False

    @contextlib.contextmanager
    def quiet(self):
        """What the tools' library prints meanwhile goes to the log, not to the screen."""
        out, screen, netfetch = _ToLog(self.log), sys.stdout, reverboxlib.netfetch
        before = netfetch.notice

        def again(url, attempt, attempts, pause, error):
            self.log.write('download failed: %s: %s' % (url, error))
            with contextlib.redirect_stdout(screen):
                self.say('net_again', seconds=pause, attempt=attempt, attempts=attempts)

        netfetch.notice = again
        try:
            with contextlib.redirect_stdout(out):
                yield
        finally:
            netfetch.notice = before
        if out.rest:
            self.log.write(out.rest)


texts({
    'default_mark': ('   <- Enter', '   <- Enter'),
    'choose': ('Deine Wahl [%(default)s]: ', 'Your choice [%(default)s]: '),
    'not_a_choice': ('Bitte eine dieser Tasten: %(keys)s', 'Please one of these keys: %(keys)s'),
    'start_or_not': ('Enter startet, 0 bricht ab: ', 'Enter starts, 0 cancels: '),
    'yn_yes': ('[J/n]', '[Y/n]'),
    'yn_no': ('[j/N]', '[y/N]'),
    'net_again': ('Die Internetverbindung hat beim Herunterladen ausgesetzt. In %(seconds)d Sekunden geht es von selbst '
                  'weiter (Versuch %(attempt)d von %(attempts)d).',
                  'The internet connection dropped while downloading. It goes on by itself in %(seconds)d seconds '
                  '(attempt %(attempt)d of %(attempts)d).'),
})
