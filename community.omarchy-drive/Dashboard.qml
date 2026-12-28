pragma ComponentBehavior: Bound
import QtQuick
import QtQuick.Layouts
import qs.Commons
import qs.Commons as Commons

ColumnLayout {
  id: panel
  required property var info
  required property var quota
  required property bool checking
  required property bool offline
  required property var catalog
  signal request(string action, string jobId)
  readonly property color ink: Commons.Color.popups.text
  readonly property color accent: Commons.Color.accent
  readonly property color muted: Qt.alpha(ink, 0.72)
  readonly property bool hasQuota: !offline && quota?.total > 0 && quota?.free >= 0
  readonly property real used: hasQuota ? Math.max(0, quota.total - quota.free) : 0
  readonly property bool canSync: info.jobs.some(j => j.ready && !j.paused && j.mode !== "Mirror")
  spacing: Style.space(14)

  function t(key) { return catalog.t(key) }
  function gib(bytes) { return Commons.I18n.formatNumber(bytes / 1073741824, 1) }
  function known(value) { return Number.isFinite(value) && value >= 0 }
  function sizeText(bytes) {
    const units = ["B", "KiB", "MiB", "GiB", "TiB", "PiB", "EiB"]
    let unit = 0
    while (bytes >= 1024 && unit < units.length - 1) {
      bytes /= 1024
      unit++
    }
    return Commons.I18n.formatNumber(bytes, unit && bytes < 100 ? 1 : 0) + " " + units[unit]
  }
  function etaText(seconds) {
    const minutes = Math.floor(seconds / 60)
    if (minutes >= 60) return t("etaHours").arg(Commons.I18n.formatNumber(Math.floor(minutes / 60))).arg(Commons.I18n.formatNumber(minutes % 60))
    if (minutes) return t("etaMinutes").arg(Commons.I18n.formatNumber(minutes)).arg(Commons.I18n.formatNumber(Math.floor(seconds % 60)))
    return t("etaSeconds").arg(Commons.I18n.formatNumber(Math.floor(seconds)))
  }
  function cadence(minutes) {
    if (!minutes) return t("manual")
    if (minutes === 60) return t("hourly")
    if (minutes === 1440) return t("daily")
    return t(width < Style.space(345) ? "shortInterval" : "interval").arg(Commons.I18n.formatNumber(minutes))
  }
  function status(job) {
    if (info.active_id === job.id) return t(info.interrupted ? "interrupted" : "syncing")
    if (job.blocked) return t("blocked")
    if (job.failed) return t("failed")
    if (job.paused) return t("paused")
    if (job.waiting) return t("waiting")
    if (!job.last) return t("pending")
    const when = new Date(job.last * 1000)
    const locale = Qt.locale(Commons.I18n.formatLocale)
    return when.toDateString() === new Date().toDateString() ? t("synced").arg(locale.toString(when, "HH:mm")) : locale.toString(when, "d MMM · HH:mm")
  }

  component Label: Text {
    textFormat: Text.PlainText
    color: panel.ink
    font.family: Style.font.family
    font.pixelSize: Style.font.body
    elide: Text.ElideRight
    maximumLineCount: 1
  }
  component Tap: Rectangle {
    id: tap
    property color resting: "transparent"
    property color hover: Qt.alpha(panel.ink, 0.085)
    signal clicked()
    radius: Style.space(8)
    color: pointer.containsMouse ? hover : resting
    opacity: !enabled ? 0.45 : pointer.pressed ? 0.7 : 1
    Behavior on color { ColorAnimation { duration: Style.duration(120); easing.type: Easing.OutCubic } }
    MouseArea {
      id: pointer
      anchors.fill: parent
      hoverEnabled: true
      cursorShape: Qt.PointingHandCursor
      onClicked: tap.clicked()
    }
  }
  component Action: Tap {
    id: button
    required property string action
    required property string glyph
    property bool strong: false
    property bool compact: false
    implicitHeight: Style.space(compact ? 30 : 38)
    readonly property real captionWidth: icon.implicitWidth + caption.spacing + title.implicitWidth
    implicitWidth: captionWidth + Style.space(20)
    resting: strong ? panel.accent : compact ? "transparent" : Qt.alpha(panel.ink, 0.075)
    hover: strong ? Qt.alpha(panel.accent, 0.85) : Qt.alpha(panel.ink, 0.13)
    onClicked: panel.request(action, "")
    Row {
      id: caption
      anchors.centerIn: parent
      spacing: Style.space(7)
      Label {
        id: icon
        anchors.verticalCenter: parent.verticalCenter
        visible: button.width >= button.captionWidth + Style.space(8)
        text: button.glyph
        color: button.strong ? Commons.Color.background : panel.accent
        font.pixelSize: Style.space(17)
      }
      Label {
        id: title
        anchors.verticalCenter: parent.verticalCenter
        width: Math.min(implicitWidth, Math.max(0, button.width - Style.space(8)))
        text: panel.t(button.action)
        font.bold: !button.compact
        color: button.strong ? Commons.Color.background : panel.ink
      }
    }
  }

  RowLayout {
    Layout.fillWidth: true
    spacing: Style.space(10)
    Label { text: panel.info.account?.type === "drive" ? "󰊶" : "󰅧"; font.pixelSize: Style.space(27); color: panel.accent }
    Tap {
      Layout.fillWidth: true
      implicitHeight: Style.space(44)
      onClicked: panel.request("switch", "")
      ColumnLayout {
        anchors.fill: parent
        anchors.leftMargin: Style.space(5)
        spacing: 0
        Label {
          Layout.fillWidth: true; font.bold: true; font.pixelSize: Style.font.title
          text: !panel.info.account ? panel.t("title") : panel.info.account.type === "drive" ? panel.t("google") : panel.t("experimental")
          elide: Text.ElideRight
        }
        Label {
          Layout.fillWidth: true; color: panel.accent; font.pixelSize: Style.font.bodySmall
          text: panel.info.account ? panel.t("switch").arg(panel.info.account.name) : panel.t("choose")
          elide: Text.ElideMiddle
        }
      }
    }
    Rectangle {
      implicitWidth: Style.space(7); implicitHeight: implicitWidth; radius: width / 2
      color: panel.offline ? Commons.Color.urgent : panel.checking || !panel.quota || panel.quota.unavailable ? panel.muted : panel.accent
    }
    Label {
      text: panel.t(panel.offline ? "offline" : panel.checking ? "checking" : !panel.quota || panel.quota.unavailable ? "unknown" : "connected")
      font.pixelSize: Style.font.bodySmall
      color: panel.offline ? Commons.Color.urgent : panel.muted
    }
    Tap {
      implicitWidth: Style.space(30)
      implicitHeight: implicitWidth
      Accessible.role: Accessible.Button
      Accessible.name: panel.t("preferences")
      Accessible.onPressAction: clicked()
      onClicked: panel.request("preferences", "")
      Label { anchors.centerIn: parent; text: "󰒓"; color: panel.accent; font.pixelSize: Style.space(18) }
    }
  }

  ColumnLayout {
    Layout.fillWidth: true
    spacing: Style.space(7)
    RowLayout {
      Layout.fillWidth: true
      Label {
        Layout.fillWidth: true
        text: panel.hasQuota ? panel.t("storage").arg(panel.gib(panel.used)).arg(panel.gib(panel.quota.total)) : panel.t("storageLabel")
      }
      Label {
        font.pixelSize: Style.font.bodySmall; color: panel.muted
        text: panel.hasQuota ? panel.t("free").arg(panel.gib(panel.quota.free)) : panel.checking ? "…" : panel.t("unavailable")
      }
    }
    Rectangle {
      Layout.fillWidth: true
      implicitHeight: Style.space(6); radius: height / 2
      color: Qt.alpha(panel.ink, 0.11)
      Rectangle {
        height: parent.height; radius: parent.radius
        width: panel.hasQuota ? parent.width * Math.min(1, panel.used / panel.quota.total) : 0
        color: width > parent.width * 0.9 ? Commons.Color.urgent : panel.accent
        Behavior on width { NumberAnimation { duration: Style.duration(180); easing.type: Easing.OutCubic } }
      }
    }
  }
  RowLayout {
    Layout.fillWidth: true
    spacing: Style.space(9)
    Action { action: "upload"; glyph: "󰕒"; Layout.fillWidth: true; Layout.preferredWidth: 1 }
    Action { action: "download"; glyph: "󰇚"; Layout.fillWidth: true; Layout.preferredWidth: 1.35 }
    Action { action: "mounts"; glyph: "󰅧"; Layout.fillWidth: true; Layout.preferredWidth: 1 }
  }
  ColumnLayout {
    id: transfer
    readonly property var stats: panel.info.interrupted ? null : panel.info.stats
    readonly property bool twoWay: panel.info.active_run?.mode === "Two-way"
    readonly property bool hasBytes: panel.known(stats?.bytes)
    readonly property bool hasSpeed: panel.known(stats?.speed)
    readonly property bool hasEta: panel.known(stats?.eta)
    readonly property bool hasTotal: hasBytes && panel.known(stats.totalBytes) && stats.totalBytes > 0
    readonly property real percent: hasTotal ? Math.min(100, stats.bytes * 100 / stats.totalBytes) : 0
    visible: !!panel.info.active || !!panel.info.interrupted
    Layout.fillWidth: true
    spacing: Style.space(5)
    RowLayout {
      Layout.fillWidth: true
      Label {
        Layout.fillWidth: true
        color: panel.accent
        text: panel.info.interrupted ? panel.t("interrupted") : panel.info.stopping ? panel.t(transfer.twoWay ? "finishing" : "stopping").arg(panel.info.active || "")
            : panel.info.active_run?.log ? panel.info.active : panel.t("busy").arg(panel.info.active || "")
        elide: Text.ElideMiddle
      }
      Label {
        visible: transfer.hasTotal
        color: panel.accent
        text: panel.t("percent").arg(Commons.I18n.formatNumber(Math.floor(transfer.percent)))
      }
      Tap {
        visible: !!panel.info.interrupted || (!!panel.info.active_run?.log && !panel.info.stopping)
        implicitWidth: stopLabel.implicitWidth + Style.space(18)
        implicitHeight: Style.space(28)
        resting: Qt.alpha(Commons.Color.urgent, 0.10)
        Accessible.role: Accessible.Button
        Accessible.name: stopLabel.text
        Accessible.onPressAction: clicked()
        onClicked: panel.info.interrupted ? panel.request("interruption", panel.info.interrupted) : panel.request("stop", panel.info.active_run.log)
        Label { id: stopLabel; anchors.centerIn: parent; text: panel.t(panel.info.interrupted ? "reviewInterrupted" : transfer.twoWay ? "pauseAfter" : "stop"); color: Commons.Color.urgent }
      }
    }
    RowLayout {
      visible: !!transfer.stats?.current_file
      Layout.fillWidth: true
      Label {
        Layout.fillWidth: true
        Layout.minimumWidth: 0
        text: transfer.stats?.current_file || ""
        font.pixelSize: Style.font.bodySmall
        elide: Text.ElideMiddle
      }
      Label {
        visible: transfer.stats?.active_files > 1
        text: panel.t("moreFiles").arg(Math.max(0, (transfer.stats?.active_files || 1) - 1))
        font.pixelSize: Style.font.bodySmall
        color: panel.muted
      }
    }
    Rectangle {
      visible: transfer.hasTotal
      Layout.fillWidth: true
      implicitHeight: Style.space(5); radius: height / 2
      color: Qt.alpha(panel.ink, 0.11)
      Rectangle {
        width: parent.width * transfer.percent / 100
        height: parent.height; radius: parent.radius
        color: panel.accent
      }
    }
    Flow {
      id: metrics
      visible: transfer.hasBytes || transfer.hasSpeed || transfer.hasEta
      Layout.fillWidth: true
      spacing: Style.space(12)
      component Metric: Label {
        width: Math.min(implicitWidth, parent.width)
        font.pixelSize: Style.font.bodySmall
        color: panel.muted
      }
      Metric {
        color: panel.ink
        text: !transfer.hasBytes ? "" : transfer.hasTotal
          ? panel.t("amount").arg(panel.sizeText(transfer.stats.bytes)).arg(panel.sizeText(transfer.stats.totalBytes))
          : panel.t("transferred").arg(panel.sizeText(transfer.stats.bytes))
      }
      Metric { text: transfer.hasSpeed ? panel.t("speed").arg(panel.sizeText(transfer.stats.speed)) : "" }
      Metric { text: transfer.hasEta ? panel.etaText(transfer.stats.eta) : "" }
    }
    Label {
      visible: !panel.info.interrupted && !metrics.visible && !!panel.info.progress
      Layout.fillWidth: true
      color: panel.muted; font.pixelSize: Style.font.bodySmall
      text: panel.info.progress || ""
      elide: Text.ElideMiddle
    }
  }
  ColumnLayout {
    Layout.fillWidth: true
    Layout.fillHeight: true
    spacing: Style.space(5)
    RowLayout {
      Layout.fillWidth: true
      Label { text: panel.t("folders"); font.bold: true; Layout.fillWidth: true }
      Action { action: "add"; glyph: "+"; compact: true }
    }
    Label {
      visible: !panel.info.jobs.length
      Layout.fillWidth: true; Layout.preferredHeight: Style.space(54)
      horizontalAlignment: Text.AlignHCenter; verticalAlignment: Text.AlignVCenter
      text: panel.t("empty"); color: panel.muted
    }
    ListView {
      id: folders
      visible: count > 0
      Layout.fillWidth: true
      Layout.fillHeight: true
      implicitHeight: Math.min(count, 5) * Style.space(58)
      clip: true
      boundsBehavior: Flickable.StopAtBounds
      model: panel.info.jobs
      Rectangle {
        visible: folders.visibleArea.heightRatio < 1
        width: Style.space(3); radius: width / 2
        height: folders.height * folders.visibleArea.heightRatio
        y: folders.height * folders.visibleArea.yPosition
        x: folders.width - width
        color: Qt.alpha(panel.ink, 0.26)
        z: 2
      }
      delegate: Tap {
        id: item
        required property var modelData
        readonly property var job: modelData
        width: folders.width
        height: Style.space(58)
        onClicked: panel.request("manage", job.id)
        RowLayout {
          anchors.fill: parent
          anchors.margins: Style.space(5)
          spacing: Style.space(10)
          Rectangle {
            implicitHeight: Style.space(35); implicitWidth: implicitHeight; radius: Style.space(9)
            color: Qt.alpha(folderIcon.color, 0.11)
            Label {
              id: folderIcon
              anchors.centerIn: parent
              text: item.job.failed ? "󰀦" : item.job.paused ? "󰏤" : "󰉋"
              color: item.job.failed ? Commons.Color.urgent : item.job.paused ? panel.muted : panel.accent
              font.pixelSize: Style.space(19)
            }
          }
          ColumnLayout {
            Layout.fillWidth: true; Layout.minimumWidth: 0
            spacing: Style.space(3)
            Label {
              text: item.job.local.split("/").pop()
              Layout.fillWidth: true; font.bold: true; elide: Text.ElideMiddle
            }
            Label {
              Layout.fillWidth: true; color: panel.muted; font.pixelSize: Style.font.bodySmall
              text: panel.t("details").arg(panel.t(item.job.mode)).arg(panel.cadence(item.job.minutes))
            }
          }
          Label {
            text: panel.status(item.job); font.pixelSize: Style.font.bodySmall
            color: item.job.failed ? Commons.Color.urgent : item.job.waiting || item.job.paused ? panel.muted : panel.accent
            Layout.maximumWidth: folders.width * 0.39
          }
          Label { text: Commons.I18n.rightToLeft ? "‹" : "›"; color: panel.muted; font.pixelSize: Style.space(18) }
        }
      }
    }
  }
  Rectangle { Layout.fillWidth: true; implicitHeight: 1; color: Qt.alpha(panel.ink, 0.11) }
  RowLayout {
    Layout.fillWidth: true
    Action { action: "activity"; glyph: "󰋚"; compact: true; Layout.fillWidth: true; Layout.maximumWidth: implicitWidth }
    Action { action: "about"; glyph: "󰋽"; compact: true; Layout.fillWidth: true; Layout.maximumWidth: implicitWidth }
    Item { Layout.fillWidth: true }
    Action {
      action: "all"; glyph: "󰑐"; strong: true
      enabled: panel.canSync && !panel.info.active && !panel.info.active_id && !panel.info.active_run
      Layout.fillWidth: true; Layout.preferredWidth: Style.space(146); Layout.maximumWidth: Style.space(146)
    }
  }
}
