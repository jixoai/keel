import { signal, Text, View } from "nsh";
import { Accordion, Breadcrumb, Button, Collapsible, IconButton, Pagination, Tabs, NavigationMenu, Tree } from "../ui";
import { color, space, typeScale } from "../ui/tokens";
import { DemoCard, SectionHeader, StateRow } from "./shell";

export function NavigationSection() {
  const tab = signal("overview");
  const page = signal(3);
  const expanded = signal(["src", "src/ui"]);
  return (
    <View style={{ flexDirection: "column", gap: space["2xl"] }}>
      <SectionHeader
        title="Navigation"
        badge="7 entries"
        description="Disclosure and movement: tabs, accordion, collapsible, pagination, a navigation menu and a virtualized tree."
      />
      <Breadcrumb items={["Workspace", "Components", "Navigation"]} />
      <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.lg, alignItems: "flex-start" }}>
        <DemoCard title="Tabs" badge="ported" description="Pill tray with a native sliding indicator; line variant for page sections." wide>
          <Tabs
            label="Settings"
            variant="default"
            value={tab()}
            onChange={(value) => tab.set(value)}
            tabs={[
              { value: "overview", label: "Overview", icon: "home" },
              { value: "members", label: "Members", icon: "users" },
              { value: "billing", label: "Billing", icon: "credit-card" },
              { value: "disabled", label: "Archived", icon: "inbox", disabled: true },
            ]}
            panels={{
              overview: <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>Manage the workspace profile and defaults.</Text>,
              members: <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>Invite people and set their roles.</Text>,
              billing: <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>Invoices, payment method and usage.</Text>,
            }}
          />
          <Tabs
            label="Line tabs"
            value="api"
            variant="line"
            tabs={[
              { value: "api", label: "API" },
              { value: "cli", label: "CLI" },
              { value: "sdk", label: "SDK" },
            ]}
            panels={{ api: <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>HTTP endpoints</Text> }}
          />
        </DemoCard>

        <DemoCard title="Accordion" badge="ported" description="Single-open sections with a reveal; disabled sections keep their content.">
          <Accordion
            defaultValue={["shipping"]}
            items={[
              { value: "shipping", title: "Shipping", content: <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>Orders arrive in five to seven business days.</Text> },
              { value: "returns", title: "Returns", content: <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>Return within 30 days in the original packaging.</Text> },
              { value: "warranty", title: "Warranty", content: <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>Two years against manufacturing defects.</Text> },
              { value: "legacy", title: "Legacy policy (archived)", content: <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>Replaced in 2025.</Text>, disabled: true },
            ]}
          />
        </DemoCard>

        <DemoCard title="Collapsible" badge="ported" description="Preserve content while hiding it; the trigger reports expanded state.">
          <Collapsible trigger="Order details" defaultOpen>
            <View style={{ flexDirection: "column", gap: space.xs, paddingLeft: space.lg }}>
              <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>2 × Linen shirt — $128.00</Text>
              <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>Shipping — $8.00</Text>
              <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>Total — $136.00</Text>
            </View>
          </Collapsible>
          <Collapsible trigger="Advanced settings">
            <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, paddingLeft: space.lg }}>Nothing changes unless you edit here.</Text>
          </Collapsible>
        </DemoCard>

        <DemoCard title="Pagination" badge="ported" description="Current page, ellipses, previous/next; disabled at the ends.">
          <Pagination page={page()} totalPages={12} onChange={(value) => page.set(value)} label="Results" />
          <Pagination page={1} totalPages={12} onChange={() => {}} label="First page" />
          <Pagination page={12} totalPages={12} onChange={() => {}} label="Last page" />
          <Pagination page={3} totalPages={12} disabled label="Disabled pagination" />
        </DemoCard>

        <DemoCard title="Navigation menu" badge="ported" description="Row of triggers with panel content; links use role=link, no hover-only actions.">
          <NavigationMenu
            items={[
              { value: "guides", label: "Guides", items: [
                { label: "Introduction", description: "Install and run the catalog", icon: "book" },
                { label: "Design tokens", description: "Color, type, radius, motion", icon: "palette" },
              ]},
              { value: "api", label: "API", items: [
                { label: "Components", description: "Every ported entry", icon: "code" },
                { label: "Theming", description: "Retune the glass surface", icon: "settings" },
              ]},
              { value: "resources", label: "Resources", items: [
                { label: "Playground", description: "Live states", icon: "play" },
                { label: "Changelog", description: "What changed", icon: "activity" },
              ]},
            ]}
          />
        </DemoCard>

        <DemoCard title="Tree" badge="ported" description="Virtualized hierarchy, arrow keys, expand/collapse, selection.">
          <Tree
            label="Project files"
            expanded={expanded()}
            onExpandedChange={(value) => expanded.set(value)}
            defaultSelected="src/ui/button.tsx"
            items={[
              { id: "src", label: "src", children: [
                { id: "src/ui", label: "ui", children: [
                  { id: "src/ui/button.tsx", label: "button.tsx" },
                  { id: "src/ui/dialog.tsx", label: "dialog.tsx" },
                  { id: "src/ui/tree.tsx", label: "tree.tsx" },
                ]},
                { id: "src/demo", label: "demo", children: [
                  { id: "src/demo/catalog.tsx", label: "catalog.tsx" },
                ]},
              ]},
              { id: "package.json", label: "package.json" },
              { id: "README.md", label: "README.md" },
            ]}
          />
        </DemoCard>
      </View>
    </View>
  );
}
