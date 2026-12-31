# SPDX-License-Identifier: MIT
#
# The boot's loader of the Echo Show's rescue package. Sourced by the Show 5's sysinit and by the Show 8's
# /init; it does nothing on its own.
#
#   t5r_try REASON   check the package and start it. 0 once it is up; 1 otherwise, with everything it set up
#                    taken down again, and the caller goes on exactly as if there were no rescue system.
#   t5r_wait         stay while it runs.
#
# Nothing is started that t5-sigverify has not checked against the release key. Every wait has a limit, no
# command's failure ends the caller, and without a package in the store nothing at all is done.
#
# The caller sets T5R_BOARD and T5R_STORE, and T5R_BEAT when something has to be kept alive meanwhile (the
# Show 5's watchdog heartbeat). The rest has defaults, set by the tests.

T5R_PKG=${T5R_PKG:-$T5R_STORE/techo5-rescue}
T5R_VERIFY=${T5R_VERIFY:-/sbin/t5-sigverify}
T5R_DIR=${T5R_DIR:-/run/t5r}
T5R_CHECK_LIMIT=${T5R_CHECK_LIMIT:-60}
T5R_UP_LIMIT=${T5R_UP_LIMIT:-90}
T5R_MOUNTS=${T5R_MOUNTS:-/proc/mounts}
T5R_PID=

T5R_MARKER=${T5R_MARKER:-$T5R_STORE/rescue}
T5R_REASON=

# t5r_asked: the Show 5's triggers beside "no slot starts" (the Show 8's /init has its own). A marker
# `slotctl rescue` or the running system left, or both volume keys held after the boot logo (held at power
# on they would be the bootloader's). Without a package in the store neither is even looked at.
t5r_asked() {
	t5r_present || return 1
	# For the running system (techo5-rescue-now): this boot can start the package. Not with ":", whose failed
	# redirection would end the shell.
	echo yes 2>/dev/null > "${T5R_TRACE:-/run/rescue-loader}"
	if [ -e "$T5R_MARKER" ]; then
		T5R_REASON=why_asked
		[ "$(head -n 1 "$T5R_MARKER" 2>/dev/null)" = why_no_wifi ] && T5R_REASON=why_no_wifi
		return 0
	fi
	"$T5R_VERIFY" held 114 115 > /dev/null 2>&1 || return 1
	T5R_REASON=why_asked
}

# t5r_take_marker: once, so that pulling the plug always leads back to the system.
t5r_take_marker() {
	[ -e "$T5R_MARKER" ] || return 0
	mount -o remount,rw "$T5R_STORE" 2>/dev/null || return 0
	rm -f "$T5R_MARKER"
	mount -o remount,ro "$T5R_STORE" 2>/dev/null
	return 0
}

t5r_log() { echo "<12>techo5-rescue-loader: $*" > /dev/kmsg 2>/dev/null; echo "rescue loader: $*"; }
t5r_beat() { [ -z "${T5R_BEAT:-}" ] || $T5R_BEAT; }

t5r_present() {
	[ -f "$T5R_PKG/manifest.json" ] && [ -f "$T5R_PKG/manifest.json.sig" ] && [ -f "$T5R_PKG/rescue.tar.gz" ] &&
		[ -x "$T5R_VERIFY" ]
}

# t5r_drop ends what was started and unmounts what it mounted.
t5r_drop() {
	if [ -n "$T5R_PID" ]; then
		kill -9 "-$T5R_PID" 2>/dev/null
		kill -9 "$T5R_PID" 2>/dev/null
		T5R_PID=
	fi
	for t5r_m in $(awk -v d="$T5R_DIR/" 'index($2, d) == 1 {print $2}' "$T5R_MOUNTS" 2>/dev/null | sort -r); do
		umount "$t5r_m" 2>/dev/null || umount -l "$t5r_m" 2>/dev/null
	done
	umount "$T5R_DIR" 2>/dev/null || umount -l "$T5R_DIR" 2>/dev/null
	return 0
}

t5r_try() {
	t5r_present || return 1
	t5r_log "a rescue package is there; checking it"
	mkdir -p "$T5R_DIR" || return 1
	# In memory: what runs was checked and nothing changes it afterwards.
	mount -t tmpfs -o mode=0755,size=200m tmpfs "$T5R_DIR" || { t5r_log "no memory for it"; return 1; }
	mkdir -p "$T5R_DIR/root" || { t5r_drop; return 1; }

	"$T5R_VERIFY" rescue unpack "$T5R_BOARD" "$T5R_PKG" "$T5R_DIR/root" > "$T5R_DIR/verify.log" 2>&1 &
	T5R_PID=$!
	t5r_n=0
	while kill -0 "$T5R_PID" 2>/dev/null; do
		if [ "$t5r_n" -ge "$T5R_CHECK_LIMIT" ]; then
			t5r_log "the check did not finish"
			t5r_drop
			return 1
		fi
		sleep 1
		t5r_n=$((t5r_n + 1))
		t5r_beat
	done
	if ! wait "$T5R_PID"; then
		T5R_PID=
		t5r_log "the package is refused: $(tail -n 1 "$T5R_DIR/verify.log" 2>/dev/null)"
		t5r_drop
		return 1
	fi
	T5R_PID=
	[ -f "$T5R_DIR/root/start.sh" ] || { t5r_log "the package has no start"; t5r_drop; return 1; }

	T5R_BOARD=$T5R_BOARD T5R_STORE=$T5R_STORE setsid sh "$T5R_DIR/root/start.sh" "$1" > "$T5R_DIR/start.log" 2>&1 &
	T5R_PID=$!
	t5r_n=0
	while [ ! -e "$T5R_DIR/root/ready" ]; do
		if ! kill -0 "$T5R_PID" 2>/dev/null; then
			t5r_log "it ended before it was up: $(tail -n 1 "$T5R_DIR/start.log" 2>/dev/null)"
			t5r_drop
			return 1
		fi
		if [ "$t5r_n" -ge "$T5R_UP_LIMIT" ]; then
			t5r_log "it did not come up in time"
			t5r_drop
			return 1
		fi
		sleep 1
		t5r_n=$((t5r_n + 1))
		t5r_beat
	done
	t5r_log "rescue system up"
	return 0
}

t5r_wait() {
	while [ -n "$T5R_PID" ] && kill -0 "$T5R_PID" 2>/dev/null; do
		sleep 2
		t5r_beat
	done
	t5r_log "the rescue system ended"
	t5r_drop
}
