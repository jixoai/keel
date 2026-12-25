import { batch, Scroll, setColorScheme, Text, UrlScheme, View, signal, windowSize, type JSX } from "nsh";
import { Combobox } from "../src/ui/kit/components/combobox";
import { Select } from "../src/ui/kit/components/select";
import { color, radius, space, typeScale, weight } from "../src/ui/kit/tokens";
import { AppShell, DOCK_HEIGHT, DOCK_RAMP_HEIGHT, type IconName, type ShellItem } from "../src/ui/solid-glass";
import { kitComponents, kitComponentSources, kitPublicInventory } from "./kit-registry.generated";
import { previewComponentSources, previewComponents } from "./preview/preview-registry.generated";
import { COMPONENTS_MANIFEST, PREVIEW_SECTIONS, PREVIEW_SOURCE_LABELS, isPreviewSection, type KitStateId, type PreviewEntry, type PreviewSection } from "./preview/preview-manifest";
import { PAGES_COVERAGE_SUMMARY } from "./preview/pages-coverage.generated";
import { PREVIEW_STATES } from "./kit-manifest";
import { KIT_GROUPS, KIT_MANIFEST } from "./kit-manifest";
import { KIT_SHELL_LABELS, KitGallery } from "./KitGallery";
import { ComponentsCanvas, EntryScenario } from "./preview/components-canvas";
import { overlayControlOpen, parseOverlayControl } from "./preview/overlay-control";

type SectionFilter = PreviewSection | "all";
const params = new URL(UrlScheme.url() ?? "", "http://local").searchParams;
const requestedEntry = COMPONENTS_MANIFEST.find((item) => item.id === params.get("entry"));
const requestedSection = params.get("section");
const initialSection: SectionFilter = requestedEntry
  ? (isPreviewSection(requestedSection) && requestedSection === requestedEntry.section ? requestedSection : requestedEntry.section)
  : isPreviewSection(requestedSection) ? requestedSection : "all";
const entriesInSection = (section: SectionFilter) => section === "all" ? COMPONENTS_MANIFEST : COMPONENTS_MANIFEST.filter((item) => item.section === section);
const initialEntries = entriesInSection(initialSection);
const initialEntry = (requestedEntry && initialEntries.includes(requestedEntry) ? requestedEntry : undefined) ?? initialEntries.find((item) => item.id === "Button") ?? initialEntries[0] ?? COMPONENTS_MANIFEST[0];
const requestedState = params.get("state");
const initialState = PREVIEW_STATES.find((state) => state === requestedState) ?? "default";
const requestedVariant = params.get("variant");
const initialVariant = initialEntry.variants.find((variant) => variant.id === requestedVariant)?.id ?? initialEntry.variants[0]?.id ?? "no-variants";
const entryId = signal(initialEntry.id);
const stateId = signal<(typeof PREVIEW_STATES)[number]>(initialState);
const variantId = signal(initialVariant);
const sectionFilter = signal<SectionFilter>(initialSection);
const scheme = signal<"dark" | "light">(params.get("theme") === "light" ? "light" : "dark");
const containerWidth = signal(320);
const singleOverlayControl = parseOverlayControl(params.toString());
export const resolvedEntrySource = (source: "kit" | "preview" | "page" | "composite", resolvedName?: string, pageSources?: Record<string, string>) => source === "kit" ? kitComponentSources[resolvedName ?? ""] ?? "registry" : previewComponentSources[resolvedName ?? ""] ?? pageSources?.[resolvedName ?? ""] ?? "preview";

/** The review shell's rail: `PREVIEW_SECTIONS` plus the "all" overview (the
 * same order as the old in-content group filter). S2-D makes this the one
 * section switch for both the default review surface and `?mode=canvas`. */
