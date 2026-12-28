#!/usr/bin/env bash
# Validate only committed files, including modes and relative paths in source releases.
set -euo pipefail
cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.."
archive=$(mktemp -d)
trap 'rm -rf -- "$archive"' EXIT
git archive --format=tar HEAD | tar -xf - -C "$archive"
cd -- "$archive"
for script in install.sh uninstall.sh folio.sh folio/omarchy-drive/link tests/*.sh; do
  [[ -x $script ]] || { echo "Missing executable: $script" >&2; exit 1; }
done
ruby tests/docs.rb
./tests/install.sh --portable
