# shellcheck shell=bash
# Sourced only for --doctor. Report fixed text, never raw command output.
# The caller suppresses probe stderr, which can contain private paths.
: "${target:?}" "${units:?}" "${plugin:?}"

doctor_line() {
  case $1 in
    FAIL) failures=$((failures + 1)) ;;
    WARN) warnings=$((warnings + 1)) ;;
  esac
  printf '[%s] %s\n' "$1" "$2"
}

# Filter version text before comparing it; do not print even a malformed value.
doctor_version() {
  local comparison
  [[ $1 =~ ^[0-9]+(\.[0-9]+)*$ ]] || return 1
  comparison=$(vercmp "$1" "$2") || return 1
  [[ $comparison == 0 || $comparison == 1 ]]
}

doctor_dependencies() {
  local command go_info rclone_info manager
  for command in pacman vercmp jq timeout flock omarchy omarchy-shell qs notify-send systemctl systemd-run; do
    if ! command -v "$command" >/dev/null; then doctor_line FAIL "Missing command: $command"; fi
  done
  # shellcheck disable=SC2154 # install.sh chooses the source or bundle package set.
  if pacman -Q "${packages[@]}" >/dev/null; then
    doctor_line OK 'Omarchy desktop and required packages installed.'
  else
    doctor_line FAIL 'Check the packages in the installation guide.'
  fi
  if [[ -n ${bundle_sha256:-} ]]; then
    if bundle_supported && verify_worker bin/drive; then
      doctor_line OK 'Linux x86-64 bundle worker verified. Go is not required.'
    else
      doctor_line FAIL 'Unsupported system or damaged bundle. Use a verified Linux x86-64 release.'
    fi
  elif go_info=$(timeout 5 env -i PATH="$PATH" GOTOOLCHAIN=local go version) &&
    [[ $go_info =~ ^go\ version\ go([0-9.]+) ]] && doctor_version "${BASH_REMATCH[1]}" 1.23; then
    doctor_line OK 'Go meets the installation minimum.'
  else
    doctor_line FAIL 'Go 1.23 or later is needed to build and update Drive.'
  fi
  if rclone_info=$(timeout 5 env -i PATH="$PATH" RCLONE_CONFIG=/dev/null rclone version) &&
    [[ $rclone_info =~ ^rclone\ v([0-9.]+) ]] && doctor_version "${BASH_REMATCH[1]}" 1.76.0; then
    doctor_line OK 'rclone meets the installation minimum.'
  else
    doctor_line FAIL 'Install rclone 1.76.0 or later.'
  fi
  if manager=$(timeout 5 systemctl --user show --property=Version --value) && doctor_version "${manager%%-*}" 254; then
    doctor_line OK 'systemd user manager is available.'
  else
    doctor_line FAIL 'Check systemd 254+ and run from your Omarchy user session.'
  fi
  if command -v fusermount3 >/dev/null && [[ -c /dev/fuse && -r /dev/fuse && -w /dev/fuse ]]; then
    doctor_line OK 'Local FUSE 3 prerequisites available.'
    if [[ -d /run/user/$EUID && -O /run/user/$EUID && -w /run/user/$EUID && -x /run/user/$EUID ]]; then
      doctor_line OK 'User runtime directory available for writable mount monitoring.'
    else
      doctor_line WARN 'Writable monitoring needs a writable user runtime directory.'
    fi
  else
    doctor_line WARN 'Optional mounts need fuse3 and read/write access to /dev/fuse.'
  fi
}

doctor_registration() {
  local status
  # For bar widgets, enabled means placed on the bar. The active flag is
  # reserved for a replacement bar and is false even on healthy widgets.
  if ! status=$(timeout 5 omarchy plugin list --json | jq -er --arg id "$plugin" '
    select(type == "array") | map(select(.id == $id)) |
    if length == 0 then "missing"
    elif length != 1 or (.[0].kinds | index("bar-widget")) == null then "unknown"
    elif .[0].enabled == true then "enabled"
    elif .[0].enabled == false then "disabled"
    else "unknown" end'); then
    status=unknown
  fi
  case $status in
    enabled) doctor_line OK 'Drive is registered and enabled on the bar.' ;;
    disabled) doctor_line WARN 'Drive is disabled. To show it, run omarchy bar put community.omarchy-drive --section right.' ;;
    missing) doctor_line FAIL 'Drive is not registered. Run omarchy restart shell, then check again.' ;;
    *) doctor_line FAIL 'Cannot check plugin registration. Run from your Omarchy desktop and check omarchy plugin list.' ;;
  esac
}

