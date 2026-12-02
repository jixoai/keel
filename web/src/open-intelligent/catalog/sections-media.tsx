import { Text, View } from "nsh";
import { BlockedEntry, Button, Carousel, ColorPicker, Resizable, ScrollArea } from "../ui";
import { Icon } from "../ui/icons";
import { color, space, typeScale } from "../ui/tokens";
import { DemoCard, SectionHeader } from "./shell";

export function MediaSection() {
  const list = Array.from({ length: 12 }, (_, index) => index + 1);
  return (
    <View style={{ flexDirection: "column", gap: space["2xl"] }}>
      <SectionHeader
        title="Media & layout"
        badge="4 entries"
        description="Carousel, color picker, resizable panels and the scroll area. The blocked entries follow on the last page."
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

        <DemoCard title="Image" badge="ported" description="Native image decoding with the glass frame; remote URLs follow the app's network capability.">
          <View style={{ flexDirection: "row", gap: space.md }}>
            <View style={{ flex: 1, height: 120, borderRadius: 12, backgroundColor: color.glassState, borderWidth: 1, borderColor: color.glassEdge, alignItems: "center", justifyContent: "center", gap: space.xs }}>
              <Icon name="image" size={22} tint={color.mutedForeground} />
              <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>Image / network capability</Text>
            </View>
            <View style={{ flex: 1, height: 120, borderRadius: 12, backgroundColor: color.glassState, borderWidth: 1, borderColor: color.glassEdge, alignItems: "center", justifyContent: "center", gap: space.xs }}>
              <Icon name="sparkles" size={22} tint={color.brand} />
              <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>Placeholder / empty image</Text>
            </View>
          </View>
        </DemoCard>
      </View>
    </View>
  );
}

export function BlockedSection() {
  return (
    <View style={{ flexDirection: "column", gap: space["2xl"], width: "100%", minWidth: 0 }}>
      <SectionHeader
        title="Blocked entries"
        badge="3 blocked"
        description="These three cannot be ported faithfully with today's NSH public APIs. Each names the exact limitation and the NSH-native alternative that replaces it."
      />
      <View style={{ flexDirection: "column", gap: space.lg, width: "100%", minWidth: 0 }}>
        <BlockedEntry
          title="File Input"
          reason="No cross-platform file-picker component in nsh/base: choosing files needs a host picker (NSH assets/picker capability), and drag-and-drop needs the desktop onFileDrop host, which the web target does not expose."
          alternative="An app-owned AssetPicker: call the host picker (or NSH's assets import), then render the chosen files with the same FileInputItem glass row and a removable chip list. This library ships the row/list visuals; selection stays in the app."
        />
        <BlockedEntry
          title="Image Cropper"
          reason="No image decode/crop API in NSH's public surface: raw pixels and a re-encoded crop cannot be produced from a TSX component, and a webview implementation is excluded by the native-only constraint."
          alternative="A transform-only CropFrame: render the image inside a clipped glass viewport with pan/zoom/rotate (View transforms), report a normalized crop rectangle to the host, and let the host (Rust nshm or a server) apply the pixel crop."
        />
        <BlockedEntry
          title="Preferences"
          reason="The source's Preferences entry is not a markup component: it needs a JavaScript controller object that writes data attributes for styles. NSH has no DOM attributes; its equivalent is reactive theme/appearance state."
          alternative="Use `<state persist>` plus NSH's appearance APIs (setColorScheme/theme tokens). The demo shell's appearance icon is the intended entry point; no component is needed."
        />
      </View>
      <DemoCard title="What a blocked row looks like" badge="policy" description="Every blocked entry keeps its alternatives visible next to the reason, so an integrator can choose a path without inventing one.">
        <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.md }}>
          <BlockedEntry title="Example" reason="Platform API missing." alternative="Route through an nshm or host callback." />
          <View style={{ flexDirection: "column", gap: space.sm, flex: 1, minWidth: 260, padding: space.lg, borderRadius: 12, borderWidth: 1, borderColor: color.glassEdge, backgroundColor: color.glassState }}>
            <Text style={{ fontSize: typeScale.sm, fontWeight: 600, color: color.foreground }}>FileInputItem visual (ported half)</Text>
            <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, padding: space.sm, borderRadius: 8, backgroundColor: color.field, borderWidth: 1, borderColor: color.fieldEdge }}>
              <Icon name="file-text" size={14} tint={color.mutedForeground} />
              <Text style={{ flex: 1, fontSize: typeScale.sm, color: color.foreground }}>release-notes.pdf</Text>
              <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>2.4 MB</Text>
              <Button size="sm" variant="ghost" icon="x" accessibilityLabel="Remove release-notes.pdf" />
            </View>
          </View>
        </View>
      </DemoCard>
    </View>
  );
}
