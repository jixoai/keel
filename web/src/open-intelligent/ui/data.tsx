// Data display: DataTable, Timeline, Waterfall, Stat, Number, CodeBlock and a
// small Canvas chart. DataTable is the one high-frequency surface: it wraps
// nsh/base's virtualized DataTable (only visible cells are made), not a TSX
// row loop, so large tables stay cheap.
import type { JSX, StyleProp, ViewStyle } from "nsh";
import { Canvas, Clipboard, Scroll, Text, View } from "nsh";
import type { CanvasRenderingContext2D, Path2D } from "nsh";
import { DataTable as NativeDataTable } from "nsh/base";
import { Icon, iconNames, type IconName } from "./icons";
import { Badge, IconButton } from "./primitives";
import { alpha, color, font, radius, space, typeScale, weight } from "./tokens";
import { glassCard, glassField, glassStateFill } from "./styles";

// ---------------------------------------------------------------------------
// Data table

export type TableColumn = { key: string; title: string; width?: number; align?: "start" | "center" | "end"; sortable?: boolean };

export function DataTable(props: {
  columns: TableColumn[];
  rows: Record<string, string | number | boolean | null | undefined>[];
  height?: number;
  rowHeight?: number;
  stripe?: boolean;
  loading?: boolean;
  loadingView?: JSX.Element;
  empty?: JSX.Element;
  onRowPress?: (row: number) => void;
  onRowActivate?: (row: number) => void;
  label?: string;
  style?: StyleProp<ViewStyle>;
}) {
  return (
    <NativeDataTable
      columns={props.columns.map((column) => ({
        key: column.key,
        title: column.title,
        width: column.width ?? 140,
        align: column.align,
        sortable: column.sortable,
        grow: 1,
      }))}
      data={props.rows}
      rowHeight={props.rowHeight ?? 32}
      stripe={props.stripe}
      loading={props.loading}
      accessibilityLabel={props.label}
      loadingView={props.loadingView}
      empty={props.empty}
      rowHeader
      scrollbar
      style={[
        {
          height: props.height ?? 260,
          borderRadius: radius.lg,
          ...glassCard(),
          overflow: "hidden",
        },
        props.style ?? null,
      ]}
      styles={{
        root: { backgroundColor: "transparent", borderWidth: 0 },
        header: { backgroundColor: color.glassState },
        headerCell: { fontSize: typeScale.xs, color: color.mutedForeground, fontWeight: weight.medium, paddingHorizontal: space.md },
        row: { borderBottomWidth: 1, borderBottomColor: color.border },
        rowHover: { backgroundColor: color.hoverFaint },
        rowSelected: { backgroundColor: color.glassState },
        cell: { fontSize: typeScale.sm, color: color.foreground, paddingHorizontal: space.md },
        rowHeader: { fontSize: typeScale.xs, color: color.mutedForeground },
        fixedEdge: { backgroundColor: color.border },
        resizeHandle: { backgroundColor: color.border },
        empty: { padding: space.xl },
      }}
      onRowPress={(event: { row: number }) => props.onRowPress?.(event.row)}
      onRowActivate={(event: { row: number }) => props.onRowActivate?.(event.row)}
    />
  );
}

// ---------------------------------------------------------------------------
// Timeline

export type TimelineEntry = {
  title: string;
  time?: string;
  description?: string;
  status?: "complete" | "current" | "upcoming";
};

