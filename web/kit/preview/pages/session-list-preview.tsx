// Preview-only page-level composite wrapper: the real SessionList screen.
import { cleanup, effect, View, windowSize } from "nsh";
import { color } from "../../../src/ui/kit/tokens";
import { SessionList as ProductionSessionList } from "../../../src/screens/session-list";
import { applySessionListState, bootPreviewFixture } from "./fixture";

const frameHeight = () => Math.max(420, Math.min(620, windowSize().height - 300));

export function SessionList(props: { state?: string; wide?: boolean }) {
  bootPreviewFixture();
  effect(() => {
    applySessionListState(props.state ?? "default");
    cleanup(() => applySessionListState("default"));
  });
  const wide = () => props.wide ?? windowSize().width > 900;
  return (
    <View
      testID="preview-page-session-list"
      accessibilityLabel={`SessionList 复合预览 · ${props.state ?? "default"}`}
      style={{ width: "100%", height: frameHeight(), overflow: "hidden", backgroundColor: color.background }}
    >
      <ProductionSessionList onSelect={() => {}} activeId={null} wide={wide()} />
    </View>
  );
}
