pragma ComponentBehavior: Bound
import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import qs.Ui as Ui

ColumnLayout {
  id: root
  required property var app
  required property var job
  readonly property string heading: "Version history"
  readonly property string glyph: "󰋚"
  readonly property bool wide: true
  property string side: job.mode === "Download" ? "local" : "remote"
  property int days: 90
  property var entries: null
  property real bytes: 0
  property int skipped: 0
  readonly property var matches: {
    const query = search.text.toLowerCase()
    if (!entries || !query) return entries || []
    return entries.filter(entry => relativePath(entry.path).toLowerCase().includes(query))
  }
  spacing: 8
  enabled: !app.busy

  function relativePath(path) { return path.slice(path.indexOf("/") + 1) }
  function savedAt(path) {
    return path.slice(0, 4) + "-" + path.slice(4, 6) + "-" + path.slice(6, 8) + " "
         + path.slice(9, 11) + ":" + path.slice(11, 13) + ":" + path.slice(13, 15) + " UTC"
  }
  function size(bytes) { return Qt.locale().formattedDataSize(bytes, 1, Locale.DataSizeSIFormat) }

  function load() {
    entries = null
    app.call(["versions", job.id, side], result => {
      bytes = result.bytes
      skipped = result.skipped || 0
      entries = (result.entries || []).slice().sort((a, b) => b.path.slice(0, 15).localeCompare(a.path.slice(0, 15)))
    })
  }
  Component.onCompleted: load()

  RowLayout {
    Layout.fillWidth: true
    Ui.Dropdown {
      Layout.preferredWidth: 120
      Accessible.name: "Version location"
      options: [{value: "local", label: "Local"}, {value: "remote", label: "Remote"}]
      value: root.side
      onChanged: choice => {
        if (choice === root.side) return
        root.side = choice
        root.load()
      }
    }
    Label {
      Layout.fillWidth: true
      horizontalAlignment: Text.AlignRight
      color: root.app.muted
      wrapMode: Text.WordWrap
      text: root.entries === null ? (root.app.busy ? "Loading versions…" : "")
          : root.entries.length + (root.entries.length === 1 ? " version" : " versions") + "  ·  " + root.size(root.bytes)
    }
  }

  Label {
    visible: root.entries !== null && root.skipped > 0
    Layout.fillWidth: true
    wrapMode: Text.WordWrap
    color: root.app.accent
    text: "Unknown size: " + root.skipped + " skipped. Check these files on the remote."
  }
  Ui.TextField {
    id: search
    Layout.fillWidth: true
    placeholderText: "Filter by file path"
  }

  ListView {
    id: list
    Layout.fillWidth: true
    Layout.fillHeight: true
    clip: true
    spacing: 6
    model: root.matches
    onModelChanged: positionViewAtBeginning()
    ScrollBar.vertical: ScrollBar {}
    Label {
      anchors.centerIn: parent
      visible: root.entries !== null && !list.count
      text: root.entries?.length ? "No matching versions" : "No " + root.side + " versions"
      color: root.app.muted
    }
    DriveButton {
      anchors.centerIn: parent
      visible: !root.app.busy && root.entries === null
      text: "Retry"
      onClicked: root.load()
    }
    delegate: Rectangle {
      id: row
      required property var modelData
      readonly property string path: root.relativePath(modelData.path)
      width: list.width
      implicitHeight: content.implicitHeight + 16
      radius: 8
      color: root.app.surface
      RowLayout {
        id: content
        anchors.fill: parent
        anchors.margins: 8
        anchors.rightMargin: 14
        spacing: 8
        ColumnLayout {
          Layout.fillWidth: true
          spacing: 3
          RowLayout {
            Layout.fillWidth: true
            Label {
              id: pathLabel
              Layout.fillWidth: true
              text: row.path
              textFormat: Text.PlainText
              elide: Text.ElideMiddle
              color: root.app.fg
              HoverHandler { id: hover }
              ToolTip {
                visible: hover.hovered && pathLabel.truncated
                delay: 400
                contentItem: Label { text: row.path; textFormat: Text.PlainText; wrapMode: Text.Wrap }
              }
            }
            Label { text: root.size(row.modelData.size); color: root.app.muted }
          }
          Label {
            Layout.fillWidth: true
            text: root.savedAt(row.modelData.path)
            color: root.app.muted
            wrapMode: Text.WordWrap
          }
        }
        DriveButton {
          text: "Recover"
          Accessible.name: "Recover " + row.path + " from " + root.savedAt(row.modelData.path)
          onClicked: root.app.recoverVersion(root.job, root.side, row.modelData)
        }
      }
    }
  }

  Label {
    Layout.fillWidth: true
    visible: root.entries !== null
    color: root.app.muted
    wrapMode: Text.WordWrap
    text: "All " + root.side + " versions, regardless of filter:"
  }
  RowLayout {
    Layout.fillWidth: true
    visible: root.entries !== null
    Ui.Dropdown {
      Layout.fillWidth: true
      Accessible.name: "Cleanup age"
      options: [30, 90, 180, 365].map(n => ({value: n, label: "Older than " + n + " days"}))
      value: String(root.days)
      onChanged: choice => root.days = Number(choice)
    }
    DriveButton {
      text: "Preview cleanup"
      enabled: !!root.entries?.length
      onClicked: root.app.reviewCleanup(root.job, root.side, root.days)
    }
  }
}
