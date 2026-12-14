import { Button, color, rowHeight, space, touchTarget } from "../../ui/kit";
import { effect, signal, View } from "nsh";
import { t } from "nsh/i18n";
import { isMobile, touchStyle } from "../books/common";
import { Icon } from "../../ui/icons";
import { typeScale, weight, iconSize } from "../../ui/kit";

type PanelKey = "context";
const PREFERENCE_KEY = "keel.board.layout.v1";

function readPanelState(): Record<PanelKey, boolean> {
  try {
    const storage = (globalThis as { localStorage?: { getItem(key: string): string | null } }).localStorage;
    const parsed: unknown = JSON.parse(storage?.getItem(PREFERENCE_KEY) ?? "{}");
    if (typeof parsed === "object" && parsed !== null && "context" in parsed && typeof parsed.context === "boolean") {
      return { context: parsed.context };
    }
  } catch {
    // Storage may be disabled; the useful default remains the work surface.
  }
  return { context: false };
}
const contextExpanded = signal(readPanelState().context);
effect(() => writePanelState({ context: contextExpanded() }));

function writePanelState(state: Record<PanelKey, boolean>): void {
  try {
    (globalThis as { localStorage?: { setItem(key: string, value: string): void } }).localStorage?.setItem(PREFERENCE_KEY, JSON.stringify(state));
  } catch {
    // A blocked storage backend must not block board work.
  }
}
export function BoardContextDisclosure(props: { children: unknown }) {
  const expanded = () => contextExpanded();
  const toggle = () => contextExpanded.set(!expanded());
  return (
    <View testID="board-context-panel" style={{ flexDirection: "column", gap: space.xs }}>
      <Button
        testID="board-context-toggle"
        variant="ghost"
        size="field"
        icon={expanded() ? "chevron-up" : "chevron-down"}
        label={t("board.layout.context")}
        accessibilityLabel={t(expanded() ? "board.layout.collapseContext" : "board.layout.expandContext")}
        onPress={toggle}
        style={[{ justifyContent: "flex-start", height: isMobile() ? touchTarget : rowHeight.line }, touchStyle()]}
      />
      {expanded() ? <View testID="board-context-content">{props.children as never}</View> : null}
    </View>
  );
}
