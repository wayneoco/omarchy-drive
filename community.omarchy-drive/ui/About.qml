pragma ComponentBehavior: Bound
import QtQuick
import QtQuick.Controls
import QtQuick.Layouts

ColumnLayout {
  id: root
  required property var app
  required property var info
  readonly property string heading: "About Omarchy Drive"
  readonly property string glyph: "󰅧"
  readonly property string actionLabel: "Check for updates"
  readonly property string repository: "https://github.com/wayneoco/omarchy-drive"
  property var result: null
  function submit() {
    result = null
    app.call(["check-update"], response => result = response)
  }
  spacing: 12
  Label {
    Layout.fillWidth: true
    text: "Version " + root.info.version
    textFormat: Text.PlainText
    font.bold: true
    color: root.app.accent
  }
  Label {
    Layout.fillWidth: true
    text: root.info.author + "  ·  MIT License\n" + root.info.rclone
    textFormat: Text.PlainText
    wrapMode: Text.Wrap
    lineHeight: 1.4
  }
  RowLayout {
    DriveButton { text: "GitHub"; onClicked: Qt.openUrlExternally(root.repository) }
    DriveButton { text: "Latest release"; onClicked: Qt.openUrlExternally(root.repository + "/releases/latest") }
  }
  Item { Layout.fillHeight: true }
  Label {
    Layout.fillWidth: true
    textFormat: Text.PlainText
    wrapMode: Text.Wrap
    color: root.app.accent
    text: root.app.busy ? "Checking GitHub…" : !root.result ? "" : !root.result.version ? "No stable release found."
        : root.result.available ? "Update available: " + root.result.version : "No newer release. Latest: " + root.result.version
  }
  Label {
    Layout.fillWidth: true
    color: root.app.muted
    wrapMode: Text.Wrap
    text: "Checks contact GitHub only when requested. Drive never downloads or installs an update automatically."
  }
}
