pragma ComponentBehavior: Bound
import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import QtQuick.Dialogs
import Quickshell
import Quickshell.Io

import qs.Commons as Commons

Scope {
  id: shell
  required property var request
  required property string executable
  signal dismissed()
  readonly property var dialogWindow: app
  FloatingWindow {
    id: app
    title: "Omarchy Drive"
    readonly property bool compact: ["upload", "switch"].includes(shell.request.action) && pages.depth <= 2
    implicitWidth: Commons.Style.space(compact ? 440 : 554)
    implicitHeight: Commons.Style.space(compact ? 274 : shell.request.action === "download" ? 542 : 462)
    minimumSize: Qt.size(370, compact ? 260 : 430)
    visible: true
    onVisibleChanged: if (!visible) shell.dismissed()
    readonly property color bg: Commons.Color.popups.background
    readonly property color fg: Commons.Color.popups.text
    readonly property color accent: Commons.Color.accent
    readonly property color muted: Qt.tint(bg, Qt.alpha(fg, 0.72))
    readonly property color surface: Qt.tint(bg, Qt.alpha(fg, 0.08))
    color: bg
    readonly property var account: shell.request.account
    property var state
    property var pending: null
    readonly property bool busy: pending !== null
    property string problem: ""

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
        let data
        try { data = JSON.parse(output.text) } catch (e) { app.problem = "Drive did not respond. Check the installation."; return }
        if (code !== 0 || data?.error) app.problem = data?.error || "Drive operation failed."
        else done(data)
      }
    }
    function finish(args) { call(args, () => shell.dismissed()) }
    function push(component, props) { pages.push(component, props, StackView.Immediate) }
    function back() {
      if (busy || pages.depth < 2) return
      problem = ""
      pages.pop(StackView.Immediate)
    }
    function confirm(heading, text, button, accept) {
      push(reviewPage, {heading, text, button, accept})
    }
    function select(heading, choices, choose) { push(choicesPage, {heading, choices, choose}) }
    function local(file, choose) { push(localPage, {file, choose}) }
    function browse(files, chosen) { push(browserPage, {files, chosen}) }
    function basename(path) { return path.slice(path.lastIndexOf("/") + 1) }
    function joined(parent, leaf) { return parent ? parent + "/" + leaf : leaf }
    function once(direction, path, remote) {
      const cloud = account.name + ":" + remote
      const route = direction === "Upload" ? path + "\n→ " + cloud : cloud + "\n→ " + path
      confirm(direction, route + "\n\nExisting files will be skipped.", direction,
              () => finish(["start", "once", direction, path, remote, JSON.stringify(account)]))
    }
    function start(action) {
      if (["add", "upload", "download"].includes(action) && !account) action = "switch"
      if (action === "switch") {
        call(["accounts"], configured => {
          const options = configured.slice()
          for (const j of state.jobs)
            if (!options.some(a => a.name === j.account.name && a.type === j.account.type)) options.push(j.account)
          if (!options.length) { problem = "No remotes found. Run rclone config first."; return }
          select("Choose a remote", options.map((a, i) => a.name + ":  ·  " + a.type +
            (i >= configured.length ? "  ·  unavailable" : "") +
            (a.name === account?.name && a.type === account?.type ? "  ·  selected" : "")),
            i => finish(["switch", JSON.stringify(options[i])]))
        })
      } else if (action === "upload") {
        select("Upload to " + account.name + ":", ["File", "Folder"], i => local(i === 0, path =>
          browse(false, dest => once("Upload", path, i ? joined(dest, basename(path)) : dest))))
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
      } else if (action === "activity") {
        if (!state.history.length) { problem = "No transfers yet."; return }
        const rows = state.history.map(h => (h[2] ? "Complete" : "Failed") + "  ·  " + (h[4] || "gdrive") + ":" + h[1] +
          "\n" + new Date(h[0] * 1000).toLocaleString())
        select("Recent activity · choose a transfer for its latest log", rows, i =>
          call(["log", state.history[i][3]], text => confirm("Latest log", text, "Close", () => shell.dismissed())))
      } else problem = "Unknown Drive action."
    }
    Component.onCompleted: call(["state"], data => {
      state = data
      start(shell.request.action)
    })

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
        confirm(change + job.mode + " · review changes", warnings[job.mode] + "\n\n" + describe(job) + "\n\n" + log,
                action === "add" ? "Start transfer" : "Apply & run", () => finish(["start", action, raw]))
      })
    }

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
        header: Heading { text: choicesList.heading; width: choicesList.width; bottomPadding: 16 }
        ScrollBar.vertical: ScrollBar {}
        delegate: ItemDelegate {
          required property string modelData
          required property int index
          width: choicesList.width
          id: choice
          padding: Commons.Style.space(14)
          background: Rectangle {
            radius: Commons.Style.cornerRadius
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
        required property var choose
        property string path: ""
        function selected(url) {
          const value = url.toString()
          if (!value.startsWith("file:///")) { app.problem = "Choose a local path."; return }
          path = decodeURIComponent(value.substring(7))
          choose(path)
        }
        Heading { text: picker.file ? "Local file" : "Local folder"; Layout.fillWidth: true }
        Label { text: picker.path; textFormat: Text.PlainText; wrapMode: Text.Wrap; Layout.fillWidth: true }
        DriveButton { iconText: picker.file ? "󰈔" : "󰉋"; primary: !picker.path; text: picker.file ? "Choose file…" : "Choose folder…"; onClicked: picker.file ? fileDialog.open() : folderDialog.open() }
        Item { Layout.fillHeight: true }
        DriveButton { visible: picker.path !== ""; text: "Continue"; primary: true; Layout.alignment: Qt.AlignRight; onClicked: picker.choose(picker.path) }
        FileDialog { id: fileDialog; onAccepted: picker.selected(selectedFile) }
        FolderDialog { id: folderDialog; onAccepted: picker.selected(selectedFolder) }
      }
    }
    Component {
      id: detailsPage
      ColumnLayout {
        id: details
        required property var job
        Heading { text: app.basename(details.job.local); Layout.fillWidth: true; maximumLineCount: 2; elide: Text.ElideMiddle }
        Label {
          Layout.fillWidth: true; wrapMode: Text.Wrap; color: app.accent
          text: details.job.failed ? "Review and run successfully before resuming." : details.job.paused ? "Paused" : details.job.waiting ? "Waiting for files" : "Enabled"
        }
        FolderSummary { Layout.fillHeight: true; Layout.fillWidth: true; job: details.job }
        Flow {
          Layout.fillWidth: true; spacing: 6
          DriveButton { text: "Edit sync"; iconText: "󰒓"; onClicked: app.settings(details.job) }
          DriveButton { text: "Protections"; iconText: "󰒃"; onClicked: app.protections(details.job, false) }
          DriveButton { text: details.job.paused ? "Resume" : "Pause"; iconText: details.job.paused ? "" : ""; enabled: !details.job.failed; onClicked: app.finish([details.job.paused ? "resume" : "pause", details.job.id]) }
        }
        RowLayout {
          Layout.fillWidth: true
          DriveButton { text: "Remove mapping"; quiet: true; foreground: Commons.Color.urgent; onClicked: app.confirm("Remove mapping?", app.describe(details.job) + "\n\nBoth folders and their contents will remain.", "Remove", () => app.finish(["remove", details.job.id])) }
          Item { Layout.fillWidth: true }
          DriveButton {
            primary: true; text: "Preview & run"; iconText: "󰑐"
            onClicked: app.review("run", [details.job, details.job.exclude || [], !!details.job.versions], details.job)
          }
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
        Heading { text: review.heading; Layout.fillWidth: true }
        Readout { text: review.text }
        DriveButton { text: review.button; Layout.alignment: Qt.AlignRight; primary: true; onClicked: review.accept() }
      }
    }
    component Heading: Label {
      font.bold: true; font.pixelSize: Commons.Style.space(19); wrapMode: Text.Wrap; textFormat: Text.PlainText
    }
    component Readout: ScrollView {
      id: box
      property alias text: area.text
      Layout.fillWidth: true; Layout.fillHeight: true; Layout.minimumHeight: 60
      contentWidth: availableWidth
      clip: true
      background: Rectangle { radius: Commons.Style.cornerRadius; color: app.surface }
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
      palette.placeholderText: app.muted
      palette.mid: app.muted
      palette.light: app.surface
      palette.dark: app.surface
      Shortcut { sequence: "Alt+Left"; onActivated: app.back() }
      Shortcut { sequence: "Escape"; onActivated: shell.dismissed() }
      ColumnLayout {
        anchors.fill: parent
        spacing: 12
        RowLayout {
          DriveButton { text: "Back"; iconText: ""; quiet: true; visible: pages.depth > 1; enabled: !app.busy; onClicked: app.back() }
          Label { text: app.account?.type === "drive" ? "󰊶" : "󰅧"; color: app.accent; font.pixelSize: Commons.Style.space(22) }
          Label { text: "Drive"; color: app.fg; font.bold: true; font.pixelSize: Commons.Style.font.subtitle }
          Item { Layout.fillWidth: true }
          BusyIndicator { running: app.busy; visible: running; implicitWidth: 28; implicitHeight: 28 }
          DriveButton { text: "Cancel"; quiet: true; onClicked: shell.dismissed() }
        }
        Rectangle { Layout.fillWidth: true; implicitHeight: 1; color: Qt.alpha(app.fg, 0.13) }
        Label { visible: app.problem !== ""; text: app.problem; textFormat: Text.PlainText; wrapMode: Text.Wrap; Layout.fillWidth: true; maximumLineCount: 4; elide: Text.ElideRight; color: app.accent }
        StackView { id: pages; enabled: !app.busy; Layout.fillWidth: true; Layout.fillHeight: true; clip: true }
      }
    }
  }
}
