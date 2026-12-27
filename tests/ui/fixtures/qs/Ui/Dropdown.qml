import QtQuick

Item {
  property var options
  property string value
  signal changed(string value)
  implicitHeight: 28
}
