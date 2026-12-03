// The catalog screen: Keel's Plugins route for `keel.open-intelligent`.
//
// Browser hosts get the full section rail + search + demo sections; the
// terminal gets an explicit reduced view (complete inventory, five-state
// vocabulary and live Button/Input/Tabs/DataTable examples) rather than a
// blank page or a webview. Every surface reads the host's theme tokens; the
// vendored library ships no palette of its own.
import type { JSX } from "nsh";
import { openUrl, platform, Scroll, signal, Text, View, windowSize } from "nsh";
import {
  Badge,
  Button,
  DataTable,
  Empty,
  Icon,
  Input,
  InputClear,
  InputGroup,
  Select,
  Tabs,
} from "../ui";
import { alpha, color, radius, space, typeScale, weight } from "../ui/tokens";
import { glassStateFill } from "../ui/styles";
import { blockedComponents } from "../components";
import {
  CATALOG_ENTRIES,
  CATALOG_SECTIONS,
  UPSTREAM,
  searchEntries,
  sectionCount,
  sectionEntries,
  sectionLabel,
  type CatalogEntry,
  type CatalogSectionId,
} from "./inventory";
import { DatesSection } from "./sections-dates";
import { DataSection } from "./sections-data";
import { FormsSection } from "./sections-forms";
import { FoundationsSection } from "./sections-foundations";
import { MediaSection, BlockedSection } from "./sections-media";
import {
  MenusSection,
  OverlaysSection,
  SelectionSection,
} from "./sections-menus";
import { NavigationSection } from "./sections-navigation";
import { LayoutSection } from "./section-layout";
import { catalogIsNarrow, DemoCard, SectionHeader } from "./shell";

const SECTION_TABS = CATALOG_SECTIONS.map((section) => ({
  value: section.id,
  label: section.label,
  icon: section.icon,
}));

/** The status pill every list row carries. */
function StatusBadge(props: { status: CatalogEntry["status"] }) {
  return props.status === "blocked" ? (
    <Badge variant="warning" icon="alert-circle" label="blocked" />
  ) : (
    <Badge variant="success" icon="check" label="ported" />
  );
}

/** The inventory row used by search results: choosing one opens its section. */
function ResultRow(props: { entry: CatalogEntry; onOpen: () => void }) {
  return (
    <View
      role="button"
      testID={`oi-entry-${props.entry.name}`}
      accessibilityLabel={`打开 ${props.entry.name} 所在分区`}
      onPress={props.onOpen}
      style={{
        flexDirection: "row",
        alignItems: "center",
        gap: space.md,
        paddingHorizontal: space.lg,
        paddingVertical: space.md,
        borderRadius: radius.md,
        ...glassStateFill(),
      }}
      hoverStyle={{ backgroundColor: color.hoverFaint }}
    >
      <Text style={{ flex: 1, minWidth: 0, fontSize: typeScale.sm, color: color.foreground }}>
        {props.entry.name}
      </Text>
      <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{sectionLabel(props.entry.section)}</Text>
      <StatusBadge status={props.entry.status} />
    </View>
  );
}

/** The section rail: every catalog section, with its entry count and a warn
 * mark on the blocked section. */
