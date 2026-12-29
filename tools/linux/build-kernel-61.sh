#!/bin/bash
# build-kernel-61.sh — the Echo 2nd gen's (radar) Linux 6.1 kernel: LibreEcho's (GPL-2.0,
# https://github.com/aslater3/LibreEcho-Linux) at a pinned commit, Linux stable merged into it
# (kernel-61-stable/merge.sh), with kernel-61-radar.fragment on top of its mt8163_arm32_defconfig. Run in
# WSL/Linux; no root needed. Needs git 2.40 or later, flex, bison, bc, and an ARM cross compiler: the
# Arm GNU Toolchain (arm-none-linux-gnueabihf) on PATH, or CROSS_COMPILE set.
#
#   tools/linux/build-kernel-61.sh [-o DIR] [--source-tarball FILE] [--source REPO --commit ID | --tree DIR]
#   tools/linux/build-kernel-61.sh --linux-618 [--probe] [-o DIR] [--source-tarball FILE | --tree DIR]
#
# --source REPO --commit ID (or KERNEL_SOURCE and KERNEL_COMMIT) builds a tree of our own kernel fork
# instead: REPO is a URL or a local clone, ID a full commit id. That commit is built as it is: nothing is
# merged, and the config fragment is the tree's own arch/arm/configs/reverbox_radar.config.
#
# --linux-618 builds Linux 6.18 instead: LibreEcho's release/0.15.0 at a pinned commit, Linux stable merged
# in (kernel-618-stable/merge.sh), our changes on top (kernel-618-patches/), and kernel-618-radar.fragment on
# top of the 6.1 fragment. This is the kernel releases ship for the unit's boot image; 6.1 stays in them for the
# rescue system and as the way back. The output is DIR/reverbox-kernel-618.zImage-dtb.
# --probe (with --linux-618) is the build for a test start on a unit (docs/building.md): it talks more, and it
# lets the hardware watchdog restart a unit whose start hangs, unless its own initramfs feeds it
# (update-boot.py --probe-618). The output is DIR/reverbox-kernel-618-probe.zImage-dtb. Never in a release.
#
# --tree DIR builds the unpacked source tree of a source tarball (below), with no git: the copy of this
# script under the tarball's reverbox/ is run, and it gives the same kernel as the build the tarball came from.
#
# --source-tarball FILE also writes the kernel's complete corresponding source: the tree that is built
# (git archive), with this script, the merge script and the config fragment under reverbox/, for the release
# to carry beside the binary (GPL-2.0). With --source-only it writes only that, with no compiler needed.
#
# Output: DIR/reverbox-kernel-61.zImage-dtb, the zImage with the Echo 2nd gen's (EVT) device
# tree appended in a 64 KiB slot, which is how the bootloader finds it. update-boot.py takes it with
# --kernel and packs it into the unit's own recovery header, as it does the 3.18 kernel: on the recovery
# partition the bootloader starts it from there only packed that way (no MediaTek header on the kernel,
# the ramdisk where the unit's recovery image has it), measured on a Dot 2 on 2026-10-25.
#
# The kernel names its builder. Neutral defaults, so that the same source gives the same kernel wherever it
# is built; the environment overrides them: KBUILD_BUILD_USER (kewe87), KBUILD_BUILD_HOST (reverbox),
# KBUILD_BUILD_VERSION (1) and KBUILD_BUILD_TIMESTAMP (the date of the commit that is built).
#
# The unit's startup needs the /lib/firmware links (init, boot.sh) for this kernel's Wi-Fi driver.
set -euo pipefail
HERE=$(cd "$(dirname "$0")" && pwd)
ROOT=${REVERBOX_ROOT:-${TECHO5_ROOT:-$(cd "$HERE/../.." && pwd)}}
OUT=''
TREE=''
REPO=https://github.com/aslater3/LibreEcho-Linux
J=${J:-$(nproc)}
export KBUILD_BUILD_USER=${KBUILD_BUILD_USER:-kewe87} KBUILD_BUILD_HOST=${KBUILD_BUILD_HOST:-reverbox}
export KBUILD_BUILD_VERSION=${KBUILD_BUILD_VERSION:-1}
SOURCE=${KERNEL_SOURCE:-} SOURCE_COMMIT=${KERNEL_COMMIT:-}
SRC_TARBALL='' SRC_ONLY=0 SERIES=61 PROBE=0
while [ $# -gt 0 ]; do
	case "$1" in
	-o) OUT=$2; shift 2;;
	--source-tarball) SRC_TARBALL=$2; shift 2;;
	--source-only) SRC_ONLY=1; shift;;
	--source) SOURCE=$2; shift 2;;
	--commit) SOURCE_COMMIT=$2; shift 2;;
	--tree) TREE=$2; shift 2;;
	--linux-618) SERIES=618; shift;;
	--probe) PROBE=1; shift;;
	*) echo "unknown argument: $1" >&2; exit 1;;
	esac
