#!/bin/bash
# ci-build-panel.sh — the tablet app of a release, unsigned (.github/workflows/build.yml): panel/ with the voice
# software of show/, built with the tags panel,reverbox. It holds no key; the release workflow's last job signs it
# (tools/ci-release.py sign-panel). Linux only; takes VERSION and TECHO5_BASE (tools/release.env), Go, a JDK and
# the Android SDK (ANDROID_SDK_ROOT), and installs the SDK parts that are missing.
#
#   tools/ci-build-panel.sh     # -> $CI_OUT (default build/dist-panel), with SHA256SUMS
set -euo pipefail
HERE=$(cd "$(dirname "$0")" && pwd)
ROOT=$(dirname "$HERE")
CI_WORK=${CI_WORK:-$ROOT/build/ci}
CI_OUT=${CI_OUT:-$ROOT/build/dist-panel}
export PYTHONDONTWRITEBYTECODE=1

# The package every tablet has the app under (tools/ci-release.py, PANEL_APP): Android keeps its data and takes
# its updates by this name.
PANEL_APP=app.techo5.panel.webhome

die() { echo "ci-build-panel.sh: $*" >&2; exit 1; }

[ -n "${VERSION:-}" ] || die "VERSION is not set"
[ -n "${TECHO5_BASE:-}" ] || die "TECHO5_BASE is not set"
[ -f "$ROOT/panel/tools/build-apk.sh" ] && [ -f "$ROOT/show/echod/go.mod" ] ||
	die "panel/ or show/ is missing: this repository carries both, so check out a complete copy"

sdk=${ANDROID_SDK_ROOT:-${ANDROID_HOME:-}}
[ -n "$sdk" ] && [ -d "$sdk" ] || die "no Android SDK (set ANDROID_SDK_ROOT)"
# The NDK the app's build script pins.
ndk=$(sed -n 's/^NDK_VERSION=//p' "$ROOT/panel/tools/build-apk.sh")
[ -n "$ndk" ] || die "panel/tools/build-apk.sh names no NDK_VERSION"
missing=()
[ -d "$sdk/ndk/$ndk" ] || missing+=("ndk;$ndk")
[ -f "$sdk/platforms/android-34/android.jar" ] || missing+=("platforms;android-34")
ls "$sdk"/build-tools/*/apksigner* >/dev/null 2>&1 || missing+=("build-tools;34.0.0")
if [ ${#missing[@]} -gt 0 ]; then
	# yes ends with a broken pipe once sdkmanager has its answers; what counts is what is there afterwards.
	yes | "$sdk/cmdline-tools/latest/bin/sdkmanager" --install "${missing[@]}" >/dev/null || true
	[ -d "$sdk/ndk/$ndk" ] || die "sdkmanager did not install ndk;$ndk"
fi

# The wake word models, each pinned to its sha256, as the Echo Shows' images take them.
inputs=$CI_WORK/panel-inputs
python3 "$ROOT/show/tools/fetch-inputs.py" --device show --out "$inputs"

ANDROID_SDK_ROOT=$sdk MODELS=$inputs/models RELEASE_VERSION=$VERSION TECHO5_BASE=$TECHO5_BASE \
	UNSIGNED=1 PANEL_APP_ID=$PANEL_APP sh "$ROOT/panel/tools/build-apk.sh" "$ROOT/show"

rm -rf "${CI_OUT:?}"
mkdir -p "$CI_OUT"
cp "$ROOT/panel/build/techo5-panel-unsigned.apk" "$CI_OUT/reverbox-panel-$VERSION-unsigned.apk"
(cd "$CI_OUT" && sha256sum -- * > "$CI_WORK/panel-SHA256SUMS")
cp "$CI_WORK/panel-SHA256SUMS" "$CI_OUT/SHA256SUMS"
cat "$CI_OUT/SHA256SUMS"
