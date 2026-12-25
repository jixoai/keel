// Evidence-only entry for change keel-ui-sg-migration-slice2 (batch 2B-1).
// It renders:
//   · every Badge/Button variant on a known background (script-computed WCAG
//     contrast proof) and the Keel size ladder;
//   · the selected / loading / disabled / interactive states;
//   · every Keel icon name through Button, Badge and IconButton (mapping/
//     fallback proof) last, so the state harness stays above the fold at 390.
// Never shipped: no product module imports it.
import { mount, Text, View } from "nsh";
import { restoreAppearance } from "../src/ui/appearance";
import { Badge, Button, focusRingInset, IconButton, type BadgeVariant, type ButtonVariant } from "../src/ui/kit";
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

const BADGES: BadgeVariant[] = ["default", "secondary", "destructive", "outline", "success", "warning", "info", "ghost"];
const BUTTONS: ButtonVariant[] = ["default", "secondary", "outline", "ghost", "destructive", "link"];

function Harness() {
  return (
    <View testID="icon-matrix" style={{ padding: space.lg, gap: space.md, backgroundColor: color.background }}>
      <Text testID="icon-count" style={{ fontSize: typeScale.base, color: color.foreground }}>{`icons=${NAMES.length}`}</Text>

      <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>Badge contrast</Text>
      <View testID="facade-contrast-badges" style={{ flexDirection: "row", flexWrap: "wrap", gap: space.xs }}>
        <Each of={BADGES} key={(variant) => variant}>
          {(variant) => <Badge testID={`facade-badge-${variant()}`} variant={variant()} label="Aa" />}
        </Each>
      </View>
      <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>Button contrast</Text>
      <View testID="facade-contrast-buttons" style={{ flexDirection: "row", flexWrap: "wrap", gap: space.xs }}>
        <Each of={BUTTONS} key={(variant) => variant}>
          {(variant) => <Button testID={`facade-button-${variant()}`} variant={variant()} label="Aa" />}
        </Each>
      </View>
      <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>Button states</Text>
      <View testID="facade-states" style={{ flexDirection: "row", flexWrap: "wrap", gap: space.xs, alignItems: "center" }}>
        <Button testID="facade-state-selected" variant="secondary" selected label="Selected" />
        <Button testID="facade-state-selected-primary" variant="default" selected label="Selected primary" />
        <Button testID="facade-state-loading" label="Loading" loading />
        <Button testID="facade-state-disabled" label="Disabled" disabled />
        <Button testID="facade-state-disabled-iconlabel" icon="download" label="Export CSV" disabled />
        <IconButton testID="facade-state-disabled-iconbutton" icon="refresh" label="Disabled icon" disabled />
        <Button testID="facade-state-interactive" variant="ghost" label="Interactive" />
        <Button testID="facade-state-focus-inset" variant="ghost" label="Focus inset" focusStyle={focusRingInset()} />
        <IconButton testID="facade-state-iconbutton-selected" icon="volume" label="Selected icon" selected />
        <Button testID="facade-tooltip-button" label="Tooltip button" tooltip="Tooltip body" />
        <IconButton testID="facade-tooltip-iconbutton" icon="dots" label="Tooltip icon" tooltip="Tooltip body" />
        <Badge testID="facade-state-badge-default" variant="default" label="Aa" />
        <Badge testID="facade-state-badge-disabled" variant="default" label="Aa" disabled />
        <Badge testID="facade-state-badge-disabled-interactive" variant="default" label="Aa" onPress={() => {}} disabled />
      </View>
      <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>Model picker warning</Text>
      <View testID="facade-model-picker-warning" style={{ flexDirection: "row", alignItems: "center", gap: space.xs }}>
        {/* The exact call-site shape from model-picker's tenantNotSet badge:
            sg's own warning Badge tone (no outline/color override). */}
        <Badge testID="facade-state-badge-warning" variant="warning" accessibilityLabel="未设置" label="未设置" />
      </View>
      <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>Size ladder</Text>
      <View testID="facade-sizes" style={{ flexDirection: "row", flexWrap: "wrap", gap: space.xs, alignItems: "center" }}>
        <Button testID="facade-size-sm" size="sm" label="sm" />
        <Button testID="facade-size-default" size="default" label="default" />
        <Button testID="facade-size-lg" size="lg" label="lg" />
        <Button testID="facade-size-field" size="field" label="field" />
        <Button testID="facade-size-icon" size="icon" icon="plus" accessibilityLabel="icon" />
        <IconButton testID="facade-size-iconbutton-default" icon="x" label="icon default" />
        <IconButton testID="facade-size-iconbutton-sm" size="sm" icon="x" label="icon sm" />
        <IconButton testID="facade-size-iconbutton-lg" size="lg" icon="x" label="icon lg" />
        <IconButton testID="facade-size-iconbutton-field" size="field" icon="x" label="icon field" />
      </View>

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