function CatalogRail(props: { active: () => CatalogSectionId; onSelect: (id: CatalogSectionId) => void }) {
  return (
    <View
      testID="oi-rail"
      style={{
        width: 232,
        flexShrink: 0,
        flexDirection: "column",
        borderRightWidth: 1,
        borderRightColor: color.headerBorder,
        backgroundColor: color.sidebar,
        paddingHorizontal: space.md,
        paddingVertical: space.lg,
        gap: space.sm,
      }}
    >
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, paddingHorizontal: space.sm, paddingBottom: space.md }}>
        <View
          style={{
            width: 28,
            height: 28,
            borderRadius: 9,
            backgroundImage: `linear-gradient(140deg, ${color.brand}, ${alpha(color.chart3, 0.9)})`,
            alignItems: "center",
            justifyContent: "center",
            borderWidth: 1,
            borderColor: alpha(color.glassRim, 0.35),
          }}
        >
          <Icon name="sparkles" size={15} tint={color.primaryForeground} />
        </View>
        <View style={{ flex: 1, minWidth: 0, flexDirection: "column" }}>
          <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground, numberOfLines: 1 }}>
            Open Intelligent
          </Text>
          <Text style={{ fontSize: typeScale["2xs"], color: color.mutedForeground, letterSpacing: 0.6 }}>
            NSH COMPONENTS
          </Text>
        </View>
      </View>
      <Text style={{ fontSize: typeScale["2xs"], color: color.mutedForeground, paddingHorizontal: space.sm, letterSpacing: 0.6 }}>
        CATALOG
      </Text>
      <Scroll style={{ flex: 1, minHeight: 0 }} contentStyle={{ flexDirection: "column", gap: space.xxs }} scrollbar={false}>
        {CATALOG_SECTIONS.map((entry) => {
          const selected = () => props.active() === entry.id;
          const count = sectionCount(entry.id);
          return (
            <View
              role="button"
              testID={`oi-section-${entry.id}`}
              accessibilityLabel={`组件分区 ${entry.label}`}
              onPress={() => props.onSelect(entry.id)}
              style={{
                flexDirection: "row",
                alignItems: "center",
                gap: space.sm,
                height: 32,
                paddingHorizontal: space.sm,
                borderRadius: radius.sm,
                backgroundColor: selected() ? color.glassState : "transparent",
                borderWidth: 1,
                borderColor: selected() ? color.glassStateEdge : "transparent",
              }}
              hoverStyle={selected() ? undefined : { backgroundColor: color.hoverFaint }}
            >
              <Icon name={entry.icon} size={14} tint={selected() ? color.foreground : color.mutedForeground} />
              <Text
                style={{
                  flex: 1,
                  minWidth: 0,
                  fontSize: typeScale.sm,
                  color: selected() ? color.foreground : color.mutedForeground,
                  fontWeight: selected() ? weight.medium : weight.regular,
                  numberOfLines: 1,
                }}
              >
                {entry.label}
              </Text>
              <Text style={{ fontSize: typeScale["2xs"], color: entry.id === "blocked" ? color.warning : color.mutedForeground }}>
                {count}
              </Text>
            </View>
          );
        })}
      </Scroll>
      <View style={{ gap: space.xs, paddingTop: space.sm, borderTopWidth: 1, borderTopColor: color.sidebarBorder }}>
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.xs }}>
          <View style={{ width: 6, height: 6, borderRadius: 3, backgroundColor: color.success }} />
          <Text style={{ fontSize: typeScale["2xs"], color: color.mutedForeground }}>内置 · 默认启用</Text>
        </View>
        <Text style={{ fontSize: typeScale["2xs"], color: color.mutedForeground }}>
          {`NSH 0.8 · ${UPSTREAM.license} · ${UPSTREAM.commit}`}
        </Text>
      </View>
    </View>
  );
}

/** The page header: title, provenance, the one real external action and the
 * note it leaves when the platform refuses to open it. */
function CatalogHeader(props: { onOpenRepo: () => void; note: () => string }) {
  return (
    <View style={{ flexDirection: "column", gap: space.sm }}>
      <View style={{ flexDirection: "row", alignItems: "flex-start", gap: space.lg, flexWrap: "wrap" }}>
        <View style={{ flex: 1, minWidth: 220, flexDirection: "column", gap: 4 }}>
          <View style={{ flexDirection: "row", alignItems: "center", gap: space.xs, flexWrap: "wrap" }}>
            <Badge variant="success" icon="check" label="内置 · 默认启用" />
            <Badge variant="secondary" label={`${UPSTREAM.ported} / ${UPSTREAM.addressed} ported`} />
            <Badge variant="outline" label={`${UPSTREAM.license} · ${UPSTREAM.commit}`} />
          </View>
          <Text style={{ fontSize: typeScale["2xl"], fontWeight: weight.semibold, color: color.foreground }}>
            Open Intelligent 组件库
          </Text>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, maxWidth: 760 }}>
            open-intelligent-nsh 的原生 NSH TSX 组件目录：同一套 solid-glass 令牌、逐组件状态与 3 个 blocked 说明。
            不替换 Keel 现有 kit。
          </Text>
        </View>
        <If when={platform.idiom !== "terminal"}>
          <Button
            variant="outline"
            size="sm"
            icon="external-link"
            label="上游仓库"
            accessibilityLabel="打开 open-intelligent-nsh 上游仓库"
            onPress={props.onOpenRepo}
          />
        </If>
      </View>
      <If when={!!props.note()}>
        <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground, userSelect: "text" }}>{props.note()}</Text>
      </If>
    </View>
  );
}

