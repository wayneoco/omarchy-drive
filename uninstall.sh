#!/usr/bin/env bash
# Remove only the desktop integration. Keep sync state, version history and files.
set -euo pipefail
umask 077

usage() { echo 'Usage: ./uninstall.sh [--check | --yes]'; }
[[ $# -le 1 ]] || { usage; exit 2; }
case ${1:-} in
  --check|--yes|'') mode=${1:-} ;;
  -h|--help) usage; exit 0 ;;
  *) usage; exit 2 ;;
esac

cd -- "$(dirname -- "${BASH_SOURCE[0]}")"
source ./lib/installation.sh
for cmd in omarchy systemctl flock jq; do
  command -v "$cmd" >/dev/null || fail "Missing command: $cmd"
done
check_idle
check_installation

if [[ ! -d $target && ! -e $units/omarchy-drive.timer && ! -e $units/omarchy-drive.service ]]; then
  echo 'Drive is not installed. Nothing to remove.'
  exit 0
fi

printf 'Remove the Drive widget and user scheduling units.\n'
printf 'Keep local and remote files, rclone configuration, and all data in %s.\n' "$state"
if [[ $mode == --check ]]; then
  echo 'Checks passed. No changes made.'
  exit 0
fi
if [[ $mode != --yes ]]; then
  [[ -t 0 ]] || fail 'Confirmation required. Run interactively or pass --yes.'
  read -r -p 'Uninstall Drive? [y/N] ' answer
  [[ $answer == [yY] ]] || { echo 'Cancelled.'; exit 0; }
fi

# A job may have started while the confirmation prompt was open.
mkdir -p "$state"
exec 9>>"$state/lock"
lock_drive
if [[ -e $state/state.json ]]; then check_state; fi
check_installation

if [[ -f $units/omarchy-drive.timer ]]; then
  systemctl --user disable --now omarchy-drive.timer
fi
if [[ -d $target ]]; then
  omarchy plugin remove "$plugin" --yes
fi
rm -f -- "$units/omarchy-drive.timer" "$units/omarchy-drive.service"
systemctl --user daemon-reload
echo 'Drive uninstalled. Your files and sync settings were preserved.'
