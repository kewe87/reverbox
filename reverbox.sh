#!/bin/sh
# Reverbox: set up and update an Echo, on macOS and Linux.  Run it with:  sh reverbox.sh
# It only finds Python 3 and the tools, then starts tools/reverbox.py.

here=$(cd "$(dirname "$0")" && pwd) || exit 1
REVERBOX_STARTER_DIR=$here
export REVERBOX_STARTER_DIR
unset REVERBOX_ARGS

say() { # German, English
    case "${REVERBOX_LANG:-${LC_ALL:-${LC_MESSAGES:-${LANG:-}}}}" in
        de*) printf '  %s\n' "$1" >&2 ;;
        *) printf '  %s\n' "$2" >&2 ;;
    esac
}

python=
for candidate in python3 python; do
    if command -v "$candidate" >/dev/null 2>&1 &&
        "$candidate" -c 'import sys, ssl, ctypes, lzma; sys.exit(0 if sys.version_info >= (3, 8) else 1)' >/dev/null 2>&1; then
        python=$candidate
        break
    fi
done
if [ -z "$python" ]; then
    say 'Python 3 (ab 3.8) fehlt auf diesem Computer.' 'Python 3 (3.8 or newer) is missing on this computer.'
    say 'macOS: xcode-select --install   Linux: das Paket python3 installieren. Dann nochmal starten.' \
        'macOS: xcode-select --install   Linux: install the python3 package. Then start again.'
    exit 1
fi

fetch() { # address, file
    if command -v curl >/dev/null 2>&1; then
        curl -fsSL -A reverbox-starter -o "$2" "$1"
    else
        wget -q -U reverbox-starter -O "$2" "$1"
    fi
}

# tools/reverbox.py: beside this file, or else the one of the newest release, kept in the program folder.
script=$here/tools/reverbox.py
if [ ! -f "$script" ]; then
    if [ -n "${REVERBOX_HOME:-}" ]; then
        own=$REVERBOX_HOME
    elif [ "$(uname -s)" = Darwin ]; then
        own="$HOME/Library/Application Support/Reverbox"
    else
        own=${XDG_DATA_HOME:-$HOME/.local/share}/reverbox
    fi
    apps=$own/app
    mkdir -p "$apps" || exit 1
    script=
    api=${REVERBOX_RELEASE_API:-https://api.github.com/repos/kewe87/reverbox/releases/latest}
    if fetch "$api" "$apps/latest.json" 2>/dev/null; then
        # "tag<newline>address of the zip", only for a tag that is a plain name
        latest=$("$python" -c 'import json, re, sys
r = json.load(open(sys.argv[1], encoding="utf-8"))
t = r["tag_name"]
if re.match("^[A-Za-z0-9][A-Za-z0-9._-]*$", t):
    print(t)
    print(r["zipball_url"])' "$apps/latest.json" 2>/dev/null | tr -d '\r')
        rm -f "$apps/latest.json"
        tag=$(printf '%s\n' "$latest" | sed -n 1p)
        url=$(printf '%s\n' "$latest" | sed -n 2p)
        if [ -n "$tag" ]; then
            folder=$apps/$tag
            if [ ! -f "$folder/tools/reverbox.py" ]; then
                say "Ich lade Reverbox $tag ..." "Fetching Reverbox $tag ..."
                rm -rf "$folder.new"
                if fetch "$url" "$folder.zip" 2>/dev/null && "$python" -m zipfile -e "$folder.zip" "$folder.new" >/dev/null 2>&1; then
                    for top in "$folder.new"/*; do
                        if [ -f "$top/tools/reverbox.py" ]; then
                            rm -rf "$folder"
                            mv "$top" "$folder"
                        fi
                    done
                fi
                rm -rf "$folder.new" "$folder.zip"
            fi
            [ -f "$folder/tools/reverbox.py" ] && script=$folder/tools/reverbox.py
        fi
    fi
    # Offline, or the newest release could not be fetched: the newest copy from before.
    if [ -z "$script" ]; then
        for earlier in $(ls -t "$apps" 2>/dev/null); do
            if [ -f "$apps/$earlier/tools/reverbox.py" ]; then
                script=$apps/$earlier/tools/reverbox.py
                break
            fi
        done
    fi
    if [ -z "$script" ]; then
        say 'Ich konnte die Werkzeuge von Reverbox nicht laden.' 'The Reverbox tools could not be fetched.'
        say 'Prüfe deine Internetverbindung, oder lade das ganze Paket von github.com/kewe87/reverbox und entpacke es.' \
            'Check your internet connection, or download the whole package from github.com/kewe87/reverbox and unpack it.'
        exit 1
    fi
fi

exec "$python" -u -X utf8 "$script" "$@"
