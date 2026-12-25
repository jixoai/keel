// Open Intelligent chat renderer — issue #241 P3.
//
// One builtin `keel.ui.tool-renderer` contribution, bound to the model-facing
// `open_intelligent_render` tool. The tool returns `{component, props}` in
// `details`; this chunk validates that document and draws the one component
// the first slice supports (Stat). Unknown components, invalid props and tool
// errors are first-class faces: the row says what happened instead of going
// blank. There is intentionally no Surface Model, OpenUI Lang parser or A2UI
// adapter here — a new component is a new branch, not a new protocol.
import { Text, View } from "nsh";
import type { JSX } from "nsh";
import { Badge, Card, color, iconSize, radius, space, typeScale, weight } from "../../ui/kit";
import { Icon } from "../../ui/icons";
import { Stat, parseStatJson, type StatJsonProps } from "../../open-intelligent/ui";
import type { PluginChunkContext } from "../types";

export const OPEN_INTELLIGENT_RENDER_TOOL = "open_intelligent_render";

export type OpenIntelligentRenderModel =
  | { kind: "loading" }
  | { kind: "error"; title: string; detail: string }
  | { kind: "stat"; props: StatJsonProps };

const asRecord = (value: unknown): Record<string, unknown> | null =>
  typeof value === "object" && value !== null && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : null;

const nonEmpty = (value: unknown): string =>
  typeof value === "string" && value.trim() !== "" ? value.trim() : "";

/** Turn the tool result into a render decision. Pure so the negative controls
 * can be asserted without a host. */
export function openIntelligentRenderModel(result: unknown): OpenIntelligentRenderModel {
  if (result === undefined || result === null) return { kind: "loading" };
  if (typeof result === "string") {
    return {
      kind: "error",
      title: "Open Intelligent 组件",
      detail: result.trim() || "工具没有返回可渲染的组件描述。",
    };
  }
  const document = asRecord(result);
  if (!document) {
    return {
      kind: "error",
      title: "Open Intelligent 组件",
      detail: "工具结果不是可渲染的组件描述。",
    };
  }
  const component = nonEmpty(document.component);
  const failure = asRecord(document.error);
  if (failure) {
    const message = nonEmpty(failure.message) || "工具拒绝了这次组件渲染。";
    const code = nonEmpty(failure.code);
    return {
      kind: "error",
      title: component ? `Open Intelligent · ${component}` : "Open Intelligent 组件",
      detail: code ? `${code}：${message}` : message,
    };
  }
  if (!component) {
    return {
      kind: "error",
      title: "Open Intelligent 组件",
      detail: "工具结果缺少 component，无法选择组件。",
    };
  }
  if (component !== "Stat") {
    return {
      kind: "error",
      title: `Open Intelligent · ${component}`,
      detail: `暂不支持组件「${component}」，当前仅支持 Stat。`,
    };
  }
  const parsed = parseStatJson(document.props);
  if (!parsed.ok) {
    return {
      kind: "error",
      title: "Open Intelligent · Stat",
      detail: `组件参数无效：${parsed.reason}`,
    };
  }
  return { kind: "stat", props: parsed.props };
}

function ErrorFace(props: { title: string; detail: string }) {
  return (
    <Card
      testID="open-intelligent-render-error"
      accessibilityLabel={`${props.title}：${props.detail}`}
      style={{ gap: space.sm }}
    >
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
        <View
          style={{
            width: 24,
            height: 24,
            borderRadius: radius.sm,
            alignItems: "center",
            justifyContent: "center",
            backgroundColor: color.dangerTint,
          }}
        >
          <Icon name="alert" size={iconSize.sm} tint={color.danger} />
        </View>
        <Text style={{ flex: 1, fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>
          {props.title}
        </Text>
      </View>
      <Text
        style={{
          fontSize: typeScale.sm,
          lineHeight: Math.round(typeScale.sm * 1.5),
          color: color.mutedForeground,
        }}
      >
        {props.detail}
      </Text>
    </Card>
  );
}

function StatFace(props: { props: StatJsonProps }) {
  return (
    <View testID="open-intelligent-render-stat" style={{ flexDirection: "column", gap: space.sm }}>
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
        <View
          style={{
            width: 24,
            height: 24,
            borderRadius: radius.sm,
            alignItems: "center",
            justifyContent: "center",
            backgroundColor: color.brandTint,
          }}
        >
          <Icon name="activity" size={iconSize.sm} tint={color.brand} />
        </View>
        <Text style={{ flex: 1, fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>
          Open Intelligent
        </Text>
        <Badge variant="outline" label="Stat" />
      </View>
      <Stat {...props.props} />
    </View>
  );
}

/** The chunk's public entry: the host calls it inside its guarded getter. */
export function render(context: PluginChunkContext): JSX.Element | null {
  const call = context.props as { result?: unknown } | undefined;
  const model = openIntelligentRenderModel(call?.result);
  switch (model.kind) {
    case "loading":
      // The tool row already owns the waiting face; an empty card would be a
      // second, less truthful spinner.
      return null;
    case "error":
      return <ErrorFace title={model.title} detail={model.detail} />;
    case "stat":
      return <StatFace props={model.props} />;
  }
}