export function Timeline(props: { items: TimelineEntry[]; label?: string; style?: StyleProp<ViewStyle> }) {
  return (
    <View accessibilityLabel={props.label ?? "Activity"} style={[{ flexDirection: "column" }, props.style ?? null]}>
      {props.items.map((item, index) => {
        const status = () => item.status ?? "complete";
        const mark = () =>
          status() === "complete" ? color.success : status() === "current" ? color.info : color.mutedForeground;
        return (
          <View style={{ flexDirection: "row", gap: space.md }}>
            <View style={{ width: 16, alignItems: "center" }}>
              <View
                style={{
                  width: 10,
                  height: 10,
                  marginTop: 5,
                  borderRadius: radius.pill,
                  backgroundColor: status() === "upcoming" ? "transparent" : mark(),
                  borderWidth: status() === "upcoming" ? 1.5 : 0,
                  borderColor: color.mutedForeground,
                }}
              />
              {index < props.items.length - 1 ? (
                <View style={{ width: 1, flex: 1, minHeight: 26, backgroundColor: color.border, marginVertical: 3 }} />
              ) : null}
            </View>
            <View style={{ flex: 1, flexDirection: "column", gap: 2, paddingBottom: index < props.items.length - 1 ? space.lg : 0 }}>
              <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
                <Text style={{ flex: 1, fontSize: typeScale.sm, fontWeight: weight.medium, color: color.foreground }}>{item.title}</Text>
                {item.time !== undefined ? (
                  <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground, fontVariant: "tabular-nums" }}>{item.time}</Text>
                ) : null}
              </View>
              {item.description !== undefined ? (
                <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground, lineHeight: 16 }}>{item.description}</Text>
              ) : null}
              {status() === "current" ? (
                <View style={{ alignSelf: "flex-start", marginTop: 2 }}>
                  <Badge variant="info" label="In progress" />
                </View>
              ) : null}
            </View>
          </View>
        );
      })}
    </View>
  );
}

// ---------------------------------------------------------------------------
// Waterfall

export type WaterfallEntry = {
  label: string;
  start: number;
  duration: number;
  group?: string;
  status?: "ok" | "slow" | "error";
};

export function Waterfall(props: {
  items: WaterfallEntry[];
  total: number;
  label?: string;
  style?: StyleProp<ViewStyle>;
}) {
  const tone = (status?: "ok" | "slow" | "error") =>
    status === "slow" ? color.warning : status === "error" ? color.destructive : color.info;
  return (
    <View accessibilityLabel={props.label ?? "Network requests"} style={[{ flexDirection: "column", gap: space.xs }, props.style ?? null]}>
      {props.items.map((item) => (
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, height: 22 }}>
          <Text style={{ width: 112, fontSize: typeScale.xs, color: color.mutedForeground, numberOfLines: 1 }}>{item.label}</Text>
          <View style={{ flex: 1, height: 10, borderRadius: radius.xs, backgroundColor: color.muted, overflow: "hidden" }}>
            <View
              style={{
                position: "absolute",
                left: `${Math.max(0, (item.start / props.total) * 100)}%`,
                width: `${Math.max(1, (item.duration / props.total) * 100)}%`,
                height: 10,
                borderRadius: radius.xs,
                backgroundColor: tone(item.status),
              }}
            />
          </View>
          <Text style={{ width: 52, fontSize: typeScale.xs, color: color.mutedForeground, textAlign: "right", fontVariant: "tabular-nums" }}>
            {item.duration}ms
          </Text>
        </View>
      ))}
      <View style={{ flexDirection: "row", justifyContent: "space-between", paddingTop: space.xs }}>
        <Text style={{ fontSize: typeScale["2xs"], color: color.mutedForeground }}>0 ms</Text>
        <Text style={{ fontSize: typeScale["2xs"], color: color.mutedForeground }}>{props.total} ms</Text>
      </View>
    </View>
  );
}

// ---------------------------------------------------------------------------
// Stat

