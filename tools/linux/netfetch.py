#!/usr/bin/env python3
"""Downloads that survive a network that drops out for a moment, for Reverbox's program and build scripts.

    python3 netfetch.py URL FILE

A timeout, a broken or cut-off connection, a name that does not resolve and the server answers 408, 429 and
5xx are tried again, four attempts in all. Anything else, such as 404 or a certificate that is not trusted,
fails at once. Checking what arrived stays the caller's job. Standard library only.
"""
import errno
import http.client
import os
import socket
import ssl
import sys
import time
import urllib.error
import urllib.request

PAUSES = (5, 15, 45)  # seconds before the second, third and fourth attempt
sleep = time.sleep  # tests put their own here

_NETWORK = {getattr(errno, name) for prefix in ('', 'WSA')
            for name in (prefix + n for n in ('ENETDOWN', 'ENETUNREACH', 'ENETRESET', 'EHOSTDOWN', 'EHOSTUNREACH',
                                              'ECONNABORTED', 'ECONNRESET', 'ECONNREFUSED', 'ETIMEDOUT'))
            if hasattr(errno, name)}


class Truncated(OSError):
    """The connection ended before everything had arrived."""


def transient(error):
    """Whether trying again can help."""
    if isinstance(error, urllib.error.HTTPError):
        return error.code in (408, 429) or error.code >= 500
    if isinstance(error, urllib.error.URLError):
        error = error.reason
    if isinstance(error, ssl.CertificateError):
        return False
    if isinstance(error, (Truncated, socket.timeout, TimeoutError, socket.gaierror, ConnectionError, ssl.SSLError,
                          http.client.HTTPException)):
        return True
    return isinstance(error, OSError) and error.errno in _NETWORK


def _say(url, attempt, attempts, pause, error):
    print('   %s: %s; attempt %d of %d in %d s' % (url, error, attempt, attempts, pause), file=sys.stderr, flush=True)


notice = _say  # what says that an attempt follows; the program puts its own words here


def retrying(url, attempt):
    """What attempt() returns, calling it again while it fails for a reason that may pass."""
    attempts = len(PAUSES) + 1
    for number in range(1, attempts + 1):
        try:
            try:
                return attempt()
            except http.client.HTTPException as e:
                if isinstance(e, OSError):
                    raise
                raise Truncated(str(e) or type(e).__name__) from e  # callers expect an OSError
        except OSError as e:
            if number == attempts or not transient(e):
                raise
            notice(url, number + 1, attempts, PAUSES[number - 1], e)
            sleep(PAUSES[number - 1])


def copy(response, out):
    """The whole response into the file object out. http.client ends a cut-off transfer without a word when
    it is read in blocks, so what arrived is counted against the length the server announced."""
    arrived = 0
    for block in iter(lambda: response.read(1 << 20), b''):
        out.write(block)
        arrived += len(block)
    headers = getattr(response, 'headers', None)
    length = headers.get('Content-Length') if headers is not None else None
    if length and length.isdigit() and arrived < int(length):
        raise Truncated('only %d of %s bytes arrived' % (arrived, length))


def _open(url, timeout):
    return urllib.request.urlopen(urllib.request.Request(url, headers={'User-Agent': 'reverbox-build'}),
                                  timeout=timeout)


def fetch_file(url, path, timeout=60):
    """url into the file path; nothing is left there when it fails."""
    def attempt():
        with _open(url, timeout) as r, open(path, 'wb') as f:
            copy(r, f)
    try:
        retrying(url, attempt)
    except BaseException:
        if os.path.exists(path):
            os.remove(path)
        raise


if __name__ == '__main__':
    if len(sys.argv) != 3:
        sys.exit('usage: netfetch.py URL FILE')
    try:
        fetch_file(sys.argv[1], sys.argv[2])
    except (OSError, ValueError) as e:
        sys.exit('%s: %s' % (sys.argv[1], e))
