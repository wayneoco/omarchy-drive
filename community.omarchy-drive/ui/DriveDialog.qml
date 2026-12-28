pragma ComponentBehavior: Bound
import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import QtQuick.Dialogs
import Quickshell
import Quickshell.Io

import qs.Commons as Commons
import qs.Ui as Ui

Scope {
  id: shell
  required property var request
  required property string executable
  signal dismissed()
  signal stopRequested(string run)
  readonly property var dialogWindow: app
  FloatingWindow {
    id: app
    readonly property var page: pages.currentItem
    title: page ? page.heading + " · Omarchy Drive" : "Omarchy Drive"
    readonly property bool compact: !wide && ["upload", "switch"].includes(requestAction) && pages.depth <= 2
    readonly property bool wide: ["manage", "activity"].includes(requestAction) || !!page?.wide
    implicitWidth: Commons.Style.space(compact ? 460 : wide ? 650 : 526)
    implicitHeight: Commons.Style.space(compact ? 286 : wide ? 556 : 444)
    minimumSize: Qt.size(370, compact ? 260 : 430)
    visible: true
    onVisibleChanged: if (!visible) shell.dismissed()
    readonly property color bg: Commons.Color.popups.background
    readonly property color fg: Commons.Color.popups.text
    readonly property color accent: Commons.Color.accent
    readonly property color muted: Qt.tint(bg, Qt.alpha(fg, 0.72))
    readonly property color surface: Qt.tint(bg, Qt.alpha(fg, 0.045))
    color: bg
    readonly property string requestAction: shell.request.action
    readonly property var account: shell.request.account
    property var state
    property var pending: null
    readonly property bool busy: pending !== null
    property string problem: ""
    property bool applying: false

    function call(args, success) {
      if (busy) return
      problem = ""
      pending = success
      query.exec([shell.executable, "rpc"].concat(args))
    }
    Process {
      id: query
      stdout: StdioCollector { id: output }
      onExited: code => {
        const done = app.pending
        app.pending = null
        app.applying = false
        let data
        try { data = JSON.parse(output.text) } catch (e) { app.problem = "Drive did not respond. Check the installation."; return }
        if (code !== 0 || data?.error) app.problem = data?.error || "Drive operation failed."
        else done(data)
      }
    }
    function refreshMounts() {
      call(["mounts"], rows => {
        if (page) page.accounts = rows
        else push(mountsPage, {accounts: rows})
      })
    }
    function mountArgs(action, entry) {
      const target = ["open-mount", "unmount"].includes(action) ? entry.path : JSON.stringify({name: entry.name, type: entry.type})
      return [action, target, entry.token]
    }
    function openMount(entry) {
      call(mountArgs("open-mount", entry), url => {
        if (!Qt.openUrlExternally(url)) problem = "Could not open the file manager."
      })
    }
    function applyMount(args) {
      applying = true
      call(args, () => {
        back()
        refreshMounts()
      })
    }
    function canChangeMount(entry) {
      if (entry.status !== "mounted") return entry.status === "available" && !entry.recovery
      return !entry.writable || (entry.pending === 0 && entry.uploading === 0 && !entry.problem)
    }
    function changeMount(entry) {
      if (!canChangeMount(entry)) return
      const mounted = entry.status === "mounted"
      const detail = entry.name + ":  ·  " + entry.type + "\n\n" + entry.path + "\n\n" + (mounted
          ? "Close files and terminals using this folder. The empty mount folder stays on disk."
          : "Browse the entire account in your file manager. Opening files uses your network connection. The mount will not restart automatically.")
      confirm(mounted ? "Unmount account?" : "Mount read-only?", detail, mounted ? "Unmount" : "Mount",
              () => applyMount(mountArgs(mounted ? "unmount" : "mount", entry)),
              mounted ? "Cloud files and sync schedules are not removed." : "This is not a backup. Cloud files remain online.")
    }
    function writeMount(entry) {
      if (entry.status !== "available") return
      const recover = entry.recovery
      const action = recover ? "recover-mount" : "mount-write"
      push(reviewPage, {
        heading: recover ? "Recover writable mount?" : "Mount with write access?",
        warning: (recover ? "Only recover on the same original account. This replays pending uploads. " : "") +
                 "Edits and deletions affect the cloud directly, bypassing sync protections.",
        text: entry.name + ":  ·  " + entry.type + "\n" + entry.path +
              "\nSync waits until unmount. Close files and finish uploads first.",
        cacheSettings: entry,
        button: recover ? "Recover" : "Mount writable",
        accept: (cacheMax, reserve) => applyMount(mountArgs(action, entry).concat(String(cacheMax), String(reserve)))
      })
    }
    function finish(args) { call(args, () => shell.dismissed()) }
    function push(component, props) { pages.push(component, props, StackView.Immediate) }
    function back() {
      if (busy) return
      problem = ""
      if (page?.creatingFolder) page.cancelFolder()
      else if (pages.depth > 1) pages.pop(StackView.Immediate)
    }
    function confirm(heading, text, button, accept, warning = "") {
      push(reviewPage, {heading, text, button, accept, warning})
    }
    function select(heading, choices, choose) { push(choicesPage, {heading, choices, choose}) }
    function local(file, choose) { push(localPage, {file, choose}) }
    function browse(files, chosen) { push(browserPage, {files, chosen}) }
    function basename(path) { return path.slice(path.lastIndexOf("/") + 1) }
    function joined(parent, leaf) { return parent ? parent + "/" + leaf : leaf }
    function once(direction, path, remote, token = "", folder = false) {
      const cloud = account.name + ":" + remote
      const route = direction === "Upload" ? path + "\n→ " + cloud : cloud + "\n→ " + path
      const args = ["start", "once", direction, path, remote, JSON.stringify(account)]
      if (direction === "Upload") args.push(token)
      confirm(direction, route + "\n\nFiles found at the destination will be skipped.", direction, () => finish(args),
              folder ? "Includes hidden files. Review the folder contents and avoid changes during upload." : "")
    }
    function providerLabel(remote) {
      return remote.type === "drive" ? "Google Drive" : remote.type + "  ·  Unsupported"
    }
    function selectAccount(remote) {
      const apply = () => finish(["switch", JSON.stringify(remote)])
      if (remote.type === "drive") {
        apply()
        return
      }
      confirm("Use unsupported provider?",
              remote.name + ":  ·  " + remote.type + "\n\nTest with disposable files first. Keep an independent backup. Switching does not move folders or change schedules.",
              "Use anyway", apply,
              "Only Google Drive is officially supported. Other providers are experimental. Stale file listings can cause overwrites without a saved version.")
    }
    function start(action) {
      if (["add", "upload", "download"].includes(action) && !account) action = "switch"
      if (action === "switch") {
        call(["accounts"], configured => {
          const options = configured.slice()
          for (const j of state.jobs)
            if (!options.some(a => a.name === j.account.name && a.type === j.account.type)) options.push(j.account)
          if (!options.length) { problem = "No remotes found. Run rclone config first."; return }
          select("Choose a remote", options.map((a, i) => a.name + ":  ·  " + providerLabel(a) +
            (i >= configured.length ? "  ·  unavailable" : "") +
            (a.name === account?.name && a.type === account?.type ? "  ·  selected" : "")),
            i => selectAccount(options[i]))
        })
      } else if (action === "upload") {
        select("Upload to " + account.name + ":", ["File", "Folder"], i => local(i === 0, path =>
          call(["upload-source", path, i ? "folder" : "file"], token =>
            browse(false, dest => once("Upload", path, i ? joined(dest, basename(path)) : dest, token, i === 1)))))
      } else if (action === "download") {
        browse(true, (src, folder) => local(false, dest => once("Download", folder ? joined(dest, basename(src)) : dest, src)))
      } else if (action === "add") {
        push(settingsPage, {job: null, creating: true, chosen: (mode, minutes) => local(false, path =>
          browse(false, remote => call(["draft", JSON.stringify({local: path, remote, account: app.account, mode, minutes})],
            job => protections(job, true))))})
      } else if (action === "manage") {
        const id = shell.request.jobId
        if (!id && !state.jobs.length) { start("add"); return }
        if (!id) { select("Manage folders", state.jobs.map(j => j.local), i => push(detailsPage, {job: state.jobs[i]})); return }
        const job = state.jobs.find(j => j.id === id)
        if (job) push(detailsPage, {job})
        else problem = "Mapping no longer exists. Reopen Drive."
      } else if (action === "interruption") {
        const token = shell.request.jobId
        call(["interruption"], current => {
          if (!token || token !== current) {
            problem = "Transfer changed. Reopen Drive to check its status."
            return
          }
          const label = state.active || "Unfinished transfer"
          const detail = state.active_id === "manual"
            ? "Check the destination before downloading or uploading again. Files found at the destination will be skipped."
            : "Drive will pause the affected mapping. Compare both folders before retrying."
          confirm("Transfer interrupted", label + "\n\n" + detail, "Mark interrupted",
            () => finish(["resolve-interruption", token]),
            "Confirm only if the transfer has stopped. Nothing will be retried or undone.")
        })
      } else if (action === "stop") {
        const run = shell.request.jobId
        if (!run || !state.active || state.active_run?.log !== run) {
          problem = "That transfer has ended. Reopen Drive to see current activity."
          return
        }
        const twoWay = state.active_run.mode === "Two-way"
        const mapped = state.active_id !== "manual"
        const detail = state.active_run.mode + " · " + state.active + "\n\n" + (twoWay
          ? "Drive will finish syncing this folder, pause its schedule and skip the rest of this batch. Other schedules are unchanged."
          : mapped
          ? "This mapping will pause for review. Remaining folders in this batch will be skipped. Other schedules are unchanged."
          : "Check the destination before retrying. One-time transfers skip files found at the destination.")
        confirm(twoWay ? "Pause after sync?" : "Stop transfer?", detail, twoWay ? "Pause after sync" : "Stop transfer", () => {
          applying = true
          call(["stop", run], () => {
            shell.stopRequested(run)
            pages.clear(StackView.Immediate)
            confirm(twoWay ? "Pause requested" : "Stop requested", twoWay
              ? "This sync will finish normally. Check Activity before resuming the mapping."
              : "Wait for Drive to finish stopping. Check Activity and compare both folders before retrying.", "Close", () => shell.dismissed())
          })
        }, twoWay ? "Two-way sync must finish to protect its sync history." : "Changes already made will not be undone. Stopping can take time.")
      } else if (action === "activity") {
        push(activityPage, {})
      } else problem = "Unknown Drive action."
    }
    Component.onCompleted: {
      if (requestAction === "mounts") refreshMounts()
      else if (requestAction === "preferences") call(["preferences"], settings => push(preferencesPage, {settings}))
      else if (requestAction === "about") call(["about"], info => push(aboutPage, {info}))
      else call(["state"], data => {
        state = data
        start(requestAction)
      })
    }

    function recoverVersion(job, side, entry) {
      push(localPage, {file: false, recovering: true, choose: dir => {
        const args = [job.id, side, JSON.stringify(entry), dir]
        call(["preview-restore"].concat(args), preview => {
          confirm("Restore a copy?", preview.text, "Restore copy", () =>
            applyVersion("restore", args, preview.fingerprint), "Existing files cannot be overwritten. The archived version stays in place.")
        })
      }})
    }
    function reviewCleanup(job, side, days) {
      const args = [job.id, side, String(days)]
      call(["preview-cleanup"].concat(args), preview => {
        confirm("Delete old versions?", preview.text, "Delete versions", () =>
          applyVersion("cleanup", args, preview.fingerprint), "Only the listed archived files will be deleted. This cannot be undone.")
      })
    }
    function applyVersion(action, args, fingerprint) {
      if (busy) return
      applying = true
      call([action].concat(args, [fingerprint]), message => {
        pages.clear(StackView.Immediate)
        confirm(action === "restore" ? "Copy restored" : "Cleanup complete", message, "Close", () => shell.dismissed())
      })
    }

    function guidance(reason) {
      switch (reason) {
      case "local": return "Check that the original folder is mounted and accessible. If it was replaced, create a new mapping."
      case "remote": return "Check the saved remote name, type and credentials in rclone. Switching dashboard accounts does not reassign a mapping."
      case "cancelled": return "Stopped by request. Compare both folders and check for partial changes before retrying."
      case "interrupted": return "Transfer interrupted. Compare both folders before retrying."
      case "deletions": return "Deletion limit reached. Restore any unexpected missing files before approving changes."
      case "both": return "Files appeared on both sides. Review the first merge carefully: newer files win collisions."
      case "listing": return "Drive could not list both folders. Check connectivity and permissions."
      default: return "Check the transfer log, available space and folder permissions before retrying."
      }
    }
    function retryJob(row) {
      const meta = row[5]
      if (row[2] || !meta?.log || row[3] === "manual" || state.active) return null
      const job = state.jobs.find(j => j.id === row[3])
      if (!job?.failed || !job.paused || job.account.name !== row[4] || job.mode !== meta.mode || job.reason !== meta.reason) return null
      return state.history.find(h => h[3] === job.id)?.[5]?.log === meta.log ? job : null
    }
    function showLog(row) {
      const meta = row[5]
      const id = meta ? meta.log : row[3]
      if (!id) { problem = "No log was saved for this transfer."; return }
      const label = (row[4] || "gdrive") + ":" + row[1]
      const job = retryJob(row)
      const warning = !meta ? "Older shared log. It may describe a different transfer."
                    : row[2] ? "" : guidance(meta.reason) + (row[3] === "manual"
                      ? " Select the original account and choose the source and destination again. Files found at the destination are skipped." : "")
      call(["log", id], text => confirm(meta ? "Transfer log" : "Shared log", label + "\n" +
        new Date(row[0] * 1000).toLocaleString() + "\n\n" + (text || "No log output."),
        job ? "Preview retry" : "Close", () => {
          if (job) review("retry", {job, log: meta.log}, job)
          else shell.dismissed()
        }, warning))
    }

    function describe(j) {
      const cadence = {0: "Manual", 15: "Every 15 minutes", 60: "Hourly", 1440: "Daily"}
      return j.local + "\n" + j.account.name + ":" + j.remote + "\n\n" + j.mode + "  ·  " + cadence[j.minutes] +
        "\nVersion history: " + (j.versions ? "On" : "Off") + "\nExclusions: " + ((j.exclude || []).join(", ") || "None")
    }
    function protections(job, creating) {
      push(protectionPage, {job, creating, chosen: (exclude, versions) => {
        const draft = Object.assign({}, job, {exclude, versions})
        if (JSON.stringify(job.exclude || []) !== JSON.stringify(exclude)) draft.ready = false
        if (creating) review("add", draft, draft)
        else review("run", [job, exclude, versions], draft)
      }})
    }
    function settings(job) {
      push(settingsPage, {job, creating: false, chosen: (mode, minutes) => {
        const args = [job, mode, minutes]
        if (mode === job.mode) finish(["start", "settings", JSON.stringify(args)])
        else review("settings", args, Object.assign({}, job, {mode, minutes, ready: false}))
      }})
    }
    function review(action, payload, job) {
      const warnings = {
        "Backup": "Local → remote. Changed files are replaced. Extras are kept.",
        "Download": "Remote → local. Changed files are replaced. Extras are kept.",
        "Mirror": "Local → remote. Extra remote files will be DELETED (10-file limit). Not a transaction.",
        "Two-way": !job.ready || job.waiting ? "Fresh merge: newer files win collisions. Missing files may reappear. Keep an independent backup." :
          "Deletions can propagate BOTH ways (10% limit). Conflicts keep numbered copies."
      }
      const raw = JSON.stringify(payload)
      call(["preview", action, raw], log => {
        const change = action === "settings" ? payload[0].mode + " → " : ""
        const retry = action === "retry"
        const notice = retry ? "This retries the whole mapping, which stays paused until you resume it.\n\n" : ""
        confirm(change + job.mode + " · review changes", notice + describe(job) + "\n\n" + log,
                retry ? "Retry now" : action === "add" ? "Start transfer" : "Apply & run", () => finish(["start", action, raw]), warnings[job.mode])
      })
    }

    Component { id: mountsPage; Mounts { app: shell.dialogWindow } }
    Component { id: preferencesPage; Preferences { app: shell.dialogWindow } }
    Component { id: aboutPage; About { app: shell.dialogWindow } }
    Component { id: activityPage; Activity { app: shell.dialogWindow } }
    Component { id: versionsPage; Versions { app: shell.dialogWindow } }
    Component { id: browserPage; Browser { app: shell.dialogWindow } }
    Component { id: protectionPage; Protections { app: shell.dialogWindow } }
    Component { id: settingsPage; SyncSettings { app: shell.dialogWindow } }
    Component {
      id: choicesPage
      ListView {
        id: choicesList
        required property string heading
        required property var choices
        required property var choose
        clip: true
        spacing: 6
        model: choices
        readonly property string glyph: shell.request.action === "upload" ? "󰕒" : shell.request.action === "activity" ? "󰋚" : "󰅧"
        ScrollBar.vertical: ScrollBar {}
        delegate: ItemDelegate {
          required property string modelData
          required property int index
          width: choicesList.width
          id: choice
          padding: Commons.Style.space(14)
          background: Rectangle {
            radius: 8
            color: choice.hovered || choice.activeFocus ? Qt.alpha(app.accent, 0.16) : app.surface
          }
          contentItem: RowLayout {
            spacing: 12
            Label { color: app.accent; font.pixelSize: Commons.Style.font.icon; text: shell.request.action === "upload" ? (choice.index ? "󰉋" : "󰈔") : shell.request.action === "activity" ? "󰋚" : "󰅧" }
            Label { Layout.fillWidth: true; text: choice.modelData; textFormat: Text.PlainText; wrapMode: Text.Wrap }
            Label { text: ""; color: app.muted }
          }
          onClicked: choicesList.choose(index)
        }
      }
    }
    Component {
      id: localPage
      ColumnLayout {
        id: picker
        required property bool file
        property bool recovering: false
        required property var choose
        property string path: ""
        function selected(url) {
          const value = url.toString()
          if (!value.startsWith("file:///")) { app.problem = "Choose a local path."; return }
          path = decodeURIComponent(value.substring(7))
          choose(path)
        }
        readonly property string heading: file ? "Choose a local file" : "Choose a local folder"
        readonly property string glyph: file ? "󰈔" : "󰉋"
        readonly property string actionLabel: path ? "Continue" : file ? "Choose file…" : "Choose folder…"
        function submit() {
          if (path) choose(path)
          else if (file) fileDialog.open()
          else folderDialog.open()
        }
        Label {
          text: picker.path || (picker.recovering ? "Choose a folder inside your home directory, outside synced and hidden folders. Drive will preview the destination first." : shell.request.action === "download" ? "Choose where to save the download." : shell.request.action === "add" ? "Choose the local folder to sync." : "Choose what to upload to " + app.account.name + ":")
          textFormat: Text.PlainText; wrapMode: Text.Wrap; Layout.fillWidth: true
        }
        DriveButton { visible: !!picker.path; text: "Change…"; onClicked: picker.file ? fileDialog.open() : folderDialog.open() }
        Item { Layout.fillHeight: true }
        FileDialog { id: fileDialog; onAccepted: picker.selected(selectedFile) }
        FolderDialog { id: folderDialog; onAccepted: picker.selected(selectedFolder) }
      }
    }
    Component {
      id: detailsPage
      ColumnLayout {
        id: details
        required property var job
        readonly property string heading: app.basename(job.local)
        readonly property bool wide: true
        readonly property var latest: app.state.history.find(row => row[3] === job.id)
        readonly property var success: app.state.history.find(row => row[3] === job.id && row[2])
        readonly property string glyph: "󰉋"
        readonly property string actionLabel: "Preview & run"
        function submit() { app.review("run", [job, job.exclude || [], !!job.versions], job) }
        spacing: 12
        Label {
          visible: details.job.failed === true
          Layout.fillWidth: true; wrapMode: Text.Wrap; color: Commons.Color.urgent
          text: app.guidance(details.job.reason || (details.job.blocked ? "deletions" : "transfer")) + " Review and run successfully before resuming."
        }
        FolderSummary {
          Layout.fillHeight: true; Layout.fillWidth: true; job: details.job
          active: app.state.active_id === details.job.id
          lastSuccess: details.job.last_success || details.success?.[0] || 0
          onOpenFolder: app.call(["folder", details.job.id], url => {
            if (!Qt.openUrlExternally(url)) app.problem = "Could not open the file manager."
          })
        }
        Flow {
          Layout.fillWidth: true; spacing: 6
          DriveButton { text: "Edit sync"; onClicked: app.settings(details.job) }
          DriveButton { text: "Protections"; onClicked: app.protections(details.job, false) }
          DriveButton { text: "Versions"; onClicked: app.push(versionsPage, {job: details.job}) }
          DriveButton { text: details.job.paused ? "Resume" : "Pause"; enabled: !details.job.failed; onClicked: app.finish([details.job.paused ? "resume" : "pause", details.job.id]) }
          DriveButton { text: "View log"; visible: !!details.latest; onClicked: app.showLog(details.latest) }
          DriveButton { text: "Remove mapping"; quiet: true; foreground: Commons.Color.urgent; onClicked: app.confirm("Remove mapping?", app.describe(details.job) + "\n\nBoth folders and their contents will remain.", "Remove", () => app.finish(["remove", details.job.id])) }
        }
      }
    }
    Component {
      id: reviewPage
      ColumnLayout {
        id: review
        required property string heading
        required property string text
        required property string button
        required property var accept
        required property string warning
        readonly property bool wide: !!warning || button === "Close"
        readonly property string glyph: button === "Remove" ? "󰆴" : "󰈈"
        readonly property string actionLabel: button
        // A double-click on Preview must not also approve the transfer.
        property var cacheSettings: null
        readonly property bool canSubmit: !guard.running && (!cacheSettings || (cacheMax.validSize && reserve.validSize))
        Timer {
          id: guard
          interval: Qt.styleHints.mouseDoubleClickInterval
          running: review.button !== "Close"
        }
        function submit() {
          if (!canSubmit) return
          if (cacheSettings) accept(Number(cacheMax.text), Number(reserve.text))
          else accept()
        }
        spacing: cacheSettings ? 6 : 12
        Label {
          visible: !!review.warning
          Layout.fillWidth: true
          text: review.warning; textFormat: Text.PlainText; wrapMode: Text.Wrap
          color: app.accent
        }
        Readout { text: review.text }
        GridLayout {
          visible: !!review.cacheSettings
          Layout.fillWidth: true
          columns: 2
          Label { text: "Cache limit (GiB)" }
          Label { text: "Keep free (GiB)" }
          component CacheSize: Ui.TextField {
            Layout.fillWidth: true
            Layout.minimumWidth: 0
            inputMethodHints: Qt.ImhDigitsOnly
            maximumLength: 4
            validator: RegularExpressionValidator { regularExpression: /[0-9]{1,4}/ }
            readonly property bool validSize: acceptableInput && Number(text) >= 1 && Number(text) <= 1024
          }
          CacheSize { id: cacheMax; Accessible.name: "Cache limit (GiB)"; text: String(review.cacheSettings?.cacheMax || 5) }
          CacheSize { id: reserve; Accessible.name: "Keep free (GiB)"; text: String(review.cacheSettings?.reserve || 2) }
          Label {
            Layout.columnSpan: 2
            text: "1–1024 GiB each. Soft limits, not quotas."
            color: cacheMax.validSize && reserve.validSize ? app.muted : app.accent
          }
        }
      }
    }
    component Readout: ScrollView {
      id: box
      property alias text: area.text
      Layout.fillWidth: true; Layout.fillHeight: true; Layout.minimumHeight: 60
      contentWidth: availableWidth
      clip: true
      background: Rectangle { radius: 9; color: app.surface; border.color: Qt.alpha(app.fg, 0.12) }
      TextArea { id: area; padding: 14; background: null; color: app.fg; readOnly: true; selectByMouse: true; wrapMode: TextEdit.Wrap; textFormat: TextEdit.PlainText }
    }
    Pane {
      anchors.fill: parent
      padding: Commons.Style.space(18)
      background: Rectangle { color: app.bg }
      font.family: Commons.Style.font.family
      font.pixelSize: Commons.Style.font.body
      palette.window: app.bg
      palette.windowText: app.fg
      palette.text: app.fg
      palette.base: app.surface
      palette.button: app.surface
      palette.buttonText: app.fg
      palette.highlight: app.accent
      palette.highlightedText: app.bg
      palette.mid: app.muted
      palette.light: app.surface
      palette.dark: app.surface
      Shortcut { sequence: "Alt+Left"; onActivated: app.back() }
      Shortcut { sequence: "Escape"; enabled: !app.applying; onActivated: shell.dismissed() }
      ColumnLayout {
        anchors.fill: parent
        spacing: 14
        RowLayout {
          spacing: 12
          Rectangle {
            implicitWidth: Commons.Style.space(46); implicitHeight: implicitWidth
            radius: 11; color: Qt.alpha(app.accent, 0.11)
            Label { anchors.centerIn: parent; text: app.page?.glyph || "󰅧"; color: app.accent; font.pixelSize: Commons.Style.space(23) }
          }
          ColumnLayout {
            Layout.fillWidth: true
            spacing: 4
            Label { text: "OMARCHY DRIVE"; color: app.accent; font.bold: true; font.letterSpacing: 1.4; font.pixelSize: Commons.Style.space(10) }
            Label {
              Layout.fillWidth: true; font.bold: true; font.pixelSize: Commons.Style.space(18)
              text: app.page?.heading || "Drive"; textFormat: Text.PlainText; elide: Text.ElideMiddle
            }
          }
          BusyIndicator { running: app.busy; visible: running; implicitWidth: 28; implicitHeight: 28 }
        }
        Label { visible: app.problem !== ""; text: app.problem; textFormat: Text.PlainText; wrapMode: Text.Wrap; Layout.fillWidth: true; maximumLineCount: 4; elide: Text.ElideRight; color: app.accent }
        StackView { id: pages; enabled: !app.busy; Layout.fillWidth: true; Layout.fillHeight: true; clip: true }
        Rectangle { Layout.fillWidth: true; implicitHeight: 1; color: Qt.alpha(app.fg, 0.12) }
        Item {
          Layout.fillWidth: true
          implicitHeight: Math.max(cancel.implicitHeight, backButton.implicitHeight, submitButton.implicitHeight)
          DriveButton {
            id: backButton
            anchors.left: parent.left
            text: "Back"; iconText: ""; visible: pages.depth > 1 || !!app.page?.creatingFolder
            enabled: !app.busy; onClicked: app.back()
          }
          DriveButton {
            id: cancel
            enabled: !app.applying
            anchors.right: submitButton.visible ? submitButton.left : parent.right
            anchors.rightMargin: submitButton.visible ? 6 : 0
            visible: submitButton.text !== "Close"
            text: app.requestAction === "stop" && !!app.page?.warning ? "Keep running" : (["about", "activity", "stop"].includes(app.requestAction) || (app.requestAction === "mounts" && pages.depth === 1)) ? "Close" : "Cancel"
            width: app.width < 440 ? implicitWidth : 116
            onClicked: shell.dismissed()
          }
          DriveButton {
            id: submitButton
            anchors.right: parent.right
            text: app.page?.actionLabel || ""; visible: !!text; primary: true
            horizontalPadding: app.width < 440 ? 6 : 12
            readonly property real available: parent.width - cancel.width - (backButton.visible ? backButton.width + 6 : 0) - 6
            width: Math.max(0, Math.min(available, Math.max(implicitWidth, app.width < 440 ? 0 : 125)))
            enabled: !app.busy && (app.page?.canSubmit ?? true)
            onClicked: app.page.submit()
          }
        }
      }
    }
  }
}