done
[ "$SRC_ONLY" = 0 ] || [ -n "$SRC_TARBALL" ] || { echo "--source-only needs --source-tarball FILE" >&2; exit 1; }
[ "$PROBE" = 0 ] || [ "$SERIES" = 618 ] || { echo "--probe goes with --linux-618" >&2; exit 1; }
# The series: the pinned commit, the config fragments on the defconfig (a later one overrides an earlier one) and
# where the kernel keeps the board's device tree.
# The pins of the kernels in releases, which NOTICE and release.ps1 name too.
COMMIT=a3a6a409aacb80c93712b0f05229ac61f51c8759 # release/0.14.8
if [ "$SERIES" = 618 ]; then
	[ -z "$SOURCE$SOURCE_COMMIT" ] || { echo "--linux-618 goes without --source and --commit" >&2; exit 1; }
	LINUX=6.18 NAME=reverbox-kernel-618 DTS=arch/arm/boot/dts/mediatek
	COMMIT=a326a25f916cb11d9f43236043e9da7b7fca6829 # release/0.15.0, 6.18.65
	FRAGMENT_NAMES=(kernel-61-radar.fragment kernel-618-radar.fragment)
	if [ "$PROBE" = 1 ]; then
		NAME=reverbox-kernel-618-probe
		FRAGMENT_NAMES+=(kernel-618-probe.fragment)
	fi
else
	LINUX=6.1 NAME=reverbox-kernel-61 DTS=arch/arm/boot/dts
	FRAGMENT_NAMES=(kernel-61-radar.fragment)
