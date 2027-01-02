#!/bin/bash
# ci-build-show.sh — the Echo Shows' part of .github/workflows/build.yml: every file of a release for the Echo
# Show 5 1st gen (checkers618) and 2nd gen (cronos618) and the Echo Show 8 2nd gen (athena), from public
# sources. Linux only; needs no key and writes nothing anywhere but into the folders below (and
# ~/apk/apk.static, where it is missing).
#
#   tools/ci-build-show.sh kernel-key BOARD    # what a cached kernel is valid for
#   tools/ci-build-show.sh kernel BOARD        # -> build/kernel-BOARD
#   tools/ci-build-show.sh helpers-key         # what cached helpers are valid for
#   tools/ci-build-show.sh helpers             # -> build/show-helpers: GPU helper, its Mesa, JPEG decoder
#   tools/ci-build-show.sh native-key          # what cached native programs are valid for
#   tools/ci-build-show.sh native              # -> build/show-native: armv7 builds (quick on an arm64 machine)
#   tools/ci-build-show.sh cross-key           # what cached cross built programs are valid for
#   tools/ci-build-show.sh cross               # -> build/show-cross
#   tools/ci-build-show.sh programs            # -> build/show-programs.tar: the daemons and the cross built ones
#   tools/ci-build-show.sh board BOARD         # -> build/show-board-BOARD: one board's files
#   tools/ci-build-show.sh package             # the three boards' -> $CI_OUT (default build/dist-show), with SHA256SUMS
#
# BOARD is athena, cronos618 or checkers618.
#
# Their source is in show/ (tools/import-show.py). programs, board and package take VERSION and TECHO5_BASE
# (tools/release.env) and SOURCE_DATE_EPOCH for the times (default: the commit's). board also takes its kernel,
# the helpers and the programs from the folders above; package only what board made of all three. programs and
# board need Go on PATH, helpers needs Docker, and QEMU's binfmt for armv7.
# CI_WORK (default build/ci) holds downloads and everything in between; its path has to be without spaces.
# The kernels need an aarch64 cross gcc, bc, bison, flex, libssl-dev, libelf-dev and cpio, and the Show 5's Go on
# PATH too (its boot image carries the rescue loader's check); programs and board need qemu-user with binfmt,
# user namespaces (uidmap), autotools, xxd, plistutil and e2fsprogs.
set -euo pipefail
HERE=$(cd "$(dirname "$0")" && pwd)
ROOT=$(dirname "$HERE")
SHOW=$ROOT/show
CI_WORK=${CI_WORK:-$ROOT/build/ci}
LLVM_BIN=${LLVM_BIN:-/usr/lib/llvm-21/bin}
export PYTHONDONTWRITEBYTECODE=1
# The commit the programs name, also in the scripts called from here: nine characters, on a shallow clone as on a
# full one.
COMMIT_ABBREV=9
n=${GIT_CONFIG_COUNT:-0}
export "GIT_CONFIG_KEY_$n=core.abbrev" "GIT_CONFIG_VALUE_$n=$COMMIT_ABBREV" GIT_CONFIG_COUNT=$((n + 1))
# The helpers built here (build_helpers), which the root filesystems take.
HELPERS=$ROOT/build/show-helpers
HELPER_FILES=(techo5-gpu-arm techo5-jpeg-arm techo5-mesa-arm.tar.gz)
# The programs and daemons every board takes (common), as one archive, which keeps their modes.
PROGRAMS=$ROOT/build/show-programs.tar

# Everything fetched is pinned here by its checksum.
# The TECHO5 release the Shows' source is based on; tools/release.env has to name the same.
BASE_RELEASE=v1.6.91
# What is taken ready-built, from a TECHO5 release of its own (it may be newer than the base): the echo
# canceller and the video decoder. Their sources are in show/tools. librespot and tailscaled are taken only so
# that the root filesystem builder finds them; tools/reverbox_rootfs.py takes them out again. The GPU helper,
# Mesa and the JPEG decoder are built here; that release's athena image is only what they are checked against.
PREBUILT_RELEASE=v1.6.93
PREBUILT_URL=https://github.com/HuskerMinion/techo5/releases/download/$PREBUILT_RELEASE
ATHENA_ROOTFS_SHA256=3945589598cc98ab3b3d4991e7cf242a25d264f86a567e0498d78acab8e0ae8c
CRONOS618_ROOTFS_SHA256=9d96ac6dd15e48169cea8444ed6a647828e7b112d6ff92b56f40f3f7a6e6e671
CHECKERS618_ROOTFS_SHA256=91227da764a7f96a5539bbca7644b01037337a1f58657c7da889a471b912499e
# linux-firmware's ROM patch for the MT7668, which the Show 5 1st gen's installer puts into the unit's store
# (show/tools/install-show5.py names the same checksum), and MediaTek's license for it. A release attaches both.
FIRMWARE_URL=https://gitlab.com/kernel-firmware/linux-firmware/-/raw/20260110
PR2H_SHA256=465ed634c61b46b34bb21240736f33d3d347fefec7cbfbd1cb6e63334aec4cc9
PR2H_LICENCE_SHA256=a90d3f66704d85889945fec5525ea77622549da83aced1aac99828383f8f1805
# MediaTek's MT7668 Wi-Fi driver, from Amazon's GPL source release for the Echo Show 5, as TECHO5 publishes it
# with its patches applied: they are taken off again, and the result has to be Amazon's tree.
WIFI_TAR=mt76x8-wlan-techo5-cronos618-$PREBUILT_RELEASE-source.tar.xz
WIFI_TAR_SHA256=4bcd038aafc3733b01c0bfb4da09421bbbb168e84a977d248ac4f6130c1498c0
WIFI_TREE_SHA256=77f3a667bfbe47bfaf3eb05ef0ddd2b12dd5c0c8082051633a4d4c5317e09cd7
# The cross compiler of the AirPlay 2 receiver and nqptp, the one tools/ci-build.sh takes.
ZIG=zig-x86_64-linux-0.17.1
ZIG_URL=https://ziglang.org/download/0.17.1/$ZIG.tar.xz
ZIG_SHA256=3581863e3cbcfd0fce0efc682ce7e9e93da96668a977791d356a26d2a7e9b17a

