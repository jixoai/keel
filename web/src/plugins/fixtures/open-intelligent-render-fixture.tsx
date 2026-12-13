// Test host for the Open Intelligent chat renderer. It mounts the real chunk
// with a tool result supplied through host params, so the NSH test can assert
// the same vnode tree the conversation's PluginToolRendererSlot mounts.
import { host, mount, View } from "nsh";
import type { PluginChunkContext } from "../types";
import { render } from "../chunks/open-intelligent-render";

const params = host.params as Record<string, unknown>;

function Fixture() {
  const context = {
    pluginId: "keel.open-intelligent",
    contribution: {},
    slot: {},
    target: "web",
    bridge: {},
    props: { result: params.payload },
  } as unknown as PluginChunkContext;
  return <View style={{ padding: 16 }}>{render(context)}</View>;
}

mount(Fixture);