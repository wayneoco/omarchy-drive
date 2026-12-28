#!/usr/bin/env bash
# Integration test: use a disposable HOME and stub every desktop/session mutation.
set -euo pipefail
if (( $# > 2 )) || [[ $# -gt 0 && $1 != --portable ]]; then
  echo 'Usage: ./tests/install.sh [--portable [BUNDLE_DIRECTORY]]' >&2
  exit 2
fi
repo=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
bundle=false
if [[ $# == 2 ]]; then
  bundle=true
  artifacts=$(realpath -- "$2")
fi
sandbox=$(mktemp -d)
trap 'rm -rf -- "$sandbox"' EXIT
# Environment-defined remotes override a disposable rclone.conf.
for key in "${!RCLONE_@}"; do unset "$key"; done
export HOME="$sandbox/test home" PATH="$sandbox/bin:$PATH" RCLONE_CONFIG="$sandbox/rclone.conf"
export XDG_CONFIG_HOME="$HOME/.config" XDG_CACHE_HOME="$HOME/.cache" GOPATH="$HOME/go" GOCACHE="$HOME/.cache/go-build"
unset XDG_DATA_HOME
# Go's default read-only module cache would prevent unprivileged sandbox cleanup.
export GOMODCACHE="$GOPATH/pkg/mod" GOFLAGS=-modcacherw
mkdir -p "$HOME" "$sandbox/bin"
cd "$sandbox"
if $bundle; then
  (cd "$artifacts" && sha256sum --check --strict SHA256SUMS)
  tar -xzf "$artifacts/omarchy-drive-linux-amd64.tar.gz"
  repo="$sandbox/omarchy-drive-linux-amd64"
  [[ -x $repo/bin/drive && ! -e $repo/go.mod && -s $repo/licenses/x-text-LICENSE ]]
  [[ -x $repo/folio.sh && -x $repo/folio/omarchy-drive/link ]]
  export TEST_BUNDLE=yes
else
  unset TEST_BUNDLE
fi
cat > bin/systemctl <<'SH'
#!/usr/bin/env bash
case "$*" in
  '--user show --property=Version --value') echo "${TEST_SYSTEMD:-254}" ;;
  '--user daemon-reload')
    case ${TEST_DEPLOY:-} in
      reload|persistent|conflict)
        if flock -n "$HOME/.local/state/omarchy-drive/lock" true; then touch "$HOME/lock-lost"; fi
        echo reload >> "$HOME/attempts"
        if [[ $TEST_DEPLOY == conflict ]]; then
          timer="$HOME/.config/systemd/user/omarchy-drive.timer"
          mv "$timer" "$HOME/displaced"
          echo external > "$timer"
          exit 1
        fi
        [[ $TEST_DEPLOY != persistent && $(wc -l < "$HOME/attempts") -gt 1 ]] || exit 1 ;;
    esac
    touch "$HOME/reloaded" ;;
  '--user is-enabled --quiet omarchy-drive.timer'|'--user is-active --quiet omarchy-drive.timer')
    [[ ${TEST_TIMER:-} != broken && ! -e $HOME/stopped ]] ;;
  '--user enable --now omarchy-drive.timer') touch "$HOME/started" ;;
  '--user disable --now omarchy-drive.timer') touch "$HOME/stopped" ;;
  *) exit 1 ;;
esac
SH
cat > bin/mv <<'SH'
#!/usr/bin/env bash
src=${@: -2:1}
if [[ $src == */.drive-install.*/omarchy-drive.timer ]]; then
  case ${TEST_DEPLOY:-} in
    timer) exit 1 ;;
    signal) /usr/bin/mv "$@" || exit 1; kill -TERM "$PPID"; exit 0 ;;
  esac
