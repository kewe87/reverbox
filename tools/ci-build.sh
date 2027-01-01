#!/bin/bash
# ci-build.sh — the steps of .github/workflows/build.yml: every file of a release but the signed manifest,
# from public sources. Linux only; needs no key and writes nothing anywhere but into the folders below.
#
#   tools/ci-build.sh kernel-key 61|618    # what a cached kernel is valid for
#   tools/ci-build.sh kernel 61|618        # -> build/kernel-61 or build/kernel-618
#   tools/ci-build.sh package              # -> $CI_OUT (default build/dist), with SHA256SUMS
#
# package builds the voice software of this repository (echod/) and takes VERSION and TECHO5_BASE
# (tools/release.env), both kernels from the folders above, Go and pwsh on PATH, and SOURCE_DATE_EPOCH for
# the times in the files (default: the commit's). CI_WORK (default build/ci) holds downloads and inputs.
# The programs built from others' sources need what tools/linux/alpine-root.sh and
# build-shairport-sync.sh name (qemu-user with binfmt, user namespaces, autotools, xxd, plistutil).
set -euo pipefail
HERE=$(cd "$(dirname "$0")" && pwd)
ROOT=$(dirname "$HERE")
CI_WORK=${CI_WORK:-$ROOT/build/ci}
export PYTHONDONTWRITEBYTECODE=1
# The commit the programs name, also in the scripts called from here: nine characters, on a shallow clone as on a
# full one.
n=${GIT_CONFIG_COUNT:-0}
export "GIT_CONFIG_KEY_$n=core.abbrev" "GIT_CONFIG_VALUE_$n=9" GIT_CONFIG_COUNT=$((n + 1))

# Everything fetched is pinned here by its checksum.
ARM_TC=arm-gnu-toolchain-13.3.rel1-x86_64-arm-none-linux-gnueabihf
ARM_TC_URL=https://developer.arm.com/-/media/Files/downloads/gnu/13.3.rel1/binrel/$ARM_TC.tar.xz
ARM_TC_SHA256=560267bdecf966b7a48467d0af6c81a85b906ef7b0a9b9dd91f506184b940281
# Linux 6.1 as released: it is built from the complete source published with that release, which carries changes
# that build-kernel-61.sh's own 6.1 recipe (LibreEcho with Linux stable) does not have, and has to come out as the
# released kernel. A new 6.1 kernel means new values here.
K61_SOURCE_URL=https://github.com/kewe87/reverbox/releases/download/v2026.12.3/reverbox-kernel-61-source.tar.xz
K61_SOURCE_SHA256=809a2cd49ab09fd244ca0bc47fbc199e1d570be4bad75d77a426acc459f3b7e4
K61_SHA256=b7c424d768438c527b20f3982f71d45d901accf06355fa8f3f3830aedb8930e9
# The cross compiler of the AirPlay 2 receiver and nqptp (tools/linux/build-shairport-sync.sh).
ZIG=zig-x86_64-linux-0.17.1
ZIG_URL=https://ziglang.org/download/0.17.1/$ZIG.tar.xz
ZIG_SHA256=3581863e3cbcfd0fce0efc682ce7e9e93da96668a977791d356a26d2a7e9b17a
# bluez-alsa as the official TECHO5 Dot release carries it.
DOT_RELEASE=dot-v1.0.115
DOT_ROOTFS=techo5-dot-rootfs-v1.0.115.tar.gz
DOT_ROOTFS_SHA256=a61edfb4e50a26d4853b0d7df404234c9ad2b28858aa68a82a363741f18f0b75

die() { echo "ci-build.sh: $*" >&2; exit 1; }

# The voice software is part of this repository: without it nothing is built, and nothing is fetched instead.
voice_software() {
	[ -f "$ROOT/echod/go.mod" ] && [ -f "$ROOT/echod/cmd/echod/main.go" ] ||
		die "no voice software in $ROOT/echod: this repository carries it, so check out a complete copy (nothing is fetched in its place)"
}

