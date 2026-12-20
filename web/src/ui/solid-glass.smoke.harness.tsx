// The smoke subject for the vendored Solid Glass layer (issue #488, slice 1).
// It consumes the layer only through the barrel, so the test proves the pinned
// submodule compiles, imports and reads its theme — not just that files exist.
import { mount, Text, token, View } from "nsh";
import { AppShell, Badge, Btn, Button, NativeShell, Panel, SG_VERSION, UnifiedShell } from "./solid-glass";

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
        <Text>{`sgVersion=${SG_VERSION}`}</Text>
      </View>
    </Panel>
  );
}

mount(SolidGlassSmoke);
