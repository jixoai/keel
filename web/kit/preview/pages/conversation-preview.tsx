// Preview-only page wrapper: the real Conversation screen over the real store.
//
// The manifest names this export (`Conversation`) only as metadata; the
// generated preview registry imports it. Product code never imports this file.
import { cleanup, effect, View, windowSize } from "nsh";
import { color } from "../../../src/ui/kit/tokens";
import { Conversation as ProductionConversation } from "../../../src/screens/conversation";
import { applyConversationState, bootPreviewFixture } from "./fixture";

const frameHeight = () => Math.max(420, Math.min(620, windowSize().height - 300));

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
      style={{ width: "100%", height: frameHeight(), overflow: "hidden", backgroundColor: color.background }}
    >
      <ProductionConversation wide={wide()} />
    </View>
  );
}