export function Stat(props: {
  label: string;
  value: string;
  detail?: string;
  delta?: string;
  trend?: "up" | "down" | "flat";
  icon?: IconName;
  style?: StyleProp<ViewStyle>;
}) {
  const trendColor = () => (props.trend === "up" ? color.success : props.trend === "down" ? color.destructive : color.mutedForeground);
  return (
    <View
      style={[
        {
          flexDirection: "column",
          gap: space.sm,
          padding: space.lg,
          borderRadius: radius.lg,
          ...glassCard(),
          minWidth: 160,
        },
        props.style ?? null,
      ]}
    >
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
        {props.icon !== undefined ? (
          <View
            style={{
              width: 24,
              height: 24,
              borderRadius: radius.sm,
              ...glassStateFill(),
              alignItems: "center",
              justifyContent: "center",
            }}
          >
            <Icon name={props.icon} size={13} tint={color.mutedForeground} />
          </View>
        ) : null}
        <Text style={{ flex: 1, fontSize: typeScale.xs, color: color.mutedForeground }}>{props.label}</Text>
      </View>
      <Text style={{ fontSize: typeScale["2xl"], fontWeight: weight.semibold, color: color.foreground, fontVariant: "tabular-nums" }}>
        {props.value}
      </Text>
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.xs }}>
        {props.delta !== undefined ? (
          <View style={{ flexDirection: "row", alignItems: "center", gap: 2 }}>
            <Icon name={props.trend === "down" ? "arrow-down" : props.trend === "flat" ? "minus" : "arrow-up"} size={11} tint={trendColor()} />
            <Text style={{ fontSize: typeScale.xs, color: trendColor(), fontWeight: weight.medium }}>{props.delta}</Text>
          </View>
        ) : null}
        {props.detail !== undefined ? (
          <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{props.detail}</Text>
        ) : null}
      </View>
    </View>
  );
}

// ---------------------------------------------------------------------------
// Stat JSON projection
//
// The chat tool surface hands components plain JSON, not TSX. `Stat` already
// has a JSON-shaped prop face; this parser is the trust boundary: it accepts
// only the documented fields, validates the icon name and enum values, and
// returns a typed reason instead of letting a bad payload reach the renderer.
// `StatFromJson` is the thin wrapper a host can mount with the raw tool props.

export type StatJsonProps = {
  label: string;
  value: string;
  detail?: string;
  delta?: string;
  trend?: "up" | "down" | "flat";
  icon?: IconName;
};

export type StatJsonParse =
  | { ok: true; props: StatJsonProps }
  | { ok: false; reason: string };

const isJsonObject = (value: unknown): value is Record<string, unknown> =>
  typeof value === "object" && value !== null && !Array.isArray(value);

const optionalJsonText = (value: unknown): string | undefined | null => {
  if (value === undefined) return undefined;
  return typeof value === "string" ? value : null;
};

/** Validate the JSON face of `Stat`. Unknown extra keys are ignored; every
 * recognized field must have the documented JSON type. */
export function parseStatJson(input: unknown): StatJsonParse {
  if (!isJsonObject(input)) {
    return { ok: false, reason: "Stat props 必须是 JSON 对象。" };
  }
  if (typeof input.label !== "string" || input.label.trim() === "") {
    return { ok: false, reason: "Stat props.label 必须是非空字符串。" };
  }
  if (typeof input.value !== "string" || input.value === "") {
    return { ok: false, reason: "Stat props.value 必须是非空字符串。" };
  }
  const detail = optionalJsonText(input.detail);
  if (detail === null) {
    return { ok: false, reason: "Stat props.detail 必须是字符串。" };
  }
  const delta = optionalJsonText(input.delta);
  if (delta === null) {
    return { ok: false, reason: "Stat props.delta 必须是字符串。" };
  }
  let trend: StatJsonProps["trend"];
  if (input.trend !== undefined) {
    if (input.trend !== "up" && input.trend !== "down" && input.trend !== "flat") {
      return { ok: false, reason: "Stat props.trend 必须是 up、down 或 flat。" };
    }
    trend = input.trend;
  }
  let icon: IconName | undefined;
  if (input.icon !== undefined) {
    if (typeof input.icon !== "string" || !(iconNames as string[]).includes(input.icon)) {
      return { ok: false, reason: `Stat props.icon 不是已知图标：${String(input.icon)}。` };
    }
    icon = input.icon as IconName;
  }
  const props: StatJsonProps = { label: input.label, value: input.value };
  if (detail !== undefined) props.detail = detail;
  if (delta !== undefined) props.delta = delta;
  if (trend !== undefined) props.trend = trend;
  if (icon !== undefined) props.icon = icon;
  return { ok: true, props };
}