fi
WORK=${WORK:-$HOME/$NAME}
if [ -n "$TREE" ]; then
	[ -z "$SOURCE$SOURCE_COMMIT$SRC_TARBALL" ] || { echo "--tree goes with -o only" >&2; exit 1; }
	[ -f "$TREE/Makefile" ] || { echo "no kernel tree in $TREE" >&2; exit 1; }
	[ -f "$HERE/KBUILD_BUILD_TIMESTAMP" ] || [ -n "${KBUILD_BUILD_TIMESTAMP:-}" ] ||
		{ echo "no KBUILD_BUILD_TIMESTAMP beside this script or in the environment" >&2; exit 1; }
	TREE=$(cd "$TREE" && pwd)
	OUT=${OUT:-$PWD/${NAME#reverbox-}-out}
fi
OUT=${OUT:-$ROOT/build/${NAME#reverbox-}}
# Our own fork: both or neither, so that a source is never built at another source's commit.
FORK=0 ORIGIN=$REPO
if [ -n "$SOURCE$SOURCE_COMMIT" ]; then
	[ -n "$SOURCE" ] && [ -n "$SOURCE_COMMIT" ] || { echo "--source and --commit go together" >&2; exit 1; }
	[[ $SOURCE_COMMIT =~ ^[0-9a-f]{40}$ ]] || { echo "--commit needs a full commit id, not $SOURCE_COMMIT" >&2; exit 1; }
	FORK=1 COMMIT=$SOURCE_COMMIT ORIGIN=$SOURCE
	# git runs in the work folder, so a local clone needs its full path.
	[ ! -d "$ORIGIN" ] || ORIGIN=$(cd "$ORIGIN" && pwd)
fi
CROSS_COMPILE=${CROSS_COMPILE:-arm-none-linux-gnueabihf-}
if [ "$SRC_ONLY" = 0 ]; then
	command -v ${CROSS_COMPILE}gcc >/dev/null || { echo "${CROSS_COMPILE}gcc is not on PATH" >&2; exit 1; }
fi

if [ -n "$TREE" ]; then
	S=$WORK/tree
	rm -rf "$S"
	mkdir -p "$WORK"
	cp -a "$TREE" "$S"
	if [ "$SERIES" = 61 ] && [ -f "$S/arch/arm/configs/reverbox_radar.config" ]; then
		FRAGMENTS=("$S/arch/arm/configs/reverbox_radar.config")
	else
		FRAGMENTS=("${FRAGMENT_NAMES[@]/#/$HERE/}")
	fi
	export KBUILD_BUILD_TIMESTAMP=${KBUILD_BUILD_TIMESTAMP:-$(cat "$HERE/KBUILD_BUILD_TIMESTAMP")}
	# A git checkout adds "+" to the release for an untagged commit; the same release without git.
	export LOCALVERSION=${LOCALVERSION-+}
else
	S=$WORK/src
	if [ ! -d "$S/.git" ]; then
		git init -q "$S"
	fi
	git -C "$S" fetch -q --depth 1 "$ORIGIN" "$COMMIT"
	git -C "$S" checkout -q --detach FETCH_HEAD
	[ "$(git -C "$S" rev-parse HEAD)" = "$COMMIT" ] || { echo "not $COMMIT" >&2; exit 1; }
	if [ "$FORK" = 1 ]; then
		REV=$COMMIT
		FRAGMENTS=("$S/arch/arm/configs/reverbox_radar.config")
		[ -f "${FRAGMENTS[0]}" ] || { echo "$COMMIT has no arch/arm/configs/reverbox_radar.config" >&2; exit 1; }
	else
		# Linux stable on top, then our own changes (6.18); the tree that is built from here on.
		REV=$(bash "$ROOT/tools/linux/kernel-$SERIES-stable/merge.sh" "$S" "$COMMIT")
		[ "$SERIES" = 61 ] || REV=$(bash "$ROOT/tools/linux/kernel-618-patches/apply.sh" "$S" "$REV")
		git -C "$S" checkout -q --detach "$REV"
		FRAGMENTS=("${FRAGMENT_NAMES[@]/#/$ROOT/tools/linux/}")
	fi
	date=$(git -C "$S" log -1 --format=%ct "$REV")
	export KBUILD_BUILD_TIMESTAMP=${KBUILD_BUILD_TIMESTAMP:-$(LC_ALL=C date -u -d "@$date")}
fi

# The complete corresponding source: the tree that is built, as git has it, and what this build adds to it.
if [ -n "$SRC_TARBALL" ]; then
	top=$NAME-source
	tmp=$(mktemp -d)
	trap 'rm -rf "$tmp"' EXIT
	tree=LibreEcho-Linux-$COMMIT
	[ "$FORK" = 0 ] || tree=reverbox-linux-$COMMIT
	git -C "$S" archive --format=tar --prefix="$top/$tree/" "$REV" > "$tmp/src.tar"
	mkdir -p "$tmp/$top/reverbox"
	cp "$ROOT/tools/linux/build-kernel-61.sh" "$tmp/$top/reverbox/"
	printf '%s\n' "$KBUILD_BUILD_TIMESTAMP" > "$tmp/$top/reverbox/KBUILD_BUILD_TIMESTAMP"
	# How to build it from here, the same words for both sources.
	options=''
	[ "$SERIES" = 61 ] || options=" --linux-618"
	[ "$PROBE" = 0 ] || options="$options --probe"
	howto="To build it, in the unpacked $top/ folder, with flex, bison, bc and the Arm GNU Toolchain
13.3.Rel1 (arm-none-linux-gnueabihf) on PATH:

    bash reverbox/build-kernel-61.sh$options --tree $tree -o out

The kernel names $KBUILD_BUILD_USER@$KBUILD_BUILD_HOST, build $KBUILD_BUILD_VERSION, $KBUILD_BUILD_TIMESTAMP."
	if [ "$FORK" = 1 ]; then
		# The path of a local clone says nothing to whoever reads this, and may name the builder's home.
		from=$ORIGIN
		[ ! -d "$ORIGIN" ] || from='a local clone'
		cat > "$tmp/$top/reverbox/README" <<EOT
The Echo 2nd gen's (radar) Linux 6.1 kernel (reverbox-kernel-61.zImage-dtb).

Source: the Reverbox kernel (GPL-2.0), $from, commit $COMMIT, in $tree/; its REVERBOX.md
says where it comes from. Configuration: mt8163_arm32_defconfig merged with
arch/arm/configs/reverbox_radar.config; device tree libreecho-radar-puffin.dtb appended in a 64 KiB slot.
build-kernel-61.sh is the script that builds it.

$howto
EOT
	elif [ "$SERIES" = 618 ]; then
		cp "${FRAGMENTS[@]}" "$ROOT/tools/linux/kernel-618-stable/merge.sh" "$tmp/$top/reverbox/"
		# Beside the others whether or not this build is the probe, so that the one archive builds both.
		cp "$ROOT/tools/linux/kernel-618-probe.fragment" "$tmp/$top/reverbox/"
		cp -r "$ROOT/tools/linux/kernel-618-patches" "$tmp/$top/reverbox/"
		cat > "$tmp/$top/reverbox/README" <<EOT
The Echo 2nd gen's (radar) Linux $LINUX kernel ($NAME.zImage-dtb).

Source: LibreEcho-Linux (GPL-2.0), $REPO, commit $COMMIT, with Linux stable
merged into it by merge.sh and the changes in kernel-618-patches/ applied by its apply.sh, all of it in
LibreEcho-Linux-$COMMIT/. Configuration: its mt8163_arm32_defconfig merged with ${FRAGMENT_NAMES[*]};
device tree libreecho-radar-puffin.dtb appended in a 64 KiB slot. build-kernel-61.sh is the script that
builds it; with --probe it adds kernel-618-probe.fragment (the probe kernel).

$howto
EOT
	else
		cp "$ROOT/tools/linux/kernel-61-radar.fragment" "$ROOT/tools/linux/kernel-61-stable/merge.sh" "$tmp/$top/reverbox/"
		cat > "$tmp/$top/reverbox/README" <<EOT
The Echo 2nd gen's (radar) Linux 6.1 kernel in Reverbox releases (reverbox-kernel-61.zImage-dtb).

Source: LibreEcho-Linux (GPL-2.0), $REPO, commit $COMMIT, with Linux stable
merged into it by merge.sh, in LibreEcho-Linux-$COMMIT/. Configuration: its mt8163_arm32_defconfig merged
with kernel-61-radar.fragment; device tree libreecho-radar-puffin.dtb appended in a 64 KiB slot.
build-kernel-61.sh is the script that builds it.

$howto
EOT
	fi
	# No account names, ids or times of this machine in the archive.
	tar -C "$tmp" --sort=name --owner=0 --group=0 --numeric-owner --mtime="@$date" -rf "$tmp/src.tar" "$top/reverbox"
	mkdir -p "$(dirname "$SRC_TARBALL")"
	xz -T0 -9 -c "$tmp/src.tar" > "$SRC_TARBALL"
	sha256sum "$SRC_TARBALL"
	[ "$SRC_ONLY" = 0 ] || exit 0
fi

K=$WORK/out
rm -rf "$K"
# RUSTC and BINDGEN name nothing: the kernel has no Rust, but its configuration, which is in the image, records
# any Rust compiler the machine happens to have.
mk() {
	make -s -C "$S" O="$K" ARCH=arm CROSS_COMPILE="$CROSS_COMPILE" LD="${CROSS_COMPILE}ld.bfd" \
		RUSTC=no-rustc BINDGEN=no-bindgen "$@"
}
mk mt8163_arm32_defconfig
"$S/scripts/kconfig/merge_config.sh" -m -O "$K" "$K/.config" "${FRAGMENTS[@]}" >/dev/null
mk olddefconfig
# Every line of the fragments has to have survived olddefconfig: a dependency it misses would drop it. A symbol
# set in two of them counts as the later one has it.
while IFS= read -r line; do
	k=${line%%=*} v=${line#*=}
	if [ "$v" = n ]; then
		grep -q "^# $k is not set" "$K/.config" || { echo "$k is set, the fragment says n" >&2; exit 1; }
	else
		grep -qx "$k=$v" "$K/.config" || { echo "$line did not take" >&2; exit 1; }
	fi
done < <(awk -F= '/^[^#]/ { last[$1] = $0 } END { for (k in last) print last[k] }' "${FRAGMENTS[@]}" | sort)
mk -j"$J" zImage dtbs

z=$K/arch/arm/boot/zImage dtb=$K/$DTS/libreecho-radar-puffin.dtb
size=$(stat -c %s "$dtb")
[ "$size" -le 65536 ] || { echo "the device tree is $size bytes, more than its 64 KiB slot" >&2; exit 1; }
mkdir -p "$OUT"
{ cat "$z" "$dtb"; head -c $((65536 - size)) /dev/zero; } > "$OUT/$NAME.zImage-dtb"
cp "$K/.config" "$OUT/$NAME.config"
ls -la "$OUT"
sha256sum "$OUT/$NAME.zImage-dtb"
