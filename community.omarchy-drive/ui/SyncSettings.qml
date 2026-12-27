import QtQuick
import QtQuick.Controls
import QtQuick.Layouts

Item {
  id: root

  required property var app
  required property var job
  required property var chosen
  required property bool creating

  readonly property bool mirror: mode.currentText === "Mirror"
  readonly property bool scheduleOnly: !creating && mode.currentText === job.mode
  readonly property var intervals: [0, 15, 60, 1440]
  property int savedMinutes: creating ? 0 : job.minutes
  readonly property int minutes: mirror ? 0 : savedMinutes

  ColumnLayout {
    anchors.fill: parent
    spacing: 12

    ScrollView {
      id: form
      Layout.fillWidth: true
      Layout.fillHeight: true
      clip: true
      contentWidth: availableWidth
      rightPadding: 10

      ColumnLayout {
        width: form.availableWidth
        spacing: 8

        Label {
          Layout.fillWidth: true
          textFormat: Text.PlainText
          text: root.creating ? "Add a synced folder" : "Edit sync"
          color: root.app.fg
          font.bold: true
          font.pixelSize: 19
          wrapMode: Text.Wrap
        }

        Label {
          Layout.fillWidth: true
          visible: !root.creating
          textFormat: Text.PlainText
          text: root.creating ? "" : root.job.local + "\n" + root.job.account.name + ":" + root.job.remote
          color: root.app.muted
          wrapMode: Text.Wrap
        }

        Label {
          id: modeLabel
          textFormat: Text.PlainText
          text: "Sync mode"
          color: root.app.fg
          font.bold: true
        }

        ComboBox {
          id: mode
          Layout.fillWidth: true
          Accessible.name: modeLabel.text
          focus: true
          model: ["Backup", "Download", "Two-way", "Mirror"]
          currentIndex: root.creating ? 0 : model.indexOf(root.job.mode)
        }

        Label {
          id: scheduleLabel
          Layout.topMargin: 4
          textFormat: Text.PlainText
          text: "Schedule"
          color: root.app.fg
          font.bold: true
        }

        ComboBox {
          Layout.fillWidth: true
          Accessible.name: scheduleLabel.text
          model: ["Manual only", "Every 15 minutes", "Hourly", "Daily"]
          enabled: !root.mirror
          currentIndex: root.intervals.indexOf(root.minutes)
          onActivated: index => root.savedMinutes = root.intervals[index]
        }

        Label {
          Layout.fillWidth: true
          textFormat: Text.PlainText
          wrapMode: Text.WordWrap
          color: root.mirror ? root.app.accent : root.app.fg
          text: {
            switch (mode.currentText) {
            case "Backup": return "Local → remote. Update changed files and keep extra remote files."
            case "Download": return "Remote → local. Update changed files and keep extra local files."
            case "Two-way": return "Merge both folders. Deletions require review before they propagate."
            case "Mirror": return "Local → remote. Extra remote files will be deleted. Manual runs only."
            default: return ""
            }
          }
        }

        Label {
          Layout.fillWidth: true
          textFormat: Text.PlainText
          wrapMode: Text.WordWrap
          color: root.app.muted
          text: (root.scheduleOnly ? "Saving the schedule does not start a transfer."
                                   : "The first run starts after you approve the preview.")
                + (root.job && root.job.paused ? " This mapping will stay paused." : "")
        }
      }
    }

    Button {
      Layout.alignment: Qt.AlignRight
      highlighted: true
      text: root.scheduleOnly ? "Save schedule" : root.creating ? "Continue" : "Preview changes"
      enabled: !root.scheduleOnly || root.minutes !== root.job.minutes
      onClicked: root.chosen(mode.currentText, root.minutes)
    }
  }
}
