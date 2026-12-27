import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import qs.Ui as Ui
import qs.Commons as Commons

Item {
  id: root

  required property var app
  required property var job
  required property var chosen
  required property bool creating

  function exclusions() {
    const patterns = new Set()
    for (const line of editor.text.split(/\r\n?|\n/)) {
      const pattern = line.trim()
      if (pattern)
        patterns.add(pattern)
    }
    return Array.from(patterns)
  }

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

      function showLocations() {
        ScrollBar.vertical.position = 1 - ScrollBar.vertical.size
      }
      onContentHeightChanged: if (locations.checked) Qt.callLater(showLocations)

      ColumnLayout {
        width: form.availableWidth
        spacing: 8

        Label {
          Layout.fillWidth: true
          textFormat: Text.PlainText
          text: "Folder protections"
          color: root.app.fg
          font.bold: true
          font.pixelSize: Commons.Style.space(19)
          wrapMode: Text.Wrap
        }

        Label {
          id: exclusionsLabel
          textFormat: Text.PlainText
          text: "Excluded files and folders"
          color: root.app.fg
          font.bold: true
        }

        Label {
          Layout.fillWidth: true
          textFormat: Text.PlainText
          text: "One rclone pattern per line, relative to the mapped folder.\nExamples:  .git/**    *.tmp    /.obsidian/workspace*.json"
          color: root.app.muted
          wrapMode: Text.Wrap
        }

        ScrollView {
          Layout.fillWidth: true
          Layout.preferredHeight: Math.min(100, root.height / 5)
          clip: true
          background: Rectangle {
            color: root.app.surface
            radius: Commons.Style.cornerRadius
            border.color: editor.activeFocus ? root.app.accent : root.app.muted
          }

          TextArea {
            id: editor
            color: root.app.fg
            background: null
            padding: 10
            Accessible.name: exclusionsLabel.text
            focus: true
            onActiveFocusChanged: if (activeFocus) form.ScrollBar.vertical.position = 0
            KeyNavigation.priority: KeyNavigation.BeforeItem
            KeyNavigation.tab: keep
            font.family: "monospace"
            textFormat: TextEdit.PlainText
            wrapMode: TextEdit.Wrap
            text: (root.job.exclude || []).join("\n")
            selectByMouse: true
            rightPadding: 12
          }
        }

        Label {
          Layout.fillWidth: true
          visible: root.job.mode === "Two-way"
          textFormat: Text.PlainText
          text: "Automatic runs stop for deletions. Reviewed runs retain the 10% limit. Changing exclusions starts a fresh merge and can restore deleted files."
          color: root.app.accent
          wrapMode: Text.WordWrap
        }

        RowLayout {
          Layout.fillWidth: true
          Label {
            id: historyLabel
            Layout.fillWidth: true
            textFormat: Text.PlainText
            text: "Version history"
            color: root.app.fg
            font.bold: true
          }
          Ui.ToggleSwitch {
            id: keep
            activeFocusOnTab: true
            hasCursor: activeFocus
            onToggled: checked = !checked
            Keys.onSpacePressed: toggled()
            Keys.onReturnPressed: toggled()
            Accessible.name: historyLabel.text
            checked: root.job.versions ?? root.creating
          }
        }

        Label {
          Layout.fillWidth: true
          textFormat: Text.PlainText
          text: "Keep replaced and deleted destination files on the same side. Versions use storage and never expire automatically."
          color: root.app.muted
          wrapMode: Text.WordWrap
        }

        DriveButton {
          id: locations
          quiet: true
          iconText: checked ? "" : ""
          property bool checked: false
          onClicked: checked = !checked
          text: checked ? "Hide version locations" : "Show version locations"
          onActiveFocusChanged: if (activeFocus) form.showLocations()
        }

        TextArea {
          Layout.fillWidth: true
          visible: locations.checked
          readOnly: true
          selectByMouse: true
          textFormat: TextEdit.PlainText
          wrapMode: TextEdit.WrapAnywhere
          color: root.app.muted
          background: null
          padding: 0
          text: {
            const paths = []
            if (root.job.mode === "Two-way" || root.job.mode === "Download")
              paths.push("~/.local/state/omarchy-drive/versions/" + root.job.id)
            if (root.job.mode !== "Download")
              paths.push(root.job.account.name + ":Omarchy Drive Versions/" + root.job.id)
            return paths.join("\n")
          }
        }
      }
    }

    DriveButton {
      Layout.alignment: Qt.AlignRight
      primary: true
      iconText: "󰈈"
      text: "Preview changes"
      onClicked: root.chosen(root.exclusions(), keep.checked)
    }
  }
}
