// Preview-only page wrapper: the real Conversation screen over the real store.
//
// The manifest names this export (`Conversation`) only as metadata; the
// generated preview registry imports it. Product code never imports this file.
import { cleanup, effect, platform, View, windowSize } from "nsh";
import { color } from "../../../src/ui/kit/tokens";
import { Conversation as ProductionConversation } from "../../../src/screens/conversation";
import { applyConversationState, bootPreviewFixture } from "./fixture";

const frameHeight = () => Math.max(420, Math.min(620, windowSize().height - 300));
// The frame is a graphical idea: a page card 420–620 points tall. A terminal
// has no such card (and lays explicit heights out as content height), so there
// the preview fills the host instead of collapsing around the composer.
const frameStyle = () =>
  platform.idiom === "terminal"
    ? { width: "100%" as const, flex: 1, minHeight: 0, overflow: "hidden" as const, backgroundColor: color.background }
    : { width: "100%" as const, height: frameHeight(), overflow: "hidden" as const, backgroundColor: color.background };

export function Conversation(props: { state?: string; wide?: boolean }) {
  bootPreviewFixture();
  effect(() => {
    applyConversationState(props.state ?? "default");
    cleanup(() => applyConversationState("default"));
  });
  const wide = () => props.wide ?? windowSize().width > 900;
  return (
    <View
      testID="preview-page-conversation"
      accessibilityLabel={`Conversation 页面预览 · ${props.state ?? "default"}`}
      style={frameStyle()}
    >
      <ProductionConversation wide={wide()} />
    </View>
  );
}
