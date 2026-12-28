#!/usr/bin/env bash
# Opt-in Linux integration test. Only use a private file-based local alias.
set -euo pipefail
umask 077
cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.."
[[ ${1:-} == --local-alias && $# == 1 ]] || { echo 'Usage: ./tests/mount.sh --local-alias' >&2; exit 2; }
[[ -c /dev/fuse && $EUID != 0 ]] || exit 1
systemctl --user show --property=Version --value >/dev/null
sandbox=$(mktemp -d /tmp/drive-mount.XXXXXXXX)
cleanup() {
  if [[ ! -r /proc/self/mountinfo ]] || grep -Fq "$sandbox/" /proc/self/mountinfo || [[ -e $sandbox/retain ]]; then
    echo "Check mounts and cached writes in $sandbox before removing anything." >&2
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

# Replace the damaged fixture state, not the user's data. Never discard a
# writable fixture while a mount or recovery obligation may still exist.
unset RCLONE_CONFIG
mv "$HOME/.local/state/omarchy-drive/state.json" "$sandbox/broken.json"
"$worker" init
touch "$sandbox/retain"
# Limit only the fixture worker's file writes, not the desktop or filesystem.
# Neither failed first attempt may strand the account or start a service.
state="$HOME/.local/state/omarchy-drive"
for attempt in 1 2; do
  (trap '' XFSZ; ulimit -f 0; rpc mount-write "$account" '' 4 1) | jq -e '.error | contains("Could not save the initial writable session")' >/dev/null
  rpc mounts | jq -e '.[0] | .status == "available" and .recovery == false' >/dev/null
  [[ -d $state/write-cache && -z $(ls -A "$state/write-cache") ]]
  if compgen -G "$state/.write-cache-init-*" >/dev/null; then exit 1; fi
  echo "Writable initialization failure $attempt left the account available."
done
rpc mount-write "$account" '' 4 1 | jq -e '. == null'
token=$(rpc mounts | jq -er '.[0] | select(.writable and .problem == "" and .cacheMax == 4 and .reserve == 1) | .token')
mountpoint -q "$path"
if ./uninstall.sh --check > "$sandbox/check" 2>&1; then exit 1; fi
grep -q 'Unmount Drive accounts' "$sandbox/check"
printf 'pending edit\n' > "$path/edit.txt"
rpc mounts | jq -e '.[0].pending > 0'
rpc unmount "$path" "$token" | jq -e '.error | contains("pending")'
# Simulate an external detach before write-back. Never do this on a real mount.
fusermount3 -u -- "$path"
[[ ! -e $sandbox/source/edit.txt ]]
rpc mounts | jq -e '.[0].recovery'
# Exercise the actual disk marker, not just an active kernel mount. No
# deployment or removal commands are allowed in this real FUSE fixture.
for script in ./install.sh ./uninstall.sh; do
  if "$script" --check > "$sandbox/check" 2>&1; then exit 1; fi
  grep -q 'Writable recovery pending' "$sandbox/check"
done
rpc mount-write "$account" '' 4 1 | jq -e '.error'
rpc recover-mount "$account" stale 4 1 | jq -e '.error'
config="$XDG_CONFIG_HOME/rclone/rclone.conf"
cp "$config" "$sandbox/original"
printf '[Test Drive]\ntype = alias\nremote = %s/other\n' "$sandbox" > "$config"
rpc recover-mount "$account" "$token" 4 1 | jq -e '.error | contains("configuration changed")'
cp "$sandbox/original" "$config"
rpc recover-mount "$account" "$token" 4 1 | jq -e '. == null'
new=$(rpc mounts | jq -er '.[0] | select(.writable) | .token')
[[ $new != "$token" ]]
rpc unmount "$path" "$token" | jq -e '.error'
for ((i=0; i<30; i++)); do
  if [[ -f $sandbox/source/edit.txt ]] && rpc mounts | jq -e '.[0] | .pending == 0 and .uploading == 0 and .problem == ""'; then break; fi
  sleep 1
done
cmp "$sandbox/source/edit.txt" <(printf 'pending edit\n')
rpc unmount "$path" "$new" | jq -e '. == null'
rpc mounts | jq -e '.[0] | .status == "available" and .recovery == false and .cacheMax == 4'
./uninstall.sh --check > "$sandbox/check" 2>&1
rm "$sandbox/retain"
echo 'Writable FUSE mount and cached edit recovery checks passed.'
