#!/usr/bin/env bash
# Install for the current Omarchy user. No sudo, package changes or file transfers.
set -euo pipefail
umask 077

usage() { echo 'Usage: ./install.sh [--check]'; }
[[ $# -le 1 ]] || { usage; exit 2; }
case ${1:-} in
  --check) check_only=true ;;
  '') check_only=false ;;
  -h|--help) usage; exit 0 ;;
  *) usage; exit 2 ;;
esac

cd -- "$(dirname -- "${BASH_SOURCE[0]}")"
source ./lib/installation.sh

printf 'Checking dependencies…\n'
for cmd in pacman vercmp omarchy omarchy-shell qs go rclone notify-send systemctl systemd-run flock jq; do
  command -v "$cmd" >/dev/null || fail "Missing command: $cmd. See Requirements in README.md."
done
check_idle
pacman -Q omarchy quickshell qt6-declarative go rclone systemd libnotify ||
  fail 'Install the missing packages listed above, then try again.'
# Check the installed compiler without downloading a different toolchain.
export GOTOOLCHAIN=local
go_version=$(go env GOVERSION)
[[ $(vercmp "${go_version#go}" 1.23) -ge 0 ]] || fail 'Go 1.23 or later is required.'
rclone_info=$(rclone version)
version=${rclone_info%%$'\n'*}
[[ $(vercmp "${version#rclone v}" 1.76.0) -ge 0 ]] || fail 'rclone 1.76.0 or later is required for safe version recovery.'
manager=$(systemctl --user show --property=Version --value) || fail 'No systemd user session. Run from your Omarchy desktop.'
[[ $(vercmp "$manager" 254) -ge 0 ]] || fail 'systemd 254 or later is required.'
omarchy plugin validate "$PWD/$plugin"

check_installation

remote_count() { rclone listremotes --json | jq -e 'length'; }
remotes=$(remote_count)
if [[ $remotes == 0 ]]; then
  if ! $check_only && [[ -t 0 ]]; then
    read -r -p 'No rclone remotes found. Open rclone config now? [y/N] ' answer
    if [[ $answer == [yY] ]]; then rclone config; remotes=$(remote_count); fi
  fi
  (( remotes > 0 )) || fail 'Run rclone config to create a named remote, then try again.'
fi
if $check_only; then
  check_idle
  echo 'Checks passed. Run ./install.sh to install or update Drive.'
  exit 0
fi

mkdir -p "${target%/*}"
stage=$(mktemp -d "$HOME/.config/omarchy/.drive-install.XXXXXXXX")
trap 'rm -rf -- "$stage"' EXIT
mkdir -p "$stage/$plugin"/{i18n,ui}
cp "$plugin"/{manifest.json,*.qml} "$stage/$plugin/"
cp "$plugin"/ui/*.qml "$stage/$plugin/ui/"
cp "$plugin"/i18n/*.json "$stage/$plugin/i18n/"
go build -trimpath -buildvcs=false -o "$stage/$plugin/drive" ./cmd/drive
[[ -x $stage/$plugin/drive ]] || fail 'Build did not produce an executable Drive worker.'
omarchy plugin validate "$stage/$plugin"

mkdir -p "$state"
# init takes the worker lock itself. Never reinitialize an existing mapping database.
if [[ ! -e $state/state.json ]]; then
  "$stage/$plugin/drive" init
  [[ -f $state/state.json ]] || fail 'Initialization did not finish. Retry when Drive is idle.'
fi
# A transfer may have started during setup. Keep the worker lock through deployment.
exec 9>>"$state/lock"
lock_drive
check_state
check_installation
mkdir -p "$units"

backup=''
if [[ -d $target ]]; then
  backup=$(mktemp -d "$state/before-update.XXXXXXXX")
  mv -- "$target" "$backup/$plugin"
  echo "Previous plugin saved in $backup"
fi
if ! mv -- "$stage/$plugin" "$target"; then
  if [[ -n ${backup:-} ]]; then mv -- "$backup/$plugin" "$target"; fi
  fail 'Unable to install the plugin.'
fi
cp systemd/omarchy-drive.service systemd/omarchy-drive.timer "$units/"
systemctl --user daemon-reload
flock -u 9

omarchy-shell shell reloadPlugins
# Registration can lag behind reloadPlugins on a fresh install.
for _ in {1..10}; do
  if omarchy plugin list | awk -v id="$plugin" '$1 == id { found=1 } END { exit !found }'; then
    omarchy bar put "$plugin" --section right
    echo 'Drive installed. Click the Drive icon on the bar to get started.'
    exit 0
  fi
  sleep 0.2
done
fail "Files installed but the shell did not register Drive. Run omarchy restart shell, then omarchy bar put $plugin --section right."