const SECTION_ICONS: Record<PreviewSection, IconName> = {
  pages: "file-text",
  composites: "blocks",
  components: "layers",
};
const REVIEW_GROUP = "审查";
const REVIEW_ITEMS: ShellItem[] = [
  { id: "all", title: "全部", icon: "list", group: REVIEW_GROUP, detail: `${COMPONENTS_MANIFEST.length} 项` },
  ...PREVIEW_SECTIONS.map((section) => ({
    id: section.id,
    title: section.label,
    icon: SECTION_ICONS[section.id],
    group: REVIEW_GROUP,
    detail: `${entriesInSection(section.id).length} 项`,
  })),
];

/** Section selection shared by the AppShell rail and the review modes. */
const selectSection = (value: SectionFilter) => {
  sectionFilter.set(value);
  const entries = entriesInSection(value);
  if (entries.some((entry) => entry.id === entryId())) return;
  const first = entries[0] ?? COMPONENTS_MANIFEST[0];
  batch(() => {
    entryId.set(first.id);
    stateId.set("default");
    variantId.set(first.variants[0]?.id ?? "no-variants");
  });
};

/** Status dock copy: the review's coverage/export facts, short on narrow
 * windows so the dock never overflows (its mode readout and padding remain). */
function reviewStatusLeft() {
  return (
    <Text testID="preview-status-coverage" style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
      {windowSize().width < 700
        ? `覆盖 ${PAGES_COVERAGE_SUMMARY.preview} · UNCOVERED ${PAGES_COVERAGE_SUMMARY.uncovered}`
        : `页面/复合覆盖 ${PAGES_COVERAGE_SUMMARY.preview} 条已预览 / ${PAGES_COVERAGE_SUMMARY.uncovered} 条 UNCOVERED`}
    </Text>
  );
}

function reviewStatusRight() {
  return (
    <Text testID="preview-status-exports" style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
      {windowSize().width < 900
        ? `出口 ${kitPublicInventory.runtime}`
        : `真实组件审查 · ${kitPublicInventory.runtime} 个公开运行时出口 · ${Object.keys(kitPublicInventory.typeOnly).length} 个仅类型声明`}
    </Text>
  );
}

function Choice(props: { label: string; value: string; values: string[]; onChange: (value: string) => void }) {
  return <Select accessibilityLabel={props.label} items={props.values.map((value) => ({ value, title: value }))} value={props.value} onChange={(value) => { if (value) props.onChange(value); }} />;
}

function Unsupported(props: { explanation: string }) {
  return <View class="ui-preview-support-unsupported" testID="ui-preview-support-unsupported" style={{ padding: space.lg, borderWidth: 1, borderColor: color.warning, borderRadius: radius.md, gap: space.sm }}><Text style={{ color: color.warning, fontWeight: weight.semibold }}>此状态不支持预览</Text><Text style={{ color: color.mutedForeground }}>{props.explanation}</Text></View>;
}

/** Build the sg InputGroup inline form with JSX lexically nested under its provider. */
export function InputGroupPreview(props: { state: () => string }) {
  const Group = kitComponents.InputGroup as (props: Record<string, unknown>) => JSX.Element;
  const Addon = kitComponents.InputGroupAddon as (props: Record<string, unknown>) => JSX.Element;
  const AddonText = kitComponents.InputGroupText as (props: Record<string, unknown>) => JSX.Element;
  const Input = kitComponents.InputGroupInput as (props: Record<string, unknown>) => JSX.Element;
  const Button = kitComponents.InputGroupButton as (props: Record<string, unknown>) => JSX.Element;
  const value = signal("api.example.test");
  return <If when={props.state() !== "empty"} else={<Group orientation="inline" />}><Group orientation="inline"><Addon align="inline-start"><AddonText>https://</AddonText></Addon><Input testID="inputgroup-input" value={value()} onChange={value.set} placeholder="api.example.test" accessibilityLabel="API 地址" /><Addon align="inline-end"><Button testID="inputgroup-button" icon="search" label="检查" /></Addon></Group></If>;
}

