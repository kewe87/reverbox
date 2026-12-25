#!/bin/bash
# merge.sh SRC COMMIT — Linux 6.1.196 (kernel.org stable) on top of LibreEcho's tree, for build-kernel-61.sh.
#
# SRC is a git repository that has COMMIT, LibreEcho's pinned commit. It fetches the stable tree's own
# two releases by commit id, LibreEcho's base (6.1.178) and the new one, and merges what lies between
# into COMMIT. It prints the id of the result, a commit that is the same on every run; the work tree and
# the index of SRC are left alone. It needs git 2.40 or later (git merge-tree --merge-base).
#
# Two files conflict, and each has a fixed answer:
#   include/net/bluetooth/hci.h  both sides add an entry at the end of the quirk list: both are kept.
#   sound/soc/codecs/tlv320aic32x4.c  LibreEcho rewrote much of the speaker's codec driver and stable
#       reworked it too: the codec driver (all of its files, which belong together) stays LibreEcho's,
#       without stable's changes to it.
# Any other conflict, or a result other than TREE, stops the build: a new pin or release needs a look.
set -euo pipefail
SRC=$1 OURS=$2
STABLE_REPO=https://git.kernel.org/pub/scm/linux/kernel/git/stable/linux.git
BASE=dc5c83b7f5f83ea99aea5c771b1ec77458263a15   # v6.1.178
THEIRS=bba45698ca6fbf59c8640ade52f99d6085ef2b71 # v6.1.196
TREE=dc00687cae76ef795c8e77cac9d7057a17a13f2e   # the merged tree for LibreEcho's pinned commit
HCI=include/net/bluetooth/hci.h
CONFLICTS="$HCI
sound/soc/codecs/tlv320aic32x4.c"

git_() { git -C "$SRC" "$@"; }
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
export GIT_INDEX_FILE=$tmp/index

if ! { git_ cat-file -e "$BASE^{commit}" && git_ cat-file -e "$THEIRS^{commit}"; } 2>/dev/null; then
	git_ fetch -q --depth 1 "$STABLE_REPO" "$BASE" "$THEIRS"
fi

# merge-tree ends with 1 when there are conflicts; its first line is the tree, then the files in conflict.
rc=0
git_ merge-tree --write-tree --name-only --no-messages --merge-base="$BASE" "$OURS" "$THEIRS" > "$tmp/merge" || rc=$?
[ "$rc" = 1 ] || { echo "git merge-tree ended with $rc, expected the two known conflicts" >&2; exit 1; }
found=$(tail -n +2 "$tmp/merge")
[ "$found" = "$CONFLICTS" ] || { printf 'conflicts other than the known ones:\n%s\n' "$found" >&2; exit 1; }
git_ read-tree "$(head -n 1 "$tmp/merge")"

git_ ls-tree -r "$OURS" -- sound/soc/codecs | grep '/tlv320aic32x4' | git_ update-index --index-info

git_ show "$BASE:$HCI" > "$tmp/base.h"
git_ show "$OURS:$HCI" > "$tmp/ours.h"
git_ show "$THEIRS:$HCI" > "$tmp/theirs.h"
git_ merge-file -q --union "$tmp/ours.h" "$tmp/base.h" "$tmp/theirs.h"
blob=$(git_ hash-object -w "$tmp/ours.h")
git_ update-index --cacheinfo "100644,$blob,$HCI"

tree=$(git_ write-tree)
[ "$tree" = "$TREE" ] || { echo "the merged tree is $tree, not $TREE" >&2; exit 1; }
# Fixed names and date, so the commit and the source tarball made from it do not change between runs.
date=$(git_ log -1 --format=%cI "$THEIRS")
GIT_AUTHOR_NAME=build GIT_AUTHOR_EMAIL=build@localhost GIT_AUTHOR_DATE=$date \
GIT_COMMITTER_NAME=build GIT_COMMITTER_EMAIL=build@localhost GIT_COMMITTER_DATE=$date \
	git_ commit-tree "$tree" -p "$OURS" -p "$THEIRS" -m "Merge Linux 6.1.196"
