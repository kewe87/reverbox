#!/bin/bash
# apply.sh SRC COMMIT — Reverbox's own changes to Linux 6.18 (the *.patch files beside this script, in name
# order) on top of COMMIT, the merged tree of kernel-618-stable/merge.sh, for build-kernel-61.sh --linux-618:
# the Wi-Fi access point of the Echo 2nd gen, as on the 6.1 kernel; ramoops in 6.1's zone order, so that each
# kernel reads what the other left; and security and stability updates.
#
# It prints the id of the result, a commit that is the same on every run; the work tree and the index of SRC
# are left alone. A patch that does not apply, or a result other than TREE, stops the build: a new pin or
# release needs a look.
set -euo pipefail
SRC=$1 ONTO=$2
HERE=$(cd "$(dirname "$0")" && pwd)
TREE=f783ebb1df913880d6a6e52045631e79a00a6bdf # LibreEcho's pinned commit, 6.18.71 and these patches

git_() { git -C "$SRC" "$@"; }
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
export GIT_INDEX_FILE=$tmp/index

git_ read-tree "$ONTO"
for p in "$HERE"/*.patch; do
	git_ apply --cached --whitespace=nowarn "$p" >&2 || { echo "${p##*/} does not apply" >&2; exit 1; }
done
tree=$(git_ write-tree)
[ "$tree" = "$TREE" ] || { echo "the patched tree is $tree, not $TREE" >&2; exit 1; }
date=$(git_ log -1 --format=%cI "$ONTO")
GIT_AUTHOR_NAME=build GIT_AUTHOR_EMAIL=build@localhost GIT_AUTHOR_DATE=$date \
GIT_COMMITTER_NAME=build GIT_COMMITTER_EMAIL=build@localhost GIT_COMMITTER_DATE=$date \
	git_ commit-tree "$tree" -p "$ONTO" -m "Reverbox changes"
