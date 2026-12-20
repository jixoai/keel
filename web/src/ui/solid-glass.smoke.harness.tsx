// The smoke subject for the vendored Solid Glass layer (issue #488, slice 1).
// It consumes the layer only through the barrel, so the test proves the pinned
// submodule compiles, imports and reads its theme — not just that files exist.
import { mount, Text, token, View } from "nsh";
import {
  AppShell,
  Badge,
  Btn,
  Button,
  Calendar,
  ColorPicker,
  DataTable,
  Drawer,
  EmojiPicker,
  MenuBar,
  NativeShell,
  Panel,
  Scrollbar,
  SG_VERSION,
  Toolbar,
  UnifiedShell,
} from "./solid-glass";

function SolidGlassSmoke() {
  return (
    <Panel>
      <View style={{ gap: 8 }}>
        <Text>solid-glass smoke</Text>
        <Btn accessibilityLabel="solid-glass action" label="Solid Glass Btn" kind="primary" />
        <Text>{`brand=${String(token("brand"))}`}</Text>
        <Text>{`radii=${String(token("radius"))}/${String(token("radius-control"))}`}</Text>
        <Text>{`appShell=${typeof AppShell}`}</Text>
        <Text>{`nativeShell=${typeof NativeShell}`}</Text>
        <Text>{`unifiedShell=${typeof UnifiedShell}`}</Text>
        <Text>{`button=${typeof Button}`}</Text>
        <Text>{`badge=${typeof Badge}`}</Text>
        <Text>{`calendar=${typeof Calendar}`}</Text>
        <Text>{`colorPicker=${typeof ColorPicker}`}</Text>
        <Text>{`emojiPicker=${typeof EmojiPicker}`}</Text>
        <Text>{`dataTable=${typeof DataTable}`}</Text>
        <Text>{`toolbar=${typeof Toolbar}`}</Text>
        <Text>{`menuBar=${typeof MenuBar}`}</Text>
        <Text>{`drawer=${typeof Drawer}`}</Text>
        <Text>{`scrollbar=${typeof Scrollbar}`}</Text>
        <Text>{`sgVersion=${SG_VERSION}`}</Text>
      </View>
    </Panel>
  );
}

mount(SolidGlassSmoke);