die() { echo "ci-build-show.sh: $*" >&2; exit 1; }

show_software() {
	[ -f "$SHOW/echod/go.mod" ] && [ -f "$SHOW/echod/cmd/echod/main.go" ] ||
		die "no Echo Show source in $SHOW: this repository carries it, so check out a complete copy (nothing is fetched in its place)"
}

# fetch URL FILE SHA256
fetch() {
	if [ ! -f "$2" ]; then
		echo "== fetching $1"
		mkdir -p "$(dirname "$2")"
		python3 -B "$HERE/linux/netfetch.py" "$1" "$2.part"
		mv "$2.part" "$2"
	fi
	echo "$3  $2" | sha256sum -c --quiet - || die "checksum mismatch: $2"
}

board() {
	case "$1" in
	athena | cronos618 | checkers618) ;;
	*) die "the board is athena, cronos618 or checkers618, not '$1'" ;;
	esac
}

# codename BOARD: what the kernel build of tools/linux/mt8163 calls a Show 5, and its files carry.
codename() { echo "${1%618}"; }

# The part of this script that makes a kernel: its functions, and what is set above that they use. A change
# elsewhere in the script leaves the cached kernels valid.
kernel_recipe() {
	declare -f die show_software fetch board codename sigverify inputs wifi_source kernel
	printf '%s\n' "$COMMIT_ABBREV" "$LLVM_BIN" "$PREBUILT_URL" "$WIFI_TAR" "$WIFI_TAR_SHA256" "$WIFI_TREE_SHA256"
}

# The files a kernel is made of, and how.
kernel_key() {
	board "$1"
	local dir=show/tools/linux/athena/kernel
	[ "$1" = athena ] || dir=show/tools/linux/mt8163/kernel
	# A Show 5's boot image carries the rescue loader and its check program, and busybox, whose pinned version is
	# named in fetch-inputs.py.
	local loader=()
	[ "$1" = athena ] || loader=(show/tools/linux/rescue-show/loader.sh show/echod/cmd/t5-sigverify show/echod/go.mod)
	(cd "$ROOT" && { echo "$1"
		find "$dir" show/tools/linux/mainline "${loader[@]}" -type f | LC_ALL=C sort | xargs -d '\n' sha256sum
		[ "$1" = athena ] || grep -o "busybox-static-[^']*\.apk" show/tools/fetch-inputs.py
		kernel_recipe; }) | sha256sum | cut -d' ' -f1
}

# The check the rescue loader trusts, built with Reverbox's release key (tag reverbox), into $1.
sigverify() {
	(cd "$SHOW/echod" && CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 \
		go build -tags reverbox -trimpath -buildvcs=false -ldflags '-s -w -buildid=' -o "$1" ./cmd/t5-sigverify)
}

# What the Shows' scripts fetch: Alpine's base, busybox.static, apk.static and the wake word models.
inputs() {
	INPUTS=$CI_WORK/show-inputs
	python3 "$SHOW/tools/fetch-inputs.py" --device show --out "$INPUTS"
	export TECHO5_INPUTS=$INPUTS
}