doctor_worker() {
  local report state_status scheduled failed preferences mounts
  if ! report=$(timeout 8 "$target/drive" rpc doctor | jq -er '
    select((.state|type)=="string" and (.scheduled|type)=="boolean" and
           (.failed|type)=="boolean" and (.preferences|type)=="boolean" and (.mounts|type)=="string") |
    [.state,.scheduled,.failed,.preferences,.mounts] | @tsv'); then
    doctor_line FAIL 'Local diagnostics unavailable. Check the worker installation (requires Drive 0.15.0 with doctor support).'
    return
  fi
  read -r state_status scheduled failed preferences mounts <<<"$report"
  case $state_status in
    ok) doctor_line OK 'Mapping state readable; no interrupted transfer recorded.' ;;
    busy) doctor_line WARN 'Drive is busy. Repeat the check after it finishes.' ;;
    missing) doctor_line FAIL 'Mapping state missing. Check the installation before creating new mappings.' ;;
    interrupted) doctor_line FAIL 'Interrupted transfer recorded. Review Activity before continuing.' ;;
    *) doctor_line FAIL 'Cannot validate mapping state. Preserve the state directory and inspect the installation.' ;;
  esac
  if [[ $failed == true ]]; then doctor_line WARN 'A mapping needs attention. Review Activity.'; fi
  if [[ $preferences == true ]]; then
    doctor_line OK 'Preferences are valid or defaults apply.'
  else
    doctor_line FAIL 'Cannot read transfer preferences. Check their format and permissions.'
  fi
  if [[ $scheduled == true ]]; then
    if timeout 5 systemctl --user is-enabled --quiet omarchy-drive.timer && timeout 5 systemctl --user is-active --quiet omarchy-drive.timer; then
      doctor_line OK 'Sync timer enabled and active.'
    else
      doctor_line FAIL 'Scheduled folders exist but the timer is disabled or inactive. Review schedules before enabling it.'
    fi
  elif [[ $state_status == ok ]]; then
    doctor_line INFO 'No scheduled folders; a running timer is not required.'
  fi
  case $mounts in
    deferred) doctor_line INFO 'Mount checks deferred until the Drive lock is available.' ;;
    idle) doctor_line OK 'No Drive mount or pending writable session recorded.' ;;
    mounted) doctor_line INFO 'Drive mount present. Check uploads in Mounts before unmounting.' ;;
    recovery) doctor_line FAIL 'Detached writable session. Preserve the cache and review Recover in Mounts.' ;;
    *) doctor_line FAIL 'Cannot verify mount records or writable sessions. Preserve the cache.' ;;
  esac
}

doctor() {
  local failures=0 warnings=0 unit asset
  echo 'Omarchy Drive — local diagnostics'
  doctor_dependencies
  if [[ ! -e $target && ! -L $target ]]; then
    doctor_line WARN 'Plugin not installed. Only prerequisites were checked.'
  else
    doctor_registration
    for unit in omarchy-drive.service omarchy-drive.timer; do
      if [[ -f $units/$unit && ! -L $units/$unit ]] && cmp -s "systemd/$unit" "$units/$unit"; then
        doctor_line OK "$unit matches this checkout."
      else
        doctor_line FAIL "$unit missing or different. Review before replacing it."
      fi
    done
    if [[ -d $target && ! -L $target && -O $target && -f $target/drive && -x $target/drive && -O $target/drive && ! -L $target/drive ]] &&
      jq -e --arg id "$plugin" '.id==$id' "$target/manifest.json" >/dev/null && timeout 5 omarchy plugin validate "$target" >/dev/null; then
      doctor_line OK 'Installed plugin metadata and worker found.'
      for asset in "$plugin"/{manifest.json,*.qml,ui/*.qml,i18n/*.json}; do
        if ! cmp -s "$asset" "$target/${asset#*/}"; then
          doctor_line WARN 'Installed version or plugin assets differ from this checkout.'
          break
        fi
      done
      if [[ -n ${bundle_sha256:-} ]] && ! verify_worker "$target/drive"; then
        doctor_line WARN 'Installed worker differs from this bundle. Skipping worker checks; use the matching release.'
      else
        doctor_worker
      fi
    else
      doctor_line FAIL 'Plugin or worker missing, invalid or not owned by you. Check the installation.'
    fi
  fi
  printf '%d failure(s), %d warning(s). No cloud access or transfer tests.\n' "$failures" "$warnings"
  if (( failures )); then return 1; fi
}
