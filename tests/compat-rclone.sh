#!/usr/bin/env bash
# Download into runner scratch space. Never replace an installed rclone.
set -euo pipefail
case ${1:-} in
  latest)
    release=$(gh api repos/rclone/rclone/releases/latest)
    tag=$(jq -er '.tag_name | select(test("^v[0-9]+[.][0-9]+[.][0-9]+$"))' <<<"$release")
    digest=$(jq -er --arg name "rclone-$tag-linux-amd64.zip" \
      '.assets[] | select(.name == $name) | .digest | select(test("^sha256:[a-f0-9]{64}$"))' <<<"$release")
    checksum=${digest#sha256:}
    ;;
  baseline)
    # Hold rclone constant when testing Go module upgrades.
    tag=v1.76.1
    checksum=76e009a1d5d9325eeec3f9e0f6140c48f7b06a8cc66cec4d8ce8f1024ffa6c31
    ;;
  *) echo 'Expected latest or baseline' >&2; exit 2 ;;
esac
work=$(mktemp -d "${RUNNER_TEMP:?}/rclone.XXXXXXXX")
cd "$work"
archive="rclone-$tag-linux-amd64.zip"
gh release download "$tag" --repo rclone/rclone --pattern "$archive"
printf '%s  %s\n' "$checksum" "$archive" | sha256sum --check
unzip -j "$archive" "rclone-$tag-linux-amd64/rclone"
printf '%s\n' "$work" >> "${GITHUB_PATH:?}"
printf 'version=%s\n' "$tag" >> "${GITHUB_OUTPUT:?}"