function ContainerScenario() {
  const Renderer = previewComponents.ContainerProof as (props: { width: number }) => JSX.Element;
  return <View style={{ padding: space.lg, gap: space.md }}><Text style={{ color: color.mutedForeground }}>固定 viewport · window.innerWidth={windowSize().width}</Text><Choice label="容器宽度" value={`${containerWidth()}px`} values={["320px", "720px"]} onChange={(value) => containerWidth.set(Number.parseInt(value, 10))} /><View style={{ width: containerWidth(), padding: space.md, borderWidth: 1, borderColor: color.border, borderRadius: radius.md }}><Renderer width={containerWidth()} /></View></View>;
}

const sectionLabel = (value: SectionFilter) => value === "all" ? "全部" : PREVIEW_SECTIONS.find((section) => section.id === value)?.label ?? value;

/** S2-D review shell: the pinned AppShell owns the window chrome, the rail
 * sections and the status counts for both review modes. `mode=kit` never
 * reaches it — KitGallery owns its own single AppShell there. */
function ReviewShell(props: { title: string; subtitle: string; children: JSX.Element }) {
  return (
    <AppShell
      items={REVIEW_ITEMS}
      activeId={sectionFilter()}
      onNavigate={(id) => { if (id === "all" || isPreviewSection(id)) selectSection(id); }}
      brand={{ name: "Keel UI Kit", subtitle: "Components Preview" }}
      title={props.title}
      subtitle={props.subtitle}
      labels={KIT_SHELL_LABELS}
      contentMode="fill"
      // Floating canvas (#602 slice 4): the same single chrome layer + 18 pt
      // card as KitGallery; the default review root stays transparent so the
      // card face shows through and the canvas keeps its own tool-surface fill
      // clipped by the card. No other prop changes, no `floatingPanels`.
      floatingCanvas
      nativeGlass={false}
      // The review surface owns its preview-local theme control (the content
      // 主题 select below and the canvas toolbar), so the shell's built-in
      // toggle is off: it would not write product appearance storage and would
      // disagree with those controls' signals.
      appearanceToggle={false}
      statusLeft={reviewStatusLeft()}
      statusRight={reviewStatusRight()}
    >
      {props.children}
    </AppShell>
  );
}

