# shellcheck shell=bash
# Sourced by install.sh. Keep rollback copies on the same filesystem as
# each destination; the long-lived plugin backup may be on another volume.
: "${stage:?}" "${plugin:?}" "${target:?}" "${state:?}" "${units:?}"
unit_stage=''
deploying=false
reload_started=false
declare -a incoming=() destinations=() identities=()

# GNU mv -n can succeed without moving anything. Never replace a file that
# appeared after our checks, or accidentally move into an existing directory.
move_new() {
  mv -nT -- "$1" "$2" && [[ ! -e $1 && ! -L $1 ]]
}

deploy_item() {
  local src=$1 dest=$2 identity
  identity=$(stat -c '%d:%i' -- "$src")
  # Register both renames before touching the destination, including for a
  # signal delivered between the successful rename and the next statement.
  destinations+=("$dest")
  identities+=("$identity")
  incoming+=("$src")
  if [[ -e $dest || -L $dest ]]; then
    move_new "$dest" "$src.previous" || fail "Cannot save the original $dest."
  fi
  move_new "$src" "$dest" || fail "Cannot install $dest."
  [[ $(stat -c '%d:%i' -- "$dest") == "$identity" ]] || fail "Cannot verify $dest."
}

restore_item() {
  local src=$1 dest=$2 identity=$3
  if [[ ! -e $src && ! -L $src ]]; then
    # Only set aside our own replacement. Preserve unexpected files for review.
    if [[ -e $dest || -L $dest ]]; then
      [[ $(stat -c '%d:%i' -- "$dest") == "$identity" ]] || return 1
      move_new "$dest" "$src" || return 1
    fi
  fi
  if [[ -e $src.previous || -L $src.previous ]]; then
    move_new "$src.previous" "$dest" || return 1
  fi
}

finish_install() {
  local status=$? i incomplete=false
  trap - EXIT
  trap '' HUP INT TERM PIPE
  # A closed terminal must not interrupt restoration of the remaining files.
  set +e
  if $deploying; then
    # Keep fd 9 locked through restoration and systemd reconciliation.
    for ((i=${#incoming[@]}-1; i>=0; i--)); do
      if ! restore_item "${incoming[i]}" "${destinations[i]}" "${identities[i]}"; then
        printf 'Drive: Cannot safely restore %s.\n' "${destinations[i]}" >&2
        incomplete=true
      fi
    done
    if $incomplete; then
      printf 'Drive: Rollback incomplete. Preserve and inspect %s and %s before retrying.\n' "$stage" "$unit_stage" >&2
      printf 'Drive: After manually restoring the files, run systemctl --user daemon-reload.\n' >&2
      exit 1
    fi
    printf 'Drive: Installation rolled back. Previous plugin and unit files restored.\n' >&2
    if $reload_started && ! systemctl --user daemon-reload; then
      printf 'Drive: User manager reload failed after rollback. Retry systemctl --user daemon-reload before using Drive.\n' >&2
    fi
    status=1
  fi
  if [[ -n $unit_stage ]]; then rm -rf -- "$unit_stage" || status=1; fi
  rm -rf -- "$stage" || status=1
  exit "$status"
}

deploy_files() {
  local backup unit
  mkdir -p "$units"
  unit_stage=$(mktemp -d "$units/.drive-install.XXXXXXXX")
  cp systemd/omarchy-drive.service systemd/omarchy-drive.timer "$unit_stage/"
  if [[ -d $target ]]; then
    backup=$(mktemp -d "$state/before-update.XXXXXXXX")
    cp -a -- "$target" "$backup/$plugin"
    echo "Previous plugin saved in $backup"
  fi

  deploying=true
  deploy_item "$stage/$plugin" "$target"
  for unit in omarchy-drive.service omarchy-drive.timer; do
    deploy_item "$unit_stage/$unit" "$units/$unit"
    cmp -s "systemd/$unit" "$units/$unit" || fail "Installed $unit does not match this release."
  done
  cmp -s "$plugin/manifest.json" "$target/manifest.json" || fail 'Installed manifest does not match this release.'
  [[ -x $target/drive ]] || fail 'Installed worker is not executable.'
  reload_started=true
  systemctl --user daemon-reload || fail 'Cannot reload the systemd user manager.'
  deploying=false
}
