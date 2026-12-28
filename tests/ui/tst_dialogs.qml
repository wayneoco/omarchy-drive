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
    property var history
    property var activeRun
    property bool mounted
    property var accounts
    property var mountInfo
    SignalSpy { id: closed; signalName: "dismissed" }

    function init() {
      previewFails = false
      accounts = [remote]
      history = []
      activeRun = null
      mounted = false
      mountInfo = {writable: false, recovery: false, pending: 0, uploading: 0, cacheBytes: 0, problem: "", cacheMax: 5, reserve: 2}
      job = {id: "sample", account: remote, mode: "Backup", minutes: 15, local: "/local",
             identity: ["9007199254740993", "18446744073709551615"],
             remote: "Notes", ready: true, versions: true, exclude: ["*.tmp"], paused: false}
      Backend.calls = []
      Backend.reply = args => {
        switch (args[0]) {
        case "state": return {jobs: [job], history: history, active: activeRun ? "fixture:Notes" : "", active_id: activeRun ? job.id : "", active_run: activeRun}
        case "interruption": return previewFails ? "changed" : job.id
        case "resolve-interruption": return null
        case "stop": return previewFails ? {error: "Transfer ended"} : null
        case "log": return "contents of " + args[1]
        case "preferences": return {upload: 512, download: 0, notifications: "manual"}
        case "save-preferences": return null
        case "about": return {version: "0.9.0", author: "Example", rclone: "rclone v1.76.0"}
        case "check-update": return {available: true, version: "v0.10.0"}
        case "upload-source": return previewFails ? {error: "Private source"} : "source-token"
        case "accounts": return accounts
        case "mounts": return [Object.assign({name: remote.name, type: remote.type, path: "/home/demo/Cloud/fixture",
                                              status: mounted ? "mounted" : "available", token: mounted ? "session" : mountInfo.recovery ? "prior" : ""}, mountInfo)]
        case "mount-write": case "recover-mount":
          mountInfo.writable = true
          mountInfo.recovery = false
          mounted = true
          return null
        case "mount": mounted = true; return null
        case "unmount":
          if (previewFails) return {error: "Close open files"}
          mounted = false
          return null
        case "versions": return {bytes: 42, entries: [{path: "20251215T101112Z-1234abcd/sub/report.txt", size: 42, modified: "2024-01-01T00:00:00Z"}]}
        case "preview-restore": case "preview-cleanup": return previewFails ? {error: "Version changed"} : {text: "review report.txt", fingerprint: "reviewed"}
        case "restore": case "cleanup": return "Finished"
        case "list": return [{Name: "report.txt", IsDir: false, Size: 42},
                             {Name: "Notes", IsDir: true}, {Name: "../invalid", IsDir: true}]
        case "preview": return previewFails ? {error: "Preview blocked"} : "Dry run: report.txt"
        case "start": case "remove": case "switch": return null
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

    function visibleButton(text) {
      return find(app, item => item.visible && item instanceof Drive.DriveButton && item.text === text)
    }

    function press(text) {
      const button = visibleButton(text)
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

    function test_mounts_data() {
      return [{tag: "compact", width: 370, height: 430}, {tag: "desktop", width: 650, height: 556}]
    }

    function test_mounts(data) {
      open("mounts", null)
      app.width = data.width
      app.height = data.height
      const page = stack.currentItem
      compare(actions(), "mounts")
      press("Mount")
      compare(stack.currentItem.heading, "Mount read-only?")
      verify(!stack.currentItem.canSubmit)
      verify(stack.currentItem.text.includes("/Cloud/fixture"))
      press("Back")
      compare(actions(), "mounts")
      press("Mount")
      press("Mount")
      compare(actions(), "mounts,mount,mounts")
      compare(JSON.parse(Backend.calls[1][1]), remote)
      compare(page.accounts[0].status, "mounted")
      press("Refresh")
      press("Unmount")
      compare(stack.currentItem.heading, "Unmount account?")
      previewFails = true
      press("Unmount")
      compare(app.problem, "Close open files")
      verify(mounted)
      previewFails = false
      press("Unmount")
      compare(Backend.calls[5].join(","), "unmount,/home/demo/Cloud/fixture,session")
      compare(page.accounts[0].status, "available")
      compare(actions(), "mounts,mount,mounts,mounts,unmount,unmount,mounts")
    }

    function cacheField(review, value) {
      const field = find(review, item => item instanceof Ui.TextField && item.text === value)
      verify(field && field.visible)
      tryVerify(() => {
        const pos = field.mapToItem(review, 0, 0)
        return field.width > 0 && field.height > 0 && pos.x >= 0 && pos.y >= 0
            && pos.x + field.width <= review.width && pos.y + field.height <= review.height
      }, 1000, "Cache settings must fit inside the review")
      return field
    }

    function test_writableMount_data() { return test_mounts_data() }

    function test_writableMount(data) {
      open("mounts")
      app.width = data.width
      app.height = data.height
      press("Write…")
      const review = stack.currentItem
      verify(!review.canSubmit)
      verify(review.warning.includes("Edits and deletions"))
      verify(review.warning.includes("bypassing sync protections"))
      verify(review.text.includes("Close files"))
      verify(review.text.includes("/Cloud/fixture"))
      const cache = cacheField(review, "5")
      const reserve = cacheField(review, "2")
      tryCompare(review, "canSubmit", true)
      for (const field of [cache, reserve]) {
        for (const value of ["", "0", "1025", "1.5"]) {
          field.text = value
          verify(!review.canSubmit)
          review.submit()
        }
        field.text = "1"
        verify(review.canSubmit)
      }
      cache.text = "1024"
      compare(actions(), "mounts")
      press("Mount writable")
      compare(actions(), "mounts,mount-write,mounts")
      compare(Backend.calls[1], ["mount-write", JSON.stringify(remote), "", "1024", "1"])
      verify(!visibleButton("Write…"))
      press("Unmount")
      press("Unmount")
      compare(actions(), "mounts,mount-write,mounts,unmount,mounts")
      press("Write…")
      press("Mount writable")
      compare(Backend.calls[5], ["mount-write", JSON.stringify(remote), "", "5", "2"])
    }

    function test_recoverMount() {
      mountInfo.recovery = true
      mountInfo.cacheMax = 12
      mountInfo.reserve = 4
      open("mounts")
      app.width = 370
      app.height = 430
      verify(!visibleButton("Write…"))
      verify(!visibleButton("Mount"))
      press("Recover…")
      verify(!stack.currentItem.canSubmit)
      verify(stack.currentItem.warning.includes("same original account"))
      verify(stack.currentItem.warning.includes("replays pending uploads"))
      cacheField(stack.currentItem, "12")
      cacheField(stack.currentItem, "4")
      press("Back")
      compare(actions(), "mounts")
      press("Recover…")
      press("Recover")
      compare(actions(), "mounts,recover-mount,mounts")
      compare(Backend.calls[1], ["recover-mount", JSON.stringify(remote), "prior", "12", "4"])
    }

    function test_writableUnmountRequiresCleanStats() {
      mounted = true
      mountInfo.writable = true
      mountInfo.pending = 2
      mountInfo.cacheBytes = 5368709120
      open("mounts")
      const page = stack.currentItem
      const cached = Qt.locale().formattedDataSize(mountInfo.cacheBytes, 1)
      verify(find(page, item => item.visible && item instanceof Label && item.text.includes("2 pending") && item.text.includes(cached)))
      verify(!visibleButton("Unmount").enabled)
      mountInfo.pending = 0
      mountInfo.uploading = 1
      press("Refresh")
      verify(find(page, item => item.visible && item instanceof Label && item.text.includes("1 uploading")))
      verify(!visibleButton("Unmount").enabled)
      mountInfo.uploading = 0
      mountInfo.problem = "<b>Stats unavailable</b>"
      press("Refresh")
      const problem = find(page, item => item.visible && item instanceof Label && item.text === mountInfo.problem)
      compare(problem.textFormat, Text.PlainText)
      verify(!visibleButton("Unmount").enabled)
      verify(!find(page, item => item.visible && item instanceof Label && item.text.includes(" pending")))
      mountInfo.problem = ""
      press("Refresh")
      verify(visibleButton("Unmount").enabled)
      compare(actions(), "mounts,mounts,mounts,mounts")
    }

    function test_interruption_data() {
      return [{tag: "compact", width: 370, height: 430}, {tag: "desktop", width: 526, height: 444}]
    }

    function test_interruption(data) {
      activeRun = {mode: "Backup", log: job.id}
      open("interruption")
      app.width = data.width
      app.height = data.height
      compare(stack.currentItem.heading, "Transfer interrupted")
      verify(stack.currentItem.text.includes("fixture:Notes"))
      verify(stack.currentItem.text.includes("pause"))
      verify(!stack.currentItem.canSubmit)
      compare(actions(), "state,interruption")
      press("Mark interrupted")
      tryCompare(closed, "count", 1)
      compare(actions(), "state,interruption,resolve-interruption")
      compare(Backend.calls[2][1], job.id)
    }

    function test_stopConfirmation() {
      activeRun = {mode: "Backup", log: job.id}
      open("stop")
      app.width = 370
      app.height = 430
      compare(stack.currentItem.heading, "Stop transfer?")
      verify(stack.currentItem.text.includes("fixture:Notes"))
      verify(stack.currentItem.text.includes("pause"))
      verify(!stack.currentItem.canSubmit)
      compare(actions(), "state")
      press("Stop transfer")
      compare(actions(), "state,stop")
      compare(Backend.calls[1][1], job.id)
      compare(stack.currentItem.heading, "Stop requested")
      press("Close")
      compare(closed.count, 1)
    }

    function test_twoWayPauseAfterSync() {
      activeRun = {mode: "Two-way", log: job.id}
      open("stop")
      app.width = 370
      app.height = 430
      compare(stack.currentItem.heading, "Pause after sync?")
      verify(stack.currentItem.warning.includes("must finish"))
      press("Pause after sync")
      compare(stack.currentItem.heading, "Pause requested")
      compare(actions(), "state,stop")
    }

    function test_keepRunning() {
      activeRun = {mode: "Backup", log: job.id}
      open("stop")
      press("Keep running")
      compare(actions(), "state")
      compare(closed.count, 1)
    }

    function test_staleStop() {
      activeRun = {mode: "Backup", log: "different"}
      open("manage")
      app.start("stop")
      verify(app.problem.includes("ended"))
      compare(actions(), "state")
    }

    function test_preferences_data() {
      return [{tag: "compact", width: 370, height: 430}, {tag: "desktop", width: 526, height: 444}]
    }

    function test_preferences(data) {
      open("preferences", null)
      app.width = data.width
      app.height = data.height
      const page = stack.currentItem
      const upload = find(page, item => item instanceof Ui.TextField && item.text === "512")
      const download = find(page, item => item instanceof Ui.TextField && item.text === "0")
      const notices = find(page, item => item instanceof Ui.Dropdown)
      compare(notices.value, "manual")
      upload.text = "1048577"
      verify(!page.canSubmit)
      upload.text = ""
      verify(!page.canSubmit)
      press("Restore defaults")
      compare(notices.value, "all")
      compare(upload.text, "0")
      compare(actions(), "preferences")
      notices.changed("issues")
      download.text = "2048"
      press("Save")
      compare(actions(), "preferences,save-preferences")
      compare(JSON.parse(Backend.calls[1][1]), {upload: 0, download: 2048, notifications: "issues"})
      compare(closed.count, 1)
    }

    function test_restoreRequiresReview() {
      open("manage")
      app.width = 370
      app.height = 430
      press("Versions")
      const page = stack.currentItem
      compare(page.side, "remote")
      compare(page.bytes, 42)
      compare(page.savedAt(page.entries[0].path), "2025-12-15 10:11:12 UTC")
      const filter = find(page, item => item instanceof Ui.TextField)
      filter.text = "unknown"
      compare(page.matches.length, 0)
      filter.text = "REPORT"
      compare(page.matches.length, 1)
      const location = find(page, item => item instanceof Ui.Dropdown && item.value === "remote")
      location.changed("local")
      tryCompare(app, "busy", false)
      compare(page.side, "local")
      press("Recover")
      stack.currentItem.selected("file:///home/demo/Recovered%20files")
      tryCompare(app, "busy", false)
      compare(actions(), "state,versions,versions,preview-restore")
      verify(!stack.currentItem.canSubmit)
      compare(Backend.calls[3][4], "/home/demo/Recovered files")
      press("Restore copy")
      compare(actions(), "state,versions,versions,preview-restore,restore")
      compare(Backend.calls[4][5], "reviewed")
      compare(stack.depth, 1)
      press("Close")
      compare(closed.count, 1)
    }

    function test_cleanupRequiresReview() {
      open("manage")
      press("Versions")
      const page = stack.currentItem
      const age = find(page, item => item instanceof Ui.Dropdown && item.value === "90")
      age.changed("180")
      previewFails = true
      press("Preview cleanup")
      compare(app.problem, "Version changed")
      compare(stack.currentItem, page)
      previewFails = false
      press("Preview cleanup")
      verify(!stack.currentItem.canSubmit)
      press("Back")
      compare(actions(), "state,versions,preview-cleanup,preview-cleanup")
      press("Preview cleanup")
      press("Delete versions")
      compare(Backend.calls[5].join(","), "cleanup,sample,remote,180,reviewed")
      compare(stack.currentItem.heading, "Cleanup complete")
    }

    function test_aboutChecksOnlyOnRequest() {
      open("about", null)
      compare(stack.currentItem.info.version, "0.9.0")
      compare(actions(), "about")
      press("Check for updates")
      compare(actions(), "about,check-update")
      verify(stack.currentItem.result.available)
      compare(stack.currentItem.result.version, "v0.10.0")
    }

    function test_activityFiltersAndOpensIndividualLogs() {
      history = [[300, "Notes", true, "sample", "fixture", {mode:"Backup", files:2, bytes:500, duration:4, log:"run-a"}],
                 [200, "Notes", false, "sample", "fixture", {mode:"Backup", reason:"remote", log:"run-b"}],
                 [100, "Other", true, "old"]]
      open("activity")
      const page = stack.currentItem
      compare(page.rows.length, 3)
      verify(page.summary(page.rows[0]).includes("2 files"))
      const dropdown = find(page, item => item instanceof Ui.Dropdown)
      dropdown.changed("fixture")
      compare(page.rows.length, 2)
      app.showLog(page.rows[1])
      tryCompare(app, "busy", false)
      verify(stack.currentItem.text.includes("contents of run-b"))
      verify(stack.currentItem.warning.includes("credentials"))
      press("Back")
      compare(page.filter, "fixture")
      app.showLog(page.rows[0])
      tryCompare(app, "busy", false)
      verify(stack.currentItem.text.includes("contents of run-a"))
      press("Back")
      dropdown.changed("gdrive")
      compare(page.rows.length, 1)
      app.showLog(page.rows[0])
      tryCompare(app, "busy", false)
      verify(stack.currentItem.warning.includes("shared log"))
      verify(stack.currentItem.text.includes("contents of old"))
    }

    function test_guidedRetry() {
      job = Object.assign({}, job, {mode: "Two-way", failed: true, paused: true, reason: "deletions"})
      const failed = [200, "Notes", false, job.id, "fixture", {mode: job.mode, log: "attempt", reason: job.reason}]
      history = [failed, [100, "Notes", false, job.id, "fixture", {mode: job.mode, log: "older", reason: job.reason}]]
      open("activity")
      app.width = 370
      app.height = 430
      verify(!app.retryJob(history[1]))
      app.showLog(failed)
      tryCompare(app, "busy", false)
      verify(stack.currentItem.warning.includes("Deletion limit"))
      previewFails = true
      press("Preview retry")
      compare(app.problem, "Preview blocked")
      compare(actions(), "state,log,preview")
      previewFails = false
      press("Preview retry")
      verify(stack.currentItem.warning.includes("10%"))
      verify(stack.currentItem.text.includes("stays paused"))
      verify(!stack.currentItem.canSubmit)
      compare(actions(), "state,log,preview,preview")
      press("Retry now")
      compare(actions(), "state,log,preview,preview,start")
      compare(Backend.calls[4][1], "retry")
      compare(Backend.calls[4][2], Backend.calls[3][2])
      compare(JSON.parse(Backend.calls[4][2]), {job, log: "attempt"})
    }

    function test_manualFailureDoesNotReplay() {
      history = [[100, "Notes", false, "manual", "fixture", {mode: "Upload", log: "manual-log", reason: "cancelled"}]]
      open("activity")
      app.showLog(history[0])
      tryCompare(app, "busy", false)
      verify(stack.currentItem.warning.includes("Files found at the destination are skipped"))
      compare(stack.currentItem.actionLabel, "Close")
      compare(actions(), "state,log")
    }

    function test_scheduleAndRecovery() {
      job = Object.assign({}, job, {last: 200, failed: true, paused: true, reason: "deletions"})
      history = [[200, "Notes", false, job.id, "fixture", {log: "attempt", reason: "deletions"}],
                 [100, "Notes", true, job.id, "fixture"]]
      open("manage")
      const summary = find(stack.currentItem, item => item instanceof Drive.FolderSummary)
      compare(summary.lastSuccess, 100)
      compare(summary.nextCheck, "Paused")
      verify(find(stack.currentItem, item => item instanceof Label && item.visible && item.text.includes("Deletion limit")) !== null)
      press("View log")
      verify(stack.currentItem.text.includes("contents of attempt"))
      compare(actions(), "state,log")
    }

    function test_scheduleDoesNotInventSuccess() {
      job = Object.assign({}, job, {last: 200, waiting: true})
      open("manage")
      const summary = find(stack.currentItem, item => item instanceof Drive.FolderSummary)
      compare(summary.lastSuccess, 0)
      compare(summary.nextCheck, "Due at next timer check")
      summary.job = Object.assign({}, job, {minutes: 0})
      compare(summary.nextCheck, "Manual only")
      const now = Math.floor(Date.now() / 1000)
      summary.job = Object.assign({}, job, {last: now})
      compare(summary.nextCheck, Qt.formatDateTime(new Date((now + 900) * 1000), "MMM d, hh:mm"))
    }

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
      const payload = JSON.parse(Backend.calls[3][2])
      compare(payload[2], false)
      compare(payload[0].identity, ["9007199254740993", "18446744073709551615"])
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
      compare(stack.currentItem.heading, "Download")
      press("New folder")
      compare(stack.currentItem.heading, "Create a folder")
      press("Back")
      compare(stack.currentItem.heading, "Download")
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

    function test_upload_data() {
      return [{tag: "compact file", width: 370, height: 430, folder: false},
              {tag: "desktop folder", width: 554, height: 542, folder: true}]
    }
    function test_upload(data) {
      open("upload")
      app.width = data.width
      app.height = data.height
      stack.currentItem.choose(data.folder ? 1 : 0)
      stack.currentItem.selected("file:///home/demo/Notes")
      tryCompare(stack, "depth", 3)
      tryCompare(app, "busy", false)
      compare(Backend.calls[1], ["upload-source", "/home/demo/Notes", data.folder ? "folder" : "file"])
      press("Use this folder")
      compare(stack.currentItem.warning.includes("hidden files"), data.folder)
      compare(actions(), "state,upload-source,list")
      press("Upload")
      compare(Backend.calls[3], ["start", "once", "Upload", "/home/demo/Notes", data.folder ? "Notes" : "", JSON.stringify(remote), "source-token"])
    }
    function test_privateUploadRejectedBeforeBrowsing() {
      open("upload")
      previewFails = true
      stack.currentItem.choose(1)
      stack.currentItem.selected("file:///home/demo")
      tryCompare(app, "problem", "Private source")
      compare(actions(), "state,upload-source")
      compare(stack.depth, 2)
    }

    function test_googleDriveByType() {
      accounts = [{name: "Work", type: "drive"}]
      open("switch")
      verify(stack.currentItem.choices[0].includes("Google Drive"))
      verify(!stack.currentItem.choices[0].includes("Unsupported"))
      verify(stack.currentItem.choices[1].includes("unavailable"))
      stack.currentItem.choose(0)
      tryCompare(closed, "count", 1)
      compare(Backend.calls[2], ["switch", JSON.stringify(accounts[0])])
    }

    function test_unsupportedProvider_data() { return test_browser_data() }
    function test_unsupportedProvider(data) {
      accounts = [{name: "gdrive", type: "webdav"}]
      open("switch")
      app.width = data.width
      app.height = data.height
      verify(stack.currentItem.choices[0].includes("Unsupported"))
      stack.currentItem.choose(0)
      compare(stack.currentItem.heading, "Use unsupported provider?")
      verify(stack.currentItem.warning.includes("Only Google Drive"))
      verify(stack.currentItem.text.includes("gdrive:"))
      verify(!stack.currentItem.canSubmit)
      press("Back")
      compare(actions(), "state,accounts")
      stack.currentItem.choose(0)
      press("Use anyway")
      compare(Backend.calls[2], ["switch", JSON.stringify(accounts[0])])
      compare(closed.count, 1)
    }

    function test_missingAccountOpensSelector() {
      open("upload", null)
      verify(stack.currentItem.choices[0].includes("fixture:"))
      compare(actions(), "state,accounts")
    }
  }
}
