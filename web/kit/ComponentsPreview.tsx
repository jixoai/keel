import { Scroll, setColorScheme, Text, UrlScheme, View, signal, windowSize, type JSX } from "nsh";
import { Select } from "../src/ui/kit/components/select";
import { color, radius, space, typeScale, weight } from "../src/ui/kit/tokens";
import { kitComponents, kitComponentSources, kitDetected, kitUnlisted } from "./kit-registry.generated";
import { previewComponents } from "./preview/preview-registry.generated";
import { COMPONENTS_MANIFEST, PREVIEW_STATES } from "./preview/preview-manifest";
import { KIT_GROUPS, KIT_MANIFEST } from "./kit-manifest";
import { KitGallery } from "./KitGallery";

const entryId = signal("Button");
const stateId = signal<(typeof PREVIEW_STATES)[number]>("default");
const variantId = signal("no-variants");
const scheme = signal<"dark" | "light">("dark");
const containerWidth = signal(320);
const params = new URL(UrlScheme.url() ?? "", "http://local").searchParams;

function Choice(props: { label: string; value: string; values: string[]; onChange: (value: string) => void }) {
  return <Select accessibilityLabel={props.label} items={props.values.map((value) => ({ value, title: value }))} value={props.value} onChange={(value) => { if (value) props.onChange(value); }} />;
}

function Unsupported(props: { explanation: string }) {
  return <View class="ui-preview-support-unsupported" style={{ padding: space.lg, borderWidth: 1, borderColor: color.warning, borderRadius: radius.md, gap: space.sm }}><Text style={{ color: color.warning, fontWeight: weight.semibold }}>此状态不支持预览</Text><Text style={{ color: color.mutedForeground }}>{props.explanation}</Text></View>;
}

function ContainerScenario() {
  const Renderer = previewComponents.ContainerProof as (props: { width: number }) => JSX.Element;
  const width = containerWidth();
  return <View style={{ padding: space.lg, gap: space.md }}><Text style={{ color: color.mutedForeground }}>固定 viewport · window.innerWidth={windowSize().width}</Text><Choice label="容器宽度" value={`${width}px`} values={["320px", "720px"]} onChange={(value) => containerWidth.set(Number.parseInt(value, 10))} /><View style={{ width, padding: space.md, borderWidth: 1, borderColor: color.border, borderRadius: radius.md }}><Renderer width={width} /></View></View>;
}

function ReviewSurface() {
  const entry = () => COMPONENTS_MANIFEST.find((item) => item.id === entryId()) ?? COMPONENTS_MANIFEST[0];
  const isKitMode = params.get("mode") === "kit";
  if (isKitMode) return <KitGallery />;
  const selected = entry();
  const registry = selected.source === "kit" ? kitComponents : previewComponents;
  const Component = registry[selected.name] as ((props: Record<string, unknown>) => JSX.Element) | undefined;
  const support = selected.support[stateId()];
  const state = selected.states?.find((candidate) => candidate.id === stateId());
  return (
    <View style={{ flex: 1, backgroundColor: color.background }}>
      <View style={{ padding: space.xl, gap: space.md, borderBottomWidth: 1, borderColor: color.border, backgroundColor: color.panel }}>
        <Text style={{ fontSize: typeScale.xl, fontWeight: weight.bold, color: color.foreground }}>Components Preview</Text>
        <Text style={{ color: color.mutedForeground }}>真实组件审查 · {kitDetected.length - kitUnlisted.length}/{kitDetected.length} exports 分类</Text>
        <Choice label="组件" value={selected.id} values={COMPONENTS_MANIFEST.map((item) => item.id)} onChange={(value) => { entryId.set(value); stateId.set("default"); variantId.set("no-variants"); }} />
        <Choice label="变体" value={variantId()} values={selected.variants.map((variant) => variant.id)} onChange={(value) => variantId.set(value)} />
        <Choice label="状态" value={stateId()} values={[...PREVIEW_STATES]} onChange={(value) => stateId.set(value as (typeof PREVIEW_STATES)[number])} />
        <Choice label="主题" value={scheme()} values={["dark", "light"]} onChange={(value) => { const next = value as "dark" | "light"; scheme.set(next); setColorScheme(next); }} />
      </View>
      <Scroll style={{ flex: 1 }} contentStyle={{ padding: space.xl, gap: space.lg }}>
        <View style={{ padding: space.lg, gap: space.sm, borderWidth: 1, borderColor: color.border, borderRadius: radius.lg, backgroundColor: color.card }}>
          <Text style={{ fontSize: typeScale.lg, fontWeight: weight.semibold, color: color.foreground }}>{selected.name} · {selected.category} · {selected.source}</Text>
          <Text style={{ color: color.mutedForeground }}>{`variant=${variantId()} · state=${stateId()} · source=${selected.source === "kit" ? kitComponentSources[selected.name] ?? "unresolved" : "preview/container-proof"}`}</Text>
          {selected.name === "ContainerProof" ? <ContainerScenario /> : !support?.supported ? <Unsupported explanation={support?.explanation ?? "该状态尚未声明"} /> : Component ? <Component {...(selected.base ?? {})} {...selected.compose?.((name) => kitComponents[name] as (props: Record<string, unknown>) => unknown) ?? {}} {...state?.props} /> : <Unsupported explanation={`未解析到 ${selected.source} renderer：${selected.name}`} />}
        </View>
        {selected.source === "kit" && !Component ? <Text style={{ color: color.danger }}>{`missing: ${selected.name}`}</Text> : null}
        {KIT_GROUPS.map((group) => <Text style={{ color: color.mutedForeground }}>{group.label}: {KIT_MANIFEST.filter((item) => item.group === group.id).length}</Text>)}
      </Scroll>
    </View>
  );
}

export function ComponentsPreview() { return <ReviewSurface />; }
