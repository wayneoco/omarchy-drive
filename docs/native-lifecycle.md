# Native plugin lifecycle proposal

**Design for 0.18, not installation instructions.** Keep using the [supported installer](installation.md). The current checkout is not a native install source. This proposal does not move any files or change scheduling.

## What Omarchy can manage

On Omarchy 4.6.3, `omarchy plugin add` clones a repository, validates a root manifest and refuses an occupied plugin ID. Update follows the remote default branch, not the latest release tag. Removal deletes a Git checkout. None of these commands consults Drive’s lock, deploys user services or checks for pending uploads. A Git update also runs new QML with the user's permissions; release attestations for a worker do **not** authenticate that QML.

In a disposable home, the native validator accepted a root manifest pointing to `community.omarchy-drive/BarWidget.qml`. A local Git update and removal both succeeded while the Drive lock was held. A separate worker with its own manifest still answered About after removal, but the original service pointed at a missing executable. Re-adding the plugin did not install a worker. These checks used simulated shell IPC and service management, not a live desktop. Directory restoration was tested separately from service rollback.

## One setup path, separate ownership

| Owner | Files and responsibilities |
| --- | --- |
| Omarchy | Git-managed `community.omarchy-drive` widget, dialogs and translations. Keep the ID and bar placement. No worker, cache or generated configuration in the checkout. |
| Drive setup | A private `~/.local/lib/omarchy-drive/` containing the worker, matching release metadata and a recovery/maintenance entry point usable without a widget. Manage both user units under the existing Drive lock. |
| User | Existing rclone configuration, state, preferences, logs, version history, bisync listings and writable caches. Never move or reset them to install, repair or remove the widget. |

The proposed entry point is native add followed by explicit runtime setup. A missing or unsupported runtime must show setup or repair instructions, not an empty dashboard. Never download or execute a worker just because QML loaded. Reuse the verified bundle or a local source build as inputs to the same guarded deployment, not two independent deployment implementations. If a safe single setup flow is not possible, keep the current installer rather than advertise a one-command install.

Before exposing operations, query a read-only compatibility endpoint. Check the supported interface and capabilities, not equality with a release version. Block incompatible requests at the worker as well as in the UI, including requests from a dialog opened before an upgrade. Do not send credentials or private state in diagnostics. Keep recovery available through the matching installed runtime even if the widget is missing or incompatible. Show widget and worker versions separately. Verify translation lookup and component loading before choosing a nested entry point; validation alone is insufficient.

## Removal policy to approve

**Recommendation: removing the widget stops admission of new scheduled work.** Do not terminate running transfers, detach mounts or discard edits. Native removal cannot disable the timer or clean up the runtime. A timer tick without an associated widget must exit without starting a transfer. A fresh clone must not silently reactivate prior schedules.

- Bind scheduling to an explicitly activated installation, not just the existence of `manifest.json`. Test a checkout-local activation marker paired with private runtime state. Missing, replaced or unverifiable activation must fail closed. The marker is not a security boundary against same-user code.
- Check activation under the Drive lock before admitting scheduled work. Native removal is outside that lock: define the last successful check as admission, and test removal before and after it, including between jobs. Do not promise instantaneous cancellation.
- Describe residual timer wakeups and any still-running mounts in setup, diagnostics and removal instructions. Provide an independent, tested way to inspect uploads, recover and unmount without re-enabling schedules. Full removal must check for transfers, interrupted records, mounts and recovery obligations, then disable scheduling and remove owned components only. Retain user data.

## Delivery gates

1. **Runtime boundary, no native switch.** Keep the current installation path usable. Introduce the compatibility contract and test old/new/missing combinations. Stage runtime files and units beside their destinations, recognize only exact prior units, and verify the candidate against saved state. Test rollback on each replacement, reload failure and conflicting edits. Preserve backups and diagnostics. No automatic updates.
2. **Recovery and scheduling without the widget.** Prove maintenance works with the checkout deleted. Test pending edits with a disposable writable mount, recovery to identical bytes, activation loss, removal during a batch and re-add without schedule reactivation. The old service path must no longer be required. Do not expose native add before these checks pass.
3. **Native setup and migration.** Stage a validated Git checkout at a reviewed revision before taking the lock. Recheck ownership, compatibility, mounts and idle state under lock. Back up the standalone plugin and units, including prior timer enablement and activity. Swap only identified destinations; restore those originals on failure. Never uninstall first or roll back user data. Quiesce UI actions across the switch and verify shell registration after deployment. Test concurrent native update/removal, power-loss recovery instructions and occupied IDs. If the checkout changes unexpectedly, stop and preserve evidence rather than overwrite it.
4. **Qualification and cutover.** Test fresh install, upgrade from 0.17, declined setup, disabled widget, native update, removal, re-add and complete uninstall in disposable homes and on an Omarchy desktop. Verify compact and desktop dialogs, translations, account bindings, schedules and unchanged baselines. Require hands-on acceptance for each build. Publish the root manifest and change installation guidance only when the safe runtime is available. Keep a documented migration path for existing installations.

Do not claim native removal is a complete uninstall or that Git updates have the release bundle's provenance. If the lifecycle cannot meet these gates, defer the switch.
