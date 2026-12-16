import { Text, View } from "nsh";
import { color, radius, space, typeScale, weight } from "../../src/ui/kit/tokens";

export function ContainerProof(props: { width: number }) {
  const columns = () => props.width >= 720 ? 2 : 1;
  const itemWidth = () => Math.max(0, Math.floor((props.width - space.md * (columns() - 1)) / columns()));
  return (
    <View class="ui-preview-container" style={{ width: props.width, gap: space.md }}>
      <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>{`${props.width}px 容器 · ${columns()} 列`}</Text>
      <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.md }}>
        {["Primary", "Context"].map((label) => (
          <View class="ui-preview-container-child" style={{ width: itemWidth(), minHeight: 72, justifyContent: "center", padding: space.md, borderWidth: 1, borderColor: color.border, borderRadius: radius.md, backgroundColor: color.card }}>
            <Text style={{ color: color.foreground }}>{label}</Text>
          </View>
        ))}
      </View>
    </View>
  );
}
