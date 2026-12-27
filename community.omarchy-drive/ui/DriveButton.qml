import QtQuick
import qs.Ui as Ui
import qs.Commons as Commons

Ui.Button {
  property bool primary: false
  property bool quiet: false
  focusable: true
  id: control
  foreground: primary && enabled ? palette.window : palette.buttonText
  Binding on color {
    when: control.primary && control.enabled
    value: control.hot || control.activeFocus ? Qt.alpha(control.accent, 0.83) : control.accent
  }
  background: quiet ? "transparent" : Qt.alpha(foreground, 0.075)
  horizontalPadding: Commons.Style.space(12)
  verticalPadding: Commons.Style.space(9)
  opacity: enabled ? 1 : 0.45
  Accessible.role: Accessible.Button
  Accessible.name: text
  Accessible.onPressAction: if (enabled) clicked()
}