# Amazon's Wi-Fi driver as it left their source release, into $1.
wifi_source() {
	local tar=$CI_WORK/dl/$WIFI_TAR dir=$1 patch file line lines=() sum
	fetch "$PREBUILT_URL/$WIFI_TAR" "$tar" "$WIFI_TAR_SHA256"
	rm -rf "$dir" "$dir.unpack"
	mkdir -p "$dir.unpack"
	tar -xJf "$tar" -C "$dir.unpack"
	mv "$dir.unpack/mt76x8_wlan-cronos-source/driver" "$dir"
	rm -rf "$dir.unpack" "$dir/.config"
	for patch in $(ls "$SHOW"/tools/linux/mainline/mt7668/patches/*.patch | LC_ALL=C sort -r); do
		patch -d "$dir" -p1 -R --batch --fuzz=0 --no-backup-if-mismatch -s -i "$patch"
	done
	# The one change the module build makes without a patch file (WPA3), back on the lines it touches.
	file=$dir/os/linux/gl_cfg80211.c
	for line in 1039 1040 1064 1065 1066 1070 1071 1074; do
		lines+=(-e "${line}s/auth_data/sae_data/g")
	done
	sed "${lines[@]}" "$file" > "$file.new"
	cat "$file.new" > "$file"
	rm "$file.new"
	sum=$( (cd "$dir" && find . -path ./config -prune -o -type f -print0 | LC_ALL=C sort -z | xargs -0 sha256sum) | sha256sum | cut -d' ' -f1)
	[ "$sum" = "$WIFI_TREE_SHA256" ] || die "the Wi-Fi driver is not Amazon's tree: $sum, expected $WIFI_TREE_SHA256"
}

kernel() {
	board "$1"
	show_software
	local out=$ROOT/build/kernel-$1 work=$CI_WORK/kernel-$1
	mkdir -p "$out" "$work"
	# The configuration must not depend on whether the machine has a Rust compiler: the kernel uses none, so none is
	# looked for. The recipes in show/ are the snapshot's, so this reaches their make through the environment.
	export MAKEFLAGS='RUSTC=no-rustc BINDGEN=no-bindgen'
	if [ "$1" = athena ]; then
		WORK=$work OUT=$work/out bash "$SHOW/tools/linux/athena/kernel/build.sh"
		cp "$work/out/boot-athena.img" "$out/boot-athena.img"
		cp "$work/out/kernel.config" "$out/reverbox-kernel-athena-618.config"
		cp "$work"/out/linux-*-techo5-athena-source.tar.xz "$out/reverbox-kernel-athena-618-source.tar.xz"
		return
	fi
	# The Show 5's kernel is a Clang 21 build (show/docs/building.md): GCC leaves out two of its hardening options.
	[ -x "$LLVM_BIN/clang" ] && [ -x "$LLVM_BIN/ld.lld" ] ||
		die "the Show 5's kernel needs Clang and LLD 21 (Ubuntu 26.04: clang-21 lld-21 llvm-21)"
	inputs
	wifi_source "$CI_WORK/mt76x8"
	sigverify "$work/t5-sigverify"
	local c
	c=$(codename "$1")
	PATH=$LLVM_BIN:$PATH BOARD=$c LLVM=1 WORK=$work OUT=$work/out AMZSRC=$CI_WORK/mt76x8 \
		BUSYBOX=$INPUTS/busybox.static T5R_SIGVERIFY=$work/t5-sigverify bash "$SHOW/tools/linux/mt8163/kernel/build.sh"
	cp "$work/out/boot-$c.img" "$work/out/rootfs-modules-$c.tar.gz" "$out/"
	cp "$work/out/kernel.config" "$out/reverbox-kernel-$1.config"
	cp "$work"/out/linux-*-techo5-mt8163-source.tar.xz "$out/reverbox-kernel-$1-source.tar.xz"
	cp "$work/out/mt76x8_wlan-$c-source.tar.xz" "$out/reverbox-wifi-$1-source.tar.xz"
}

# The programs built from others' sources are the same for every board, and built in two groups by where they
# build fastest. Each group ends up as build/show-GROUP/programs.tar, which keeps their modes; a test build takes
# it from a cache under the group's key (native-key, cross-key).

# What runs on the units' own processor while it is built (armv7): under QEMU on an x86_64 machine, which takes
# most of an hour on two processors, or directly on an arm64 one that has AArch32.
native() {
	release_settings
	local out=$ROOT/build/show-native work=$CI_WORK/show-native
	rm -rf "${work:?}" "${out:?}"
	mkdir -p "$work" "$out"
	inputs
	apk_static
	CAST_SDK="$CI_WORK/show-ffmpeg" bash "$SHOW/tools/linux/build-ffmpeg.sh" -o "$work/techo5-ffmpeg-arm"
	WPA_SDK="$CI_WORK/show-wpa" bash "$SHOW/tools/linux/build-wpa-supplicant-show.sh" -o "$work"
	tar -cf "$out/programs.tar" -C "$work" .
}

# What is cross built, on x86_64.
cross() {
	release_settings
	local out=$ROOT/build/show-cross work=$CI_WORK/show-cross
	rm -rf "${work:?}" "${out:?}"
	mkdir -p "$work" "$out"
	inputs
	apk_static
	fetch "$ZIG_URL" "$CI_WORK/dl/$ZIG.tar.xz" "$ZIG_SHA256"
	[ -d "$CI_WORK/$ZIG" ] || tar -xJf "$CI_WORK/dl/$ZIG.tar.xz" -C "$CI_WORK"
	PATH="$CI_WORK/$ZIG:$PATH" WORK="$CI_WORK/show-shairport" APK="$HOME/apk/apk.static" \
		bash "$SHOW/tools/linux/build-shairport-sync.sh" -o "$work"
	CROSS_SDK="$CI_WORK/show-ffmpeg64" bash "$SHOW/tools/linux/build-ffmpeg-arm64.sh" -o "$work/techo5-ffmpeg-arm64"
	tar -cf "$out/programs.tar" -C "$work" .
}

# The checksum of Alpine's package index at $1 (a repository) for architecture $2. It changes with every package
# there, so a cache is not used past an update of anything the builds install with apk.
alpine_index() {
	local file=$CI_WORK/index/APKINDEX.tar.gz sum
	rm -f "${file:?}"
	mkdir -p "$CI_WORK/index"
	# Called in a command substitution, where set -e does not reach: an index that did not arrive must not give a
	# key, which could then find an older cache.
	python3 -B "$HERE/linux/netfetch.py" "$1/$2/APKINDEX.tar.gz" "$file" >&2 || die "no index at $1/$2"
	sum=$(sha256sum < "$file") || die "no index at $1/$2"
	echo "$1/$2 ${sum%% *}"
}

# What every group of programs is valid for besides its own recipes: what is fetched and how, and the machine
# and runner image that build it.
programs_common() {
	declare -f die show_software fetch inputs apk_static release_settings
	(cd "$ROOT" && sha256sum show/tools/fetch-inputs.py show/tools/techo5lib.py)
	uname -m
	echo "${ImageOS:-} ${ImageVersion:-} $BASE_RELEASE"
}

# The repositories the armv7 roots take their packages from, as Alpine's base image names them.
armv7_repositories() {
	tar -xzOf "$(ls "$INPUTS"/alpine-minirootfs-*-armv7.tar.gz | head -1)" --wildcards '*etc/apk/repositories'
}

native_key() {
	show_software
	inputs >&2
	local repo repos index=''
	repos=$(armv7_repositories)
	for repo in $repos; do
		index+=$(alpine_index "$repo" armv7)$'\n'
	done
	{ declare -f native
		programs_common
		(cd "$ROOT" && find show/tools/linux/build-ffmpeg.sh show/tools/linux/build-wpa-supplicant-show.sh \
			show/tools/linux/wpa-show -type f | LC_ALL=C sort | xargs -d '\n' sha256sum)
		echo "$index"; } | sha256sum | cut -d' ' -f1
}

cross_key() {
	show_software
	inputs >&2
	local repo repos branch arch host index=''
	repos=$(armv7_repositories)
	for repo in $repos; do
		index+=$(alpine_index "$repo" armv7)$'\n'
	done
	# build-ffmpeg-arm64.sh has an Alpine release of its own.
	branch=$(sed -n 's/^ALPINE=\([0-9]*\.[0-9]*\).*/\1/p' "$SHOW/tools/linux/build-ffmpeg-arm64.sh")
	[ -n "$branch" ] || die "build-ffmpeg-arm64.sh names no Alpine release"
	for arch in x86_64 aarch64; do
		for repo in main community; do
			index+=$(alpine_index "https://dl-cdn.alpinelinux.org/alpine/v$branch/$repo" "$arch")$'\n'
		done
	done
	# The host's tools that shairport-sync's build runs, as installed.
	host=$(dpkg-query -W autoconf automake libtool pkgconf xxd libplist-utils 2>/dev/null) || true
	{ declare -f cross
		programs_common
		printf '%s\n' "$ZIG" "$ZIG_URL" "$ZIG_SHA256" "$host"
		(cd "$ROOT" && find show/tools/linux/build-shairport-sync.sh show/tools/linux/build-ffmpeg.sh \
			show/tools/linux/build-ffmpeg-arm64.sh show/tools/linux/*.patch -type f |
			LC_ALL=C sort | xargs -d '\n' sha256sum)
		echo "$index"; } | sha256sum | cut -d' ' -f1
}

# The ready-built programs of board $1, out of TECHO5's root filesystem for it, into $2.
prebuilt() {
	local b=$1 out=$2 sum tar
	case "$b" in
	athena) sum=$ATHENA_ROOTFS_SHA256 ;;
	cronos618) sum=$CRONOS618_ROOTFS_SHA256 ;;
	checkers618) sum=$CHECKERS618_ROOTFS_SHA256 ;;
	esac
	tar=$CI_WORK/dl/techo5-rootfs-$b-$PREBUILT_RELEASE.tar.gz
	fetch "$PREBUILT_URL/techo5-rootfs-$b-$PREBUILT_RELEASE.tar.gz" "$tar" "$sum"
	mkdir -p "$out"
	python3 - "$tar" "$out" "$b" <<'PY'
import os, sys, tarfile

source, out, board = sys.argv[1:]
programs = {'usr/local/bin/techo5-aec': 'techo5-aec-arm',
            'usr/local/bin/techo5-librespot': 'techo5-librespot-arm', 'usr/local/bin/tailscaled': 'tailscaled-arm64',
            'usr/share/licenses/tailscale/LICENSE': 'tailscaled-arm64.LICENSE'}
if board != 'athena':
    programs['usr/local/bin/techo5-vdec'] = 'techo5-vdec-arm'
found = []
with tarfile.open(source, 'r:gz') as t:
    for m in t:
        name = m.name[2:] if m.name.startswith('./') else m.name
        if name in programs:
            with open(os.path.join(out, programs[name]), 'wb') as f:
                f.write(t.extractfile(m).read())
            os.chmod(os.path.join(out, programs[name]), 0o755)
            found.append(name)
missing = sorted(set(programs) - set(found))
if missing:
    sys.exit('%s lacks %s' % (source, ', '.join(missing)))
print('taken from %s: %d files' % (os.path.basename(source), len(found)))
PY
}

# What the cached helpers are valid for: their sources and recipes, how they are built and what they are
# checked against.
helpers_key() {
	(cd "$ROOT" && { { find show/tools/gpu show/tools/jpeg show/tools/linux/patches/mesa -type f
			echo show/tools/linux/build-mesa.sh
			echo show/tools/linux/mesa-armv7-cross.ini; } | LC_ALL=C sort | xargs -d '\n' sha256sum
		declare -f build_helpers check_helpers
		echo "$ATHENA_ROOTFS_SHA256"; }) | sha256sum | cut -d' ' -f1
}

# The GPU helper, its Mesa and the JPEG decoder from show/, into $HELPERS, by their own build scripts.
build_helpers() {
	rm -rf "$HELPERS" "$SHOW/bin"
	mkdir -p "$HELPERS"
	sh "$SHOW/tools/gpu/build.sh" arm --cross
	sh "$SHOW/tools/linux/build-mesa.sh" arm --cross
	sh "$SHOW/tools/jpeg/build.sh" arm
	local f
	for f in "${HELPER_FILES[@]}"; do
		cp "$SHOW/bin/$f" "$HELPERS/"
	done
	(cd "$HELPERS" && sha256sum "${HELPER_FILES[@]}" > SHA256SUMS)
	rm -rf "$SHOW/bin"
}

# The helpers in $HELPERS against the ready-built ones of TECHO5's Show 8 image: the same architecture and
# loader, no library they did not need, the Mesa the build script names, and they start under QEMU.
check_helpers() {
	local tar=$CI_WORK/dl/techo5-rootfs-athena-$PREBUILT_RELEASE.tar.gz work=$CI_WORK/helpers-check version
	fetch "$PREBUILT_URL/techo5-rootfs-athena-$PREBUILT_RELEASE.tar.gz" "$tar" "$ATHENA_ROOTFS_SHA256"
	rm -rf "$work"
	mkdir -p "$work/new/usr/local/bin" "$work/old"
	tar -xzf "$HELPERS/techo5-mesa-arm.tar.gz" -C "$work/new"
	install -m 755 "$HELPERS/techo5-gpu-arm" "$work/new/usr/local/bin/techo5-gpu"
	install -m 755 "$HELPERS/techo5-jpeg-arm" "$work/new/usr/local/bin/techo5-jpeg"
	tar -xzf "$tar" -C "$work/old" --wildcards '*usr/local/bin/techo5-gpu' '*usr/local/bin/techo5-jpeg' \
		'*usr/lib/libEGL.so*' '*usr/lib/libGLESv2.so*' '*usr/lib/libgbm.so*' '*usr/lib/libgallium-*' '*usr/lib/gbm/*'
	python3 - "$work/old" "$work/new" <<'PY'
import os, re, subprocess, sys

def survey(root):
    kinds, needed, provided = {}, {}, set()
    for d, _, files in os.walk(root):
        for f in files:
            path = os.path.join(d, f)
            provided.add(f)
            if os.path.islink(path) or open(path, 'rb').read(4) != b'\x7fELF':
                continue
            text = subprocess.run(['readelf', '-hld', path], check=True, capture_output=True, text=True).stdout
            head = tuple(re.search(r'%s:\s*(.*)' % k, text).group(1).strip() for k in ('Class', 'Machine', 'Flags'))
            loader = re.search(r'program interpreter: ([^\]]+)\]', text)
            name = re.sub(r'libgallium-[\d.]+\.so', 'libgallium.so', os.path.relpath(path, root))
            kinds[name] = (head, loader and loader.group(1))
            needed[name] = set(re.findall(r'\(NEEDED\).*\[(.+)\]', text))
    outside = set().union(*needed.values()) - provided
    return kinds, needed, outside

old, new = survey(sys.argv[1]), survey(sys.argv[2])
bad = []
for name in sorted(set(old[0]) | set(new[0])):
    if name not in old[0] or name not in new[0]:
        bad.append('only in one of them: ' + name)
        continue
    print(name, new[0][name], sorted(new[1][name]))
    if old[0][name] != new[0][name]:
        bad.append('%s: %s, was %s' % (name, new[0][name], old[0][name]))
if new[2] - old[2]:
    bad.append('needs libraries the ready-built ones did not: %s' % sorted(new[2] - old[2]))
sys.exit('\n'.join(bad) if bad else 0)
PY
	version=$(sed -n 's/^VERSION=//p' "$SHOW/tools/linux/build-mesa.sh")
	grep -aq "Mesa $version" "$work/new/usr/lib/libgallium-$version.so" || die "the Mesa built is not $version"
	echo "Mesa $version"
	docker run --rm --platform linux/arm/v7 -v "$work/new:/new:ro" arm32v7/alpine:3.25 sh -ec '
		apk add -q --no-cache libdrm expat zlib zstd-libs libstdc++ libgcc >/dev/null
		cp -a /new/. /
		out=$(/usr/local/bin/techo5-gpu --mm21 2>&1) && rc=0 || rc=$?
		echo "techo5-gpu --mm21: $rc $out"
		[ "$rc" -lt 126 ]
		echo "$out" | grep -qi usage
		out=$(/usr/local/bin/techo5-jpeg 1 </dev/null 2>&1) && rc=0 || rc=$?
		echo "techo5-jpeg 1 </dev/null: $rc $out"
		[ "$rc" -gt 0 ] && [ "$rc" -lt 126 ]
		echo "$out" | grep -qi header
		for f in /usr/lib/libgallium-*.so /usr/lib/gbm/*.so /usr/lib/libEGL.so.1 /usr/lib/libGLESv2.so.2; do
			ldd "$f" >/tmp/ldd 2>&1 || { cat /tmp/ldd; exit 1; }
			if grep -i -e error -e "not found" /tmp/ldd; then exit 1; fi
		done'
}

# Whether $HELPERS holds what helpers built and checked from this source.
helpers_ready() {
	[ "$(cat "$HELPERS/KEY" 2>/dev/null)" = "$(helpers_key)" ] &&
		(cd "$HELPERS" && sha256sum -c --quiet SHA256SUMS)
}

# Builds the helpers, unless they are there for this source already, and checks them in either case. KEY is
# written only after that: without it package takes nothing.
helpers() {
	show_software
	local key built=''
	key=$(helpers_key)
	helpers_ready && built=1
	rm -f "$HELPERS/KEY"
	[ -n "$built" ] || build_helpers
	check_helpers
	echo "$key" > "$HELPERS/KEY"
}

# The Go programs, with the flags tools/release.ps1 gives the Echo 2nd gen's.
daemons() {
	local out=$1 pkg=github.com/HuskerMinion/techo5/echod/internal/layout commit date product
	commit=$(git -C "$ROOT" rev-parse --short=9 HEAD)
	date=$(date -u -d "@$SOURCE_DATE_EPOCH" +%Y-%m-%dT%H:%M:%SZ)
	grep -Eq '^\s*Product\s*=' "$SHOW/echod/internal/layout/build.go" || die "show/echod has no layout.Product"
	grep -Eq '^\s*TECHO5Base\s*=' "$SHOW/echod/internal/layout/build.go" || die "show/echod has no layout.TECHO5Base"
	product="-X $pkg.Product=Reverbox -buildid="
	(cd "$SHOW/echod" && export GOOS=linux GOARCH=arm GOARM=7 CGO_ENABLED=0 &&
		go build -tags reverbox -trimpath -ldflags "-s -w -X $pkg.Version=$VERSION -X $pkg.GitCommit=$commit \
			-X $pkg.BuildDate=$date -X $pkg.TECHO5Base=$TECHO5_BASE $product" -o "$out/echod-arm" ./cmd/echod &&
		go build -tags reverbox -trimpath -ldflags "-s -w $product" -o "$out/techo5-rescue" ./cmd/techo5-rescue)
	# The daemon takes its updates from this repository's releases and nowhere else.
	grep -aq 'https://github.com/kewe87/reverbox/releases' "$out/echod-arm" ||
		die "the Echo Shows' daemon does not name this repository's releases"
}

# rootfs BOARD OUT WORK: the finished root filesystem of one board.
rootfs() {
	local b=$1 out=$2 work=$3 extra='' modules=''
	rm -rf "$SHOW/bin"
	mkdir -p "$SHOW/bin"
	cp "$work"/programs/* "$work/prebuilt-$b"/* "$SHOW/bin/"
	# The helpers built here. Only the Show 8 takes the JPEG decoder; the modes are set, as an artifact loses them.
	install -m 755 "$HELPERS/techo5-gpu-arm" "$SHOW/bin/"
	install -m 644 "$HELPERS/techo5-mesa-arm.tar.gz" "$SHOW/bin/"
	[ "$b" != athena ] || install -m 755 "$HELPERS/techo5-jpeg-arm" "$SHOW/bin/"
	[ "$b" != athena ] || extra=busybox-extras
	local image=$ROOT/build/kernel-athena/boot-athena.img
	if [ "$b" != athena ]; then
		image=$ROOT/build/kernel-$b/boot-$(codename "$b").img
		modules=$ROOT/build/kernel-$b/rootfs-modules-$(codename "$b").tar.gz
	fi
	BUILD_TAGS=reverbox DEVICE_OVERLAY="$SHOW/tools/linux/$b/overlay" EXTRA_PACKAGES="$extra" \
		KERNEL_IMAGE="$image" MODULES_TGZ="$modules" TRIAL_NEEDS_NETWORK=1 \
		BUILD_DATE="$(date -u -d "@$SOURCE_DATE_EPOCH" +%Y-%m-%dT%H:%M:%SZ)" \
		TECHO5_BUILD_DIR="$CI_WORK/show-root-$b" \
		bash "$SHOW/tools/linux/deploy-rootfs.sh" --out "$work/base-$b.tar.gz" --version "$VERSION"
	rm -f "$work/trimmed-$b.tar.gz" "$out"
	python3 "$SHOW/tools/reverbox_rootfs.py" "$work/base-$b.tar.gz" "$work/trimmed-$b.tar.gz"
	# The release's daemon goes in, and what the Rescue Mode needs; the daemon is run to ask for its version.
	python3 - "$SHOW/tools" "$work/trimmed-$b.tar.gz" "$work/echod-arm" "$out" "$VERSION" "$SOURCE_DATE_EPOCH" <<'PY'
import sys
sys.path.insert(0, sys.argv[1])
import repack_show
base, daemon, out, version, now = sys.argv[2:]
repack_show.repack(base, daemon, out, version, now=int(now))
print('written ' + out)
PY
}

# The Show 8's own two files: its system partition's image (the rescue system with the loader, slot a with this
# release's root filesystem) and its boot image. Into $1, with the rescue system's package database in
# $2/store-db.tar.gz for the source archive.
store() {
	local out=$1 work=$2
	sigverify "$work/t5-sigverify"
	T5R_SIGVERIFY=$work/t5-sigverify APK="$HOME/apk/apk.static" bash "$SHOW/tools/linux/athena/mkstore.sh" \
		-r "$out/reverbox-rootfs-athena-$VERSION.tar.gz" -k none -i "$INPUTS" -w "$CI_WORK/athena-store" \
		-o "$work/system.img"
	# The check the installer makes of a release's image, made here too.
	python3 - "$SHOW/tools" "$work/system.img" <<'PY'
import importlib.util, os, sys
sys.path.insert(0, sys.argv[1])
spec = importlib.util.spec_from_file_location('install_athena', os.path.join(sys.argv[1], 'install-athena.py'))
inst = importlib.util.module_from_spec(spec)
spec.loader.exec_module(inst)
inst.check_rescue_loader(sys.argv[2])
inst.check_image(sys.argv[2])
PY
	gzip -n -9 -c "$work/system.img" > "$out/reverbox-system-athena-$VERSION.img.gz"
	cp "$ROOT/build/kernel-athena/boot-athena.img" "$out/reverbox-boot-athena-$VERSION.img"
	tar -czf "$work/store-db.tar.gz" -C "$CI_WORK/athena-store/root" lib/apk/db/installed
}

# What a release is built with, and the time its files carry.
release_settings() {
	local v
	show_software
	for v in VERSION TECHO5_BASE; do
		[ -n "${!v:-}" ] || die "$v is not set"
	done
	[ "$TECHO5_BASE" = "$BASE_RELEASE" ] ||
		die "release.env names TECHO5 $TECHO5_BASE, the Shows' source here is based on $BASE_RELEASE"
	export SOURCE_DATE_EPOCH=${SOURCE_DATE_EPOCH:-$(git -C "$ROOT" log -1 --format=%ct)}
}

# apk.static for this machine into ~/apk. fetch-inputs.py takes the x86_64 one; on another machine the same
# package for its processor, checked against Alpine's index as fetch-inputs.py checks what it takes.
apk_static() {
	mkdir -p "$HOME/apk"
	[ ! -x "$HOME/apk/apk.static" ] || return 0
	if [ "$(uname -m)" = x86_64 ]; then
		install -m 755 "$INPUTS/apk.static" "$HOME/apk/apk.static"
		return
	fi
	python3 - "$SHOW/tools" "$CI_WORK/dl/apk-host" "$HOME/apk/apk.static" <<'PY'
import importlib, os, re, sys
tools, folder, out = sys.argv[1:]
sys.path.insert(0, tools)
inputs = importlib.import_module('fetch-inputs')
with open(os.path.join(tools, 'fetch-inputs.py'), encoding='utf-8') as f:
    name, branch = re.search(r"get_apk\('(apk-tools-static-[^']+\.apk)', \w+, '(v[\d.]+)'", f.read()).groups()
inputs.from_apk(inputs.get_apk(name, folder, branch, os.uname().machine), 'sbin/apk.static', out)
os.chmod(out, 0o755)
PY
}

# The daemons, and with them the cross built programs, into $PROGRAMS: what every board takes besides the
# native programs. The daemons change all the time and are built every time.
common() {
	release_settings
	local work=$CI_WORK/show-common
	[ -f "$ROOT/build/show-cross/programs.tar" ] ||
		die "no cross built programs in build/show-cross (run tools/ci-build-show.sh cross)"
	rm -rf "${work:?}" "${PROGRAMS:?}"
	mkdir -p "$work/programs" "$(dirname "$PROGRAMS")"
	tar -xf "$ROOT/build/show-cross/programs.tar" -C "$work/programs"
	daemons "$work"
	tar -cf "$PROGRAMS" -C "$work" programs echod-arm techo5-rescue
}

# one_board BOARD: its files of a release into build/show-board-BOARD/release, and next to that folder what
# package needs besides.
one_board() {
	board "$1"
	release_settings
	local b=$1 out=$ROOT/build/show-board-$1 work=$CI_WORK/show
	[ -f "$ROOT/build/kernel-$b/reverbox-kernel-$b$([ "$b" = athena ] && echo -618).config" ] ||
		die "no kernel in build/kernel-$b"
	# There is no other place to take them from.
	helpers_ready ||
		die "no helpers built from this source in build/show-helpers (run tools/ci-build-show.sh helpers)"
	[ -f "$PROGRAMS" ] || die "no programs in build/show-programs.tar (run tools/ci-build-show.sh programs)"
	[ -f "$ROOT/build/show-native/programs.tar" ] ||
		die "no native programs in build/show-native (run tools/ci-build-show.sh native)"
	# A release's Show 5 boot images carry the rescue loader, also one that came from the cache.
	if [ "$b" != athena ]; then
		local c
		c=$(codename "$b")
		python3 "$SHOW/tools/linux/mt8163/kernel/check-boot.py" --board "$c" --system --require-loader \
			--baseline "$SHOW/tools/linux/mt8163/kernel/hardening-baseline-$c-llvm.json" "$ROOT/build/kernel-$b/boot-$c.img"
	fi
	rm -rf "${work:?}" "${out:?}"
	mkdir -p "$work" "$out/release"
	tar -xf "$PROGRAMS" -C "$work"
	tar -xf "$ROOT/build/show-native/programs.tar" -C "$work/programs"
	inputs
	apk_static

	prebuilt "$b" "$work/prebuilt-$b"
	rootfs "$b" "$out/release/reverbox-rootfs-$b-$VERSION.tar.gz" "$work"
	python3 "$SHOW/tools/build-rescue-show.py" --rootfs "$out/release/reverbox-rootfs-$b-$VERSION.tar.gz" \
		--program "$work/techo5-rescue" -o "$out/release/reverbox-show-rescue-$b.tar.gz"
	tar -xzOf "$out/release/reverbox-rootfs-$b-$VERSION.tar.gz" ./usr/share/licenses/techo5/NOTICE > "$out/NOTICE"
	[ -s "$out/NOTICE" ] || die "the $b root filesystem has no NOTICE"
	if [ "$b" = athena ]; then
		store "$out/release" "$work"
		cp "$work/store-db.tar.gz" "$out/"
	fi
	cp "$ROOT/build/kernel-$b"/reverbox-* "$out/release/"
}

# The release's files of all three boards, and what they have together, into $CI_OUT.
package() {
	release_settings
	local b f from out=${CI_OUT:-$ROOT/build/dist-show} work=$CI_WORK/show
	for b in athena cronos618 checkers618; do
		from=$ROOT/build/show-board-$b
		[ -s "$from/NOTICE" ] && [ -f "$from/release/reverbox-rootfs-$b-$VERSION.tar.gz" ] ||
			die "nothing of the $b in build/show-board-$b (run tools/ci-build-show.sh board $b)"
	done
	[ -f "$ROOT/build/show-board-athena/store-db.tar.gz" ] || die "build/show-board-athena has no store-db.tar.gz"
	rm -rf "${work:?}" "${out:?}"
	mkdir -p "$work" "$out"
	for b in athena cronos618 checkers618; do
		for f in "$ROOT/build/show-board-$b/release"/*; do
			[ ! -e "$out/${f##*/}" ] || die "two boards made ${f##*/}"
			cp "$f" "$out/"
		done
	done
	for b in cronos618 checkers618; do
		cmp "$ROOT/build/show-board-athena/NOTICE" "$ROOT/build/show-board-$b/NOTICE" ||
			die "the root filesystems carry different NOTICEs"
	done
	cp "$ROOT/build/show-board-athena/NOTICE" "$out/NOTICE-show"

	fetch "$FIRMWARE_URL/mediatek/mt7668pr2h.bin" "$CI_WORK/dl/mt7668pr2h.bin" "$PR2H_SHA256"
	fetch "$FIRMWARE_URL/LICENCE.mediatek" "$CI_WORK/dl/LICENCE.mediatek" "$PR2H_LICENCE_SHA256"
	cp "$CI_WORK/dl/mt7668pr2h.bin" "$CI_WORK/dl/LICENCE.mediatek" "$out/"

	python3 "$HERE/linux/reverbox-sources.py" --version "$VERSION" --cache "$CI_WORK/sources-cache" \
		--show "$out/reverbox-rootfs-athena-$VERSION.tar.gz" "$out/reverbox-rootfs-cronos618-$VERSION.tar.gz" \
		"$out/reverbox-rootfs-checkers618-$VERSION.tar.gz" "$ROOT/build/show-board-athena/store-db.tar.gz" \
		--out "$out/reverbox-show-third-party-sources.tar.gz"
	(cd "$out" && sha256sum -- * > "$work/SHA256SUMS")
	cp "$work/SHA256SUMS" "$out/SHA256SUMS"
}

command=${1:-}
[ $# -eq 0 ] || shift
case "$command" in
kernel-key) kernel_key "${1:-}" ;;
kernel) kernel "${1:-}" ;;
helpers-key) helpers_key ;;
helpers) helpers ;;
native-key) native_key ;;
native) native ;;
cross-key) cross_key ;;
cross) cross ;;
programs) common ;;
board) one_board "${1:-}" ;;
package) package ;;
*) die "usage: ci-build-show.sh kernel-key|kernel|board athena|cronos618|checkers618, helpers-key, helpers, native-key, native, cross-key, cross, programs or package" ;;
esac
