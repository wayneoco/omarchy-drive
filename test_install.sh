#!/usr/bin/env bash
# Integration test: use a disposable HOME and stub every desktop/session mutation.
set -euo pipefail
repo=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
sandbox=$(mktemp -d)
trap 'rm -rf -- "$sandbox"' EXIT
export HOME="$sandbox/test home" PATH="$sandbox/bin:$PATH" RCLONE_CONFIG="$sandbox/rclone.conf"
export XDG_CONFIG_HOME="$HOME/.config" XDG_CACHE_HOME="$HOME/.cache" GOPATH="$HOME/go" GOCACHE="$HOME/.cache/go-build"
# Go's default read-only module cache would prevent unprivileged sandbox cleanup.
export GOMODCACHE="$GOPATH/pkg/mod" GOFLAGS=-modcacherw
mkdir -p "$HOME" "$sandbox/bin"
cd "$sandbox"
cat > bin/systemctl <<'SH'
#!/usr/bin/env bash
case "$*" in
  '--user show --property=Version --value') echo "${TEST_SYSTEMD:-254}" ;;
  '--user daemon-reload') touch "$HOME/reloaded" ;;
  '--user disable --now omarchy-drive.timer') touch "$HOME/stopped" ;;
  *) exit 1 ;;
esac
SH
cat > bin/omarchy-shell <<'SH'
#!/usr/bin/env bash
[[ $* == 'shell reloadPlugins' ]] && touch "$HOME/registered"
SH
cat > bin/omarchy <<'SH'
#!/usr/bin/env bash
case "$*" in
  'plugin validate '*)
    if [[ ${TEST_START_TRANSFER:-} == yes ]]; then flock -n 8 || exit 1; fi
    exec omarchy-plugin-validate "$3" ;;
  'plugin list') test -f "$HOME/registered" && echo 'community.omarchy-drive enabled' ;;
  'plugin remove community.omarchy-drive --yes')
    test -f "$HOME/stopped" || exit 1
    mv "$HOME/.config/omarchy/plugins/community.omarchy-drive" "$HOME/removed-plugin" ;;
  'bar put community.omarchy-drive --section right') touch "$HOME/placed" ;;
  *) exit 1 ;;
esac
SH
chmod +x bin/*
script="$repo/install.sh"
plugin="$HOME/.config/omarchy/plugins/community.omarchy-drive"
state="$HOME/.local/state/omarchy-drive"
units="$HOME/.config/systemd/user"
run() { "$script" "$@" </dev/null >output 2>&1; }
reject() { if run "$@"; then echo 'Unexpected success' >&2; exit 1; fi; }

cat > bin/go <<'SH'
#!/usr/bin/env bash
[[ $* == 'env GOVERSION' ]] && echo go1.22.9
SH
chmod +x bin/go
reject --check
grep -q 'Go 1.23' output
rm bin/go
touch "$RCLONE_CONFIG"
reject --check
grep -q 'rclone config' output
printf '[fixture]\ntype = alias\nremote = %s\n' "$sandbox" > "$RCLONE_CONFIG"
TEST_SYSTEMD=253 reject --check
grep -q 'systemd 254' output
run --check
[[ ! -e $plugin && ! -e $state && ! -e $HOME/placed ]]
run
[[ -f $HOME/reloaded && -f $HOME/placed && -f $state/state.json ]]
cmp "$repo/omarchy-drive.service" "$units/omarchy-drive.service"
cmp "$repo/omarchy-drive.timer" "$units/omarchy-drive.timer"
[[ -x $plugin/drive ]]
grep -Fxq 'ExecStart=%h/.config/omarchy/plugins/community.omarchy-drive/drive due' "$units/omarchy-drive.service"
for asset in "$repo/community.omarchy-drive"/{*.qml,ui/*.qml,i18n/*.json}; do
  cmp "$asset" "$plugin/${asset#"$repo/community.omarchy-drive/"}"
done
cp "$plugin/drive" expected-drive
printf '{"jobs":[],"history":[],"account":{"name":"fixture","type":"alias"}}\n' > "$state/state.json"
cp "$state/state.json" expected
printf '# older release\n' >> "$plugin/drive"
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
cmp expected "$state/state.json"
jq '.active = "interrupted"' expected > "$state/state.json"
reject --check
grep -q 'interrupted transfer' output
reject
grep -q 'interrupted transfer' output
jq -e '.active == "interrupted"' "$state/state.json" >/dev/null
cp expected "$state/state.json"
grep -aFq 'older release' "$plugin/drive"
if compgen -G "$state/before-update.*" >/dev/null; then exit 1; fi
run
cmp expected "$state/state.json"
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
cmp expected "$state/state.json"
cmp expected-drive "$plugin/drive"
cmp "$repo/omarchy-drive.service" "$units/omarchy-drive.service"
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
cmp expected "$state/state.json"
echo 'Installer checks passed.'

script="$repo/uninstall.sh"
reject --yes
grep -q 'Another Drive installation' output
mv "${plugin%/*}/legacy.drive" "$sandbox/old-plugin"
reject --yes
grep -q 'differs from this release' output
cp "$repo/omarchy-drive.service" "$units/"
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
run --yes
[[ ! -e $plugin && -f $HOME/stopped && -f $HOME/reloaded ]]
[[ ! -e $units/omarchy-drive.timer && ! -e $units/omarchy-drive.service ]]
[[ -f $state/versions/saved && -f $units/unrelated.service ]]
cmp expected "$state/state.json"
cmp expected-config "$RCLONE_CONFIG"
run --yes
grep -q 'Nothing to remove' output
echo 'Uninstaller checks passed.'
