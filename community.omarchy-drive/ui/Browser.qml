pragma ComponentBehavior: Bound
import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import qs.Ui as Ui
import qs.Commons as Commons

Item {
  id: root
  required property var app
  required property bool files
  required property var chosen
  property string previous: ""

  property string path: files ? parentPath(previous) : previous
  property var entries: null
  property bool creating: false
  readonly property string part: folderName.text.trim()
  readonly property var matches: {
    const query = search.text.toLowerCase()
    if (!entries || !query) return entries || []
    return entries.filter(entry => entry.Name.toLowerCase().includes(query))
  }
  readonly property var selected: matches[list.currentIndex]

  function parentPath(value) { return value.substring(0, value.lastIndexOf("/")) }
  function child(name) { return path ? path + "/" + name : name }
  function validName(name) {
    return typeof name === "string" && name.length > 0 && name.length <= 512
        && name !== "." && name !== ".." && !name.includes("/")
  }

  function load(target, restore = "") {
    app.call(["list", JSON.stringify(app.account), target, files ? "all" : "dirs"], rows => {
      path = target
      search.clear()
      entries = rows.filter(row => validName(row.Name) && (files || row.IsDir))
                    .sort((a, b) => a.IsDir === b.IsDir
                        ? a.Name.toLowerCase().localeCompare(b.Name.toLowerCase())
                        : a.IsDir ? -1 : 1)
      if (restore) {
        list.currentIndex = entries.findIndex(row => child(row.Name) === restore)
        if (list.currentIndex >= 0) list.positionViewAtIndex(list.currentIndex, ListView.Contain)
      }
      search.forceActiveFocus()
    })
  }

  function activate() {
    if (!selected || app.busy || creating) return
    if (selected.IsDir) load(child(selected.Name))
    else if (files) chosen(child(selected.Name), false)
  }

  function createFolder() {
    const target = child(part)
    app.call(["mkdir", JSON.stringify(app.account), target], () => {
      creating = false
      load(target)
    })
  }

  Component.onCompleted: load(path, files ? previous : "")

  ColumnLayout {
    anchors.fill: parent
    spacing: 10
    enabled: !root.app.busy

    RowLayout {
      Layout.fillWidth: true
      DriveButton {
        iconText: ""
        text: "Up"
        enabled: !root.creating && root.path !== ""
        onClicked: root.load(root.parentPath(root.path))
      }
      Label {
        Layout.fillWidth: true
        text: root.app.account.name + ":/" + root.path
        textFormat: Text.PlainText
        elide: Text.ElideLeft
        color: root.app.fg
      }
      DriveButton {
        visible: !root.creating
        enabled: root.entries !== null
        iconText: "+"
        text: "New folder"
        onClicked: {
          folderName.clear()
          root.creating = true
          folderName.forceActiveFocus()
        }
      }
    }

    Ui.TextField {
      id: search
      Layout.fillWidth: true
      visible: !root.creating
      enabled: root.entries !== null
      placeholderText: "Search this folder"
      Keys.onDownPressed: {
        if (list.count) {
          list.forceActiveFocus()
          if (list.currentIndex < 0) list.currentIndex = 0
        }
      }
    }
    Ui.TextField {
      id: folderName
      Layout.fillWidth: true
      visible: root.creating
      maximumLength: 150
      placeholderText: "Folder name"
    }

    Rectangle {
      Layout.fillWidth: true
      Layout.fillHeight: true
      color: root.app.surface
      radius: Commons.Style.cornerRadius

      ListView {
        id: list
        anchors.fill: parent
        clip: true
        visible: !root.app.busy && !root.creating
        model: root.matches
        currentIndex: -1
        onModelChanged: {
          currentIndex = -1
          positionViewAtBeginning()
        }
        ScrollBar.vertical: ScrollBar {}
        Keys.onReturnPressed: root.activate()
        Keys.onEnterPressed: root.activate()

        delegate: ItemDelegate {
          id: row
          required property int index
          required property var modelData
          width: list.width
          padding: Commons.Style.space(10)
          rightPadding: 14
          highlighted: ListView.isCurrentItem
          background: Rectangle {
            color: row.highlighted ? Qt.alpha(root.app.accent, 0.24)
                : row.hovered ? Qt.alpha(root.app.fg, 0.08) : "transparent"
          }
          onClicked: {
            list.currentIndex = index
            list.forceActiveFocus()
          }
          onDoubleClicked: {
            list.currentIndex = index
            root.activate()
          }
          contentItem: RowLayout {
            spacing: 10
            Label {
              text: row.modelData.IsDir ? "󰉋" : "󰈔"
              color: row.modelData.IsDir ? root.app.accent : root.app.muted
              font.pixelSize: Commons.Style.space(16)
            }
            Label {
              Layout.fillWidth: true
              text: row.modelData.Name
              textFormat: Text.PlainText
              elide: Text.ElideMiddle
              color: root.app.fg
            }
            Label {
              text: row.modelData.IsDir ? "Folder" : row.modelData.Size >= 0
                  ? Qt.locale().formattedDataSize(row.modelData.Size, 1, Locale.DataSizeSIFormat) : ""
              textFormat: Text.PlainText
              color: row.modelData.IsDir ? root.app.accent : root.app.muted
            }
          }
        }
      }

      Label {
        anchors.centerIn: parent
        width: parent.width - 24
        visible: !root.app.busy && (root.creating || (root.entries !== null && !list.count))
        horizontalAlignment: Text.AlignHCenter
        wrapMode: Text.Wrap
        textFormat: Text.PlainText
        color: root.app.muted
        maximumLineCount: 4
        elide: Text.ElideRight
        text: {
          if (root.creating) {
            if (!root.part) return "Enter a name for the new folder."
            if (!root.validName(root.part)) return "Choose a name other than “.” or “..” without any slashes."
            return "Create “" + root.part + "” here?"
          }
          if (search.text) return "No matches"
          return root.files ? "No files or folders" : "No subfolders"
        }
      }
      DriveButton {
        anchors.centerIn: parent
        visible: !root.app.busy && root.entries === null
        text: "Retry"
        onClicked: root.load(root.path, root.files ? root.previous : "")
      }
      RowLayout {
        anchors.centerIn: parent
        visible: root.app.busy
        BusyIndicator { running: root.app.busy }
        Label {
          text: root.creating ? "Creating folder…" : "Loading folder…"
          color: root.app.muted
        }
      }
    }

    Label {
      Layout.fillWidth: true
      visible: !root.creating
      wrapMode: Text.Wrap
      color: root.app.muted
      text: root.files ? "Double-click a folder to open it. Select a file or folder to download."
          : "Open a folder, then choose Use this folder."
    }
    RowLayout {
      Layout.fillWidth: true
      Item { Layout.fillWidth: true }
      DriveButton {
        text: root.creating ? "Cancel" : "Open"
        enabled: root.creating || !!root.selected?.IsDir
        onClicked: {
          if (root.creating) {
            root.creating = false
            search.forceActiveFocus()
          } else root.activate()
        }
      }
      DriveButton {
        primary: true
        iconText: root.creating ? "+" : root.files ? "󰇚" : ""
        text: root.creating ? "Create" : root.files ? "Download" : "Use this folder"
        enabled: root.creating ? root.validName(root.part)
            : root.entries !== null && (!root.files || !!root.selected)
        onClicked: {
          if (root.creating) root.createFolder()
          else if (root.files) root.chosen(root.child(root.selected.Name), root.selected.IsDir)
          else root.chosen(root.path, true)
        }
      }
    }
  }
}
