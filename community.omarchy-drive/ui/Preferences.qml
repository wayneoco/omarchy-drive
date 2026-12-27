pragma ComponentBehavior: Bound
import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import qs.Ui as Ui

ColumnLayout {
  id: root
  required property var app
  required property var settings
  readonly property string heading: "Transfer preferences"
  readonly property string glyph: "󰒓"
  readonly property string actionLabel: "Save"
  readonly property bool canSubmit: upload.validRate && download.validRate
  spacing: root.height < 340 ? 5 : 9

  function submit() {
    if (!canSubmit) return
    app.finish(["save-preferences", JSON.stringify({upload: Number(upload.text), download: Number(download.text), notifications: notices.value})])
  }

  Label { text: "Bandwidth limits · KiB/s"; font.bold: true }
  GridLayout {
    Layout.fillWidth: true
    columns: 2
    columnSpacing: 12
    Label { text: "Upload" }
    Label { text: "Download" }
    component Rate: Ui.TextField {
      Layout.fillWidth: true
      Layout.minimumWidth: 0
      inputMethodHints: Qt.ImhDigitsOnly
      maximumLength: 7
      validator: RegularExpressionValidator { regularExpression: /[0-9]{1,7}/ }
      readonly property bool validRate: acceptableInput && Number(text) <= 1048576
    }
    Rate { id: upload; Accessible.name: "Upload KiB/s"; text: String(root.settings.upload) }
    Rate { id: download; Accessible.name: "Download KiB/s"; text: String(root.settings.download) }
  }
  Label {
    Layout.fillWidth: true
    wrapMode: Text.Wrap
    color: root.canSubmit ? root.app.muted : root.app.accent
    text: root.canSubmit ? "0 = no Drive limit. 1024 KiB/s = 1 MiB/s. Applies to future transfers across all accounts."
                         : "Enter whole numbers from 0 to 1048576."
  }
  Item { Layout.fillHeight: true; Layout.maximumHeight: 14 }
  Label { text: "Desktop notifications"; font.bold: true }
  Ui.Dropdown {
    id: notices
    Layout.fillWidth: true
    Accessible.name: "Desktop notifications"
    options: [{label: "All transfers", value: "all"},
              {label: "Manual transfers and issues", value: "manual"},
              {label: "Issues only", value: "issues"}]
    value: root.settings.notifications
    onChanged: choice => value = choice
  }
  Label {
    Layout.fillWidth: true
    wrapMode: Text.Wrap
    color: root.app.muted
    text: "Failures and safety warnings always appear. Activity history is unchanged."
  }
  Item { Layout.fillHeight: true }
  DriveButton {
    text: "Restore defaults"
    onClicked: { upload.text = "0"; download.text = "0"; notices.value = "all" }
  }
}