fi
exec /usr/bin/mv "$@"
SH
cat > bin/omarchy-shell <<'SH'
#!/usr/bin/env bash
[[ ${TEST_DEPLOY:-} != shell && $* == 'shell reloadPlugins' ]] && touch "$HOME/registered"
SH
cat > bin/omarchy <<'SH'
#!/usr/bin/env bash
case "$*" in
  'plugin validate '*)
    if [[ ${TEST_START_TRANSFER:-} == yes ]]; then flock -n 8 || exit 1; fi
    if [[ -n ${TEST_LATE_MARKER:-} && $3 == */.drive-install.*/* ]]; then
      cp "$HOME/pending" "$TEST_LATE_MARKER" || exit 1
    fi
    exec omarchy-plugin-validate "$3" ;;
  'plugin list') test -f "$HOME/registered" && echo 'community.omarchy-drive enabled' ;;
  'plugin list --json')
    case ${TEST_REGISTRY:-enabled} in
      offline) echo 'private-shell-error' >&2; exit 1 ;;
      malformed) echo 'private-shell-output' ;;
      missing) echo '[{"id":"other","enabled":true}]' ;;
      disabled) echo '[{"id":"community.omarchy-drive","kinds":["bar-widget"],"enabled":false}]' ;;
      enabled) test -f "$HOME/registered" && echo '[{"id":"community.omarchy-drive","kinds":["bar-widget"],"active":false,"enabled":true}]' ;;
    esac ;;
  'plugin remove community.omarchy-drive --yes')
    test -f "$HOME/stopped" || exit 1
    mv "$HOME/.config/omarchy/plugins/community.omarchy-drive" "$HOME/removed-plugin" ;;
  'bar put community.omarchy-drive --section right') [[ ${TEST_DEPLOY:-} != bar ]] && touch "$HOME/placed" ;;
  *) exit 1 ;;
esac
SH
if [[ ${1:-} == --portable ]]; then
  # Hosted Linux runners lack Arch's package tools and Omarchy's validator.
  cat > bin/pacman <<'SH'
#!/usr/bin/env bash
expected='-Q omarchy quickshell qt6-declarative rclone systemd libnotify'
if [[ ${TEST_BUNDLE:-} != yes ]]; then expected+=' go'; fi
[[ $* == "$expected" && ${TEST_MISSING_PACKAGE:-} != yes ]]
SH
  cat > bin/vercmp <<'SH'
#!/usr/bin/env bash
# Only compare the upstream tool versions queried by install.sh.
if [[ $1 == "$2" ]]; then echo 0
elif printf '%s\n' "$1" "$2" | sort -VC; then echo -1
else echo 1
fi
SH
  cat > bin/omarchy-plugin-validate <<'SH'
#!/usr/bin/env bash
jq -e '.schemaVersion == 1 and .id == "community.omarchy-drive" and .entryPoints.barWidget == "BarWidget.qml"' "$1/manifest.json" >/dev/null &&
  test -f "$1/BarWidget.qml"
SH
  # Presence checks only: never launch a desktop process or transient unit.
  for cmd in qs notify-send systemd-run; do
    printf '#!/usr/bin/env bash\nexit 1\n' > "bin/$cmd"
  done
fi
chmod +x bin/*
script="$repo/install.sh"
plugin="$HOME/.config/omarchy/plugins/community.omarchy-drive"
state="$HOME/.local/state/omarchy-drive"
units="$HOME/.config/systemd/user"
run() { "$script" "$@" </dev/null >output 2>&1 || { tail -n 20 output >&2; return 1; }; }
reject() { if run "$@" 2>/dev/null; then echo 'Unexpected success' >&2; exit 1; fi; }

# Test the optional action with a recording worker, never a real remote or clipboard.
test_folio() {
  local -x HOME="$sandbox/folio home" XDG_DATA_HOME="$sandbox/folio data"
  local script="$repo/folio.sh" drive dest selected
  drive="$HOME/.config/omarchy/plugins/community.omarchy-drive"
  dest="$XDG_DATA_HOME/folio/plugins/omarchy-drive"
  reject install
  [[ ! -e $dest ]]
  mkdir -p "$drive"
  cat > "$drive/drive" <<'SH'
#!/usr/bin/env bash
printf '%s\0' "$@" > "$HOME/called"
printf '%s\n' '{"copy":"fixture"}'
SH
  chmod +x "$drive/drive"
  XDG_DATA_HOME=relative reject install
  run install
  [[ -x $dest/link && ! -e $HOME/.local/share/folio ]]
  jq -e '.folio == 1 and (has("poll") | not) and (.actions | length == 1) and
    (.actions[0] | .id == "link" and .menu == "share" and .label == "Copy Google Drive Link" and
      .files and .single and .command == ["./link"] and (.busy | length > 0))' "$dest/manifest.json" >/dev/null
  selected="$HOME/quoted ' \" \$(touch unexpected) *"$'\nfile'
  touch "$selected"
  script="$dest/link"
  reject "$HOME"
  ln -s "$selected" "$HOME/symlink"
  reject "$HOME/symlink"
  reject "$selected" "$selected"
  [[ ! -e $HOME/called ]]
  run "$selected"
  printf '%s\0' rpc folio-link "$selected" | cmp - "$HOME/called"
  grep -Fxq '{"copy":"fixture"}' output
  script="$repo/folio.sh"
  touch "$dest/.keep"
  reject remove
  [[ -f $dest/.keep && -x $dest/link && -f $dest/manifest.json ]]
  rm "$dest/.keep"
  echo edited >> "$dest/link"
  reject install
  reject remove
  grep -Fxq edited "$dest/link"
  [[ -f $dest/manifest.json ]]
  cp "$repo/folio/omarchy-drive/link" "$dest/link"
  mv "$dest/manifest.json" "$HOME/saved"
  ln -s "$HOME/saved" "$dest/manifest.json"
  reject remove
  [[ -L $dest/manifest.json && -x $dest/link ]]
  mv -T "$HOME/saved" "$dest/manifest.json"
  mv "$dest" "$HOME/original"
  ln -s "$HOME/original" "$dest"
  reject install
  reject remove
  [[ -L $dest && -x $dest/link ]]
  rm "$dest"
  mv "$HOME/original" "$dest"
  rm "$drive/drive"
  script="$dest/link" reject "$selected"
  [[ $(<output) == '{"error":"Install Omarchy Drive to copy a Google Drive link."}' ]]
  run remove
  [[ ! -e $dest ]]
  run remove
}
test_folio
echo 'Folio plugin checks passed.'

if [[ ${1:-} == --portable ]]; then
  TEST_MISSING_PACKAGE=yes reject --check
  grep -q 'missing packages' output
fi
if $bundle; then
  # Even version checks or fallback builds are forbidden in the prebuilt path.
  printf '#!/bin/bash\ntouch "%s/go-called"\nexit 1\n' "$sandbox" > bin/go
  chmod +x bin/go
  cat > bin/uname <<'SH'
#!/bin/bash
case $1 in
  -s) echo "${TEST_OS:-Linux}" ;;
  -m) echo aarch64 ;;
  *) exit 1 ;;
esac
SH
  chmod +x bin/uname
  reject --check
  grep -q 'requires Linux x86-64' output
  TEST_OS=Darwin reject --check
  grep -q 'requires Linux x86-64' output
  rm bin/uname
  mv "$repo/bin/drive" original
  reject --check
  grep -q 'worker missing or damaged' output
  ln -s "$sandbox/original" "$repo/bin/drive"
  reject --check
  grep -q 'worker missing or damaged' output
  rm "$repo/bin/drive"
  printf '#!/bin/bash\ntouch "%s/tampered"\n' "$sandbox" > "$repo/bin/drive"
  chmod +x "$repo/bin/drive"
  reject
  grep -q 'worker missing or damaged' output
  [[ ! -e tampered && ! -e $state && ! -e $plugin ]]
  mv original "$repo/bin/drive"
else
  cat > bin/go <<'SH'
#!/usr/bin/env bash
[[ $* == 'env GOVERSION' ]] && echo go1.22.9
SH
  chmod +x bin/go
  # A stray binary and matching inherited variable cannot select bundle mode.
  mkdir -p source/bin
  cp "$repo/install.sh" source/
  cp -R "$repo/lib" source/
  printf '#!/bin/bash\ntouch "%s/stray-worker"\n' "$sandbox" > source/bin/drive
  chmod +x source/bin/drive
  digest=$(sha256sum < source/bin/drive)
  script="$sandbox/source/install.sh" bundle_sha256=${digest%% *} reject --check
  grep -q 'Go 1.23' output
  [[ ! -e stray-worker ]]
  rm bin/go
fi
cat > bin/rclone <<'SH'
#!/usr/bin/env bash
echo 'private-fixture-error' >&2
[[ $* == version ]] && echo 'rclone v1.75.9'
SH
chmod +x bin/rclone
TEST_SYSTEMD=253 reject --doctor
grep -q '2 failure(s)' output
if grep -q 'private-fixture-error' output; then exit 1; fi
reject --check
grep -q 'rclone 1.76.0' output
reject
grep -q 'rclone 1.76.0' output
[[ ! -e $plugin && ! -e $state ]]
rm bin/rclone
run --doctor
grep -q 'Plugin not installed' output
[[ ! -e $RCLONE_CONFIG && ! -e $state && ! -e $plugin ]]
touch "$RCLONE_CONFIG"
reject --check
grep -q 'rclone config' output
printf '[fixture]\ntype = alias\nremote = %s\n' "$sandbox" > "$RCLONE_CONFIG"
TEST_SYSTEMD=253 reject --check
grep -q 'systemd 254' output
RCLONE_DELETE_EXCLUDED=true reject --check
grep -q 'unsupported RCLONE_' output
RCLONE_CONFIG_PRIVATE_TOKEN=secret-fixture reject
grep -q 'unsupported RCLONE_' output
if grep -Eq 'PRIVATE_TOKEN|secret-fixture' output; then exit 1; fi
RCLONE_BWLIMIT=1M run --check
run --check
[[ ! -e $plugin && ! -e $state && ! -e $HOME/placed ]]
if $bundle; then
  # Simulate a corrupted copy after the initial digest check, before worker init.
  cat > bin/install <<'SH'
#!/bin/bash
/usr/bin/install "$@" || exit 1
printf 'damaged' >> "${!#}"
SH
  chmod +x bin/install
  reject
  grep -q 'Staged worker checksum mismatch' output
  [[ ! -e $plugin && ! -e $state && ! -e $HOME/placed ]]
  rm bin/install
fi
# Fresh deployment: no old files to restore, and no desktop registration on failure.
TEST_DEPLOY=reload reject
grep -q 'Installation rolled back' output
[[ ! -e $plugin && ! -e $units/omarchy-drive.service && ! -e $units/omarchy-drive.timer ]]
[[ ! -e $HOME/registered && ! -e $HOME/placed && -f $state/state.json ]]
[[ $(wc -l < "$HOME/attempts") == 2 && ! -e $HOME/lock-lost ]]
rm "$HOME/attempts" "$HOME/reloaded"
run
[[ -f $HOME/reloaded && -f $HOME/placed && -f $state/state.json ]]
cmp "$repo/systemd/omarchy-drive.service" "$units/omarchy-drive.service"
cmp "$repo/systemd/omarchy-drive.timer" "$units/omarchy-drive.timer"
[[ -x $plugin/drive ]]
folio="$HOME/.local/share/folio/plugins/omarchy-drive"
[[ ! -e $folio ]]
grep -Fxq 'ExecStart=%h/.config/omarchy/plugins/community.omarchy-drive/drive due' "$units/omarchy-drive.service"
for asset in "$repo/community.omarchy-drive"/{*.qml,ui/*.qml,i18n/*.json}; do
  cmp "$asset" "$plugin/${asset#"$repo/community.omarchy-drive/"}"
done
if $bundle; then
  cmp "$repo/bin/drive" "$plugin/drive"
  mv "$plugin/drive" installed-worker
  cp installed-worker "$plugin/drive"
  printf 'changed' >> "$plugin/drive"
  run --doctor
  grep -q 'Installed worker differs' output
  mv installed-worker "$plugin/drive"
fi
cp "$plugin/drive" expected-drive
mkdir "$HOME/Documents" "$state/baseline"
jq -n --arg local "$HOME/Documents" --argjson identity "$(stat -c '[%d,%i]' "$HOME/Documents")" '
  {name:"fixture", type:"alias"} as $account |
  {account:$account, history:[[1700000000,"Documents",true,"docs","fixture"]],
   jobs:[{id:"docs", account:$account, local:$local, remote:"docs", identity:$identity,
          mode:"Two-way", minutes:15, last:1700000000, paused:true, ready:true, baseline:"baseline"}]}' > expected
cp expected "$state/state.json"
printf 'saved bisync listing\n' > expected-listing
cp expected-listing "$state/baseline/docs.path1.lst"
check_preserved() {
  cmp expected "$state/state.json"
  cmp expected-listing "$state/baseline/docs.path1.lst"
}
# Diagnostics must work with no usable remote configuration and must never
# print account names, saved paths or raw backend errors, even on failure.
rm "$HOME/reloaded"
mv "$RCLONE_CONFIG" saved-config
run --doctor
grep -q 'Sync timer enabled and active' output
grep -q 'registered and enabled' output
TEST_REGISTRY=disabled run --doctor
grep -q 'WARN.*Drive is disabled' output
TEST_REGISTRY=missing reject --doctor
grep -q 'FAIL.*not registered' output
for registry in offline malformed; do
  TEST_REGISTRY=$registry reject --doctor
  grep -q 'FAIL.*Cannot check plugin registration' output
  if grep -q 'private-shell' output; then exit 1; fi
done
if grep -Eq 'test home|fixture|Documents|/tmp/' output; then exit 1; fi
TEST_TIMER=broken reject --doctor
grep -q 'disabled or inactive' output
flock "$state/lock" "$script" --doctor >output
grep -q 'Drive is busy' output
grep -q 'Mount checks deferred' output
[[ ! -e $RCLONE_CONFIG && ! -e $HOME/reloaded && ! -e $HOME/stopped ]]
mv saved-config "$RCLONE_CONFIG"
check_preserved
jq '.active="private-job"' expected > "$state/state.json"
reject --doctor
grep -q 'Interrupted transfer' output
jq -e '.active=="private-job"' "$state/state.json" >/dev/null
if grep -Eq 'private-job|fixture|Documents|/tmp/' output; then exit 1; fi
cp expected "$state/state.json"
printf 'private-invalid' > "$state/preferences.json"
mkdir -p "$state/write-cache/invalid"
reject --doctor
grep -q 'Cannot read transfer preferences' output
grep -q 'Cannot verify mount records' output
if grep -q 'private-invalid' output; then exit 1; fi
rm "$state/preferences.json"
rmdir "$state/write-cache/invalid" "$state/write-cache"

# A detached session is still a recovery obligation. Never inspect file data
# or run a worker to decide whether removal is safe.
key=$(printf 'fixture' | sha256sum)
cache="$state/write-cache/${key%% *}"
marker="$cache/session.json"
mkdir -m 700 "$state/write-cache"
# An interrupted first publication is outside the authoritative cache tree.
# A directory at the account path, even an empty one, remains ambiguous.
stage=$(mktemp -d "$state/.write-cache-init-XXXXXXXX")
printf 'partial' > "$stage/session-123.tmp"
run --check
script="$repo/uninstall.sh" run --check
run --doctor
grep -q 'No Drive mount or pending' output
mkdir -m 700 "$cache"
reject --check
script="$repo/uninstall.sh" reject --check
grep -Fxq partial "$stage/session-123.tmp"
printf 'unuploaded fixture\n' > "$cache/edit"
jq -n --arg config "$RCLONE_CONFIG" --arg token "omarchy-drive-write-$EUID-$(printf '%032d' 1)" '
  {name:"fixture",type:"alias",config:$config,binding:("a"*64),token:$token,cacheMax:5,reserve:2}' > "$HOME/pending"
jq '.token=""' "$HOME/pending" > clean-marker
cp clean-marker "$marker"
run --check
script="$repo/uninstall.sh" run --check
run --doctor
grep -q 'No Drive mount or pending' output
# Start clean but change the marker between initial validation and deployment.
TEST_LATE_MARKER=$marker reject
grep -q 'Writable recovery pending' output
cmp "$HOME/pending" "$marker"
reject --doctor
grep -q 'Detached writable session' output
for command in install uninstall; do
  script="$repo/$command.sh" reject --check
  grep -q 'Writable recovery pending' output
done
reject
grep -q 'Writable recovery pending' output
script="$repo/uninstall.sh" reject --yes
grep -q 'Writable recovery pending' output
cmp "$HOME/pending" "$marker"
for change in 'del(.token)' '.token=null' '.token=false' '.binding="bad"' '.name="changed"' '.type="alias\n"'; do
  jq "$change" clean-marker > "$marker"
  reject --check
  grep -q 'Cannot verify writable sessions' output
done
# Keep numeric spellings intact even on jq versions which normalize 5.0.
sed 's/"cacheMax": 5,/"cacheMax": 5.0,/' clean-marker > "$marker"
reject --check
grep -q 'Cannot verify writable sessions' output
sed 's/"token": ""/"token": "pending", "token": ""/' clean-marker > "$marker"
reject --check
grep -q 'Writable recovery pending' output
hidden=$(printf '.fixture' | sha256sum)
mkdir -m 700 "$state/write-cache/${hidden%% *}"
jq '.name=".fixture"' clean-marker > "$state/write-cache/${hidden%% *}/session.json"
cp clean-marker "$marker"
reject --check
grep -q 'Cannot verify writable sessions' output
mv "$state/write-cache/${hidden%% *}" "$sandbox/invalid-name"
rm "$marker"
reject --check
grep -q 'Cannot verify writable sessions' output
ln -s "$sandbox/clean-marker" "$marker"
script="$repo/uninstall.sh" reject --yes
grep -q 'Cannot verify writable sessions' output
rm "$marker"
cp clean-marker "$marker"
chmod 755 "$cache"
reject --check
grep -q 'Cannot verify writable sessions' output
chmod 700 "$cache"
grep -Fxq 'unuploaded fixture' "$cache/edit"
[[ ! -e $HOME/stopped && ! -e $HOME/reloaded ]]
check_preserved
cmp expected-drive "$plugin/drive"
mv "$state/write-cache" "$sandbox/tested-cache"
touch "$HOME/reloaded"
# Replace the fixture by rename; the just-executed candidate can still be mapped.
cp expected-drive "$plugin/old"
printf '# older release\n' >> "$plugin/old"
mv "$plugin/old" "$plugin/drive"
# Refuse both paths before prompting, creating backups or changing the installation.
exec 8>>"$state/lock"
flock -n 8
reject --check
grep -q 'transfer is running' output
reject
grep -q 'transfer is running' output
flock -u 8
# The validation stub locks the inherited descriptor after the initial check.
TEST_START_TRANSFER=yes reject
grep -q 'transfer is running' output
flock -u 8
exec 8>&-
check_preserved
jq '.active = "interrupted"' expected > "$state/state.json"
reject --check
grep -q 'interrupted transfer' output
reject
grep -q 'interrupted transfer' output
jq -e '.active == "interrupted"' "$state/state.json" >/dev/null
for marker in '.active_id="docs"' '.active_run={mode:"Backup"}'; do
  jq "$marker" expected > "$state/state.json"
  reject --check
  grep -q 'interrupted transfer' output
  if "$repo/uninstall.sh" --check >output 2>&1; then exit 1; fi
  grep -q 'interrupted transfer' output
done
cp expected "$state/state.json"
grep -aFq 'older release' "$plugin/drive"
if compgen -G "$state/before-update.*" >/dev/null; then exit 1; fi
# Valid JSON can still be incompatible with the candidate worker.
jq '.jobs[0].unknown = true' expected > "$state/state.json"
reject
grep -q 'cannot read the saved mappings' output
grep -aFq 'older release' "$plugin/drive"
cp expected "$state/state.json"
if compgen -G "$state/before-update.*" >/dev/null; then exit 1; fi

# Fail after the original timer has been moved, on a caught signal after
# replacement, or during manager reload. Restore actual originals, not copies.
cp "$plugin/drive" old-drive
printf 'private preference fixture\n' > "$state/preferences.json"
originals() { stat -c '%d:%i' "$plugin" "$units/omarchy-drive.service" "$units/omarchy-drive.timer"; }
old_ids=$(originals)
rm "$HOME/registered" "$HOME/placed"
for failure in timer signal reload persistent; do
  rm -f "$HOME/attempts"
  TEST_DEPLOY=$failure reject
  grep -q 'Installation rolled back' output
  [[ $(originals) == "$old_ids" && ! -e $HOME/registered && ! -e $HOME/placed && ! -e $HOME/lock-lost ]]
  cmp old-drive "$plugin/drive"
  check_preserved
  grep -Fxq 'private preference fixture' "$state/preferences.json"
  if [[ $failure == persistent ]]; then grep -q 'reload failed after rollback' output; fi
  if [[ -e $HOME/attempts ]]; then [[ $(wc -l < "$HOME/attempts") == 2 ]]; fi
  if compgen -G "$units/.drive-install.*" || compgen -G "${plugin%/*}/.drive-install.*"; then exit 1; fi
done
# A conflicting replacement must survive, even if rollback diagnostics cannot
# be written. Restore the other files and preserve the remaining rollback data.
if TEST_DEPLOY=conflict "$script" </dev/null >output 2>/dev/full; then exit 1; fi
grep -Fxq external "$units/omarchy-drive.timer"
cmp old-drive "$plugin/drive"
cmp "$repo/systemd/omarchy-drive.service" "$units/omarchy-drive.service"
cmp "$repo/systemd/omarchy-drive.timer" "$units"/.drive-install.*/omarchy-drive.timer.previous
mv "$units"/.drive-install.*/omarchy-drive.timer.previous "$units/omarchy-drive.timer"
rm -rf -- "$units"/.drive-install.* "${plugin%/*}"/.drive-install.*
rm "$state/preferences.json"
# Shell RPCs happen after the commit point. A failed registration must not
# undo the verified files or suggest that the previous version is still active.
for failure in shell bar; do
  TEST_DEPLOY=$failure reject
  grep -q 'Files installed but' output
  cmp expected-drive "$plugin/drive"
  [[ ! -e $HOME/placed ]]
  check_preserved
done
run
check_preserved
cmp expected-drive "$plugin/drive"
grep -aFq 'older release' "$state"/before-update.*/community.omarchy-drive/drive

# Upgrade an installation from the previous release, but never a customized unit.
rm "$plugin/drive"
printf '# omarchy-drive.timer\n' > "$plugin/drive.py"
touch "$plugin/dialogs.css"
cat > previous.service <<'UNIT'
[Unit]
Description=Run due Omarchy Drive folder transfers

[Service]
Type=oneshot
ExecStart=/usr/bin/python3 -B %h/.config/omarchy/plugins/community.omarchy-drive/drive.py due
UMask=0077
UNIT
cp previous.service "$units/omarchy-drive.service"
printf '# custom unit\n' >> "$units/omarchy-drive.service"
reject
grep -q 'differs from this release' output
grep -q 'custom unit' "$units/omarchy-drive.service"
cp previous.service "$units/omarchy-drive.service"
run --check
cmp previous.service "$units/omarchy-drive.service"
run
check_preserved
cmp expected-drive "$plugin/drive"
cmp "$repo/systemd/omarchy-drive.service" "$units/omarchy-drive.service"
if compgen -G "$plugin/*.py" || compgen -G "$plugin/*.css"; then exit 1; fi
grep -q 'omarchy-drive.timer' "$state"/before-update.*/community.omarchy-drive/drive.py
printf '# custom unit\n' >> "$units/omarchy-drive.service"
reject
grep -q 'differs from this release' output
mkdir -p "${plugin%/*}/legacy.drive"
cp "$plugin/drive" "${plugin%/*}/legacy.drive/drive"
reject
grep -q 'Another Drive installation' output
rm "${plugin%/*}/legacy.drive/drive"
cp "$state"/before-update.*/community.omarchy-drive/drive.py "${plugin%/*}/legacy.drive/drive.py"
reject
grep -q 'Another Drive installation' output
check_preserved
echo 'Installer checks passed.'

script="$repo/uninstall.sh"
reject --yes
grep -q 'Another Drive installation' output
mv "${plugin%/*}/legacy.drive" "$sandbox/old-plugin"
reject --yes
grep -q 'differs from this release' output
cp "$repo/systemd/omarchy-drive.service" "$units/"
mkdir -p "$state/versions"
touch "$state/versions/saved" "$units/unrelated.service"
cp "$RCLONE_CONFIG" expected-config
rm "$HOME/reloaded"
run --check
reject
grep -q 'Confirmation required' output
exec 8>>"$state/lock"
flock -n 8
reject --check
reject --yes
grep -q 'transfer is running' output
exec 8>&-
jq '.active = "interrupted"' expected > "$state/state.json"
reject --yes
grep -q 'interrupted transfer' output
cp expected "$state/state.json"
[[ -d $plugin && ! -e $HOME/stopped && ! -e $HOME/reloaded ]]
script="$repo/folio.sh" run install
script="$repo/folio.sh" reject install
run --yes
[[ ! -e $plugin && -f $HOME/stopped && -f $HOME/reloaded ]]
[[ -x $folio/link ]]
script="$repo/folio.sh" run remove
[[ ! -e $folio ]]
[[ ! -e $units/omarchy-drive.timer && ! -e $units/omarchy-drive.service ]]
[[ -f $state/versions/saved && -f $units/unrelated.service ]]
check_preserved
cmp expected-config "$RCLONE_CONFIG"
[[ ! -e go-called ]]
run --yes
grep -q 'Nothing to remove' output
echo 'Uninstaller checks passed.'

# Reinstall with a preserved, paused schedule and a disabled shared timer.
script="$repo/install.sh"
run
check_preserved
mkdir "$HOME/Another"
draft=$(jq -c --arg local "$HOME/Another" --argjson identity "$(stat -c '[%d,%i]' "$HOME/Another")" '
  {id:"0123456789abcdef0123456789abcdef", account:.account, local:$local, remote:"another",
   identity:$identity, mode:"Backup", minutes:60, last:0, paused:false, ready:false}' expected)
"$plugin/drive" rpc preview add "$draft" | jq -e '.error | contains("shared sync timer")' >/dev/null
[[ ! -e $HOME/started && ! -e go-called ]]
check_preserved
echo 'Reinstall schedule checks passed.'