function DefaultReview(props: { previewRegistry?: Record<string, unknown>; previewSources?: Record<string, string> }) {
  const visibleEntries = () => entriesInSection(sectionFilter());
  const resolvedNameOf = (entry: PreviewEntry) => [entry.name, ...(entry.aliases ?? [])].find((name) => entry.source === "kit" ? Boolean(kitComponentSources[name]) : Boolean(previewComponentSources[name] ?? props.previewRegistry?.[name]));
  return <Each of={[`${entryId()}:${stateId()}:${variantId()}:${sectionFilter()}`]}>{(scenario) => {
    const selectedId = () => scenario().split(":")[0];
    const selected = () => COMPONENTS_MANIFEST.find((item) => item.id === selectedId()) ?? COMPONENTS_MANIFEST[0];
    const registrySource = () => resolvedEntrySource(selected().source, resolvedName(), props.previewSources);
    const resolvedName = () => resolvedNameOf(selected());
    return (
      // The review page root sits directly under the shell's FilledContent:
      // transparent so the floating card's surface shows through (floating
      // canvas audit, design §4); the controls band and the preview card keep
      // their own fills.
      <View style={{ flex: 1, minHeight: 0 }}>
        <View testID="preview-review-controls" style={{ padding: space.xl, gap: space.md, borderBottomWidth: 1, borderColor: color.border, backgroundColor: color.panel }}>
          <Text testID="preview-review-section" style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>{`${sectionLabel(sectionFilter())} · ${visibleEntries().length} 项`}</Text>
          <Combobox testID="components-preview-search" accessibilityLabel="组件" size="default" cleanable={false} placeholder="搜索页面、复合组件或组件" items={visibleEntries().map((item) => ({ value: item.id, title: `${item.id} · ${PREVIEW_SOURCE_LABELS[item.source]}` }))} value={selectedId() ? [selectedId()] : []} onChange={(values) => { const value = values[0]; if (!value) return; const picked = COMPONENTS_MANIFEST.find((item) => item.id === value); batch(() => { entryId.set(value); stateId.set("default"); variantId.set(picked?.variants[0]?.id ?? "no-variants"); }); }} />
          {/* Searchable selection avoids mid-scroll ambiguity in the virtualized list. */}
          <Choice label="变体" value={variantId()} values={selected().variants.map((variant) => variant.id)} onChange={(value) => variantId.set(value)} />
          <Choice label="状态" value={stateId()} values={[...PREVIEW_STATES]} onChange={(value) => stateId.set(value as (typeof PREVIEW_STATES)[number])} />
          <Choice label="主题" value={scheme()} values={["dark", "light"]} onChange={(value) => { const next = value as "dark" | "light"; scheme.set(next); setColorScheme(next); }} />
        </View>
        <Scroll testID="preview-review-scroll" style={{ flex: 1 }} contentStyle={{ padding: space.xl, gap: space.lg, paddingBottom: space.xl + DOCK_HEIGHT + DOCK_RAMP_HEIGHT }}>
          <View testID={`preview-entry-card-${selected().id}`} style={{ padding: space.lg, gap: space.sm, borderWidth: 1, borderColor: color.border, borderRadius: radius.lg, backgroundColor: color.card }}>
            <Text style={{ fontSize: typeScale.lg, fontWeight: weight.semibold, color: color.foreground }}>{selected().name} · {selected().category} · {selected().source}</Text>
            <Text style={{ color: color.mutedForeground }}>{`scenario=${selected().id}:${variantId()}:${stateId()}:${selected().support[stateId()].supported ? "rendered" : "unsupported-not-rendered"} · section=${selected().section} · renderer=${resolvedName() ?? "unresolved"} · variant=${variantId()} · state=${stateId()} · source=${resolvedName() ? registrySource() : "unresolved"}`}</Text>
            <If when={selected().name === "ContainerProof" && selected().support[stateId()].supported} else={<EntryScenario entry={selected()} options={{ stateId, variantId, previewRegistry: props.previewRegistry, overlayOpen: () => overlayControlOpen(singleOverlayControl, selected().id) }} />}>
              <ContainerScenario />
            </If>
            <If when={selected().name !== "ContainerProof" && selected().source !== "kit" && !resolvedName()}><Text style={{ color: color.danger }}>{`missing: ${selected().name}`}</Text></If>
          </View>
          {PREVIEW_SECTIONS.map((section) => <Text style={{ color: color.mutedForeground }}>{section.label}: {entriesInSection(section.id).length}</Text>)}
          {KIT_GROUPS.map((group) => <Text style={{ color: color.mutedForeground }}>{group.label}: {KIT_MANIFEST.filter((item) => item.group === group.id).length}</Text>)}
        </Scroll>
      </View>
    );
  }}</Each>;
}

function ReviewSurface(props: { previewRegistry?: Record<string, unknown>; previewSources?: Record<string, string> }) {
  const mode = params.get("mode");
  // KitGallery owns its AppShell; returning it directly is the no-nested-shell
  // contract for `?mode=kit` (and the product `/kit` route).
  if (mode === "kit") return <KitGallery onAppearanceChange={(next) => scheme.set(next)} />;
  if (mode === "canvas") {
    return (
      <ReviewShell title="Components Preview · Canvas" subtitle="真实组件审查 · 缩放画布">
        <ComponentsCanvas previewRegistry={props.previewRegistry} section={sectionFilter} />
      </ReviewShell>
    );
  }
  return (
    <ReviewShell title="Components Preview" subtitle="真实组件审查 · 单一组件卡">
      <DefaultReview previewRegistry={props.previewRegistry} previewSources={props.previewSources} />
    </ReviewShell>
  );
}

export function ComponentsPreview(props: { previewRegistry?: Record<string, unknown>; previewSources?: Record<string, string> } = {}) { setColorScheme(scheme()); return <ReviewSurface previewRegistry={props.previewRegistry} previewSources={props.previewSources} />; }
