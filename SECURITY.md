# Security policy

## Report a vulnerability privately

Use [Report a vulnerability](https://github.com/wayneoco/omarchy-drive/security/advisories/new) to contact the maintainer through GitHub’s private reporting channel. Do not file a public issue or pull request for an undisclosed vulnerability.

Examples include access to another account’s data, unintended writes outside a chosen folder, credential exposure, or a bypass of deletion, upload or recovery checks. If unsure whether a problem is security-sensitive, start privately.

Please include:

- Drive, rclone and Omarchy versions, and the affected operation.
- The expected behavior, actual result and likely impact.
- Minimal reproduction steps using a temporary local alias and invented file names, if safe to reproduce.

Even in private, **never send authentication tokens, rclone configuration, private files, entire logs, cache contents or the Drive state directory**. Redact account names, personal paths and identifiers. If a credential was exposed, revoke or rotate it through the provider.

## Supported versions

Security fixes target the [latest stable release](https://github.com/wayneoco/omarchy-drive/releases/latest). Include the affected version even if you cannot safely update. Do not force-unmount a writable account, discard cached edits or repeat a destructive operation to verify a report. See [interrupted writes](docs/mounting.md#cache-and-interrupted-writes) before upgrading.
