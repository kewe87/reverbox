#!/bin/sh
# SPDX-License-Identifier: MIT
#
# The rescue package's own start: it comes with the package, signed, so it can change without a new boot image
# or a new /init. The loader (loader.sh) runs it once the package is checked, in whatever environment the boot
# has: the Show 5's initramfs, or the Show 8's store root.
#
#   start.sh REASON        REASON: why_asked, why_no_wifi or why_no_system
#
# Environment from the loader: T5R_BOARD (cronos, checkers or athena) and T5R_STORE (where the slot store is
# mounted).
# It loads what the screen and Wi-Fi need, sets up a root of its own from the package and runs the program in
# it. The program writes $ROOT/ready once its page is up. Every step goes on when the one before failed: the
# page over a network somebody set up before is worth more than a tidy stop.

ROOT=${0%/*}
REASON=${1:-why_asked}
BOARD=${T5R_BOARD:?}
STORE=${T5R_STORE:?}
KREL=$(uname -r)

say() { echo "$(cut -d' ' -f1 /proc/uptime 2>/dev/null) rescue: $*"; echo "<12>techo5-rescue: $*" > /dev/kmsg 2>/dev/null; }

mounted() { grep -q " $1 " /proc/mounts 2>/dev/null; }

# A slot whose modules fit this kernel; they are only read.
modules_from=""
for s in "$STORE"/slots/*; do
	[ -f "$s/lib/modules/$KREL/modules.dep" ] && modules_from=$s && break
done

mkdir -p "$ROOT/proc" "$ROOT/sys" "$ROOT/dev" "$ROOT/run" "$ROOT/tmp" "$ROOT/store" "$ROOT/data" "$ROOT/lib/modules" "$ROOT/vendor"

case $BOARD in
cronos | checkers)
	# Firmware view and modules as sysinit would have set them up, for the boot where it found no slot.
	if [ -r /lib/sysinit-lib.sh ] && [ -r /board ]; then
		log() { say "$*"; }
		. /lib/sysinit-lib.sh
		if [ -n "$modules_from" ]; then
			[ -e /run/fw/wifi.cfg ] || sl_stage_fw "$modules_from" || say "no Wi-Fi firmware in the store"
			sl_load_modules "$modules_from" $SL_DISP_MODS
		else
			say "no slot has modules for kernel $KREL: no screen and no Wi-Fi"
		fi
	fi
	WIFI_MODULE=mt76x8_wlan
	;;
athena)
	if [ "$KREL" != "${KREL#4.}" ]; then # the vendor's 4.9: its driver and firmware are on the vendor partition
		mounted /vendor || { [ -n "$VENDOR_DEV" ] && mount -t ext4 -o ro,noatime "$VENDOR_DEV" /vendor; } || say "no vendor partition"
		printf %s /vendor/firmware > /sys/module/firmware_class/parameters/path 2>/dev/null
		for m in "$WIFI_PRE" "$WIFI_MODULE"; do
			[ -n "$m" ] && [ -f "$m" ] && insmod "$m" 2>/dev/null
		done
	fi
	WIFI_MODULE=
	;;
*)
	say "not a board of this package: $BOARD"
	exit 1
	;;
esac

mount --bind /proc "$ROOT/proc" 2>/dev/null || mount -t proc proc "$ROOT/proc"
mount --bind /sys "$ROOT/sys" 2>/dev/null || mount -t sysfs sysfs "$ROOT/sys"
mount --bind /dev "$ROOT/dev"
mount -t tmpfs -o mode=0755 tmpfs "$ROOT/run"
mount -t tmpfs -o mode=1777,size=64m tmpfs "$ROOT/tmp"
mount --bind "$STORE" "$ROOT/store" || say "the store could not be bound"
if [ -d /run/fw ]; then
	mkdir -p "$ROOT/run/fw" && mount --bind /run/fw "$ROOT/run/fw"
fi
[ -n "$modules_from" ] && mount --bind "$modules_from/lib/modules" "$ROOT/lib/modules"

# TECHO5's own folder on userdata, as /data: the saved Wi-Fi networks are there and a new one goes there. The
# rest of the partition is Fire OS's and is left alone.
if mounted /data; then
	mount --bind /data "$ROOT/data"
else
	DATA_DEV=""
	for ue in "${T5R_BLOCKS:-/sys/class/block}"/mmcblk*p*/uevent; do
		if grep -qx "PARTNAME=userdata" "$ue" 2>/dev/null; then
			d=${ue%/uevent}
			DATA_DEV=/dev/${d##*/}
		fi
	done
	if [ -n "$DATA_DEV" ]; then
		blockdev --setrw "$DATA_DEV" 2>/dev/null
		[ -x "$ROOT/sbin/e2fsck" ] && chroot "$ROOT" /sbin/e2fsck -p "$DATA_DEV" 2>&1
		mkdir -p "$ROOT/userdata"
		mount -t ext4 -o noatime,nosuid,nodev "$DATA_DEV" "$ROOT/userdata" &&
			mkdir -p "$ROOT/userdata/techo5" && mount --bind "$ROOT/userdata/techo5" "$ROOT/data" ||
			say "userdata did not mount"
	else
		say "no userdata partition"
	fi
fi
mkdir -p "$ROOT/data/techo5-linux" 2>/dev/null

ifconfig lo 127.0.0.1 up 2>/dev/null
[ -n "$WIFI_MODULE" ] && { chroot "$ROOT" /bin/busybox modprobe "$WIFI_MODULE" 2>&1 || say "the Wi-Fi driver did not load"; }

# The program, again if it dies; after a few times the loader's caller takes over.
n=0
while [ $n -lt 3 ]; do
	n=$((n + 1))
	chroot "$ROOT" /usr/local/bin/techo5-rescue serve --board "$BOARD" --reason "$REASON" --ready /ready && exit 0
	say "the program ended with $? (try $n)"
	sleep 2
done
exit 1
