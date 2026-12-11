// Fixture · one resizable column + the main column.
//
// A two-panel container has exactly one native splitter, so the headless test
// driver can drag it by its own accessible name (`调整面板尺寸`); the
// three-column fixture can only be addressed through the three identical
// native bands, which the terminal/headless hosts do not lay out. This file
// defines nothing the kit exports; it exists for that test only.
import { mount, signal, Text, View } from "nsh";
import { ResizablePane } from "./resizable-pane";

const left = signal(0);

mount(() => (
  <View style={{ flex: 1, flexDirection: "column" }}>
    <Text testID="drag-readout">{String(left())}</Text>
    <ResizablePane
      testID="drag-panes"
      mainMinWidthPx={320}
      leftNav={{
        testID: "drag-left",
        children: <Text testID="drag-left-content">左导航</Text>,
        onWidthChange: (widthPx) => left.set(widthPx),
      }}
      main={<Text testID="drag-main-content">主区内容</Text>}
    />
  </View>
));
