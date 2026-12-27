import QtQuick
import Quickshell
import Quickshell.Io
import qs.Commons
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
    const program = key === "all" ? "drive.py" : "manage.py"
    const args = ["/usr/bin/python3", "-B", folder + program, key]
    if (key === "manage" && jobId) args.push(jobId)
    if (["all", "upload", "download", "add"].includes(key)) args.push(accountKey)
    Quickshell.execDetached(args)
  }
  onPopupOpenChanged: if (popupOpen) refresh()
  Translations { id: strings; directory: Qt.resolvedUrl("i18n") }
  FileView {
    path: Quickshell.env("HOME") + "/.local/state/omarchy-drive/state.json"
    watchChanges: true
    onFileChanged: reload()
    onLoaded: {
      try { root.info = JSON.parse(text()) } catch (e) { console.warn("Invalid Drive state") }
    }
  }
  Process {
    id: about
    command: ["/usr/bin/python3", "-B", root.folder + "accounts.py", root.requested]
    stdout: StdioCollector {
      onStreamFinished: {
        if (root.requested !== root.accountKey) return
        try { root.quota = JSON.parse(text) } catch (e) { root.offline = true }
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
    text: root.info.active ? "󰓦" : root.failed || root.offline ? "󰅟" : root.info.jobs.some(j => j.paused) ? "󰏤" : root.google ? "󰊶" : "󰅧"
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
