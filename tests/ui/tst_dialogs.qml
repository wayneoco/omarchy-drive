import QtQuick
import QtQuick.Controls
import QtTest
import Quickshell.Io
import qs.Ui as Ui
import "../../community.omarchy-drive/ui" as Drive

Item {
  id: host
  width: 650
  height: 600
  Component { id: dialog; Drive.DriveDialog {} }

  TestCase {
    name: "DriveDialogs"
    when: windowShown
    readonly property var remote: ({name: "fixture", type: "alias"})
    property var job
    property var app
    property var stack
    property bool previewFails
    SignalSpy { id: closed; signalName: "dismissed" }

    function init() {
      previewFails = false
      job = {id: "sample", account: remote, mode: "Backup", minutes: 15, local: "/local",
             remote: "Notes", ready: true, versions: true, exclude: ["*.tmp"], paused: false}
      Backend.calls = []
      Backend.reply = args => {
        switch (args[0]) {
        case "state": return {jobs: [job], history: []}
        case "accounts": return [remote]
        case "list": return [{Name: "report.txt", IsDir: false, Size: 42},
                             {Name: "Notes", IsDir: true}, {Name: "../invalid", IsDir: true}]
        case "preview": return previewFails ? {error: "Preview blocked"} : "Dry run: report.txt"
        case "start": case "remove": return null
        default: fail("Unexpected RPC: " + args[0])
        }
      }
    }

    function find(item, predicate) {
      if (predicate(item)) return item
      // Qt 6.4 exposes children as an indexed QML list, not a JS iterable.
      for (let i = 0; i < item.children.length; ++i) {
        const match = find(item.children[i], predicate)
        if (match) return match
      }
      return null
    }

    function open(action, account = remote) {
      const shell = createTemporaryObject(dialog, host, {
        executable: "fixture", request: {action, account, jobId: job.id}
      })
      verify(shell !== null)
      closed.target = shell
      closed.clear()
      app = shell.dialogWindow
      stack = find(app, item => item instanceof StackView)
      verify(stack !== null)
      tryCompare(app, "busy", false)
      tryCompare(stack, "depth", 1)
    }

    function press(text) {
      const button = find(app, item => item.visible && item instanceof Drive.DriveButton && item.text === text)
      verify(button !== null, "Missing button: " + text)
      tryCompare(button, "enabled", true, 2000)
      tryVerify(() => {
        const pos = button.mapToItem(app, 0, 0)
        return button.width > 0 && button.height > 0 && pos.x >= 0 && pos.y >= 0
            && pos.x + button.width <= app.width && pos.y + button.height <= app.height
      }, 1000, text + " must fit inside the dialog")
      mouseClick(button)
      tryCompare(app, "busy", false)
    }

    function actions() { return Backend.calls.map(args => args[0]).join(",") }

    function test_removeNeedsConfirmation() {
      open("manage")
      press("Remove mapping")
      compare(stack.depth, 2)
      press("Back")
      compare(actions(), "state")
      press("Remove mapping")
      press("Remove")
      compare(actions(), "state,remove")
      compare(Backend.calls[1][1], job.id)
      compare(closed.count, 1)
    }

    function test_revisedPreviewOnlyStartsAfterApproval() {
      open("manage")
      press("Protections")
      press("Preview changes")
      verify(stack.currentItem.text.includes("Version history: On"))
      press("Back")
      const toggle = find(stack.currentItem, item => item instanceof Ui.ToggleSwitch)
      toggle.toggled()
      press("Preview changes")
      verify(stack.currentItem.text.includes("Version history: Off"))
      verify(!stack.currentItem.canSubmit, "A second click must not immediately approve a preview")
      stack.currentItem.submit()
      compare(actions(), "state,preview,preview")
      press("Apply & run")
      compare(actions(), "state,preview,preview,start")
      compare(Backend.calls[3][2], Backend.calls[2][2])
      compare(JSON.parse(Backend.calls[3][2])[2], false)
    }

    function test_failedPreviewStopsTransfer() {
      previewFails = true
      open("manage")
      press("Preview & run")
      compare(app.problem, "Preview blocked")
      compare(stack.depth, 1)
      press("Cancel")
      compare(closed.count, 1)
      compare(actions(), "state,preview")
    }

    function test_mirrorIsManualAndWarnsBeforeRunning() {
      open("manage")
      press("Edit sync")
      const page = stack.currentItem
      const mode = find(page, item => item instanceof Ui.Dropdown && item.value === "Backup")
      mode.changed("Mirror")
      compare(page.minutes, 0)
      mode.changed("Backup")
      compare(page.minutes, 15)
      mode.changed("Mirror")
      press("Preview changes")
      const warning = find(stack.currentItem, item => item instanceof Label && item.text.includes("DELETED"))
      verify(warning !== null && warning.visible, "Mirror warning must remain visible outside the scrolling log")
      compare(JSON.parse(Backend.calls[1][2])[2], 0)
      compare(actions(), "state,preview")
    }

    function test_scheduleOnlyDoesNotRunPreview() {
      open("manage")
      press("Edit sync")
      const schedule = find(stack.currentItem, item => item instanceof Ui.Dropdown && item.value === "15")
      schedule.changed("60")
      press("Save schedule")
      compare(actions(), "state,start")
      compare(Backend.calls[1][1], "settings")
      compare(JSON.parse(Backend.calls[1][2])[2], 60)
    }

    function test_mappingCannotUseRemoteRoot() {
      open("add")
      press("Continue")
      stack.currentItem.selected("file:///Example")
      tryCompare(app, "busy", false)
      compare(stack.currentItem.heading, "Choose a Drive folder")
      verify(!stack.currentItem.canSubmit)
      const arrow = find(stack.currentItem, item => item instanceof Drive.DriveButton && item.visible && item.text === "")
      verify(arrow !== null)
      arrow.clicked()
      tryCompare(app, "busy", false)
      compare(stack.currentItem.path, "Notes")
      verify(stack.currentItem.canSubmit)
      compare(actions(), "state,list,list")
    }

    function test_backOutOfFolderCreation() {
      open("download")
      compare(stack.currentItem.heading, "Browse Drive")
      press("New folder")
      compare(stack.currentItem.heading, "Create a folder")
      press("Back")
      compare(stack.currentItem.heading, "Browse Drive")
      compare(stack.depth, 1)
      compare(actions(), "state,list")
    }

    function test_browser_data() {
      return [{tag: "compact", width: 370, height: 430}, {tag: "desktop", width: 554, height: 542}]
    }
    function test_browser(data) {
      open("download")
      app.width = data.width
      app.height = data.height
      const page = stack.currentItem
      compare(page.entries.length, 2)
      compare(page.entries[0].Name, "Notes")
      const search = find(page, item => item instanceof Ui.TextField && item.visible)
      search.text = "REPORT"
      compare(page.matches.length, 1)
      page.load("Notes", "Notes/report.txt")
      tryCompare(app, "busy", false)
      compare(page.selected.Name, "report.txt")
      compare(Backend.calls[2][1], JSON.stringify(remote))
      press("Download")
      compare(stack.depth, 2)
      press("Back")
      compare(stack.currentItem.path, "Notes")
      compare(app.width, data.width)
      compare(app.height, data.height)
      compare(actions(), "state,list,list")
    }

    function test_missingAccountOpensSelector() {
      open("upload", null)
      verify(stack.currentItem.choices[0].includes("fixture:"))
      compare(actions(), "state,accounts")
    }
  }
}
