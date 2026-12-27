pragma ComponentBehavior: Bound
import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import qs.Ui as Ui
import qs.Commons as Commons

ColumnLayout {
  id: root
  required property var app
  readonly property string heading: "Recent activity"
  readonly property string glyph: "󰋚"
  readonly property bool wide: true
  readonly property var history: app.state.history
  readonly property var accounts: Array.from(new Set(history.map(row => row[4] || "gdrive")))
  property string filter: ""
  readonly property var rows: history.filter(row => !filter || (row[4] || "gdrive") === filter)
  spacing: 10

  function summary(row) {
    const meta = row[5]
    if (!meta) return "Older entry · shared log"
    const parts = [meta.mode]
    if (meta.files != null) parts.push(meta.files + (meta.files === 1 ? " file" : " files"))
    if (meta.bytes != null) parts.push(Qt.locale().formattedDataSize(meta.bytes, 1, Locale.DataSizeSIFormat))
    if (meta.duration != null) parts.push(meta.duration ? meta.duration + " s" : "<1 s")
    return parts.join("  ·  ")
  }

  RowLayout {
    Layout.fillWidth: true
    visible: root.history.length > 0
    Label { text: root.rows.length + " of 30"; color: root.app.muted }
    Item { Layout.fillWidth: true }
    Ui.Dropdown {
      Layout.preferredWidth: Math.min(235, root.width * 0.65)
      Accessible.name: "Filter by remote"
      options: [{value: "", label: "All accounts"}].concat(root.accounts.map(name => ({value: name, label: name + ":"})))
      value: root.filter
      onChanged: name => root.filter = name
    }
  }
  ListView {
    Layout.fillHeight: true
    Layout.fillWidth: true
    clip: true
    spacing: 6
    model: root.rows
    onModelChanged: positionViewAtBeginning()
    ScrollBar.vertical: ScrollBar {}
    Label {
      visible: !root.history.length
      anchors.centerIn: parent
      text: "No transfers yet."
      color: root.app.muted
    }
    delegate: ItemDelegate {
      id: entry
      required property var modelData
      width: ListView.view.width
      padding: 12
      rightPadding: 18
      background: Rectangle {
        radius: 8
        color: entry.hovered || entry.activeFocus ? Qt.alpha(root.app.accent, 0.14) : root.app.surface
      }
      contentItem: ColumnLayout {
        spacing: 5
        RowLayout {
          Layout.fillWidth: true
          Label {
            Layout.fillWidth: true
            text: (entry.modelData[4] || "gdrive") + ":" + entry.modelData[1]
            font.bold: true
            textFormat: Text.PlainText
            elide: Text.ElideMiddle
          }
          Label {
            text: entry.modelData[2] ? "✓ Complete" : entry.modelData[5]?.reason === "cancelled" ? "Stopped" : "! Failed"
            color: entry.modelData[2] ? root.app.accent : Commons.Color.urgent
          }
        }
        Label {
          Layout.fillWidth: true
          color: root.app.muted
          textFormat: Text.PlainText
          wrapMode: Text.Wrap
          text: Qt.formatDateTime(new Date(entry.modelData[0] * 1000), "MMM d, hh:mm") + "  ·  " + root.summary(entry.modelData)
        }
      }
      onClicked: root.app.showLog(modelData)
    }
  }
  Label {
    visible: root.history.length > 0
    Layout.fillWidth: true
    wrapMode: Text.Wrap
    color: root.app.muted
    text: "Select a transfer to see its log. Older entries may share a log."
  }
}
