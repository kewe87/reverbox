#!/bin/bash
# build-wpa-supplicant-show.sh: wpa_supplicant 2.12.2 for the Echo Shows (armv7, musl), built the way
# Alpine's wpa_supplicant-2.12.2-r0 is (its .config, its three patches, its compiler and libraries,
# against Alpine 3.24) plus one change of ours.
#
#   tools/linux/build-wpa-supplicant-show.sh [-o DIR]
#
# It writes wpa_supplicant-arm, wpa_cli-arm and wpa_passphrase-arm into DIR (default: bin/).
# deploy-rootfs.sh puts them in the root filesystem of the boards that take this build, in place of the
# 2.9 set from Alpine 3.12 and its OpenSSL 1.1.
#
# wpa-show/0004-do-not-advertise-16-ptksa-replay-counters.patch keeps the RSN capabilities of message 2/4
# as 2.9 sent them: MediaTek's vendor drivers (mt76x8, on the Show 5 also on Linux 6.18) write their own
# RSN element into the association request, and the two have to agree.
#
# Built inside an Alpine armv7 root under QEMU user emulation, the way build-ffmpeg.sh builds, with
# Alpine's own compiler. Needs what wsl-build.sh needs (qemu-user-static, binfmt-support, uidmap,
# ~/apk/apk.static) and the Alpine minirootfs from TECHO5_INPUTS (default: inputs/ in this repository).
# apk checks every package against Alpine's signing keys. The root (~/alpine-armv7-wpa) is kept; ROOTS=fresh
# makes it again, which is how a fix in OpenSSL's headers or in the compiler reaches the build.
set -euo pipefail
ROOT=${TECHO5_ROOT:-$(cd "$(dirname "$0")/../.." && pwd)}
export TECHO5_ROOT=$ROOT
INPUTS=${TECHO5_INPUTS:-$ROOT/inputs}
HERE=$ROOT/tools/linux
SDK=${WPA_SDK:-$HOME/alpine-armv7-wpa}
APK=$HOME/apk/apk.static
OUTDIR=$ROOT/bin
while [ $# -gt 0 ]; do
	case "$1" in
	-o) OUTDIR=$2; shift 2;;
	*) echo "unknown argument: $1" >&2; exit 1;;
	esac
done

PKGVER=2.12.2
# The sha512 in Alpine's APKBUILD (main/wpa_supplicant); the tarball's signature (.asc, Jouni Malinen)
# was checked when the pin was made.
SHA512=8ec95f7cd215ab310d569fb2dc63fb822d93d24cf93dd34c829b620b313c6912f82b33228d6d377beb47e63d430b0314e220febb47b1400ec90bbe89742dd8c1

# The patches by name, so that a missing one stops the build instead of being left out: Alpine's three,
# then ours.
PATCH_NAMES="
0001-nl80211-add-extra-ies-only-if-allowed-by-driver.patch
0002-AP-guard-FT-SAE-code-with-CONFIG_IEEE80211R_AP.patch
0003-wpa_ctrl-Align-client-socket-file-permissions-with-d.patch
0004-do-not-advertise-16-ptksa-replay-counters.patch
"
for p in $PATCH_NAMES alpine-config; do
	[ -f "$HERE/wpa-show/$p" ] || { echo "missing file: $HERE/wpa-show/$p" >&2; exit 1; }
done

if [ -z "${TECHO5_IN_NS:-}" ]; then
	exec unshare -Ur --map-auto env TECHO5_IN_NS=1 bash "$0" -o "$OUTDIR"
fi

[ "${ROOTS:-}" = fresh ] && rm -rf "$SDK"
if [ ! -x "$SDK/usr/bin/gcc" ] || [ ! -e "$SDK/usr/include/openssl/ssl.h" ]; then
	echo "== making the armv7 root at $SDK"
	rm -rf "$SDK"; mkdir -p "$SDK"
	tar -xzf "$(ls "$INPUTS"/alpine-minirootfs-*-armv7.tar.gz | head -1)" -C "$SDK"
	cp /etc/resolv.conf "$SDK/etc/resolv.conf"
	"$APK" --root "$SDK" --arch armv7 --no-cache upgrade
	"$APK" --root "$SDK" --arch armv7 --no-cache add build-base pkgconf linux-headers openssl-dev dbus-dev libnl3-dev pcsc-lite-dev
fi

mkdir -p "$SDK/build"
TARBALL=$SDK/build/wpa_supplicant-$PKGVER.tar.gz
if [ ! -f "$TARBALL" ]; then
	echo "== fetching wpa_supplicant $PKGVER"
	curl -fsSL "https://w1.fi/releases/wpa_supplicant-$PKGVER.tar.gz" -o "$TARBALL.part"
	mv "$TARBALL.part" "$TARBALL"
fi
echo "$SHA512  $TARBALL" | sha512sum -c - || { echo "the tarball is not the wpa_supplicant $PKGVER this script was written for" >&2; exit 1; }

# A fresh source each time: the patches go on once.
rm -rf "$SDK/build/wpa" && mkdir -p "$SDK/build/wpa"
tar --no-same-owner -xzf "$TARBALL" -C "$SDK/build/wpa" --strip-components=1
n=0
for p in $PATCH_NAMES; do
	echo "applying $p"
	# Alpine's go on as abuild applies them, with patch's usual fuzz; ours has to match exactly.
	case "$p" in 0004-*) fuzz=0;; *) fuzz=2;; esac
	patch -d "$SDK/build/wpa" -p1 -F"$fuzz" -N --no-backup-if-mismatch < "$HERE/wpa-show/$p"
	n=$((n + 1))
done
cp "$HERE/wpa-show/alpine-config" "$SDK/build/wpa/wpa_supplicant/.config"

# Alpine's compiler defaults (PIE, stack protector, fortify-headers) come with its gcc; these are the
# flags abuild adds. wpa_supplicant links with LDFLAGS only, so LTO needs them there too.
cat > "$SDK/build/wpa.sh" <<'INSIDE'
#!/bin/sh
set -e
export CFLAGS="-Os -fstack-clash-protection -Wformat -Werror=format-security -flto=auto"
export LDFLAGS="-Os -flto=auto -Wl,-z,relro,-z,now -Wl,--as-needed,-O1,--sort-common"
cd /build/wpa/wpa_supplicant
make -j"$(nproc)" LIBDIR=/lib BINDIR=/sbin wpa_supplicant wpa_cli wpa_passphrase
strip wpa_supplicant wpa_cli wpa_passphrase
INSIDE
echo "== building under QEMU"
chroot "$SDK" /bin/sh /build/wpa.sh

mkdir -p "$OUTDIR"
for b in wpa_supplicant wpa_cli wpa_passphrase; do
	cp "$SDK/build/wpa/wpa_supplicant/$b" "$OUTDIR/$b-arm"
done
sha256sum "$OUTDIR/wpa_supplicant-arm" "$OUTDIR/wpa_cli-arm" "$OUTDIR/wpa_passphrase-arm"
echo "done: $n patch(es) applied"
