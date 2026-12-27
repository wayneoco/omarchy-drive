# shellcheck shell=bash
# Shared by install.sh and uninstall.sh, both run from the repository root.
fail() { printf 'Drive: %s\n' "$*" >&2; exit 1; }

(( EUID != 0 )) || fail 'Run as your desktop user, without sudo.'
plugin=community.omarchy-drive
target="$HOME/.config/omarchy/plugins/$plugin"
units="$HOME/.config/systemd/user"
state="$HOME/.local/state/omarchy-drive"

lock_drive() {
  flock -n 9 || fail 'A Drive transfer is running. Wait for it to finish, then retry.'
}

check_state() {
  jq -e '(.jobs | type == "array") and (.active == null or .active == "") and
    (.active_id == null or .active_id == "") and .active_run == null' "$state/state.json" >/dev/null ||
    fail 'Drive state is invalid or reports an interrupted transfer. Review it before continuing.'
}

# Probe without creating files. Release the lock before interactive prompts.
check_idle() (
  if [[ -e $state/lock ]]; then
    exec 9<"$state/lock"
    lock_drive
  fi
  if [[ -e $state/state.json ]]; then check_state; fi
)

# The only other service shipped under this plugin ID. Compare every byte.
previous_service() {
  cmp -s - "$1" <<'UNIT'
[Unit]
Description=Run due Omarchy Drive folder transfers

[Service]
Type=oneshot
ExecStart=/usr/bin/python3 -B %h/.config/omarchy/plugins/community.omarchy-drive/drive.py due
UMask=0077
UNIT
}

# A detached mount can still own unuploaded edits. Preflight must work even
# without a worker (source --check, legacy installs or a missing plugin).
# Inspect only private session markers; never run an installed binary, walk
# the cached user files, or infer a clean shutdown from an absent mount.
private_cache_dir() {
  [[ -d $1 && ! -L $1 && -O $1 && -r $1 && -x $1 && $(stat -c %a -- "$1" 2>/dev/null) =~ ^[0-7]*00$ ]]
}

check_write_sessions() (
  local root="$state/write-cache" dir marker key
  local problem='Cannot verify writable sessions. Preserve the cache and check Mounts before updating or removing Drive.'
  [[ -e $root || -L $root ]] || return 0
  private_cache_dir "$root" || fail "$problem"
  unset GLOBIGNORE
  shopt -s nullglob dotglob
  for dir in "$root"/*; do
    private_cache_dir "$dir" || fail "$problem"
    marker="$dir/session.json"
    [[ -f $marker && ! -L $marker && -O $marker && -r $marker ]] || fail "$problem"
    # Only an explicit empty token in a complete, matching marker is clean.
    # Keep these fields aligned with readSession in cmd/drive/writecache.go.
    key=$(jq -eRsj '
      def limit: type == "number" and . >= 1 and . <= 1024 and floor == .;
      def printable: type == "string" and length > 0 and (test("[^\\p{L}\\p{M}\\p{N}\\p{P}\\p{S} ]") | not);
      # Go integer fields reject decimals and exponents even when jq rounds them.
      select(([scan("\"(?:cacheMax|reserve)\"\\s*:\\s*[0-9]+\\s*[,}]")] | length) == 2) |
      fromjson |
      select(keys == ["binding","cacheMax","config","name","reserve","token","type"]) |
      select((.name | printable and utf8bytelength <= 255 and (test("^[. -]| $|[:,/\\\\]") | not)) and
             (.type | printable) and (.config | startswith("/")) and
             (.binding | test("^[a-f0-9]{64}\\z")) and (.cacheMax | limit) and (.reserve | limit) and
             (.token | type == "string")) | .name' "$marker" 2>/dev/null | sha256sum) || fail "$problem"
    [[ ${dir##*/} == "${key%% *}" ]] || fail "$problem"
    # Stream the field so a second token cannot hide a pending one.
    jq --stream -es '[.[] | select(.[0] == ["token"] and length == 2) | .[1]] == [""]' "$marker" >/dev/null 2>&1 ||
      fail 'Writable recovery pending. Preserve the cache and use Mounts → Recover before updating or removing Drive.'
  done
)

check_installation() {
  local worker unit
  # Called again under the worker lock immediately before replacing files.
  [[ -r /proc/self/mountinfo ]] || fail 'Cannot verify mounted filesystems.'
  if grep -Eq " - fuse[.]rclone omarchy-drive-(mount|write)-${EUID}-[0-9a-f]{32} " /proc/self/mountinfo; then
    fail 'Unmount Drive accounts from the Mounts dialog before updating or removing Drive.'
  else
    [[ $? == 1 ]] || fail 'Cannot verify mounted filesystems.'
  fi
  check_write_sessions
  # A previous plugin ID may share the timer and private mapping database.
  for worker in "$HOME"/.config/omarchy/plugins/*/{drive,drive.py}; do
    if [[ -f $worker && ${worker%/*} != "$target" ]] && LC_ALL=C grep -aFq 'omarchy-drive.timer' "$worker"; then
      fail "Another Drive installation exists at ${worker%/*}. Do not run two copies against the same mappings."
    fi
  done
  if [[ -e $target || -L $target ]]; then
    [[ ! -L $target && -f $target/manifest.json && ( -f $target/drive || -f $target/drive.py ) ]] || fail "Unexpected plugin directory: $target"
    jq -e --arg id "$plugin" '.id == $id' "$target/manifest.json" >/dev/null || fail 'Installed plugin ID does not match.'
    [[ ! -e $target/.git && ! -L $target/.git ]] || fail 'The installed plugin is Git-managed. Manage it through its checkout instead.'
  fi
  for unit in omarchy-drive.service omarchy-drive.timer; do
    [[ ! -e $units/$unit && ! -L $units/$unit ]] && continue
    if [[ -f $units/$unit && ! -L $units/$unit ]]; then
      cmp -s "systemd/$unit" "$units/$unit" && continue
      if [[ $unit == omarchy-drive.service ]] && previous_service "$units/$unit"; then continue; fi
    fi
    fail "Existing $units/$unit differs from this release. Review it before continuing."
  done
}
