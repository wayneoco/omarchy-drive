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

check_installation() {
  local worker unit
  # Called again under the worker lock immediately before replacing files.
  [[ -r /proc/self/mountinfo ]] || fail 'Cannot verify mounted filesystems.'
  if grep -Eq " - fuse[.]rclone omarchy-drive-(mount|write)-${EUID}-[0-9a-f]{32} " /proc/self/mountinfo; then
    fail 'Unmount Drive accounts from the Mounts dialog before updating or removing Drive.'
  else
    [[ $? == 1 ]] || fail 'Cannot verify mounted filesystems.'
  fi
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
