// Fixture · the three-column container (`ResizablePane`).
//
// Mounts the container the way a shell does (left navigation, secondary
// navigation, main content and the extension rail), and exposes each column's
// committed width as a readout, so `resizable-pane.test.tsx` can assert the
// drag, the persistence and the breakpoints without a browser. This file
// defines nothing the kit exports; it exists for that test only.
import { mount, signal, Text, View } from "nsh";
import { ResizablePane } from "./resizable-pane";

const left = signal(0);
const secondary = signal(0);
const rail = signal(0);

mount(() => (
  <View style={{ flex: 1, flexDirection: "column" }}>
    <Text testID="fixture-readout">{`${left()}|${secondary()}|${rail()}`}</Text>
    <ResizablePane
      testID="fixture-panes"
      mainMinWidthPx={320}
      leftNav={{
        testID: "fixture-left",
        children: <Text testID="fixture-left-content">左导航</Text>,
        onWidthChange: (widthPx) => left.set(widthPx),
      }}
      secondaryNav={{
        testID: "fixture-secondary",
        children: <Text testID="fixture-secondary-content">二级导航</Text>,
        onWidthChange: (widthPx) => secondary.set(widthPx),
      }}
      extensionRail={{
        testID: "fixture-rail",
        children: <Text testID="fixture-rail-content">右扩展栏</Text>,
        onWidthChange: (widthPx) => rail.set(widthPx),
      }}
      main={<Text testID="fixture-main-content">主区内容</Text>}
    />
  </View>
));
