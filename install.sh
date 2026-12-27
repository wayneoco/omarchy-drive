#!/usr/bin/env bash
# Install for the current Omarchy user. No sudo, package changes or file transfers.
set -euo pipefail
umask 077

fail() { printf 'Drive: %s\n' "$*" >&2; exit 1; }
usage() { echo 'Usage: ./install.sh [--check]'; }
[[ $# -le 1 ]] || { usage; exit 2; }
case ${1:-} in
  --check) check_only=true ;;
  '') check_only=false ;;
  -h|--help) usage; exit 0 ;;
  *) usage; exit 2 ;;
esac

(( EUID != 0 )) || fail 'Run as your desktop user, without sudo.'
cd -- "$(dirname -- "${BASH_SOURCE[0]}")"
plugin=community.omarchy-drive
target="$HOME/.config/omarchy/plugins/$plugin"
units="$HOME/.config/systemd/user"
state="$HOME/.local/state/omarchy-drive"

lock_drive() {
  flock -n 9 || fail 'A Drive transfer is running. Wait for it to finish, then retry.'
}

check_state() {
  jq -e '(.jobs | type == "array") and (.active | not)' "$state/state.json" >/dev/null ||
    fail 'Drive state is invalid or reports an interrupted transfer. Review it before updating.'
}

# Probe without creating files. Release the lock before any interactive setup.
check_idle() (
  if [[ -e $state/lock ]]; then
    exec 9<"$state/lock"
    lock_drive
  fi
  if [[ -e $state/state.json ]]; then check_state; fi
)

printf 'Checking dependencies…\n'
for cmd in pacman vercmp omarchy omarchy-shell rclone notify-send systemctl systemd-run flock jq; do
  command -v "$cmd" >/dev/null || fail "Missing command: $cmd. See Requirements in README.md."
done
check_idle
pacman -Q omarchy quickshell qt6-declarative python python-gobject gtk3 rclone systemd libnotify ||
  fail 'Install the missing packages listed above, then try again.'
/usr/bin/python3 -B - <<'PY'
import sys
if sys.version_info < (3, 9):
    sys.exit('Drive requires Python 3.9 or later.')
import gi
gi.require_version('Gtk', '3.0')
PY
rclone_info=$(rclone version)
version=${rclone_info%%$'\n'*}
[[ $(vercmp "${version#rclone v}" 1.68.0) -ge 0 ]] || fail 'rclone 1.68.0 or later is required.'
manager=$(systemctl --user show --property=Version --value) || fail 'No systemd user session. Run from your Omarchy desktop.'
[[ $(vercmp "$manager" 254) -ge 0 ]] || fail 'systemd 254 or later is required.'
omarchy plugin validate "$PWD/$plugin"

# A previous plugin ID may share both the timer and the private mapping database.
for worker in "$HOME"/.config/omarchy/plugins/*/drive.py; do
  if [[ -f $worker && $worker != "$target/drive.py" ]] && grep -Fq 'omarchy-drive.timer' "$worker"; then
    fail "Another Drive installation exists at ${worker%/*}. Do not run two copies against the same mappings."
  fi
done
if [[ -e $target || -L $target ]]; then
  [[ ! -L $target && -f $target/manifest.json && -f $target/drive.py ]] || fail "Unexpected plugin directory: $target"
  jq -e --arg id "$plugin" '.id == $id' "$target/manifest.json" >/dev/null || fail 'Installed plugin ID does not match.'
  [[ ! -e $target/.git ]] || fail 'The installed plugin is Git-managed. Update it through its checkout instead.'
fi
for unit in omarchy-drive.service omarchy-drive.timer; do
  if [[ -L $units/$unit ]] || { [[ -e $units/$unit ]] && ! cmp -s "$unit" "$units/$unit"; }; then
    fail "Existing $units/$unit differs from this release. Review it before installing."
  fi
done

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

mkdir -p "$state"
# init takes the worker lock itself. Never reinitialize an existing mapping database.
if [[ ! -e $state/state.json ]]; then
  /usr/bin/python3 -B "$plugin/drive.py" init
  [[ -f $state/state.json ]] || fail 'Initialization did not finish. Retry when Drive is idle.'
fi
# A transfer may have started during setup. Keep the worker lock through deployment.
exec 9>>"$state/lock"
lock_drive
check_state
mkdir -p "${target%/*}" "$units"

stage=$(mktemp -d "$HOME/.config/omarchy/.drive-install.XXXXXXXX")
trap 'rm -rf -- "$stage"' EXIT
mkdir -p "$stage/$plugin/i18n"
cp "$plugin"/{manifest.json,*.py,*.qml,*.css} "$stage/$plugin/"
cp "$plugin"/i18n/*.json "$stage/$plugin/i18n/"
omarchy plugin validate "$stage/$plugin"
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
cp omarchy-drive.service omarchy-drive.timer "$units/"
systemctl --user daemon-reload
flock -u 9

omarchy-shell shell reloadPlugins
# Registration can lag behind reloadPlugins on a fresh install.
for attempt in {1..10}; do
  if omarchy plugin list | awk -v id="$plugin" '$1 == id { found=1 } END { exit !found }'; then
    omarchy bar put "$plugin" --section right
    echo 'Drive installed. Click the Drive icon on the bar to get started.'
    exit 0
  fi
  sleep 0.2
done
fail "Files installed but the shell did not register Drive. Run omarchy restart shell, then omarchy bar put $plugin --section right."
