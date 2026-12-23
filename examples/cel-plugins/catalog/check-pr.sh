#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Run at the root of a clean checkout of the standalone catalog's trusted base.
set -euo pipefail

head=$(git rev-parse --verify --end-of-options "${1:?provide the fetched PR head SHA}^{commit}")
path=$(git diff --name-only --no-renames HEAD "$head")
if [[ ! $path =~ ^providers/[a-z0-9-]+\.json$ ]] ||
   [[ $(git ls-tree "$head" -- "$path") != "100644 blob "* ]]; then
    echo "expected one regular provider manifest in a release PR" >&2
    exit 1
fi

# Read one blob as data. Never check out the contributor's tree.
directory=$(mktemp -d)
candidate=$directory/${path##*/}
trap 'rm -f "$candidate" && rmdir "$directory"' EXIT
git cat-file blob "$head:$path" > "$candidate"
python3 -I catalog.py check-update "$candidate"
