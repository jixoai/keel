import { mount, signal, Text, View } from "nsh";
import { restoreAppearance } from "../ui/appearance";
import { EmptyConversation } from "./messages";
import { color, typeScale } from "../ui/kit";

const prefilled = signal("");

void restoreAppearance();

function Harness() {
  return (
    <View style={{ flex: 1, backgroundColor: color.background }}>
      <EmptyConversation onSuggestion={(text) => prefilled.set(text)} />
      <View testID="welcome-prefill-result" style={{ height: typeScale.lg, flexShrink: 0, justifyContent: "center" }}>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
          {prefilled() ? `已填入：${prefilled()}` : "尚未填入建议"}
        </Text>
      </View>
    </View>
  );
}

mount(Harness);