# fetch URL FILE sha1|sha256 SUM
fetch() {
	if [ ! -f "$2" ]; then
		echo "== fetching $1"
		mkdir -p "$(dirname "$2")"
		python3 -B "$HERE/linux/netfetch.py" "$1" "$2.part"
		mv "$2.part" "$2"
	fi
	echo "$4  $2" | "$3sum" -c --quiet - || die "checksum mismatch: $2"
}

# The files the 6.18 kernel and its source archive are made of; 6.1's source is pinned above.
kernel_files() {
	echo tools/linux/build-kernel-61.sh
	echo tools/linux/kernel-61-radar.fragment
	echo tools/linux/kernel-618-radar.fragment
	echo tools/linux/kernel-618-probe.fragment # in the source archive
	echo tools/linux/kernel-618-stable/merge.sh
	(cd "$ROOT" && find tools/linux/kernel-618-patches -type f | LC_ALL=C sort)
}

series() { [ "$1" = 61 ] || [ "$1" = 618 ] || die "the kernel is 61 or 618, not '$1'"; }

kernel_key() {
	series "$1"
	if [ "$1" = 61 ]; then
		printf '%s\n' "$ARM_TC_SHA256" "$K61_SOURCE_SHA256" "$K61_SHA256"
	else
		local files
		mapfile -t files < <(kernel_files)
		echo "$ARM_TC_SHA256"
		(cd "$ROOT" && sha256sum "${files[@]}")
	fi | sha256sum | cut -d' ' -f1
}

