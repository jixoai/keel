// Result-layer specimens for the main canvas cards of overlay entries. They
// render the visual result of an open dialog/sheet/menu/toast inside a bounded
// stage instead of mounting a real top-layer overlay; real interactive layers
// live in the isolated Presentation World.
import { Text, View } from "nsh";
import { Button } from "../../../src/ui/kit/components/button";
import { alpha, color, radius, space, typeScale, weight } from "../../../src/ui/kit/tokens";

const scrim = () => <View style={{ position: "absolute", top: 0, left: 0, right: 0, bottom: 0, backgroundColor: alpha(color.foreground, 0.14) }} />;

const stage = (children: any, align: "center" | "flex-start" | "flex-end" = "center") => (
  <View testID="layer-specimen-stage" style={{ position: "relative", width: "100%", height: 188, pointerEvents: "none", borderRadius: radius.lg, borderWidth: 1, borderColor: alpha(color.border, 0.6), backgroundColor: color.background, overflow: "hidden", alignItems: align, justifyContent: "center", padding: space.md }}>
    {children}
  </View>
);

const dialogCard = (title: string, description: string, body: string, confirmLabel: string, destructive = false, width = 252) => (
  <View style={{ width, maxWidth: "100%", padding: space.lg, gap: space.sm, borderWidth: 1, borderColor: color.border, borderRadius: radius.xl, backgroundColor: color.popover, boxShadow: `0 12px 30px ${alpha(color.foreground, 0.16)}` }}>
    <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
      <Text style={{ flex: 1, fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>{title}</Text>
      <Button size="sm" variant="ghost" icon="x" accessibilityLabel="关闭" onPress={() => {}} />
    </View>
    <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{description}</Text>
    <Text style={{ fontSize: typeScale.xs, color: color.foreground }}>{body}</Text>
    <View style={{ flexDirection: "row", justifyContent: "flex-end", gap: space.xs }}>
      <Button size="sm" variant="outline" label="取消" onPress={() => {}} />
      <Button size="sm" variant={destructive ? "destructive" : "default"} label={confirmLabel} onPress={() => {}} />
    </View>
  </View>
);

const menuItem = (label: string, danger = false) => (
  <View style={{ flexDirection: "row", alignItems: "center", height: 28, paddingHorizontal: space.sm, borderRadius: radius.sm, backgroundColor: "transparent" }}>
    <Text style={{ fontSize: typeScale.xs, color: danger ? color.destructive : color.foreground }}>{label}</Text>
  </View>
);

const menuPanel = (header: string, first: string, last: string) => (
  <View style={{ width: 184, padding: space.xs, gap: space.xxs, borderWidth: 1, borderColor: color.border, borderRadius: radius.md, backgroundColor: color.popover, boxShadow: `0 12px 30px ${alpha(color.foreground, 0.16)}` }}>
    <Text style={{ fontSize: typeScale["2xs"], fontWeight: weight.semibold, color: color.mutedForeground, paddingHorizontal: space.sm, paddingVertical: space.xxs }}>{header}</Text>
    {menuItem(first)}
    <View style={{ height: 1, marginHorizontal: space.sm, backgroundColor: alpha(color.border, 0.8) }} />
    {menuItem(last, true)}
  </View>
);

const toastCard = (title: string, description: string, tone: "default" | "success" | "warning" | "danger" = "success") => (
  <View style={{ width: 252, padding: space.md, gap: space.xs, borderRadius: radius.lg, borderWidth: 1, borderColor: tone === "danger" ? alpha(color.destructive, 0.5) : tone === "warning" ? alpha(color.warning, 0.5) : color.border, backgroundColor: color.popover, boxShadow: `0 12px 30px ${alpha(color.foreground, 0.14)}` }}>
    <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
      <View style={{ width: 8, height: 8, borderRadius: radius.pill, backgroundColor: tone === "danger" ? color.destructive : tone === "warning" ? color.warning : tone === "success" ? color.success : color.primary }} />
      <Text style={{ flex: 1, fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>{title}</Text>
      <Button size="sm" variant="ghost" icon="x" accessibilityLabel="关闭" onPress={() => {}} />
    </View>
    <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{description}</Text>
  </View>
);

export function LayerSpecimen(props: { entryId: string; variantId?: string; stateId?: string }) {
  const variant = props.variantId ?? "";
  switch (props.entryId) {
    case "Dialog": {
      const width = variant === "sm" ? 208 : variant === "lg" ? 300 : 252;
      return stage(<>{scrim()}{dialogCard("对话框", "说明文字", "对话框内容", "确认", false, width)}</>);
    }
    case "AlertDialog": {
      const destructive = variant !== "default";
      return stage(<>{scrim()}{dialogCard("删除这个会话？", "删除后无法恢复", "此操作立即生效。", destructive ? "删除" : "确认", destructive, 252)}</>);
    }
    case "Sheet": {
      const side = variant === "left" || variant === "top" || variant === "bottom" ? variant : "right";
      const panel = side === "left" || side === "right"
        ? { position: "absolute" as const, top: 0, bottom: 0, [side]: 0, width: 178, padding: space.md, gap: space.sm, [side === "left" ? "borderRightWidth" : "borderLeftWidth"]: 1, borderColor: color.border, backgroundColor: color.popover, boxShadow: `0 10px 24px ${alpha(color.foreground, 0.12)}` }
        : { position: "absolute" as const, left: 0, right: 0, [side]: 0, height: 92, padding: space.md, gap: space.xs, [side === "top" ? "borderBottomWidth" : "borderTopWidth"]: 1, borderColor: color.border, backgroundColor: color.popover, boxShadow: `0 10px 24px ${alpha(color.foreground, 0.12)}` };
      return stage(<>
        {scrim()}
        <View style={panel}>
          <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
            <Text style={{ flex: 1, fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>筛选</Text>
            <Button size="sm" variant="ghost" icon="x" accessibilityLabel="关闭" onPress={() => {}} />
          </View>
          <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>抽屉内容</Text>
          <If when={side === "left" || side === "right"}><View style={{ flex: 1 }} /><Button size="sm" variant="outline" label="应用筛选" onPress={() => {}} /></If>
        </View>
      </>);
    }
    case "Popover":
      return stage(<>
        <View style={{ width: 228, padding: space.md, gap: space.sm, borderWidth: 1, borderColor: color.popoverEdge, borderRadius: radius.lg, backgroundColor: color.popover, boxShadow: `0 12px 30px ${alpha(color.foreground, 0.16)}` }}>
          <Text style={{ fontSize: typeScale.xs, fontWeight: weight.semibold, color: color.foreground }}>气泡内容</Text>
          <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{variant ? `placement · ${variant}` : "锚定在触发元素旁的浮层表面。"}</Text>
        </View>
      </>);
    case "Tooltip":
      return stage(<>
        <View style={{ paddingHorizontal: space.lg, paddingVertical: space.sm, borderRadius: radius.md, borderWidth: 1, borderColor: color.popoverEdge, backgroundColor: color.popover, boxShadow: `0 8px 20px ${alpha(color.foreground, 0.14)}` }}>
          <Text style={{ fontSize: typeScale.xs, fontWeight: weight.medium, color: color.popoverForeground }}>保存并继续</Text>
        </View>
      </>);
    case "DropdownMenu":
      return stage(<>{menuPanel("会话", "重命名", "删除")}</>, "flex-start");
    case "ContextMenu":
      return stage(<>{menuPanel("右键区域", "复制路径", "删除")}</>, "center");
    case "Toast": {
      const tone = variant === "success" || variant === "warning" || variant === "danger" ? variant : "default";
      return stage(<>{toastCard("已保存", "模型配置", tone)}</>);
    }
    case "ToastViewport":
      return stage(<>
        <View style={{ position: "absolute", right: space.md, bottom: space.md, gap: space.sm, alignItems: "flex-end" }}>
          {toastCard("已保存", "模型配置", "success")}
          <View style={{ opacity: 0.78 }}>{toastCard("后台同步完成", "3 个工作项已更新", "warning")}</View>
        </View>
      </>, "flex-end");
    default:
      return stage(<Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{props.entryId}</Text>);
  }
}
