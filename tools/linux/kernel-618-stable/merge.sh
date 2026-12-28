#!/bin/bash
# merge.sh SRC COMMIT — Linux 6.18.71 (kernel.org stable) on top of LibreEcho's tree, for
# build-kernel-61.sh --linux-618.
#
# SRC is a git repository that has COMMIT, LibreEcho's pinned commit. It fetches the stable tree's own
# two releases by commit id, LibreEcho's base (6.18.65) and the new one, and merges what lies between
# into COMMIT. It prints the id of the result, a commit that is the same on every run; the work tree and
# the index of SRC are left alone. It needs git 2.40 or later (git merge-tree --merge-base).
#
# The merge has no conflicts. A conflict, or a result other than TREE, stops the build: a new pin or
# release needs a look.
set -euo pipefail
SRC=$1 OURS=$2
# kernel.org, and its mirror on GitHub for when it cannot be reached; the commit ids are what is trusted.
STABLE_REPOS="https://git.kernel.org/pub/scm/linux/kernel/git/stable/linux.git
https://github.com/gregkh/linux"
BASE=4700e3adf3b24b39dd4929e9c6d62811ba3ccea8   # v6.18.65
THEIRS=68322516d3972657bbf338e17fd1dcad276aa2ad # v6.18.71
TREE=42764aafebddfa016ce9666895a585459226bbaf   # the merged tree for LibreEcho's pinned commit

git_() { git -C "$SRC" "$@"; }
have() { git_ cat-file -e "$BASE^{commit}" 2>/dev/null && git_ cat-file -e "$THEIRS^{commit}" 2>/dev/null; }

for repo in $STABLE_REPOS; do
	have && break
	git_ fetch -q --depth 1 "$repo" "$BASE" "$THEIRS" >&2 || echo "could not fetch from $repo" >&2
done
have || { echo "Linux 6.18.65 and 6.18.71 could not be fetched" >&2; exit 1; }

# merge-tree ends with 1 when there are conflicts; its first line is the tree.
tree=$(git_ merge-tree --write-tree --name-only --no-messages --merge-base="$BASE" "$OURS" "$THEIRS") ||
	{ printf 'git merge-tree found conflicts:\n%s\n' "$(tail -n +2 <<<"$tree")" >&2; exit 1; }
[ "$tree" = "$TREE" ] || { echo "the merged tree is $tree, not $TREE" >&2; exit 1; }
# Fixed names and date, so the commit and the source tarball made from it do not change between runs.
date=$(git_ log -1 --format=%cI "$THEIRS")
GIT_AUTHOR_NAME=build GIT_AUTHOR_EMAIL=build@localhost GIT_AUTHOR_DATE=$date \
GIT_COMMITTER_NAME=build GIT_COMMITTER_EMAIL=build@localhost GIT_COMMITTER_DATE=$date \
	git_ commit-tree "$tree" -p "$OURS" -p "$THEIRS" -m "Merge Linux 6.18.71"
