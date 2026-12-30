#!/bin/bash
# build-shairport-classic.sh — Shairport Sync 5.9 without AirPlay 2 for the Echo 2nd gen (radar): the
# classic receiver, which the daemon runs when the AirPlay 2 one is switched off or will not start. Alpine
# v3.24 ships 5.5.1. Run inside WSL/Linux; no root.
#
#   tools/linux/build-shairport-classic.sh [-o DIR]
#
# It writes shairport-sync; the root filesystem carries it as /usr/bin/shairport-sync. The AirPlay 2
# receiver is another build of the same source, TECHO5's tools/linux/build-shairport-sync.sh. What this one
# has: the stdout output, avahi, OpenSSL, soxr and the metadata pipe, which is all the daemon's
# configuration asks for.
#
# What it needs and how the Alpine root is made: alpine-root.sh.
#
# Environment: WORK (default ~/shairport-classic-build), OUTDIR (default build/shairport-classic in this
# repository; or -o), REVERBOX_INPUTS and APK (alpine-root.sh), JOBS (default 4).
set -euo pipefail

HERE=$(cd "$(dirname "$0")" && pwd)
# shellcheck source=alpine-root.sh
. "$HERE/alpine-root.sh"
WORK=${WORK:-$HOME/shairport-classic-build}
OUTDIR=${OUTDIR:-}
JOBS=${JOBS:-4}
while [ $# -gt 0 ]; do
	case "$1" in
	-o) OUTDIR=$2; shift 2;;
	*) echo "unknown argument: $1" >&2; exit 1;;
	esac
done
OUTDIR=${OUTDIR:-$(cd "$HERE/../.." && pwd)/build/shairport-classic}

SPS_VERSION=5.9
# The same source and sum as TECHO5's tools/linux/build-shairport-sync.sh.
SPS_SHA256=4f64fa88742f980be8fb376938f8a5d5eab535bfb042da3184074d5ec7d0909e
SRC_URL=https://github.com/mikebrady/shairport-sync/archive/refs/tags/$SPS_VERSION.tar.gz
# Shairport Sync 5 decodes with FFmpeg (its other ALAC decoders are deprecated for security reasons). As in
# TECHO5's build a small one, the ALAC and AAC decoders and swresample, is linked in statically; the same
# source and sum as there.
FF_VERSION=8.1.4
FF_SHA256=8155bdaf6640bfcec206d543a152832d1737a225eb64edf7d9e4f912f0f04bac

alpine_root_enter "$0" -o "$OUTDIR"

mkdir -p "$WORK/dl" "$OUTDIR"
fetch() { # name url sha256
	local f=$WORK/dl/$1
	if [ ! -f "$f" ]; then
		curl -fsSL --retry 3 -A reverbox-build -o "$f.part" "$2"
		mv "$f.part" "$f"
	fi
	echo "$3  $f" | sha256sum -c --quiet - || { echo "checksum mismatch: $f" >&2; exit 1; }
}
fetch shairport-sync-$SPS_VERSION.tar.gz "$SRC_URL" "$SPS_SHA256"
fetch ffmpeg-$FF_VERSION.tar.xz https://ffmpeg.org/releases/ffmpeg-$FF_VERSION.tar.xz "$FF_SHA256"

SDK=$WORK/root
alpine_root "$SDK" build-base autoconf automake libtool pkgconf xxd xz libconfig-dev popt-dev openssl-dev avahi-dev soxr-dev

mkdir -p "$SDK/build/sps" "$SDK/build/ffmpeg"
tar --no-same-owner -xzf "$WORK/dl/shairport-sync-$SPS_VERSION.tar.gz" -C "$SDK/build/sps" --strip-components=1
tar --no-same-owner -xJf "$WORK/dl/ffmpeg-$FF_VERSION.tar.xz" -C "$SDK/build/ffmpeg" --strip-components=1

# abuild's flags on top of Alpine's compiler defaults.
cat > "$SDK/build/sps.sh" <<INSIDE
set -e
cd /build/ffmpeg
./configure --prefix=/build/ffmpeg-out --strip=true \
	--disable-autodetect --disable-everything --disable-doc --disable-debug --disable-programs \
	--disable-avdevice --disable-avfilter --disable-swscale --disable-network \
	--enable-static --disable-shared --enable-pthreads \
	--enable-avcodec --enable-avformat --enable-avutil --enable-swresample \
	--enable-decoder=alac,aac >/dev/null
make -j$JOBS >/dev/null
make install >/dev/null
export CFLAGS="-Os -fstack-clash-protection -Wformat -Werror=format-security"
export LDFLAGS="-Wl,-z,relro,-z,now -Wl,--as-needed,-O1,--sort-common"
export PKG_CONFIG_PATH=/build/ffmpeg-out/lib/pkgconfig
cd /build/sps
autoreconf -fi
./configure --prefix=/usr --sysconfdir=/etc --with-avahi --with-ssl=openssl --with-soxr --with-stdout --with-metadata
make -j$JOBS
if grep -q '^#define CONFIG_AIRPLAY_2 1' config.h; then echo "built with AirPlay 2" >&2; exit 1; fi
strip shairport-sync
INSIDE
chroot "$SDK" /bin/sh /build/sps.sh

cp "$SDK/build/sps/shairport-sync" "$OUTDIR/shairport-sync"
sha256sum "$OUTDIR/shairport-sync"
echo "built: shairport-sync $SPS_VERSION, classic AirPlay"