/** Search over the inventory. An empty result is the page's own empty state,
 * not a blank section. */
function SearchView(props: { query: () => string; onOpen: (entry: CatalogEntry) => void; onClear: () => void }) {
  const results = () => searchEntries(props.query());
  return (
    <View style={{ flexDirection: "column", gap: space.md }}>
      <SectionHeader
        title="搜索结果"
        badge={`${results().length} 项`}
        description={`匹配「${props.query()}」的组件、分区与备注。`}
      />
      <If
        when={results().length === 0}
        else={
          <View style={{ flexDirection: "column", gap: space.xxs }}>
            {results().map((entry) => (
              <ResultRow entry={entry} onOpen={() => props.onOpen(entry)} />
            ))}
          </View>
        }
      >
        <Empty
          icon="search"
          title="没有匹配的组件"
          description={`「${props.query()}」没有命中任何条目。换个关键词，或清除搜索回到全部分区。`}
          action={<Button variant="outline" size="sm" label="清除搜索" onPress={props.onClear} />}
        />
      </If>
    </View>
  );
}

/** The section body. The getter is read inside the JSX expression so a rail
 * click swaps the mounted section without remounting the shell. */
function ActiveSection(props: { section: () => CatalogSectionId }) {
  return (
    <View testID="oi-section-body">
      {props.section() === "foundations" ? (
        <FoundationsSection />
      ) : props.section() === "forms" ? (
        <FormsSection />
      ) : props.section() === "selection" ? (
        <SelectionSection />
      ) : props.section() === "overlays" ? (
        <OverlaysSection />
      ) : props.section() === "menus" ? (
        <MenusSection />
      ) : props.section() === "dates" ? (
        <DatesSection />
      ) : props.section() === "navigation" ? (
        <NavigationSection />
      ) : props.section() === "data" ? (
        <DataSection />
      ) : props.section() === "media" ? (
        <MediaSection />
      ) : props.section() === "layout" ? (
        <LayoutSection />
      ) : (
        <BlockedSection />
      )}
    </View>
  );
}