kernel() {
	series "$1"
	local out=$ROOT/build/kernel-$1
	fetch "$ARM_TC_URL" "$CI_WORK/dl/$ARM_TC.tar.xz" sha256 "$ARM_TC_SHA256"
	[ -d "$CI_WORK/$ARM_TC" ] || tar -xJf "$CI_WORK/dl/$ARM_TC.tar.xz" -C "$CI_WORK"
	mkdir -p "$out"
	export CROSS_COMPILE="$CI_WORK/$ARM_TC/bin/arm-none-linux-gnueabihf-" WORK="$CI_WORK/kernel-$1"
	if [ "$1" = 618 ]; then
		bash "$HERE/linux/build-kernel-61.sh" --linux-618 -o "$out" \
			--source-tarball "$out/reverbox-kernel-618-source.tar.xz"
		return
	fi
	# The archive is built by the script inside it, and published again as it is.
	local src=$out/reverbox-kernel-61-source.tar.xz tree=$CI_WORK/source-61
	fetch "$K61_SOURCE_URL" "$src" sha256 "$K61_SOURCE_SHA256"
	rm -rf "$tree"
	mkdir -p "$tree"
	tar -xJf "$src" -C "$tree" --strip-components=1
	local linux=("$tree"/reverbox-linux-*)
	# That script is the published one, so what build-kernel-61.sh keeps from a Rust compiler on the machine
	# reaches its make through the environment.
	MAKEFLAGS='RUSTC=no-rustc BINDGEN=no-bindgen' \
		bash "$tree/techo5/build-kernel-61.sh" --tree "${linux[0]}" -o "$tree/out"
	cp "$tree"/out/*.zImage-dtb "$out/reverbox-kernel-61.zImage-dtb"
	echo "$K61_SHA256  $out/reverbox-kernel-61.zImage-dtb" | sha256sum -c --quiet - ||
		die "the 6.1 kernel built from its published source is not the released one"
}

package() {
	local v
	voice_software
	for v in VERSION TECHO5_BASE; do
		[ -n "${!v:-}" ] || die "$v is not set"
	done
	export SOURCE_DATE_EPOCH=${SOURCE_DATE_EPOCH:-$(git -C "$ROOT" log -1 --format=%ct)}
	local out=${CI_OUT:-$ROOT/build/dist} inputs=$CI_WORK/inputs k
	for k in 61 618; do
		[ -f "$ROOT/build/kernel-$k/reverbox-kernel-$k.zImage-dtb" ] || die "no kernel in build/kernel-$k"
	done

	python3 "$HERE/fetch-inputs.py" --device dot --dot "$ROOT" --out "$inputs"
	# For the builds below that compile against Alpine's libraries.
	export REVERBOX_INPUTS="$inputs" TECHO5_INPUTS="$inputs" APK="$inputs/apk.static"

	# The one program the release takes ready-built.
	fetch "https://github.com/HuskerMinion/techo5-dot/releases/download/$DOT_RELEASE/$DOT_ROOTFS" \
		"$CI_WORK/dl/$DOT_ROOTFS" sha256 "$DOT_ROOTFS_SHA256"
	mkdir -p "$CI_WORK/prebuilt" "$ROOT/bin" "$ROOT/build/bluealsa"
	tar -xzf "$CI_WORK/dl/$DOT_ROOTFS" -C "$CI_WORK/prebuilt" usr/bin/bluealsa
	install -m 755 "$CI_WORK/prebuilt/usr/bin/bluealsa" "$ROOT/build/bluealsa/bluealsa"

	# AirPlay 2's receiver and its clock, the classic receiver and wpa_supplicant, each from its project's
	# release.
	fetch "$ZIG_URL" "$CI_WORK/dl/$ZIG.tar.xz" sha256 "$ZIG_SHA256"
	[ -d "$CI_WORK/$ZIG" ] || tar -xJf "$CI_WORK/dl/$ZIG.tar.xz" -C "$CI_WORK"
	PATH="$CI_WORK/$ZIG:$PATH" WORK="$CI_WORK/shairport-sync" \
		bash "$HERE/linux/build-shairport-sync.sh" -o "$CI_WORK/airplay2"
	install -m 755 "$CI_WORK/airplay2/techo5-shairport-sync-arm" "$ROOT/bin/techo5-shairport-sync"
	install -m 755 "$CI_WORK/airplay2/techo5-nqptp-arm" "$ROOT/bin/techo5-nqptp"
	WORK="$CI_WORK/shairport-classic" bash "$HERE/linux/build-shairport-classic.sh" -o "$ROOT/build/shairport-classic"
	WORK="$CI_WORK/wpa" bash "$HERE/linux/build-wpa-supplicant.sh" -o "$ROOT/build/wpa_supplicant-radar"

	local third=$ROOT/build/reverbox-third-party-sources.tar.gz
	python3 "$HERE/linux/reverbox-sources.py" --inputs "$inputs" --version "$VERSION" \
		--cache "$CI_WORK/sources-cache" --out "$third"

	local release=$ROOT/bin/release/$VERSION k61=$ROOT/build/kernel-61 k618=$ROOT/build/kernel-618
	rm -rf "$release"
	pwsh -NoProfile -NonInteractive -File "$HERE/release.ps1" -Unsigned -Version "$VERSION" -Notes 'unsigned build' \
		-Techo5Base "$TECHO5_BASE" -Inputs "$inputs" \
		-KernelRadar61 "$k61/reverbox-kernel-61.zImage-dtb" -KernelRadar61Source "$k61/reverbox-kernel-61-source.tar.xz" \
		-KernelRadar61Sha256 "$K61_SHA256" \
		-KernelRadar618 "$k618/reverbox-kernel-618.zImage-dtb" \
		-KernelRadar618Source "$k618/reverbox-kernel-618-source.tar.xz" \
		-KernelRadar618Config "$k618/reverbox-kernel-618.config" \
		-ThirdPartySources "$third"

	rm -rf "$out"
	mkdir -p "$out"
	local name
	while read -r _ name; do
		cp "$release/$name" "$out/$name"
	done < "$release/SHA256SUMS"
	cp "$release/SHA256SUMS" "$out/SHA256SUMS"
	# Beside release.ps1's files, and not in the manifest: who wrote what is inside, and its licenses.
	cp "$ROOT/NOTICE" "$out/NOTICE"
	TZ=UTC git -C "$ROOT" archive --format=zip HEAD NOTICE LICENSE licenses > "$out/reverbox-licenses.zip"
	(cd "$out" && sha256sum NOTICE reverbox-licenses.zip >> SHA256SUMS && sha256sum -c SHA256SUMS)
}

command=${1:-}
[ $# -eq 0 ] || shift
case "$command" in
kernel-key) kernel_key "${1:-}" ;;
kernel) kernel "${1:-}" ;;
package) package ;;
*) die "usage: ci-build.sh kernel-key|kernel 61|618, or package" ;;
esac
