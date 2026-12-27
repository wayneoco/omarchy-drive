import QtQuick

Rectangle {
  id: button
  property string text
  property string iconText
  property bool focusable
  property color foreground
  property color background
  property color accent: palette.highlight
  property int horizontalPadding
  property int verticalPadding
  readonly property bool hot: false
  signal clicked()
  implicitWidth: label.implicitWidth + 2 * horizontalPadding
  implicitHeight: label.implicitHeight + 2 * verticalPadding
  Text { id: label; text: button.text }
  MouseArea { anchors.fill: parent; onClicked: button.clicked() }
}
