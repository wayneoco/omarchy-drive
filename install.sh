#!/usr/bin/env bash
# Install for the current Omarchy user. No sudo, package changes or file transfers.
set -euo pipefail
umask 077

usage() { echo 'Usage: ./install.sh [--check | --doctor]'; }
[[ $# -le 1 ]] || { usage; exit 2; }
case ${1:-} in
  --check) check_only=true ;;
  --doctor) check_only=false ;;
  '') check_only=false ;;
  -h|--help) usage; exit 0 ;;
  *) usage; exit 2 ;;
esac

cd -- "$(dirname -- "${BASH_SOURCE[0]}")"
source ./lib/installation.sh

# Only the release packager fills this literal. A checkout must never select
# a pre-existing binary or switch modes based on environment variables.
readonly bundle_sha256=''
packages=(omarchy quickshell qt6-declarative rclone systemd libnotify)
if [[ -z $bundle_sha256 ]]; then packages+=(go); fi

verify_worker() {
  local digest
  [[ -f $1 && ! -L $1 && -x $1 ]] || return 1
  digest=$(sha256sum < "$1") || return 1
  [[ ${digest%% *} == "$bundle_sha256" ]]
}

bundle_supported() {
  [[ $(uname -s) == Linux && $(uname -m) == x86_64 ]]
}

if [[ ${1:-} == --doctor ]]; then
  source ./lib/doctor.sh
  doctor 2>/dev/null
  exit 0
fi

printf 'Checking dependencies…\n'
for cmd in pacman vercmp omarchy omarchy-shell qs rclone notify-send systemctl systemd-run flock jq; do
  command -v "$cmd" >/dev/null || fail "Missing command: $cmd. See Requirements in README.md."
done
check_idle
pacman -Q "${packages[@]}" || fail 'Install the missing packages listed above, then try again.'
if [[ -n $bundle_sha256 ]]; then
  bundle_supported || fail 'This bundle requires Linux x86-64. Use the source archive instead.'
  verify_worker bin/drive || fail 'Bundled worker missing or damaged. Get a fresh verified release.'
else
  # Check the installed compiler without downloading a different toolchain.
  export GOTOOLCHAIN=local
  go_version=$(go env GOVERSION) || fail 'Go 1.23 or later is required for source installs.'
  [[ $(vercmp "${go_version#go}" 1.23) -ge 0 ]] || fail 'Go 1.23 or later is required.'
fi
# Match checkRcloneEnv before running rclone or changing any installed files.
for key in "${!RCLONE_@}"; do
  [[ -n ${!key} ]] || continue
  case $key in
    RCLONE_CONFIG|RCLONE_CONFIG_PASS|RCLONE_PASSWORD_COMMAND|RCLONE_BWLIMIT) ;;
    *) fail 'Drive requires file-based rclone settings. Remove unsupported RCLONE_ overrides before retrying.' ;;
  esac
done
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
# Keep all renames within the destination mount, even for bind-mounted plugins.
stage=$(mktemp -d "${target%/*}/.drive-install.XXXXXXXX")
source ./lib/deployment.sh
trap finish_install EXIT
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 143' TERM
mkdir -p "$stage/$plugin"/{i18n,ui}
cp "$plugin"/{manifest.json,*.qml} "$stage/$plugin/"
cp "$plugin"/ui/*.qml "$stage/$plugin/ui/"
cp "$plugin"/i18n/*.json "$stage/$plugin/i18n/"
if [[ -n $bundle_sha256 ]]; then
  install -m 755 bin/drive "$stage/$plugin/drive"
  verify_worker "$stage/$plugin/drive" || fail 'Staged worker checksum mismatch.'
else
  go build -trimpath -buildvcs=false -o "$stage/$plugin/drive" ./cmd/drive
  [[ -x $stage/$plugin/drive ]] || fail 'Build did not produce an executable Drive worker.'
fi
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
# Reuse the candidate's strict decoder. RPC errors are JSON values, not
# process failures. Do not print mapping contents or invoke a transfer.
"$stage/$plugin/drive" rpc state | jq -e '(.jobs | type == "array") and (has("error") | not)' >/dev/null ||
  fail 'This version cannot read the saved mappings. Keep your current installation and review the state.'
deploy_files
flock -u 9
exec 9>&-

# Once systemd has accepted the files a timer may start using them. Do not
# undo deployment if an independent shell registration step fails later.
omarchy-shell shell reloadPlugins || fail 'Files installed but the shell could not reload plugins. Run omarchy restart shell, then retry bar registration.'
# Registration can lag behind reloadPlugins on a fresh install.
for _ in {1..10}; do
  if omarchy plugin list | awk -v id="$plugin" '$1 == id { found=1 } END { exit !found }'; then
    omarchy bar put "$plugin" --section right ||
      fail "Files installed but bar registration failed. Retry omarchy bar put $plugin --section right."
    echo 'Drive installed. Click the Drive icon on the bar to get started.'
    exit 0
  fi
  sleep 0.2
done
fail "Files installed but the shell did not register Drive. Run omarchy restart shell, then omarchy bar put $plugin --section right."
