import { ErrorBoundary, host, Scroll, Text, View, setColorScheme, signal, windowSize, type JSX } from "nsh";
import { Button } from "../../../src/ui/kit/components/button";
import { alpha, color, radius, space, typeScale, weight } from "../../../src/ui/kit/tokens";
import { EntryScenario } from "../components-canvas";
import { COMPONENTS_MANIFEST, type PreviewEntry } from "../preview-manifest";
import { PREVIEW_STATES } from "../../kit-manifest";
import { ThemeToggle } from "../theme-toggle";
import { isPresentationLayerOnly } from "./presentation-targets";

const entryId = signal<string | null>(null);
const theme = signal<"dark" | "light">("dark");
const variantId = signal("no-variants");
const stateId = signal("default");
const layerNonce = signal(0);

host.on("preview.present", (raw) => {
  const data = raw as { entryId?: string; theme?: "dark" | "light"; open?: boolean } | null;
  if (!data || !data.entryId) return;
  const found = COMPONENTS_MANIFEST.find((candidate) => candidate.id === data.entryId);
  if (!found) return;
  entryId.set(found.id);
  variantId.set(found.variants[0]?.id ?? "no-variants");
  stateId.set("default");
  layerNonce.set(data.open ? 1 : 0);
  if (data.theme === "light" || data.theme === "dark") {
    theme.set(data.theme);
    setColorScheme(data.theme);
  }
});

host.on("preview.setTheme", (raw) => {
  const data = raw as { theme?: "dark" | "light" } | null;
  if (data?.theme === "light" || data?.theme === "dark") {
    theme.set(data.theme);
    setColorScheme(data.theme);
  }
});

const post = (name: string, data: unknown) => {
  if (host.available()) host.post(name, data as any);
};

const fallback = (error: unknown, reset: () => void) => <View style={{ gap: space.xs, alignItems: "flex-start" }}>
  <Text style={{ fontSize: typeScale.sm, color: color.warning }}>{`展示渲染失败：${error instanceof Error ? error.message : String(error)}`}</Text>
  <Button size="sm" variant="outline" label="重试" onPress={() => reset()} />
</View>;

function PresentationStage(props: { entry: PreviewEntry; variantId: string; stateId: string; initialOpen?: boolean; stageWidth?: number }) {
  return <ErrorBoundary fallback={fallback}><EntryScenario entry={props.entry} options={{ variantId: props.variantId, stateId: props.stateId, initialOverlayOpen: props.initialOpen === true, stageWidth: props.stageWidth }} /></ErrorBoundary>;
}

