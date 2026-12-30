# alpine-root.sh: sourced by the builds that compile inside an Alpine armv7 root under QEMU user
# emulation, with Alpine's own compiler and libraries (build-wpa-supplicant.sh, build-shairport-classic.sh).
#
# Needs on the host (Linux or WSL), no root: qemu-user registered in binfmt_misc with flag F, newuidmap
# (uidmap) with subuid and subgid ranges, and a static apk, apk-tools-static from Alpine (APK, default
# ~/apk/apk.static). The base is the minirootfs among the inputs (REVERBOX_INPUTS, default inputs/ here);
# apk checks every package against the signing keys it carries.

# alpine_root_enter <script> <args>: runs the script again in a user and mount namespace, once.
alpine_root_enter() {
	[ -n "${REVERBOX_IN_NS:-}" ] || exec unshare -Urm --map-auto env REVERBOX_IN_NS=1 bash "$@"
}

# alpine_root <dir> <package>...: a fresh root at dir, upgraded to the branch's current packages, with the
# named ones added and /proc and /dev mounted (in the namespace only).
alpine_root() {
	local root=$1 base inputs apk
	shift
	inputs=${REVERBOX_INPUTS:-$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)/inputs}
	apk=${APK:-$HOME/apk/apk.static}
	base=$(ls "$inputs"/alpine-minirootfs-*-armv7.tar.gz 2>/dev/null | head -n 1)
	[ -n "$base" ] || { echo "no Alpine armv7 minirootfs in $inputs (docs/building.md)" >&2; exit 1; }
	[ -x "$apk" ] || { echo "no static apk at $apk: set APK" >&2; exit 1; }
	rm -rf --one-file-system "$root"
	mkdir -p "$root"
	tar -xzf "$base" -C "$root"
	cp /etc/resolv.conf "$root/etc/resolv.conf"
	"$apk" --root "$root" --arch armv7 --no-cache upgrade
	"$apk" --root "$root" --arch armv7 --no-cache add "$@"
	mount --rbind /proc "$root/proc"
	mount --rbind /dev "$root/dev"
}