/** Render `Stat` from an untrusted JSON value. A host can pass its own
 * fallback; the default is a readable inline reason, never a blank or throw. */
export function StatFromJson(props: {
  json: unknown;
  fallback?: (reason: string) => JSX.Element;
}) {
  const parsed = () => parseStatJson(props.json);
  return (
    <If when={parsed()}>
      {(result) => {
        const current = result();
        if (current.ok) return <Stat {...current.props} />;
        if (props.fallback) return props.fallback(current.reason);
        return (
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
            {current.reason}
          </Text>
        );
      }}
    </If>
  );
}

// ---------------------------------------------------------------------------
// Number / currency / percent

export function formatNumber(value: number, style: "number" | "currency" | "percent" | "compact" = "number", currency = "$"): string {
  if (style === "currency") {
    const rounded = Math.round(value * 100) / 100;
    return `${currency}${rounded.toLocaleString("en-US", { minimumFractionDigits: rounded % 1 === 0 ? 0 : 2, maximumFractionDigits: 2 })}`;
  }
  if (style === "percent") return `${Math.round(value * 1000) / 10}%`;
  if (style === "compact") {
    if (Math.abs(value) >= 1_000_000) return `${Math.round((value / 1_000_000) * 10) / 10}M`;
    if (Math.abs(value) >= 1_000) return `${Math.round((value / 1_000) * 10) / 10}K`;
  }
  return Math.round(value).toLocaleString("en-US");
}

export function NumberValue(props: {
  value: number;
  format?: "number" | "currency" | "percent" | "compact";
  currency?: string;
  size?: "sm" | "base" | "lg" | "xl" | "2xl";
  tone?: "default" | "success" | "danger" | "muted";
  style?: StyleProp<ViewStyle>;
}) {
  const fontSize = () =>
    props.size === "sm" ? typeScale.sm
      : props.size === "lg" ? typeScale.lg
      : props.size === "xl" ? typeScale.xl
      : props.size === "2xl" ? typeScale["2xl"]
      : typeScale.base;
  const ink = () =>
    props.tone === "success" ? color.success
      : props.tone === "danger" ? color.destructive
      : props.tone === "muted" ? color.mutedForeground
      : color.foreground;
  return (
    <Text style={[{ fontSize: fontSize(), color: ink(), fontVariant: "tabular-nums" }, props.style ?? null]}>
      {formatNumber(props.value, props.format, props.currency)}
    </Text>
  );
}

// ---------------------------------------------------------------------------
// Code block

export function CodeBlock(props: {
  code: string;
  language?: string;
  title?: string;
  maxHeight?: number;
  onCopy?: () => void;
  style?: StyleProp<ViewStyle>;
}) {
  return (
    <View
      style={[
        {
          borderRadius: radius.lg,
          ...glassField(),
          overflow: "hidden",
        },
        props.style ?? null,
      ]}
    >
      <View
        style={{
          flexDirection: "row",
          alignItems: "center",
          gap: space.sm,
          paddingHorizontal: space.md,
          height: 32,
          borderBottomWidth: 1,
          borderBottomColor: color.border,
          backgroundColor: color.glassState,
        }}
      >
        <Icon name="code" size={12} tint={color.mutedForeground} />
        <Text style={{ flex: 1, fontSize: typeScale.xs, color: color.mutedForeground }}>{props.title ?? props.language ?? "code"}</Text>
        <IconButton
          icon="copy"
          label="Copy code"
          size="sm"
          onPress={() => {
            Clipboard.writeText(props.code);
            props.onCopy?.();
          }}
        />
      </View>
      <Scroll style={{ maxHeight: props.maxHeight ?? 180 }} contentStyle={{ padding: space.md }}>
        <Text style={{ fontFamily: font.mono, fontSize: typeScale.sm, lineHeight: 19, color: color.foreground }}>
          {props.code}
        </Text>
      </Scroll>
    </View>
  );
}

// ---------------------------------------------------------------------------
// Chart (Canvas: line, area, bar, donut)

