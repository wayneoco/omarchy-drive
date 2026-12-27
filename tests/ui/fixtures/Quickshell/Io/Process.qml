import QtQuick

QtObject {
  property QtObject stdout
  signal exited(int code)

  function exec(argv) {
    if (argv[0] !== "fixture" || argv[1] !== "rpc") throw Error("Unexpected command")
    const args = argv.slice(2)
    Backend.calls.push(args)
    Qt.callLater(() => {
      stdout.text = JSON.stringify(Backend.reply(args))
      exited(0)
    })
  }
}
