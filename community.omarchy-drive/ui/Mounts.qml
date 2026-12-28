pragma ComponentBehavior: Bound
import QtQuick
import QtQuick.Controls
import QtQuick.Layouts

ColumnLayout {
  id: root
  required property var app
  required property var accounts
  readonly property string heading: "Cloud mounts"
  readonly property string glyph: "󰅧"
  readonly property bool wide: true
  spacing: 10
  enabled: !app.busy

  RowLayout {
    Layout.fillWidth: true
    Label {
      Layout.fillWidth: true
      text: "Mount is read-only by default. Mounts don’t restart at login."
      color: root.app.muted
      wrapMode: Text.WordWrap
    }
    DriveButton {
      text: "Refresh"
      onClicked: root.app.refreshMounts()
    }
  }
  ListView {
    Layout.fillWidth: true
    Layout.fillHeight: true
    clip: true
    spacing: 6
    model: root.accounts
    ScrollBar.vertical: ScrollBar {}
    Label {
      anchors.centerIn: parent
      visible: !root.accounts.length
      text: "No remote accounts configured."
      color: root.app.muted
    }
    delegate: Rectangle {
      id: row
      required property var modelData
      readonly property bool mounted: modelData.status === "mounted"
      readonly property bool blocked: modelData.status === "blocked"
      readonly property bool recover: modelData.status === "available" && !!modelData.recovery
      width: ListView.view.width
      implicitHeight: content.implicitHeight + 20
      radius: 8
      color: root.app.surface
      border.width: root.app.account?.name === modelData.name ? 1 : 0
      border.color: root.app.accent
      ColumnLayout {
        id: content
        anchors.fill: parent
        anchors.margins: 10
        anchors.rightMargin: 16
        spacing: 6
        RowLayout {
          Layout.fillWidth: true
          Label {
            Layout.fillWidth: true
            text: row.modelData.name + ":  ·  " + root.app.providerLabel(row.modelData)
            textFormat: Text.PlainText
            font.bold: true
            wrapMode: Text.Wrap
          }
          Label {
            text: row.mounted ? (row.modelData.writable ? "Writable" : "Read-only")
                              : row.blocked ? "Blocked" : row.recover ? "Recovery needed" : "Available"
            color: row.mounted ? root.app.accent : root.app.muted
          }
        }
        Label {
          Layout.fillWidth: true
          text: row.modelData.path
          textFormat: Text.PlainText
          color: root.app.muted
          wrapMode: Text.Wrap
        }
        Label {
          Layout.fillWidth: true
          visible: row.mounted && !!row.modelData.writable && !row.modelData.problem
          text: visible ? row.modelData.pending + " pending  ·  " + row.modelData.uploading + " uploading  ·  " +
                          Qt.locale().formattedDataSize(row.modelData.cacheBytes, 1) + " cached" : ""
          textFormat: Text.PlainText
          wrapMode: Text.Wrap
        }
        Label {
          Layout.fillWidth: true
          visible: !!row.modelData.problem
          text: row.modelData.problem || "This account cannot be mounted."
          textFormat: Text.PlainText
          wrapMode: Text.Wrap
        }
        RowLayout {
          Layout.alignment: Qt.AlignRight
          DriveButton {
            visible: row.mounted
            text: "Open"
            Accessible.name: "Open " + row.modelData.name
            onClicked: root.app.openMount(row.modelData)
          }
          DriveButton {
            id: writeButton
            visible: row.modelData.status === "available"
            text: row.recover ? "Recover…" : "Write…"
            Accessible.name: writeButton.text + " " + row.modelData.name
            onClicked: root.app.writeMount(row.modelData)
          }
          DriveButton {
            id: changeButton
            visible: !row.recover
            enabled: root.app.canChangeMount(row.modelData)
            text: row.mounted ? "Unmount" : "Mount"
            Accessible.name: changeButton.text + " " + row.modelData.name
            onClicked: root.app.changeMount(row.modelData)
          }
        }
      }
    }
  }
}