export type ChartDatum = { label: string; value: number };

export function Chart(props: {
  type?: "bar" | "line" | "area" | "donut";
  data: ChartDatum[];
  height?: number;
  tone?: "brand" | "success" | "warning" | "info";
  showLabels?: boolean;
  style?: StyleProp<ViewStyle>;
}) {
  const ink = () =>
    props.tone === "success" ? color.success
      : props.tone === "warning" ? color.warning
      : props.tone === "info" ? color.info
      : color.info;
  const values = () => props.data.map((datum) => datum.value);
  const max = () => Math.max(1, ...values());
  const height = () => props.height ?? 160;
  return (
    <View style={[{ flexDirection: "column", gap: space.sm }, props.style ?? null]}>
      <Canvas
        style={{ width: "100%", height: height() }}
        draw={(cx: CanvasRenderingContext2D, size: { width: number; height: number }) => {
          const w = size.width;
          const h = size.height;
          const pad = 12;
          const type = props.type ?? "bar";
          const data = props.data;
          const maximum = max();
          cx.lineWidth = 2;
          cx.lineJoin = "round";
          cx.lineCap = "round";
          if (type === "donut") {
            const total = Math.max(1, data.reduce((sum, datum) => sum + datum.value, 0));
            let angle = -Math.PI / 2;
            const cx0 = w / 2;
            const cy0 = h / 2;
            const r = Math.min(w, h) / 2 - 8;
            const palette = [color.chart1, color.chart2, color.chart3, color.chart4, color.chart5];
            data.forEach((datum, index) => {
              const sweep = (datum.value / total) * Math.PI * 2;
              cx.beginPath();
              cx.arc(cx0, cy0, r, angle + 0.02, angle + sweep - 0.02);
              cx.strokeStyle = palette[index % palette.length];
              cx.lineWidth = 14;
              cx.stroke();
              angle += sweep;
            });
            cx.fillStyle = color.foreground;
            cx.font = `600 18px ${font.mono}`;
            cx.textAlign = "center";
            cx.textBaseline = "middle";
            cx.fillText(String(total), cx0, cy0);
            return;
          }
          const slot = (w - pad * 2) / Math.max(1, data.length);
          if (type === "bar") {
            data.forEach((datum, index) => {
              const barWidth = Math.max(6, slot * 0.52);
              const barHeight = ((h - pad * 2) * datum.value) / maximum;
              cx.fillStyle = index === data.length - 1 ? ink() : alpha(color.info, 0.5);
              cx.beginPath();
              cx.roundRect(pad + slot * index + (slot - barWidth) / 2, h - pad - barHeight, barWidth, barHeight, 3);
              cx.fill();
            });
            return;
          }
          const points = data.map((datum, index) => ({
            x: pad + slot * index + slot / 2,
            y: h - pad - ((h - pad * 2) * datum.value) / maximum,
          }));
          if (type === "area" && points.length > 0) {
            cx.beginPath();
            cx.moveTo(points[0].x, h - pad);
            points.forEach((point) => cx.lineTo(point.x, point.y));
            cx.lineTo(points[points.length - 1].x, h - pad);
            cx.closePath();
            cx.fillStyle = alpha(ink(), 0.18);
            cx.fill();
          }
          cx.strokeStyle = ink();
          cx.beginPath();
          points.forEach((point, index) => (index === 0 ? cx.moveTo(point.x, point.y) : cx.lineTo(point.x, point.y)));
          cx.stroke();
          points.forEach((point) => {
            cx.beginPath();
            cx.arc(point.x, point.y, 2.5, 0, Math.PI * 2);
            cx.fillStyle = ink();
            cx.fill();
          });
        }}
      />
      {props.showLabels !== false ? (
        <View style={{ flexDirection: "row" }}>
          {props.data.map((datum) => (
            <Text style={{ flex: 1, fontSize: typeScale["2xs"], color: color.mutedForeground, textAlign: "center" }}>{datum.label}</Text>
          ))}
        </View>
      ) : null}
    </View>
  );
}
