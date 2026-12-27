import QtQuick.Controls

Switch {
  property bool hasCursor
  checkable: false
  onClicked: toggled()
}
