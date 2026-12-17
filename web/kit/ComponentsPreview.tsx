import { batch, Scroll, setColorScheme, Text, UrlScheme, View, signal, windowSize, type JSX } from "nsh";
import { Select } from "../src/ui/kit/components/select";
import { color, radius, space, typeScale, weight } from "../src/ui/kit/tokens";
import { kitComponents, kitComponentSources, kitPublicInventory } from "./kit-registry.generated";
import { previewComponents } from "./preview/preview-registry.generated";
import { COMPONENTS_MANIFEST, type KitStateId } from "./preview/preview-manifest";
import { PREVIEW_STATES } from "./kit-manifest";
import { KIT_GROUPS, KIT_MANIFEST } from "./kit-manifest";
import { KitGallery } from "./KitGallery";
import { ComponentsCanvas, EntryScenario } from "./preview/components-canvas";
import { overlayControlOpen, parseOverlayControl } from "./preview/overlay-control";

const params = new URL(UrlScheme.url() ?? "", "http://local").searchParams;
const requestedEntry = COMPONENTS_MANIFEST.find((item) => item.id === params.get("entry"));
const initialEntry = requestedEntry ?? COMPONENTS_MANIFEST.find((item) => item.id === "Button") ?? COMPONENTS_MANIFEST[0];
const requestedState = params.get("state");
const initialState = PREVIEW_STATES.find((state) => state === requestedState) ?? "default";
const requestedVariant = params.get("variant");
const initialVariant = initialEntry.variants.find((variant) => variant.id === requestedVariant)?.id ?? initialEntry.variants[0]?.id ?? "no-variants";
const entryId = signal(initialEntry.id);
const stateId = signal<(typeof PREVIEW_STATES)[number]>(initialState);
const variantId = signal(initialVariant);
const scheme = signal<"dark" | "light">(params.get("theme") === "light" ? "light" : "dark");
const containerWidth = signal(320);
const singleOverlayControl = parseOverlayControl(params.toString());
export const resolvedEntrySource = (source: "kit" | "preview", resolvedName?: string) => source === "kit" ? kitComponentSources[resolvedName ?? ""] ?? "registry" : "preview/container-proof";

function Choice(props: { label: string; value: string; values: string[]; onChange: (value: string) => void }) {
  return <Select accessibilityLabel={props.label} items={props.values.map((value) => ({ value, title: value }))} value={props.value} onChange={(value) => { if (value) props.onChange(value); }} />;
}

function Unsupported(props: { explanation: string }) {
  return <View class="ui-preview-support-unsupported" testID="ui-preview-support-unsupported" style={{ padding: space.lg, borderWidth: 1, borderColor: color.warning, borderRadius: radius.md, gap: space.sm }}><Text style={{ color: color.warning, fontWeight: weight.semibold }}>此状态不支持预览</Text><Text style={{ color: color.mutedForeground }}>{props.explanation}</Text></View>;
}

/** Build the compound InputGroup with JSX lexically nested under its provider. */
export function InputGroupPreview(props: { state: () => string }) {
  const Group = kitComponents.InputGroup as (props: Record<string, unknown>) => JSX.Element;
  const Addon = kitComponents.InputGroupAddon as (props: Record<string, unknown>) => JSX.Element;
  const AddonText = kitComponents.InputGroupText as (props: Record<string, unknown>) => JSX.Element;
  const Input = kitComponents.InputGroupInput as (props: Record<string, unknown>) => JSX.Element;
  const Button = kitComponents.InputGroupButton as (props: Record<string, unknown>) => JSX.Element;
  const Textarea = kitComponents.InputGroupTextarea as (props: Record<string, unknown>) => JSX.Element;
  return <If when={props.state() !== "empty"} else={<Group accessibilityLabel="搜索" size="default" />}><Group accessibilityLabel="搜索" size="default"><Addon align="inline-start"><AddonText testID="inputgroup-addon-text">https://</AddonText></Addon><Input testID="inputgroup-input" placeholder="api.example.test" /><Button testID="inputgroup-button" label="检查" /><Textarea testID="inputgroup-textarea" rows={2} placeholder="多行" /></Group></If>;
}

