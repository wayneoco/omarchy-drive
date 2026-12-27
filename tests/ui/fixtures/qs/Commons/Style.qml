pragma Singleton
import QtQuick

QtObject {
  readonly property int cornerRadius: 4
  readonly property var font: ({family: "monospace", body: 12, subtitle: 14, icon: 16})
  function space(px) { return px }
}
