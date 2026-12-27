import QtQuick
import Quickshell
import Quickshell.Io
import qs.Commons
import "ui" as Drive
import qs.Ui

BarWidget {
  id: root
  moduleName: "community.omarchy-drive"
  implicitWidth: icon.implicitWidth
  implicitHeight: icon.implicitHeight
  property bool popupOpen: false
  property var info: ({jobs: []})
  property var quota: null
  property bool offline: false
  readonly property string accountKey: JSON.stringify(info.account || null)
  readonly property bool google: info.account?.type === "drive"
  property string requested: ""
  property string stoppingRun: ""
  function refresh() {
    if (!popupOpen || about.running || !info.account) return
    offline = false
    requested = accountKey
    about.running = true
  }
  onAccountKeyChanged: {
    quota = null
    offline = false
    Qt.callLater(root.refresh)
  }
  readonly property bool failed: info.jobs.some(j => j.failed)
  readonly property string folder: Quickshell.env("HOME") + "/.config/omarchy/plugins/" + moduleName + "/"
  function close() { popupOpen = false }
  function launch(key, jobId) {
    close()
    if (key === "all") {
      Quickshell.execDetached([folder + "drive", "all", accountKey])
      return
    }
    if (dialog.active) return
    dialog.request = {action: key, jobId: jobId || "", account: info.account || null}
    dialog.active = true
  }
  LazyLoader {
    id: dialog
    property var request
    component: Component {
      Drive.DriveDialog {
        request: dialog.request
        executable: root.folder + "drive"
        onStopRequested: run => root.stoppingRun = run
        onDismissed: dialog.active = false
      }
    }
  }
  readonly property bool hasTransfer: !!info.active || !!info.active_id || !!info.active_run
  property string interrupted: ""
  onPopupOpenChanged: {
    interrupted = ""
    if (popupOpen) {
      refresh()
      if (hasTransfer) probe.running = true
    }
  }
  Process {
    id: probe
    command: [root.folder + "drive", "rpc", "interruption"]
    stdout: StdioCollector {
      onStreamFinished: {
        if (!root.popupOpen || !root.hasTransfer) return
        try {
          const token = JSON.parse(text)
          if (typeof token === "string") root.interrupted = token
        } catch (e) { console.warn("Unable to check Drive transfer") }
      }
    }
  }
  Translations { id: strings; directory: Qt.resolvedUrl("i18n") }
  FileView {
    path: Quickshell.env("HOME") + "/.local/state/omarchy-drive/state.json"
    watchChanges: true
    onFileChanged: reload()
    onLoaded: {
      root.interrupted = ""
      try { root.info = JSON.parse(text()) } catch (e) { console.warn("Invalid Drive state") }
    }
  }
  Process {
    id: about
    command: [root.folder + "drive", "rpc", "quota", root.requested]
    stdout: StdioCollector {
      onStreamFinished: {
        if (root.requested !== root.accountKey) return
        try {
          const result = JSON.parse(text)
          root.offline = !!result.error
          root.quota = root.offline ? null : result
        } catch (e) { root.offline = true }
      }
    }
    onExited: code => {
      if (root.requested !== root.accountKey) Qt.callLater(root.refresh)
      else if (code !== 0) root.offline = true
    }
  }
  WidgetButton {
    id: icon
    anchors.fill: parent
    bar: root.bar
    text: root.hasTransfer ? "󰓦" : root.failed || root.offline ? "󰅟" : root.info.jobs.some(j => j.paused) ? "󰏤" : root.google ? "󰊶" : "󰅧"
    active: root.failed || root.offline
    tooltipText: strings.t("title")
    onPressed: root.popupOpen = !root.popupOpen
  }
  PopupCard {
    id: popup
    anchorItem: root
    bar: root.bar
    owner: root
    open: root.popupOpen
    padding: Style.space(16)
    contentWidth: popup.fittedContentWidth(Style.space(412))
    contentHeight: popup.fittedContentHeight(dashboard.implicitHeight)
    Dashboard {
      id: dashboard
      anchors.fill: parent
      info: Object.assign({}, root.info, {
        interrupted: root.interrupted,
        stopping: root.stoppingRun !== "" && root.stoppingRun === root.info.active_run?.log,
        jobs: root.info.jobs.filter(j => j.account?.name === root.info.account?.name && j.account?.type === root.info.account?.type)
      })
      quota: root.quota
      checking: about.running
      offline: root.offline
      catalog: strings
      onRequest: (action, jobId) => root.launch(action, jobId)
    }
  }
}
