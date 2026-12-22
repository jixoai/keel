// TUI states harness for the global command palette's catalog read.
//
// The fixture transport answers the command catalog at once; this harness
// injects a command transport so the real store and the real CommandPalette
// show the in-flight state (sg `loading` hides the empty row and the palette's
// `searchSuffix` carries the spinner) and then the ready state.
import { effect, host, mount, View } from "nsh";
import type { CommandApi, CommandCatalogView, CommandExecutionView } from "../data/contract";
import { store } from "../data/store";
import { CommandPalette, paletteOpen } from "./command-palette";

const scenario = () => String((host.params as Record<string, unknown> | undefined)?.scenario ?? "loading");

function client(): CommandApi {
  const name = scenario();
  return {
    commandCatalog: async (): Promise<CommandCatalogView> => {
      if (name === "loading") return await new Promise<CommandCatalogView>(() => {});
      return {
        commands: [
          {
            name: "compact",
            source: "builtin",
            summary: "压缩当前会话上下文",
            argsSchema: { type: "object" },
            danger: "write",
            idempotent: true,
            targets: ["web", "native", "tui"],
            requiredPermissions: ["session.write", "model.invoke"],
            available: true,
          },
        ],
        truncated: false,
        generation: 1,
      };
    },
    executeCommand: async (): Promise<CommandExecutionView> => ({
      requestId: "noop",
      command: "compact",
      source: "builtin",
      status: "ok",
    }),
  };
}

function Harness() {
  let booted = false;
  effect(() => {
    if (booted) return;
    booted = true;
    store.activeId.set("palette-states");
    store.setCommandTransport(client());
    paletteOpen.set(true);
  });
  return (
    <View style={{ flex: 1 }}>
      <CommandPalette />
    </View>
  );
}

mount(Harness);
