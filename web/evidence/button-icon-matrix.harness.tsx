// Evidence-only entry for change keel-ui-sg-migration-slice2 (batch 2B-1).
// It renders every Keel icon name through Button, Badge and IconButton so the
// capture script can prove the facade's mapping/fallback draws all 56 names,
// not only the ones the product screens happen to use. Never shipped: no
// product module imports it.
import { mount, Text, View } from "nsh";
import { restoreAppearance } from "../src/ui/appearance";
import { Badge, Button, IconButton } from "../src/ui/kit";
import { color, space, typeScale } from "../src/ui/kit/tokens";
import type { IconName } from "../src/ui/icons";

const NAMES: IconName[] = [
  "plus", "search", "filter", "trash", "chevron-left", "chevron-down", "chevron-up", "chevron-right",
  "arrow-up", "arrow-down", "stop", "paperclip", "x", "refresh", "check", "alert", "clock", "tool",
  "brain", "file", "image", "dots", "wifi", "wifi-off", "sun", "moon", "volume", "volume-off", "bell",
  "command", "minus", "square", "message", "panel", "spark", "terminal", "external", "layers", "users",
  "settings", "key", "keyboard", "info", "play", "pause", "copy", "shield", "bot", "activity", "download",
  "lock", "eye", "eye-off", "inbox", "user-plus", "database",
];

function Harness() {
  return (
    <View testID="icon-matrix" style={{ padding: space.lg, gap: space.md, backgroundColor: color.background }}>
      <Text testID="icon-count" style={{ fontSize: typeScale.base, color: color.foreground }}>{`icons=${NAMES.length}`}</Text>
      <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>Button</Text>
      <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.xxs }}>
        <Each of={NAMES} key={(name) => name}>
          {(name) => <Button testID={`icon-button-${name()}`} size="sm" variant="outline" icon={name()} label={name()} />}
        </Each>
      </View>
      <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>Badge</Text>
      <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.xxs }}>
        <Each of={NAMES} key={(name) => name}>
          {(name) => <Badge testID={`icon-badge-${name()}`} variant="outline" icon={name()} label={name()} />}
        </Each>
      </View>
      <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>IconButton</Text>
      <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.xxs }}>
        <Each of={NAMES} key={(name) => name}>
          {(name) => <IconButton testID={`icon-iconbutton-${name()}`} icon={name()} label={name()} variant="outline" />}
        </Each>
      </View>
    </View>
  );
}

void restoreAppearance();
mount(Harness);
