#!/usr/bin/env bash
# Create a standalone distribution from a clean release tree, never an installed plugin.
set -euo pipefail
umask 022
[[ $# == 1 ]] || { echo 'Usage: scripts/bundle.sh OUTPUT_DIRECTORY' >&2; exit 2; }
mkdir -p -- "$1"
out=$(realpath -- "$1")
cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.."
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
name=omarchy-drive-linux-amd64
root="$work/$name"
plugin=community.omarchy-drive
mkdir -p "$root"/{bin,licenses,lib,systemd,folio/omarchy-drive} "$root/$plugin"/{ui,i18n}
cp LICENSE README.md uninstall.sh folio.sh "$root/"
cp folio/omarchy-drive/{manifest.json,link} "$root/folio/omarchy-drive/"
cp lib/{installation,deployment,doctor}.sh "$root/lib/"
cp systemd/omarchy-drive.{timer,service} "$root/systemd/"
cp "$plugin"/{manifest.json,*.qml} "$root/$plugin/"
cp "$plugin"/ui/*.qml "$root/$plugin/ui/"
cp "$plugin"/i18n/*.json "$root/$plugin/i18n/"
mkdir -p "$root/docs/images"
cp docs/*.md "$root/docs/"
cp docs/images/*.{png,svg} "$root/docs/images/"
export GOTOOLCHAIN=local GOOS=linux GOARCH=amd64 GOAMD64=v1 CGO_ENABLED=0 GOWORK=off
# Avoid host paths, local VCS metadata and a runtime dependency on the build host's libc.
go build -mod=readonly -trimpath -buildvcs=false -o "$root/bin/drive" ./cmd/drive
go mod verify
go_license="$(go env GOROOT)/LICENSE"
# Arch installs the license separately from the toolchain.
if [[ ! -f $go_license ]]; then go_license=/usr/share/licenses/go/LICENSE; fi
cp "$go_license" "$root/licenses/Go-LICENSE"
text=$(go list -mod=readonly -m -f '{{.Dir}}' golang.org/x/text)
cp "$text/LICENSE" "$root/licenses/x-text-LICENSE"
cp "$text/PATENTS" "$root/licenses/x-text-PATENTS"
digest=$(sha256sum < "$root/bin/drive")
grep -Fxq "readonly bundle_sha256=''" install.sh
sed "s/^readonly bundle_sha256=''$/readonly bundle_sha256='${digest%% *}'/" install.sh > "$root/install.sh"
chmod 755 "$root"/{install.sh,uninstall.sh,folio.sh,folio/omarchy-drive/link,bin/drive}
# Normalize timestamps and owners so the same sources and toolchain yield the same archive.
tar --sort=name --mtime=@0 --owner=0 --group=0 --numeric-owner --mode='u+rwX,go+rX,go-w' \
  -C "$work" -cf - "$name" | gzip -n > "$work/$name.tar.gz"
(cd "$work" && sha256sum "$name.tar.gz" > SHA256SUMS)
cp "$work/$name.tar.gz" "$work/SHA256SUMS" "$out/"
