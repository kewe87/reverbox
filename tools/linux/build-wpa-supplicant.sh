#!/bin/bash
# build-wpa-supplicant.sh — wpa_supplicant 2.12.2 for the Echo 2nd gen (radar), built the way Alpine's
# wpa_supplicant-2.12.2-r0 is (its .config, its three patches, its compiler) against the libraries of
# Alpine v3.24, which still ships 2.11. Run inside WSL/Linux; no root.
#
#   tools/linux/build-wpa-supplicant.sh [-o DIR]
#
# It writes wpa_supplicant, wpa_cli and wpa_passphrase. The releases' root filesystem carries all three
# and the rescue image wpa_supplicant, in place of Alpine's.
#
# What it needs and how the Alpine root is made: alpine-root.sh.
#
# Environment: WORK (default ~/wpa-build), OUTDIR (default build/wpa_supplicant-radar in this repository;
# or -o), REVERBOX_INPUTS and APK (alpine-root.sh), JOBS (default 4: keep it light).
set -euo pipefail

HERE=$(cd "$(dirname "$0")" && pwd)
# shellcheck source=alpine-root.sh
. "$HERE/alpine-root.sh"
WORK=${WORK:-$HOME/wpa-build}
OUTDIR=${OUTDIR:-}
JOBS=${JOBS:-4}
while [ $# -gt 0 ]; do
	case "$1" in
	-o) OUTDIR=$2; shift 2;;
	*) echo "unknown argument: $1" >&2; exit 1;;
	esac
done
OUTDIR=${OUTDIR:-$(cd "$HERE/../.." && pwd)/build/wpa_supplicant-radar}

# The patches by name, so that a missing one stops the build instead of being left out: Alpine's three.
PATCH_NAMES="
0001-nl80211-add-extra-ies-only-if-allowed-by-driver.patch
0002-AP-guard-FT-SAE-code-with-CONFIG_IEEE80211R_AP.patch
0003-wpa_ctrl-Align-client-socket-file-permissions-with-d.patch
"
for p in $PATCH_NAMES alpine-config; do
	[ -f "$HERE/wpa-patches/$p" ] || { echo "missing file: $HERE/wpa-patches/$p" >&2; exit 1; }
done

PKGVER=2.12.2
SRC_URL=https://w1.fi/releases/wpa_supplicant-$PKGVER.tar.gz
# The sha512 in Alpine's APKBUILD (main/wpa_supplicant); the tarball's signature (.asc, Jouni Malinen,
# EC4A A0A9 91A5 F246 4582  D52D 2B6E F432 EFC8 95FA) was checked when the pin was made.
SRC_SHA512=8ec95f7cd215ab310d569fb2dc63fb822d93d24cf93dd34c829b620b313c6912f82b33228d6d377beb47e63d430b0314e220febb47b1400ec90bbe89742dd8c1

alpine_root_enter "$0" -o "$OUTDIR"

mkdir -p "$WORK/dl" "$OUTDIR"
TARBALL=$WORK/dl/wpa_supplicant-$PKGVER.tar.gz
if [ ! -f "$TARBALL" ]; then
	curl -fsSL --retry 3 -o "$TARBALL.part" "$SRC_URL"
	mv "$TARBALL.part" "$TARBALL"
fi
echo "$SRC_SHA512  $TARBALL" | sha512sum -c --quiet - || { echo "checksum mismatch: $TARBALL" >&2; exit 1; }

SDK=$WORK/root
# Alpine's makedepends and build-base.
alpine_root "$SDK" build-base pkgconf linux-headers openssl-dev dbus-dev libnl3-dev pcsc-lite-dev

mkdir -p "$SDK/build/wpa"
tar --no-same-owner -xzf "$TARBALL" -C "$SDK/build/wpa" --strip-components=1
n=0
for p in $PATCH_NAMES; do
	echo "applying $p"
	# As abuild applies them, with patch's usual fuzz.
	patch -d "$SDK/build/wpa" -p1 -F2 -N --no-backup-if-mismatch < "$HERE/wpa-patches/$p"
	n=$((n + 1))
done
cp "$HERE/wpa-patches/alpine-config" "$SDK/build/wpa/wpa_supplicant/.config"

# Alpine's compiler defaults (PIE, stack protector, fortify-headers) come with its gcc; these are the
# flags abuild adds. wpa_supplicant links with LDFLAGS only, so LTO needs them there too.
cat > "$SDK/build/wpa.sh" <<INSIDE
set -e
export CFLAGS="-Os -fstack-clash-protection -Wformat -Werror=format-security -flto=auto"
export LDFLAGS="-Os -flto=auto -Wl,-z,relro,-z,now -Wl,--as-needed,-O1,--sort-common"
cd /build/wpa/wpa_supplicant
make -j$JOBS LIBDIR=/lib BINDIR=/sbin wpa_supplicant wpa_cli wpa_passphrase
strip wpa_supplicant wpa_cli wpa_passphrase
INSIDE
chroot "$SDK" /bin/sh /build/wpa.sh

for b in wpa_supplicant wpa_cli wpa_passphrase; do
	cp "$SDK/build/wpa/wpa_supplicant/$b" "$OUTDIR/$b"
done
sha256sum "$OUTDIR/wpa_supplicant" "$OUTDIR/wpa_cli" "$OUTDIR/wpa_passphrase"
echo "done: $n patch(es) applied"