/** The browser screen. */
function BrowserCatalog() {
  const section = signal<CatalogSectionId>("foundations");
  const query = signal("");
  const openNote = signal("");

  const openRepo = () => {
    openNote.set("");
    void openUrl(UPSTREAM.repository)
      .then((result) => {
        if (!result.opened) openNote.set(`没有应用能打开：${UPSTREAM.repository}`);
      })
      .catch((error: unknown) => {
        openNote.set(error instanceof Error ? error.message : String(error));
      });
  };
  const choose = (id: CatalogSectionId) => {
    query.set("");
    section.set(id);
  };
  const openResult = (entry: CatalogEntry) => {
    choose(entry.section);
  };

  const narrow = () => catalogIsNarrow();

  return (
    <View testID="open-intelligent-catalog" style={{ flex: 1, minWidth: 0, minHeight: 0 }}>
      <View style={{ flex: 1, minWidth: 0, minHeight: 0, flexDirection: "row" }}>
        <If when={!narrow()}>
          <CatalogRail active={() => section()} onSelect={choose} />
        </If>
        <View style={{ flex: 1, minWidth: 0, minHeight: 0, flexDirection: "column" }}>
          <View
            style={{
              flexShrink: 0,
              paddingHorizontal: narrow() ? space.lg : space["3xl"],
              paddingTop: space.xl,
              paddingBottom: space.md,
              gap: space.md,
              borderBottomWidth: 1,
              borderBottomColor: color.headerBorder,
              backgroundColor: alpha(color.background, 0.6),
            }}
          >
            <CatalogHeader onOpenRepo={openRepo} note={() => openNote()} />
            <InputGroup>
              <View style={{ paddingLeft: space.sm }}>
                <Icon name="search" size={14} tint={color.mutedForeground} />
              </View>
              <Input
                testID="oi-search"
                value={query()}
                onChange={(value) => query.set(value)}
                placeholder="搜索组件：Button、Dialog、Tabs…"
                accessibilityLabel="搜索组件"
                style={{ flex: 1, minWidth: 0, borderWidth: 0, backgroundColor: "transparent", boxShadow: undefined }}
              />
              <If when={!!query()}>
                <InputClear onPress={() => query.set("")} label="清除搜索" />
              </If>
            </InputGroup>
            <If when={narrow() && !query()}>
              <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
                <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>分类</Text>
                <Select
                  options={SECTION_TABS.map((tab) => ({ value: tab.value, label: tab.label }))}
                  value={section()}
                  onChange={(value) => {
                    if (value) choose(value as CatalogSectionId);
                  }}
                  label="组件分类"
                  style={{ flex: 1, minWidth: 0 }}
                />
              </View>
            </If>
          </View>
          <Scroll
            style={{ flex: 1, minHeight: 0 }}
            contentStyle={{
              paddingHorizontal: narrow() ? space.lg : space["3xl"],
              paddingVertical: space.xl,
              paddingBottom: space["4xl"],
              gap: space["2xl"],
              flexDirection: "column",
            }}
            scrollbar={{
              mode: "hover",
              vertical: {
                style: { backgroundColor: "transparent", width: 10 },
                thumbStyle: { backgroundColor: alpha(color.foreground, 0.2), borderRadius: radius.pill, width: 6 },
              },
            }}
          >
            <If when={!!query()}>
              <SearchView query={() => query()} onOpen={openResult} onClear={() => query.set("")} />
            </If>
            <If when={!query()}>
              <ActiveSection section={() => section()} />
            </If>
            <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap", paddingTop: space.md }}>
              <Icon name="git-branch" size={12} tint={color.mutedForeground} />
              <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
                {`Vendored from ${UPSTREAM.repository.replace("https://github.com/", "github.com/")} @ ${UPSTREAM.commit} · ${UPSTREAM.license}`}
              </Text>
            </View>
          </Scroll>
        </View>
      </View>
    </View>
  );
}

/** A text row for the terminal inventory. */
function TuiInventory() {
  return (
        <DemoCard
          title="完整清单"
          badge={`${CATALOG_ENTRIES.length} 个导出名`}
          wide
          description="终端列出全部导出名与状态；52 个上游条目、布局原语与内容部件都在此展开。图形窗口的完整卡片与媒体示例在浏览器中打开。"
        >
      {CATALOG_SECTIONS.map((section) => (
        <View style={{ flexDirection: "column", gap: 2 }}>
          <Text style={{ fontSize: typeScale.xs, fontWeight: weight.semibold, color: color.foreground }}>
            {`${section.label} · ${sectionCount(section.id)} entries`}
          </Text>
          <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
            {sectionEntries(section.id)
              .map((entry) => (entry.status === "blocked" ? `${entry.name} (blocked)` : entry.name))
              .join(" · ")}
          </Text>
          {section.id === "blocked" ? (
            <View style={{ flexDirection: "column", gap: space.xs, paddingTop: space.xs }}>
              {blockedComponents.map((entry) => (
                <View style={{ flexDirection: "column", gap: 1 }}>
                  <Text style={{ fontSize: typeScale.xs, fontWeight: weight.semibold, color: color.warning }}>
                    {entry.name}
                  </Text>
                  <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
                    {entry.reason}
                  </Text>
                  <Text style={{ fontSize: typeScale.xs, color: color.foreground }}>
                    {`替代：${entry.alternative}`}
                  </Text>
                </View>
              ))}
            </View>
          ) : null}
        </View>
      ))}
    </DemoCard>
  );
}

/** The terminal screen: no rail, no canvas charts, no media; the same
 * inventory and the five key controls the change promises. */
