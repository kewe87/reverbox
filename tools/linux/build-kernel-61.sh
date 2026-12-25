#!/bin/bash
# build-kernel-61.sh — the Echo 2nd gen's (radar) Linux 6.1 kernel: LibreEcho's (GPL-2.0,
# https://github.com/aslater3/LibreEcho-Linux) at a pinned commit, Linux stable merged into it
# (kernel-61-stable/merge.sh), with kernel-61-radar.fragment on top of its mt8163_arm32_defconfig. Run in
# WSL/Linux; no root needed. Needs git 2.40 or later, flex, bison, bc, and an ARM cross compiler: the
# Arm GNU Toolchain (arm-none-linux-gnueabihf) on PATH, or CROSS_COMPILE set.
#
#   tools/linux/build-kernel-61.sh [-o DIR] [--source-tarball FILE] [--source REPO --commit ID | --tree DIR]
#
# --source REPO --commit ID (or KERNEL_SOURCE and KERNEL_COMMIT) builds a tree of our own kernel fork
# instead: REPO is a URL or a local clone, ID a full commit id. That commit is built as it is: nothing is
# merged, and the config fragment is the tree's own arch/arm/configs/reverbox_radar.config.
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
COMMIT=a3a6a409aacb80c93712b0f05229ac61f51c8759 # release/0.14.8
WORK=${WORK:-$HOME/reverbox-kernel-61}
J=${J:-$(nproc)}
export KBUILD_BUILD_USER=${KBUILD_BUILD_USER:-kewe87} KBUILD_BUILD_HOST=${KBUILD_BUILD_HOST:-reverbox}
export KBUILD_BUILD_VERSION=${KBUILD_BUILD_VERSION:-1}
SOURCE=${KERNEL_SOURCE:-} SOURCE_COMMIT=${KERNEL_COMMIT:-}
SRC_TARBALL='' SRC_ONLY=0
while [ $# -gt 0 ]; do
	case "$1" in
	-o) OUT=$2; shift 2;;
	--source-tarball) SRC_TARBALL=$2; shift 2;;
	--source-only) SRC_ONLY=1; shift;;
	--source) SOURCE=$2; shift 2;;
	--commit) SOURCE_COMMIT=$2; shift 2;;
	--tree) TREE=$2; shift 2;;
	*) echo "unknown argument: $1" >&2; exit 1;;
	esac
done
[ "$SRC_ONLY" = 0 ] || [ -n "$SRC_TARBALL" ] || { echo "--source-only needs --source-tarball FILE" >&2; exit 1; }
if [ -n "$TREE" ]; then
	[ -z "$SOURCE$SOURCE_COMMIT$SRC_TARBALL" ] || { echo "--tree goes with -o only" >&2; exit 1; }
	[ -f "$TREE/Makefile" ] || { echo "no kernel tree in $TREE" >&2; exit 1; }
	[ -f "$HERE/KBUILD_BUILD_TIMESTAMP" ] || [ -n "${KBUILD_BUILD_TIMESTAMP:-}" ] ||
		{ echo "no KBUILD_BUILD_TIMESTAMP beside this script or in the environment" >&2; exit 1; }
	TREE=$(cd "$TREE" && pwd)
	OUT=${OUT:-$PWD/kernel-61-out}
fi
OUT=${OUT:-$ROOT/build/kernel-61}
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
	FRAGMENT=$S/arch/arm/configs/reverbox_radar.config
	[ -f "$FRAGMENT" ] || FRAGMENT=$HERE/kernel-61-radar.fragment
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
		FRAGMENT=$S/arch/arm/configs/reverbox_radar.config
		[ -f "$FRAGMENT" ] || { echo "$COMMIT has no arch/arm/configs/reverbox_radar.config" >&2; exit 1; }
	else
		# Linux stable on top; the tree that is built from here on.
		REV=$(bash "$ROOT/tools/linux/kernel-61-stable/merge.sh" "$S" "$COMMIT")
		git -C "$S" checkout -q --detach "$REV"
		FRAGMENT=$ROOT/tools/linux/kernel-61-radar.fragment
	fi
	date=$(git -C "$S" log -1 --format=%ct "$REV")
	export KBUILD_BUILD_TIMESTAMP=${KBUILD_BUILD_TIMESTAMP:-$(LC_ALL=C date -u -d "@$date")}
fi

# The complete corresponding source: the tree that is built, as git has it, and what this build adds to it.
if [ -n "$SRC_TARBALL" ]; then
	top=reverbox-kernel-61-source
	tmp=$(mktemp -d)
	trap 'rm -rf "$tmp"' EXIT
	tree=LibreEcho-Linux-$COMMIT
	[ "$FORK" = 0 ] || tree=reverbox-linux-$COMMIT
	git -C "$S" archive --format=tar --prefix="$top/$tree/" "$REV" > "$tmp/src.tar"
	mkdir -p "$tmp/$top/reverbox"
	cp "$ROOT/tools/linux/build-kernel-61.sh" "$tmp/$top/reverbox/"
	printf '%s\n' "$KBUILD_BUILD_TIMESTAMP" > "$tmp/$top/reverbox/KBUILD_BUILD_TIMESTAMP"
	# How to build it from here, the same words for both sources.
	howto="To build it, in the unpacked $top/ folder, with flex, bison, bc and the Arm GNU Toolchain
13.3.Rel1 (arm-none-linux-gnueabihf) on PATH:

    bash reverbox/build-kernel-61.sh --tree $tree -o out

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
mk() { make -s -C "$S" O="$K" ARCH=arm CROSS_COMPILE="$CROSS_COMPILE" LD="${CROSS_COMPILE}ld.bfd" "$@"; }
mk mt8163_arm32_defconfig
"$S/scripts/kconfig/merge_config.sh" -m -O "$K" "$K/.config" "$FRAGMENT" >/dev/null
mk olddefconfig
# Every line of the fragment has to have survived olddefconfig: a dependency it misses would drop it.
while IFS= read -r line; do
	case "$line" in ''|'#'*) continue;; esac
	k=${line%%=*} v=${line#*=}
	if [ "$v" = n ]; then
		grep -q "^# $k is not set" "$K/.config" || { echo "$k is set, the fragment says n" >&2; exit 1; }
	else
		grep -qx "$k=$v" "$K/.config" || { echo "$line did not take" >&2; exit 1; }
	fi
done < "$FRAGMENT"
mk -j"$J" zImage dtbs

z=$K/arch/arm/boot/zImage dtb=$K/arch/arm/boot/dts/libreecho-radar-puffin.dtb
size=$(stat -c %s "$dtb")
[ "$size" -le 65536 ] || { echo "the device tree is $size bytes, more than its 64 KiB slot" >&2; exit 1; }
mkdir -p "$OUT"
{ cat "$z" "$dtb"; head -c $((65536 - size)) /dev/zero; } > "$OUT/reverbox-kernel-61.zImage-dtb"
cp "$K/.config" "$OUT/reverbox-kernel-61.config"
ls -la "$OUT"
sha256sum "$OUT/reverbox-kernel-61.zImage-dtb"
