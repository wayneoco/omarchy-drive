#!/usr/bin/env bash
# Separate opt-in integration: Drive's installer and uninstaller never manage Folio.
set -euo pipefail
umask 077

fail() { printf 'Drive: %s\n' "$*" >&2; exit 1; }
if [[ $# != 1 || ( $1 != install && $1 != remove ) ]]; then
  echo 'Usage: ./folio.sh install|remove' >&2
  exit 2
fi
(( EUID != 0 )) || fail 'Run as your desktop user, without sudo.'
[[ $HOME == /* ]] || fail 'HOME must be an absolute path.'
data=${XDG_DATA_HOME:-$HOME/.local/share}
[[ $data == /* ]] || fail 'XDG_DATA_HOME must be an absolute path.'
plugins="$data/folio/plugins"
target="$plugins/omarchy-drive"
for dir in "$data" "$data/folio" "$plugins" "$target"; do
  [[ ! -L $dir ]] || fail 'Refusing a symbolic link in the Folio plugin path.'
done
cd -- "$(dirname -- "${BASH_SOURCE[0]}")"
source_dir=folio/omarchy-drive

if [[ $1 == install ]]; then
  plugin="$HOME/.config/omarchy/plugins/community.omarchy-drive"
  [[ ! -L $plugin && -f $plugin/drive && ! -L $plugin/drive && -x $plugin/drive ]] || fail 'Install Omarchy Drive first.'
  [[ ! -e $target ]] || fail 'Folio plugin already exists. Nothing overwritten.'
  mkdir -p -- "$plugins"
  stage=$(mktemp -d "$plugins/.omarchy-drive.XXXXXXXX")
  trap 'rm -rf -- "$stage"' EXIT
  install -m 600 "$source_dir/manifest.json" "$stage/"
  install -m 700 "$source_dir/link" "$stage/"
  mv -nT -- "$stage" "$target"
  [[ ! -e $stage ]] || fail 'Folio plugin already exists. Nothing overwritten.'
  trap - EXIT
  echo 'Installed. Press F5 in Folio. Remove separately with ./folio.sh remove from this release.'
else
  if [[ ! -e $target ]]; then
    echo 'Folio plugin not installed. Nothing to remove.'
    exit 0
  fi
  # Check the whole directory before deleting either file, including hidden additions.
  changed() { fail 'Folio plugin differs from this release. Nothing removed.'; }
  [[ -d $target && -O $target && $(stat -c %a -- "$target") == 700 ]] || changed
  unset GLOBIGNORE
  shopt -s dotglob nullglob
  entries=("$target"/*)
  [[ ${#entries[@]} == 2 ]] || changed
  for file in manifest.json link; do
    mode=600
    if [[ $file == link ]]; then mode=700; fi
    path="$target/$file"
    [[ -f $path && ! -L $path && -O $path && $(stat -c %a:%h -- "$path") == "$mode:1" ]] || changed
    cmp -s -- "$source_dir/$file" "$path" || changed
  done
  rm -- "$target/manifest.json" "$target/link"
  rmdir -- "$target"
  echo 'Removed. Press F5 in Folio.'
fi