function TuiCatalog() {
  const tab = signal("overview");
  return (
    <View testID="open-intelligent-catalog" style={{ flex: 1, minWidth: 0, minHeight: 0 }}>
      <Scroll style={{ flex: 1, minHeight: 0 }} contentStyle={{ padding: space.lg, gap: space.lg, flexDirection: "column" }}>
        <CatalogHeader onOpenRepo={() => {}} note={() => ""} />
        <DemoCard
          title="终端视图"
          badge="TUI"
          wide
          description="chunk 在终端宿主内原生渲染：完整清单、五态词汇与 Button/Input/Tabs/DataTable 示例。图表、媒体与颜色选择器需要图形窗口。"
        >
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
            {`${UPSTREAM.ported} 个条目已移植，${UPSTREAM.blocked} 个 blocked；默认启用，无外部进程。`}
          </Text>
        </DemoCard>

        <DemoCard title="Button" badge="key" wide description="变体、加载与禁用；终端的按下状态由宿主绘制。">
          <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.sm }}>
            <Button label="Solid" />
            <Button variant="secondary" label="Secondary" />
            <Button variant="outline" label="Outline" />
            <Button variant="ghost" label="Ghost" />
            <Button variant="destructive" label="Delete" />
            <Button variant="link" label="Link" />
          </View>
          <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.sm }}>
            <Button loading label="Saving" />
            <Button disabled label="Disabled" />
            <Button icon="download" label="Download" />
          </View>
        </DemoCard>

        <DemoCard title="Input" badge="key" wide description="原生输入、无效与禁用状态。">
          <Input placeholder="Project name" accessibilityLabel="Project name" />
          <Input invalid defaultValue="not-an-email" accessibilityLabel="Invalid email" />
          <Input disabled defaultValue="Locked by policy" accessibilityLabel="Disabled field" />
        </DemoCard>

        <DemoCard title="Tabs" badge="key" wide description="原生指示器与禁用标签；方向键切换。">
          <Tabs
            tabs={[
              { value: "overview", label: "Overview" },
              { value: "activity", label: "Activity" },
              { value: "settings", label: "Settings", disabled: true },
            ]}
            value={tab()}
            onChange={(value) => tab.set(value)}
            label="示例标签"
            panels={{
              overview: <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>Overview panel</Text>,
              activity: <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>Activity panel</Text>,
              settings: <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>Settings panel</Text>,
            }}
          />
        </DemoCard>

        <DemoCard title="DataTable" badge="key" wide description="虚拟化表格：只创建可见单元格；加载与空态是真实属性。">
          <DataTable
            columns={[
              { key: "service", title: "Service", width: 120, sortable: true },
              { key: "region", title: "Region", width: 120 },
              { key: "status", title: "Status", width: 96 },
            ]}
            rows={[
              { service: "api-gateway", region: "us-east-1", status: "healthy" },
              { service: "postgres", region: "us-west-2", status: "healthy" },
            ]}
            height={140}
            label="服务列表"
          />
        </DemoCard>

        <DemoCard title="五态" badge="states" wide description="加载 / 空 / 错 / 权限不足 / 成功。">
          {[
            ["加载", "Spinner + Skeleton：正在读取组件清单…"],
            ["空", "没有匹配的组件；清除搜索回到全部分区。"],
            ["错", "组件目录读取失败；重试是真实动作。"],
            ["权限不足", "需要 plugin.read；服务端清单不显示，内置库只读可用。"],
            ["成功", "52 ported / 3 blocked；默认启用。"],
          ].map(([label, detail]) => (
            <View style={{ flexDirection: "row", gap: space.sm }}>
              <Text style={{ width: 64, fontSize: typeScale.xs, color: color.foreground }}>{label}</Text>
              <Text style={{ flex: 1, minWidth: 0, fontSize: typeScale.xs, color: color.mutedForeground }}>{detail}</Text>
            </View>
          ))}
        </DemoCard>

        <TuiInventory />
      </Scroll>
    </View>
  );
}

export function CatalogScreen() {
  return (
    <If when={platform.idiom === "terminal"} else={<BrowserCatalog />}>
      <TuiCatalog />
    </If>
  );
}
