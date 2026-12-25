import { Text, View } from "nsh";
import demoShot from "../../../assets/demo-shot.png";
import { Button, Carousel, ColorPicker, MediaImage, Resizable, ScrollArea } from "../ui";
import { Icon } from "../ui/icons";
import { color, space, typeScale } from "../ui/tokens";
import { DemoCard, SectionHeader } from "./shell";

export function MediaSection() {
  const list = Array.from({ length: 12 }, (_, index) => index + 1);
  return (
    <View style={{ flexDirection: "column", gap: space["2xl"] }}>
      <SectionHeader
        title="Media & layout"
        badge="ported"
        description="Carousel, color picker, resizable panels and the scroll area."
      />
      <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.lg, alignItems: "flex-start" }}>
        <DemoCard title="Carousel" badge="ported" description="Swipe, wheel and arrow keys; previous/next and pagination share one index.">
          <Carousel
            label="Featured"
            slides={[
              { title: "Native performance", body: "NSH renders the catalog without a webview: one UI tree on every platform.", tone: "brand" },
              { title: "Solid glass", body: "Dark surfaces, rim light and hairline borders from one theme file.", tone: "info" },
              { title: "One vocabulary", body: "Every control reads the same spacing, type, radius and motion tokens.", tone: "success" },
            ]}
          />
        </DemoCard>

        <DemoCard title="Color picker" badge="ported" description="Area, hue, alpha, hex field, presets and the platform eyedropper (hidden where the OS has no sampler).">
          <ColorPicker label="Brand color" defaultValue="#38bdf8" />
        </DemoCard>

        <DemoCard title="Resizable" badge="ported" description="Panels resize natively under the drag; keyboard-accessible handles.">
          <Resizable
            height={200}
            leftSize={220}
            label="Resize file tree"
            left={
              <View style={{ flexDirection: "column", gap: space.xs }}>
                <Text style={{ fontSize: typeScale.sm, fontWeight: 600, color: color.foreground }}>Files</Text>
                <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>src/ui/button.tsx</Text>
                <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>src/ui/dialog.tsx</Text>
                <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>src/ui/tree.tsx</Text>
              </View>
            }
            right={
              <View style={{ flexDirection: "column", gap: space.xs }}>
                <Text style={{ fontSize: typeScale.sm, fontWeight: 600, color: color.foreground }}>Editor</Text>
                <Text style={{ fontFamily: "monospace", fontSize: typeScale.xs, color: color.mutedForeground }}>export function Button() {"{"} … {"}"}</Text>
                <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>Drag the divider to resize both panes.</Text>
              </View>
            }
          />
        </DemoCard>

        <DemoCard title="Scroll area" badge="ported" description="Native scroll with an app-owned glass thumb; content clips inside the glass pane.">
          <ScrollArea height={190} label="Release notes">
            {list.map((item) => (
              <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, height: 28 }}>
                <Icon name="git-branch" size={12} tint={color.brand} />
                <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>Release 0.1.{item}</Text>
                <View style={{ flex: 1 }} />
                <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>Dec {item}, 2026</Text>
              </View>
            ))}
          </ScrollArea>
        </DemoCard>

        <DemoCard title="Image" badge="ported" description="MediaImage renders an imported asset with the glass frame; remote URLs follow the app's network capability.">
          <View style={{ flexDirection: "row", gap: space.md }}>
            <View style={{ flex: 1, minWidth: 0 }}>
              <MediaImage src={demoShot} height={120} radius={12} />
            </View>
            <View style={{ flex: 1, height: 120, borderRadius: 12, backgroundColor: color.glassState, borderWidth: 1, borderColor: color.glassEdge, alignItems: "center", justifyContent: "center", gap: space.xs }}>
              <Icon name="image" size={22} tint={color.mutedForeground} />
              <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>Empty image placeholder</Text>
            </View>
          </View>
        </DemoCard>
      </View>
    </View>
  );
}
