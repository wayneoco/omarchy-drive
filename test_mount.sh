#!/usr/bin/env bash
# Opt-in Linux integration test. Only use a private file-based local alias.
set -euo pipefail
umask 077
cd -- "$(dirname -- "${BASH_SOURCE[0]}")"
[[ ${1:-} == --local-alias && $# == 1 ]] || { echo 'Usage: ./test_mount.sh --local-alias' >&2; exit 2; }
[[ -c /dev/fuse && $EUID != 0 ]] || exit 1
systemctl --user show --property=Version --value >/dev/null
sandbox=$(mktemp -d /tmp/drive-mount.XXXXXXXX)
cleanup() {
  if [[ ! -r /proc/self/mountinfo ]] || grep -Fq "$sandbox/" /proc/self/mountinfo; then
    echo "Mount still present. Inspect $sandbox before removing anything." >&2
    return 1
  fi
  rm -rf -- "$sandbox"
}
trap cleanup EXIT
go build -o "$sandbox/drive" ./cmd/drive
export HOME="$sandbox/home" XDG_CONFIG_HOME="$sandbox/settings" XDG_CACHE_HOME="$sandbox/cache"
while IFS= read -r key; do unset "$key"; done < <(compgen -A variable RCLONE_ || true)
mkdir -p "$XDG_CONFIG_HOME/rclone" "$HOME" "$sandbox/source"
printf '[Test Drive]\ntype = alias\nremote = %s/source\n' "$sandbox" > "$XDG_CONFIG_HOME/rclone/rclone.conf"
printf 'test data\n' > "$sandbox/source/sample.txt"
account='{"name":"Test Drive","type":"alias"}'
path="$HOME/Cloud/Test Drive"
worker="$sandbox/drive"
rpc() { "$worker" rpc "$@"; }
"$worker" init
rpc mount "$account" '' | jq -e '. == null'
token=$(rpc mounts | jq -er '.[0] | select(.status == "mounted" and .type == "alias") | .token')
mountpoint -q "$path"
cmp "$sandbox/source/sample.txt" "$path/sample.txt"
if touch "$path/write" 2>/dev/null; then exit 1; fi
[[ ! -e $sandbox/source/write ]]
rpc open-mount "$path" "$token" | jq -e 'endswith("/Cloud/Test%20Drive")'
rpc unmount "$path" stale | jq -e '.error'
exec 7<"$path/sample.txt"
rpc unmount "$path" "$token" | jq -e '.error'
exec 7<&-
if ./uninstall.sh --check > "$sandbox/check" 2>&1; then exit 1; fi
grep -q 'Unmount Drive accounts' "$sandbox/check"
# A renamed parent, missing remote and damaged state must not strand a mount.
mv "$HOME/Cloud" "$HOME/Moved"
printf 'bad json\n' > "$HOME/.local/state/omarchy-drive/state.json"
export RCLONE_CONFIG=/dev/null
rpc mounts | jq -e '.[0] | .status == "mounted" and .type == "alias" and .problem != ""'
rpc unmount "$path" "$token" | jq -e '.error'
rpc unmount "$HOME/Moved/Test Drive" "$token" | jq -e '. == null'
[[ ! -e $HOME/Moved/Test\ Drive/sample.txt && -f $sandbox/source/sample.txt ]]
echo 'Read-only FUSE mount checks passed.'
