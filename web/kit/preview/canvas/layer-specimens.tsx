// Result-layer specimens for the main canvas cards of overlay entries. Dialog /
// AlertDialog / Sheet render the REAL Keel adapters with `layer="container"`
// (sg-v2.12.0) inside a positioned bounded stage, so the main canvas card is the
// contained layer rather than a look-alike. The remaining non-modal menu/toast
// entries still draw a result specimen; real interactive layers live in the
// isolated Presentation World.
import { Text, View } from "nsh";
import { Button } from "../../../src/ui/kit/components/button";
import { AlertDialog } from "../../../src/ui/kit/components/alert-dialog";
import { Dialog } from "../../../src/ui/kit/components/dialog";
import { Sheet } from "../../../src/ui/kit/components/sheet";
import { alpha, color, radius, space, typeScale, weight } from "../../../src/ui/kit/tokens";

const stage = (children: any, align: "center" | "flex-start" | "flex-end" = "center", testID = "layer-specimen-stage") => (
  <View testID={testID} style={{ position: "relative", width: "100%", height: 188, pointerEvents: "none", borderRadius: radius.lg, borderWidth: 1, borderColor: alpha(color.border, 0.6), backgroundColor: color.background, overflow: "hidden", alignItems: align, justifyContent: "center", padding: space.md }}>
    {children}
  </View>
);

/** A positioned stage for a real contained modal layer. 220 pt matches the
 * canvas overlay stage and leaves room for a full Dialog/AlertDialog pane
 * (role node ≈ 290×218 at the canvas card width) without clipping its footer.
 * The layer's backdrop and pane fill this box (sg-v2.12.0 `layer="container"`),
 * never the window. The real components keep their roles/labels inside the
 * stage so the card shows the actual overlay faces. */
export const LAYER_SPECIMEN_STAGE_HEIGHT = 220;
const containerStage = (testID: string, layer: any) => (
  <View testID={testID} style={{ position: "relative", width: "100%", height: LAYER_SPECIMEN_STAGE_HEIGHT, borderRadius: radius.lg, borderWidth: 1, borderColor: alpha(color.border, 0.6), backgroundColor: color.background, overflow: "hidden" }}>
    {layer}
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
      const size = variant === "sm" ? "sm" : variant === "lg" ? "lg" : "default";
      return containerStage("layer-specimen-dialog-stage", <Dialog
        layer="container"
        open
        onOpenChange={() => {}}
        title="对话框"
        description="说明文字"
        size={size === "sm" || size === "lg" ? size : undefined}
        closeLabel="关闭"
        testID="layer-specimen-dialog"
      ><Text style={{ fontSize: typeScale.xs, color: color.foreground }}>对话框内容</Text></Dialog>);
    }
    case "AlertDialog": {
      const destructive = variant !== "default";
      return containerStage("layer-specimen-alert-stage", <AlertDialog
        layer="container"
        open
        title="删除这个会话？"
        description="删除后无法恢复"
        confirmLabel={destructive ? "删除" : "确认"}
        cancelLabel="取消"
        destructive={destructive}
        closeLabel="关闭"
        testID="layer-specimen-alert"
        onConfirm={() => {}}
        onCancel={() => {}}
      ><Text style={{ fontSize: typeScale.xs, color: color.foreground }}>此操作立即生效。</Text></AlertDialog>);
    }
    case "Sheet": {
      const side = variant === "left" || variant === "top" || variant === "bottom" ? variant : "right";
      return containerStage("layer-specimen-sheet-stage", <Sheet
        layer="container"
        open
        side={side}
        width={side === "left" || side === "right" ? 178 : undefined}
        title="筛选"
        closeLabel="关闭"
        testID="layer-specimen-sheet"
        footer={<Button size="sm" variant="outline" label="应用筛选" onPress={() => {}} />}
        onOpenChange={() => {}}
      ><Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>抽屉内容</Text></Sheet>);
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
