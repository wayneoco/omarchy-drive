pragma ComponentBehavior: Bound
import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import qs.Commons as Commons

ScrollView {
  id: summary
  required property var job
  readonly property var cadence: ({0: "Manual", 15: "Every 15 minutes", 60: "Hourly", 1440: "Daily"})
  clip: true
  contentWidth: availableWidth
  padding: Commons.Style.space(12)
  background: Rectangle {
    color: Qt.alpha(summary.palette.text, 0.045)
    border.color: Qt.alpha(summary.palette.text, 0.12)
    radius: 9
  }
  GridLayout {
    width: summary.availableWidth
    columns: 2
    columnSpacing: Commons.Style.space(16)
    rowSpacing: Commons.Style.space(summary.width < 420 ? 8 : 14)
    component Key: Label {
      Layout.alignment: Qt.AlignTop
      color: Qt.alpha(summary.palette.text, 0.66)
    }
    component Value: TextEdit {
      Layout.fillWidth: true
      Layout.minimumWidth: 0
      readOnly: true
      selectByMouse: true
      color: summary.palette.text
      textFormat: TextEdit.PlainText
      font: summary.font
      wrapMode: TextEdit.Wrap
    }
    Key { text: "Local folder" }
    Value { text: summary.job.local }
    Key { text: "Remote" }
    Value { text: summary.job.account.name + ":" + summary.job.remote }
    Key { text: "Sync" }
    Value { text: summary.job.mode + "  ·  " + summary.cadence[summary.job.minutes] }
    Key { text: "Status" }
    Value {
      text: summary.job.failed ? "Review and run successfully before resuming." : summary.job.paused ? "Paused" : summary.job.waiting ? "Waiting for files" : "Enabled"
      color: summary.job.failed ? Commons.Color.urgent : summary.palette.text
    }
    Key { text: summary.width < 420 ? "Versions" : "Version history" }
    Value { text: summary.job.versions ? "On" : "Off" }
    Key { text: "Exclusions" }
    Value { text: (summary.job.exclude || []).join(", ") || "None" }
  }
}