function ContainerScenario() {
  const Renderer = previewComponents.ContainerProof as (props: { width: number }) => JSX.Element;
  return <View style={{ padding: space.lg, gap: space.md }}><Text style={{ color: color.mutedForeground }}>固定 viewport · window.innerWidth={windowSize().width}</Text><Choice label="容器宽度" value={`${containerWidth()}px`} values={["320px", "720px"]} onChange={(value) => containerWidth.set(Number.parseInt(value, 10))} /><View style={{ width: containerWidth(), padding: space.md, borderWidth: 1, borderColor: color.border, borderRadius: radius.md }}><Renderer width={containerWidth()} /></View></View>;
}

function ReviewSurface() {
  const isKitMode = params.get("mode") === "kit";
  if (isKitMode) return <KitGallery />;
  if (params.get("mode") === "canvas") return <ComponentsCanvas />;
  return <Each of={[`${entryId()}:${stateId()}:${variantId()}`]}>{(scenario) => {
    const selectedId = () => scenario().split(":")[0];
    const selected = () => COMPONENTS_MANIFEST.find((item) => item.id === selectedId()) ?? COMPONENTS_MANIFEST[0];
    const registrySource = () => resolvedEntrySource(selected().source, resolvedName());
    const resolvedName = () => [selected().name, ...(selected().aliases ?? [])].find((name) => selected().source === "kit" ? Boolean(kitComponentSources[name]) : name === "ContainerProof");
    return (
      <View style={{ flex: 1, backgroundColor: color.background }}>
        <View style={{ padding: space.xl, gap: space.md, borderBottomWidth: 1, borderColor: color.border, backgroundColor: color.panel }}>
          <Text style={{ fontSize: typeScale.xl, fontWeight: weight.bold, color: color.foreground }}>Components Preview</Text>
          <Text style={{ color: color.mutedForeground }}>真实组件审查 · {kitPublicInventory.runtime} 个公开运行时出口 · {Object.keys(kitPublicInventory.typeOnly).length} 个仅类型声明（无运行时 renderer）</Text>
          <Select accessibilityLabel="组件" searchable searchPlaceholder="搜索组件" items={COMPONENTS_MANIFEST.map((item) => ({ value: item.id, title: item.id }))} value={selectedId()} onChange={(value) => { if (!value) return; const picked = COMPONENTS_MANIFEST.find((item) => item.id === value); batch(() => { entryId.set(value); stateId.set("default"); variantId.set(picked?.variants[0]?.id ?? "no-variants"); }); }} />
          {/* Searchable selection avoids mid-scroll ambiguity in the virtualized list. */}
          <Choice label="变体" value={variantId()} values={selected().variants.map((variant) => variant.id)} onChange={(value) => variantId.set(value)} />
          <Choice label="状态" value={stateId()} values={[...PREVIEW_STATES]} onChange={(value) => stateId.set(value as (typeof PREVIEW_STATES)[number])} />
          <Choice label="主题" value={scheme()} values={["dark", "light"]} onChange={(value) => { const next = value as "dark" | "light"; scheme.set(next); setColorScheme(next); }} />
        </View>
        <Scroll style={{ flex: 1 }} contentStyle={{ padding: space.xl, gap: space.lg }}>
          <View style={{ padding: space.lg, gap: space.sm, borderWidth: 1, borderColor: color.border, borderRadius: radius.lg, backgroundColor: color.card }}>
            <Text style={{ fontSize: typeScale.lg, fontWeight: weight.semibold, color: color.foreground }}>{selected().name} · {selected().category} · {selected().source}</Text>
            <Text style={{ color: color.mutedForeground }}>{`scenario=${selected().id}:${variantId()}:${stateId()}:${selected().support[stateId()].supported ? "rendered" : "unsupported-not-rendered"} · renderer=${resolvedName() ?? "unresolved"} · variant=${variantId()} · state=${stateId()} · source=${resolvedName() ? registrySource() : "unresolved"}`}</Text>
            <If when={selected().name === "ContainerProof" && selected().support[stateId()].supported} else={<EntryScenario entry={selected()} options={{ stateId, variantId, overlayOpen: () => overlayControlOpen(singleOverlayControl, selected().id) }} />}>
              <ContainerScenario />
            </If>
            <If when={selected().source === "kit" && !resolvedName()}><Text style={{ color: color.danger }}>{`missing: ${selected().name}`}</Text></If>
          </View>
          {KIT_GROUPS.map((group) => <Text style={{ color: color.mutedForeground }}>{group.label}: {KIT_MANIFEST.filter((item) => item.group === group.id).length}</Text>)}
        </Scroll>
      </View>
    );
  }}</Each>;
}

export function ComponentsPreview() { setColorScheme(scheme()); return <ReviewSurface />; }
