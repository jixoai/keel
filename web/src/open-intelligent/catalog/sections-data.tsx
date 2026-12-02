import { Text, View } from "nsh";
import { Chart, CodeBlock, DataTable, Meter, NumberValue, Progress, Spinner, Stat, Timeline, Waterfall } from "../ui";
import { color, space, typeScale, weight } from "../ui/tokens";
import { DemoCard, SectionHeader } from "./shell";

const rows = [
  { service: "api-gateway", region: "us-east-1", status: "healthy", latency: 42, requests: 128400 },
  { service: "worker-pool", region: "us-east-1", status: "degraded", latency: 318, requests: 88200 },
  { service: "postgres", region: "us-west-2", status: "healthy", latency: 11, requests: 402100 },
  { service: "redis", region: "us-west-2", status: "healthy", latency: 3, requests: 910500 },
  { service: "cdn-edge", region: "eu-central-1", status: "healthy", latency: 19, requests: 2210000 },
  { service: "billing", region: "eu-central-1", status: "failed", latency: 0, requests: 1200 },
];

export function DataSection() {
  return (
    <View style={{ flexDirection: "column", gap: space["2xl"] }}>
      <SectionHeader
        title="Data display"
        badge="8 entries"
        description="The DataTable is the one high-frequency surface: it wraps nsh/base's virtualized Rust table, so only visible cells are created. Charts are Canvas drawings in the theme's chart tokens."
      />
      <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.lg, alignItems: "flex-start" }}>
        <DemoCard title="Stat" badge="ported" description="Metric, trend and detail in the solid-glass card." wide>
          <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.md }}>
            <Stat label="Requests / min" value="128.4K" delta="+12.4%" trend="up" detail="vs last hour" icon="activity" />
            <Stat label="p95 latency" value="318ms" delta="+21%" trend="down" detail="budget 250ms" icon="clock" />
            <Stat label="Error rate" value="0.42%" delta="−0.08%" trend="up" detail="last 24h" icon="alert-circle" />
            <Stat label="Uptime" value="99.98%" detail="30-day window" icon="shield" />
          </View>
        </DemoCard>

        <DemoCard title="Data table" badge="ported · nsh/base" description="Sortable headers, row selection, fixed row header, loading and empty states. 2M+ rows stay virtualized." wide>
          <DataTable
            label="Services"
            columns={[
              { key: "service", title: "Service", width: 160, sortable: true },
              { key: "region", title: "Region", width: 120 },
              { key: "status", title: "Status", width: 110 },
              { key: "latency", title: "p95", width: 90, align: "end", sortable: true },
              { key: "requests", title: "Requests", width: 120, align: "end", sortable: true },
            ]}
            rows={rows}
            height={260}
            stripe
            loading={false}
          />
          <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.lg, alignItems: "flex-start" }}>
            <View style={{ flex: 1, minWidth: 220 }}>
              <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground, paddingBottom: space.xs }}>Loading</Text>
              <DataTable label="Loading table" columns={[{ key: "service", title: "Service" }, { key: "region", title: "Region" }]} rows={[]} height={110} loading loadingView={<View style={{ flex: 1, alignItems: "center", justifyContent: "center", paddingVertical: 20 }}><Spinner size={18} /></View>} />
            </View>
            <View style={{ flex: 1, minWidth: 220 }}>
              <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground, paddingBottom: space.xs }}>Empty</Text>
              <DataTable
                label="Empty table"
                columns={[{ key: "service", title: "Service" }, { key: "region", title: "Region" }]}
                rows={[]}
                height={110}
                empty={<View style={{ flex: 1, alignItems: "center", justifyContent: "center", width: "100%", paddingVertical: 16 }}><Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, textAlign: "center" }}>No services match this filter.</Text></View>}
              />
            </View>
          </View>
        </DemoCard>

        <DemoCard title="Chart" badge="ported · Canvas" description="Bar, area, line and donut share the chart-1…5 tokens; no webview, no SVG host dependency.">
          <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.lg, alignItems: "flex-start" }}>
            <View style={{ flex: 1, minWidth: 220 }}>
              <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground, paddingBottom: space.xs }}>Bar</Text>
              <Chart type="bar" height={120} data={[
                { label: "Mon", value: 32 }, { label: "Tue", value: 48 }, { label: "Wed", value: 41 },
                { label: "Thu", value: 66 }, { label: "Fri", value: 58 }, { label: "Sat", value: 22 },
              ]} />
            </View>
            <View style={{ flex: 1, minWidth: 220 }}>
              <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground, paddingBottom: space.xs }}>Area</Text>
              <Chart type="area" tone="success" height={120} data={[
                { label: "00", value: 20 }, { label: "04", value: 18 }, { label: "08", value: 44 },
                { label: "12", value: 61 }, { label: "16", value: 52 }, { label: "20", value: 70 },
              ]} />
            </View>
            <View style={{ flex: 1, minWidth: 180 }}>
              <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground, paddingBottom: space.xs }}>Donut</Text>
              <Chart type="donut" height={120} data={[
                { label: "API", value: 52 }, { label: "Workers", value: 24 }, { label: "CDN", value: 18 }, { label: "Other", value: 6 },
              ]} />
            </View>
          </View>
        </DemoCard>

        <DemoCard title="Timeline" badge="ported" description="Ordered events with complete/current/upcoming marks.">
          <Timeline
            label="Deployment activity"
            items={[
              { title: "Deployed to production", time: "14:32", description: "Version 0.1.0 is live.", status: "complete" },
              { title: "Smoke tests passed", time: "14:35", description: "42 checks across 6 regions.", status: "complete" },
              { title: "Rolling out to edge", time: "14:38", description: "5 of 12 regions updated.", status: "current" },
              { title: "Notify owners", time: "—", description: "Runs after the rollout completes.", status: "upcoming" },
            ]}
          />
        </DemoCard>

        <DemoCard title="Waterfall" badge="ported" description="Bars on a shared time axis: start offset, duration and slow/error tone.">
          <Waterfall
            label="Network requests"
            total={400}
            items={[
              { label: "index.html", start: 0, duration: 120 },
              { label: "app.css", start: 90, duration: 60 },
              { label: "app.js", start: 105, duration: 140, status: "slow" },
              { label: "api/session", start: 250, duration: 90 },
              { label: "analytics.js", start: 300, duration: 100, status: "error" },
            ]}
          />
        </DemoCard>

        <DemoCard title="Code block" badge="ported" description="Monospace, selectable, copy action; the header keeps language and title.">
          <CodeBlock
            title="src/ui/button.tsx"
            language="tsx"
            code={`export function Button(props: ButtonProps) {
  return <NativeButton onPress={props.onPress} />;
}`}
          />
        </DemoCard>

        <DemoCard title="Numbers & progress" badge="ported" description="Currency, percent and compact formatting; determinate and indeterminate progress.">
          <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.xl }}>
            <View style={{ flexDirection: "column", gap: 2 }}>
              <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>Currency</Text>
              <NumberValue value={1284.5} format="currency" size="xl" />
            </View>
            <View style={{ flexDirection: "column", gap: 2 }}>
              <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>Percent</Text>
              <NumberValue value={0.684} format="percent" size="xl" />
            </View>
            <View style={{ flexDirection: "column", gap: 2 }}>
              <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>Compact</Text>
              <NumberValue value={2210000} format="compact" size="xl" />
            </View>
          </View>
          <Progress label="Rollout" value={42} showValue />
          <Progress label="Indexing" indeterminate />
          <Meter label="Memory" value={82} max={100} low={60} high={85} />
        </DemoCard>
      </View>
    </View>
  );
}
