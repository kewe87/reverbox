#!/bin/sh
# Runs the app's unit tests: the classes that are plain Java (nothing of Android's), compiled and run
# with the JDK alone. No Android SDK or device is used.
#
#   tools/test.sh
set -eu
here=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)

# The app is Reverbox: nothing a person reads in it (a label, a resource, a string in the code) names
# TECHO5.
shown=$(grep -rnE '"[^"]*TECHO5|>[^<]*TECHO5' "$here/app/AndroidManifest.xml" "$here/app/res" "$here/app/src" || true)
if [ -n "$shown" ]; then
    printf '%s\n' "$shown" >&2
    echo "test: the app shows TECHO5" >&2
    exit 1
fi
echo "Names: ok"

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT HUP INT TERM
javac=${JAVA_HOME:+$JAVA_HOME/bin/}javac
java=${JAVA_HOME:+$JAVA_HOME/bin/}java
"$javac" --release 8 -Xlint:-options -d "$tmp" \
    "$here/app/src/app/techo5/panel/Standing.java" \
    "$here/app/test/app/techo5/panel/StandingTest.java" \
    "$here/app/src/app/techo5/panel/ScanStartBudget.java" \
    "$here/app/test/app/techo5/panel/ScanStartBudgetTest.java" \
    "$here/app/src/app/techo5/panel/Beacon.java" \
    "$here/app/test/app/techo5/panel/BeaconTest.java" \
    "$here/app/src/app/techo5/panel/HomeRules.java" \
    "$here/app/src/app/techo5/panel/HomeState.java" \
    "$here/app/src/app/techo5/panel/HomeBridge.java" \
    "$here/app/test/app/techo5/panel/HomeTest.java"
"$java" -cp "$tmp" app.techo5.panel.StandingTest
"$java" -cp "$tmp" app.techo5.panel.ScanStartBudgetTest
"$java" -cp "$tmp" app.techo5.panel.BeaconTest
"$java" -cp "$tmp" app.techo5.panel.HomeTest
# The script the app puts into the start page is JavaScript: run it too, where Node is at hand.
if command -v node >/dev/null 2>&1; then
    "$java" -cp "$tmp" app.techo5.panel.HomeTest script >"$tmp/shim.js"
    node "$here/app/test/shim-test.js" "$tmp/shim.js"
else
    echo "Shim: not run, no node"
fi
