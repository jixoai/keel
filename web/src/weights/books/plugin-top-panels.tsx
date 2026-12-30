// The global system bar's plugin slot — change A4.4f, folded into the system
// bar by the shell IA change. State: `plugin-top-band.machine.ts` through
// `plugin-top-panels-state.ts`; this component renders the derived face.
import type { JSX } from "nsh";
import { Text, View } from "nsh";
import { color, column, radius, space, typeScale, rowHeight, corners } from "../../ui/kit";
import { PluginSlot, PluginTopBandEntry } from "../../plugins/slots";
import { isMobile } from "./common";
import { pluginTopBandController, pluginTopPanels } from "./plugin-top-panels-state";

/** One panel a plugin puts in the shell's top band. */
export interface PluginTopPanel {
  id: string;
  label: string;
  node: JSX.Element;
}

export { pluginTopPanels, registerPluginTopPanel, topBandHasContent } from "./plugin-top-panels-state";

export function PluginTopPanels(props: { testID?: string }) {
  const controller = pluginTopBandController();
  const state = () => controller.state();
  const hasContent = () => state() !== "empty";
  return (
    <If when={hasContent()}>
      <View
        testID={props.testID ?? "plugin-top-panels"}
        accessibilityLabel="插件面板"
        style={{
          flexGrow: 0,
          flexShrink: 1,
          maxWidth: isMobile() ? "46%" : column.aside,
          minWidth: 0,
          flexDirection: "row",
          alignItems: "center",
          gap: space.sm,
          overflow: "hidden",
        }}
      >
        <Each of={pluginTopPanels()} key={(panel) => panel.id}>
          {(panel) => (
            <View
              testID={`plugin-top-panel-${panel().id}`}
              accessibilityLabel={panel().label}
              style={{
                minWidth: 0,
                maxWidth: "100%",
                flexShrink: 1,
                height: rowHeight.compact,
                flexDirection: "row",
                alignItems: "center",
                gap: space.sm,
                paddingHorizontal: space.md,
                borderRadius: radius.md, ...corners(),
                backgroundColor: color.glassControl,
                borderWidth: 1,
                borderColor: color.glassControlRim,
                boxShadow: `inset 0 1px 0 ${color.glassRim}`,
              }}
            >
              {panel().node}
            </View>
          )}
        </Each>
        <PluginSlot
          slot="keel.ui.top-band"
          testID="plugin-top-band-contributions"
          style={{ flexDirection: "row", alignItems: "center", gap: space.sm, minWidth: 0, overflow: "hidden" }}
          render={(entry) => <PluginTopBandEntry entry={entry} />}
          renderUnavailable={(entry) =>
            entry.status === "failed" ? (
              <Text style={{ fontSize: typeScale.xs, color: color.danger, numberOfLines: 1 }}>
                {`${entry.code ?? "ERR_PLUGIN"} · ${entry.declaration.pluginId}`}
              </Text>
            ) : (
              <Text style={{ fontSize: typeScale.xs, color: color.warning, numberOfLines: 1 }}>
                {`${entry.code ?? "ERR_TARGET_UNAVAILABLE"} · 插件面板不可用`}
              </Text>
            )
          }
        />
      </View>
    </If>
  );
}
