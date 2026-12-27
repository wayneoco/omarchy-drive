#!/usr/bin/env bash
# Use Qt Quick Test offscreen. The fixture modules never start a process.
set -euo pipefail
cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.."
runner=${QMLTESTRUNNER:-/usr/lib/qt6/bin/qmltestrunner}
if [[ ! -x $runner ]]; then
  echo 'Qt 6 qmltestrunner not found. Set QMLTESTRUNNER to its absolute path.' >&2
  exit 1
fi
sandbox=$(mktemp -d)
trap 'rm -rf -- "$sandbox"' EXIT
env -i HOME="$sandbox" XDG_RUNTIME_DIR="$sandbox" PATH="$PATH" LANG=C.UTF-8 \
  QT_QPA_PLATFORM=offscreen QT_QUICK_BACKEND=software QT_QUICK_CONTROLS_STYLE=Basic \
  "$runner" -import "$PWD/tests/ui/fixtures" -input "$PWD/tests/ui" "$@"
