import QtQuick
import qs.Ui as Ui
import qs.Commons as Commons

Ui.Button {
  property bool primary: false
  property bool quiet: false
  radius: 8
  focusable: true
  id: control
  foreground: primary && enabled ? palette.window : palette.buttonText
  Binding on color {
    when: control.primary && control.enabled
    value: control.hot || control.activeFocus ? Qt.alpha(control.accent, 0.83) : control.accent
  }
  background: quiet ? "transparent" : Qt.alpha(foreground, 0.05)
  Rectangle {
    anchors.fill: parent
    radius: control.radius
    color: "transparent"
    border.color: Qt.alpha(control.foreground, 0.12)
    visible: !control.primary && !control.quiet
  }
  horizontalPadding: Commons.Style.space(12)
  verticalPadding: Commons.Style.space(9)
  opacity: enabled ? 1 : 0.45
  Accessible.role: Accessible.Button
  Accessible.name: text
  Accessible.onPressAction: if (enabled) clicked()
}