function PresentationContent(props: { current: PreviewEntry }) {
  const current = props.current;
  const supported = PREVIEW_STATES.filter((id) => current.support[id].supported);
  const compact = () => windowSize().width < 640;
  const cardWidth = () => Math.max(240, Math.min(current.wide ? 1040 : 360, windowSize().width - space["3xl"]));
  const layerOnly = isPresentationLayerOnly(current.id);
  const heroStageWidth = () => current.wide ? Math.max(320, Math.min(1280, windowSize().width - space["4xl"])) : Math.max(240, Math.min(640, windowSize().width - space["4xl"]));
  const toggleTheme = () => {
    const next = theme() === "dark" ? "light" : "dark";
    theme.set(next);
    setColorScheme(next);
    post("preview.setTheme", { theme: next });
  };
  const gridStageWidth = () => Math.max(200, cardWidth() - space["3xl"]);
  return <View testID="presentation-content" style={{ flex: 1 }}>
    <View testID="presentation-header" style={{ flexDirection: "row", alignItems: compact() ? "flex-start" : "center", gap: space.md, paddingHorizontal: compact() ? space.lg : space.xl, paddingVertical: compact() ? space.md : space.lg, borderBottomWidth: 1, borderColor: color.border, backgroundColor: color.panel }}>
      <View style={{ flex: 1, minWidth: 0, gap: space.xs }}>
        <Text style={{ fontSize: typeScale["2xs"], fontWeight: weight.semibold, color: color.mutedForeground }}>展示 · PLAYGROUND</Text>
        <View style={{ flexDirection: "row", alignItems: "baseline", flexWrap: "wrap", gap: space.sm }}>
          <Text testID="presentation-title" style={{ fontSize: compact() ? typeScale.xl : typeScale["2xl"], fontWeight: weight.bold, color: color.foreground }}>{current.id}</Text>
          <Text testID="presentation-tags" style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{`${current.source === "preview" ? "Preview" : "Kit"} · ${current.category === "composite" ? "复合" : "基础"}`}</Text>
        </View>
        <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.xs }}>
          <Each of={current.tags} key={(tag) => tag}>
            {(tag) => <View style={{ paddingHorizontal: space.sm, paddingVertical: space.xxs, borderRadius: radius.pill, borderWidth: 1, borderColor: alpha(color.border, 0.8), backgroundColor: color.card }}>
              <Text style={{ fontSize: typeScale.xs, fontWeight: weight.medium, color: color.mutedForeground }}>{`#${tag()}`}</Text>
            </View>}
          </Each>
        </View>
      </View>
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.xs }}>
        <ThemeToggle testID="presentation-theme-toggle" theme={theme()} onToggle={toggleTheme} />
        <Button testID="presentation-close" size="sm" variant="outline" icon="x" label="关闭" accessibilityLabel="关闭展示" onPress={() => post("preview.presentClose", null)} />
      </View>
    </View>

    <Scroll testID="presentation-scroll" style={{ flex: 1 }} contentStyle={{ padding: compact() ? space.lg : space.xl, gap: space["2xl"] }}>
      <View style={{ gap: space.xs }}>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>专注当前组件的真实交互、全部变体与支持状态；浮层会在此展示 Modal 中按真实层级打开，不改变画布视角。</Text>
        <If when={Boolean(current.note)}><Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{current.note}</Text></If>
      </View>

      <View testID="presentation-hero" style={{ padding: compact() ? space.lg : space.xl, gap: space.md, borderWidth: 1, borderColor: color.border, borderRadius: radius.xl, backgroundColor: color.card }}>
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
          <Text style={{ flex: 1, fontSize: typeScale.lg, fontWeight: weight.semibold, color: color.foreground }}>交互预览</Text>
          <If when={layerOnly}>
            <Button testID="presentation-layer-open" size="sm" variant="outline" label="打开真实浮层" accessibilityLabel="打开当前组件的真实浮层结果图层" onPress={() => layerNonce.set(layerNonce() + 1)} />
          </If>
        </View>
        <If when={layerOnly}><Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>该组件是浮层/窗口层：主画布只保留结果图样卡；真实弹层、遮罩与关闭交互在此打开。</Text></If>
        <If when={current.variants.length > 1}>
          <View style={{ gap: space.xs }}>
            <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.mutedForeground }}>{`变体 · ${current.variants.length}`}</Text>
            <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.xs }}>
              <Each of={current.variants} key={(variant) => variant.id}>
                {(variant) => <Button testID={`presentation-variant-select-${variant().id}`} size="sm" variant={variantId() === variant().id ? "default" : "outline"} label={variant().id} onPress={() => variantId.set(variant().id)} />}
              </Each>
            </View>
          </View>
        </If>
        <If when={supported.length > 1}>
          <View style={{ gap: space.xs }}>
            <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.mutedForeground }}>{`状态 · ${supported.length}`}</Text>
            <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.xs }}>
              <Each of={supported} key={(id) => id}>
                {(id) => <Button testID={`presentation-state-select-${id()}`} size="sm" variant={stateId() === id() ? "default" : "outline"} label={id()} onPress={() => stateId.set(id())} />}
              </Each>
            </View>
          </View>
        </If>
        <View testID="presentation-hero-stage" style={{ minHeight: compact() ? 160 : 220, padding: compact() ? space.xl : space["2xl"], gap: space.md, alignItems: "center", justifyContent: "center", borderWidth: 1, borderColor: alpha(color.border, 0.5), borderRadius: radius.lg, backgroundColor: color.background }}>
          <View style={{ width: "100%", maxWidth: current.wide ? 1280 : 640, alignItems: "center" }}>
            <Each of={[`${variantId()}:${stateId()}:${layerOnly ? layerNonce() : 0}`]}>
              {(key) => { const parts = key().split(":"); return <PresentationStage entry={current} variantId={parts[0] ?? variantId()} stateId={parts[1] ?? stateId()} initialOpen={layerOnly && layerNonce() > 0} stageWidth={heroStageWidth()} />; }}
            </Each>
          </View>
        </View>
      </View>

      <If when={current.variants.length > 1}>
      <View testID="presentation-variants" style={{ gap: space.md }}>
        <View style={{ gap: space.xxs }}>
          <Text style={{ fontSize: typeScale.lg, fontWeight: weight.semibold, color: color.foreground }}>{`全部变体 · ${current.variants.length}`}</Text>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>同一组件并排对比；上方选择器会切换主展示。</Text>
        </View>
        <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.xl }}>
          <Each of={current.variants} key={(variant) => variant.id}>
            {(variant) => <View testID={`presentation-variant-card-${variant().id}`} style={{ width: cardWidth(), padding: space.xl, gap: space.sm, borderWidth: 1, borderColor: variantId() === variant().id ? color.ring : color.border, borderRadius: radius.xl, backgroundColor: color.card }}>
              <Text style={{ fontSize: typeScale.base, fontWeight: weight.semibold, color: color.foreground }}>{variant().id}</Text>
              <View style={{ minHeight: 96, padding: space.xl, gap: space.sm, alignItems: "center", justifyContent: "center", borderWidth: 1, borderColor: alpha(color.border, 0.5), borderRadius: radius.lg, backgroundColor: color.background }}>
                <PresentationStage entry={current} variantId={variant().id} stateId="default" stageWidth={gridStageWidth()} />
              </View>
            </View>}
          </Each>
        </View>
      </View>
      </If>

      <If when={supported.length > 1}>
      <View testID="presentation-states" style={{ gap: space.md }}>
        <View style={{ gap: space.xxs }}>
          <Text style={{ fontSize: typeScale.lg, fontWeight: weight.semibold, color: color.foreground }}>{`支持状态 · ${supported.length}`}</Text>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>保持当前变体，仅切换交互/语义状态。</Text>
        </View>
        <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.xl }}>
          <Each of={supported} key={(state) => state}>
            {(state) => <View testID={`presentation-state-card-${state()}`} style={{ width: cardWidth(), padding: space.xl, gap: space.sm, borderWidth: 1, borderColor: stateId() === state() ? color.ring : color.border, borderRadius: radius.xl, backgroundColor: color.card }}>
              <Text style={{ fontSize: typeScale.base, fontWeight: weight.semibold, color: color.foreground }}>{state()}</Text>
              <View style={{ minHeight: 96, padding: space.xl, gap: space.sm, alignItems: "center", justifyContent: "center", borderWidth: 1, borderColor: alpha(color.border, 0.5), borderRadius: radius.lg, backgroundColor: color.background }}>
                <PresentationStage entry={current} variantId={variantId()} stateId={state()} stageWidth={gridStageWidth()} />
              </View>
            </View>}
          </Each>
        </View>
      </View>
      </If>
    </Scroll>
  </View>;
}

/** Isolated NSH World Player: no canvas Chrome, no camera/pan/zoom. Presents one component at a time. */
export function PresentationApp() {
  setColorScheme(theme());
  const entry = () => {
    const id = entryId();
    return id ? COMPONENTS_MANIFEST.find((candidate) => candidate.id === id) ?? null : null;
  };
  return <View testID="presentation-world" style={{ flex: 1, backgroundColor: color.background }}>
    <If when={entry() === null}>
      <View style={{ flex: 1, alignItems: "center", justifyContent: "center" }}>
        <Text style={{ color: color.mutedForeground }}>正在准备展示…</Text>
      </View>
    </If>
    <Each of={[entry()?.id ?? ""]}>{(key) => {
      const found = COMPONENTS_MANIFEST.find((candidate) => candidate.id === key()) ?? null;
      return found ? <PresentationContent current={found} /> : null;
    }}</Each>
  </View>;
}
