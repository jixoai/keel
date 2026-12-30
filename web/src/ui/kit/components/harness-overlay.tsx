// TUI harness · C4 overlays & navigation — the Solid Glass Dialog / AlertDialog
// / Sheet with app-owned `open` signals, Popover / Tooltip / DropdownMenu /
// ContextMenu (sg data rows), a Toast viewport fed by a signal list, and the
// Empty / Breadcrumb surfaces. S3 B4: every overlay is the pinned sg component
// through the Keel adapter; the Dialog probes pin sg's own panel/body parts
// (`-panel`, `-body` when bounded), not the deleted Keel card/nav/fill frame.
import { effect, mount, signal, Text, View, type Signal } from "nsh";
import { typeScale } from "../tokens";
import {
  AlertDialog,
  Breadcrumb,
  Button,
  ContextMenu,
  Dialog,
  DropdownMenu,
  Empty,
  type MenuAction,
  Popover,
  Sheet,
  ToastViewport,
  Tooltip,
} from "../index";

const dialogOpen = signal(false);
const containerDialogOpen = signal(false);
const containerAlertOpen = signal(false);
const containerSheetOpen = signal(false);
const dialogShortOpen = signal(false);
const dialogLongOpen = signal(false);
const dialogCappedOpen = signal(false);
const alertOpen = signal(false);
const sheetOpen = signal(false);
const countedDialogOpen = signal(false);
const countedSheetOpen = signal(false);
const dialogMounts = signal(0);
const sheetMounts = signal(0);
const popoverOpen = signal(false);
const menuOpen = signal(false);
const toasts = signal<{ id: string; title: string; description?: string; tone?: "success" | "danger" }[]>([
  { id: "t1", title: "已保存", description: "模型配置", tone: "success" },
]);
const lastAction = signal("未操作");
// Enough rows to overflow every hosted dialog cap the layout tests use.
const dialogLines = Array.from({ length: 40 }, (_, index) => index);

/** Counts its own construction: every nsh lazy children read that builds this
 * subtree runs the mount effect once. Pins the sg-v2.1.0+ (unchanged in sg-v2.1.1/v2.2.0/v2.3.0/v2.4.0/v2.4.1/v2.4.2/v2.9.1/v2.9.3/v2.9.5/v2.9.6/v2.9.7/v2.9.8/v2.9.9/v2.9.10/v2.9.11/v2.9.12/v2.9.13/v2.10.0) #111/#114 single
 * construction (one per open, one more per reopen). */
function MountCounter(props: { counter: Signal<number>; testID: string }) {
  effect(() => {
    props.counter.update((n) => n + 1);
  });
  return (
    <Text testID={props.testID} style={{ fontSize: typeScale.sm }}>
      {`mounts: ${props.counter()}`}
    </Text>
  );
}

function Harness() {
  const menuItems = (): MenuAction[] => [
    { id: "rename", label: "重命名", icon: "file", onSelect: () => lastAction.set("已选 重命名") },
    { id: "delete", label: "删除", icon: "trash", destructive: true, separatorBefore: true, onSelect: () => lastAction.set("已选 删除") },
  ];
  const contextItems = (): MenuAction[] => [
    { id: "copy-path", label: "复制路径", icon: "copy", onSelect: () => lastAction.set("已选 复制路径") },
  ];
  return (
    <View style={{ flex: 1, flexDirection: "column", gap: 8, padding: 8 }}>
      <View style={{ flexDirection: "row", gap: 8 }}>
        <Button testID="open-dialog" label="打开对话框" onPress={() => dialogOpen.set(true)} />
        <Button testID="open-alert" label="打开确认框" onPress={() => alertOpen.set(true)} />
        <Button testID="open-sheet" label="打开抽屉" onPress={() => sheetOpen.set(true)} />
        <Button testID="open-container-dialog" label="容器层对话框" onPress={() => containerDialogOpen.set(true)} />
        <Button testID="open-container-alert" label="容器层确认框" onPress={() => containerAlertOpen.set(true)} />
        <Button testID="open-container-sheet" label="容器层抽屉" onPress={() => containerSheetOpen.set(true)} />
        <Button
          testID="add-danger-toast"
          label="加错误提示"
          onPress={() =>
            toasts.update((list) => [
              ...list,
              {
                id: "t-danger",
                title: "新建会话失败",
                description: "authentication required",
                tone: "danger",
              },
            ])
          }
        />
      </View>

      <View style={{ flexDirection: "row", gap: 8 }}>
        <Button testID="open-dialog-short" label="短对话框" onPress={() => dialogShortOpen.set(true)} />
        <Button testID="open-dialog-long" label="长对话框" onPress={() => dialogLongOpen.set(true)} />
        <Button testID="open-dialog-capped" label="上限短对话框" onPress={() => dialogCappedOpen.set(true)} />
        <Button testID="open-counted-dialog" label="计数对话框" onPress={() => countedDialogOpen.set(true)} />
        <Button testID="open-counted-sheet" label="计数抽屉" onPress={() => countedSheetOpen.set(true)} />
      </View>

      <Button
        testID="tooltip-target"
        variant="outline"
        label="带提示的按钮"
        tooltip="保存并继续"
      />

      {/* A controlled sg tooltip: the app opens it, so the terminal host shows
          the hint without a pointer to rest on the anchor. */}
      <Tooltip content="常显提示" open>
        <View testID="tooltip-open-target" style={{ padding: 6, borderWidth: 1 }}>
          <Text style={{ fontSize: typeScale.sm }}>常显提示目标</Text>
        </View>
      </Tooltip>

      <Popover
        trigger={<Button testID="popover-trigger" label="气泡" />}
        open={popoverOpen()}
        onOpenChange={(open) => popoverOpen.set(open)}
        accessibilityLabel="气泡说明"
      >
        <Text style={{ fontSize: typeScale.sm }}>气泡内容</Text>
        <Button testID="popover-close" variant="ghost" label="关闭气泡" onPress={() => popoverOpen.set(false)} />
      </Popover>

      <DropdownMenu
        trigger={<Button testID="menu-trigger" label="操作菜单" />}
        open={menuOpen()}
        onOpenChange={(open) => menuOpen.set(open)}
        accessibilityLabel="操作菜单"
        items={menuItems()}
      />

      <ContextMenu
        trigger={
          <View testID="context-area" style={{ padding: 6, borderWidth: 1 }}>
            <Text style={{ fontSize: typeScale.sm }}>右键区域</Text>
          </View>
        }
        items={contextItems()}
      />

      <Empty
        accessibilityLabel="空态"
        testID="empty-state"
        icon="message"
        title="还没有消息"
        description="发送一条消息，Keel 会在这里开始工作。"
        action={<Button testID="empty-action" label="新建会话" />}
      />

      <Breadcrumb
        accessibilityLabel="面包屑"
        items={[
          { label: "首页", onPress: () => lastAction.set("已选 首页") },
          { label: "设置" },
        ]}
      />

      <Text testID="overlay-readout" style={{ fontSize: typeScale.sm }}>
        {lastAction()}
      </Text>
      <Text testID="toast-readout" style={{ fontSize: typeScale.sm }}>
        {`提示数 ${toasts().length}`}
      </Text>

      <Dialog
        open={dialogOpen()}
        testID="dialog-plan"
        title="重命名会话"
        description="改名后列表会立即更新"
        onOpenChange={(open) => {
          if (!open) dialogOpen.set(false);
        }}
        footer={<Button testID="dialog-cancel" variant="outline" label="取消" onPress={() => dialogOpen.set(false)} />}
      >
        <Text style={{ fontSize: typeScale.sm }}>对话框内容</Text>
      </Dialog>

      {/* Frame probes: a short panel, a bounded long panel (sg's `-body`
          Scroll), and a capped short panel. */}
      <Dialog
        open={dialogShortOpen()}
        testID="dialog-short"
        title="短对话框"
        description="内容不多，卡片按内容收缩"
        onOpenChange={(open) => {
          if (!open) dialogShortOpen.set(false);
        }}
        footer={<Button testID="dialog-short-close" variant="outline" label="关闭短对话框" onPress={() => dialogShortOpen.set(false)} />}
      >
        <Text style={{ fontSize: typeScale.sm }}>短对话框正文</Text>
      </Dialog>

      <Dialog
        open={dialogLongOpen()}
        testID="dialog-long"
        title="长对话框"
        description="只有正文滚动，标题与操作固定"
        maxHeight={420}
        onOpenChange={(open) => {
          if (!open) dialogLongOpen.set(false);
        }}
        footer={<Button testID="dialog-long-close" variant="outline" label="关闭长对话框" onPress={() => dialogLongOpen.set(false)} />}
      >
        {dialogLines.map((line) => (
          <Text testID={`dialog-long-line-${line}`} style={{ fontSize: typeScale.sm }}>
            {`长表单第 ${line + 1} 行`}
          </Text>
        ))}
      </Dialog>

      <Dialog
        open={dialogCappedOpen()}
        testID="dialog-capped"
        title="上限短对话框"
        description="有 maxHeight，但正文很短"
        maxHeight={720}
        onOpenChange={(open) => {
          if (!open) dialogCappedOpen.set(false);
        }}
        footer={<Button testID="dialog-capped-close" variant="outline" label="关闭上限短对话框" onPress={() => dialogCappedOpen.set(false)} />}
      >
        <Text style={{ fontSize: typeScale.sm }}>短正文</Text>
      </Dialog>

      <AlertDialog
        open={alertOpen()}
        testID="alert-delete"
        title="删除这个会话？"
        description="删除后无法恢复"
        confirmLabel="删除"
        cancelLabel="取消"
        destructive
        onConfirm={() => {
          lastAction.set("已确认删除");
          alertOpen.set(false);
        }}
        onCancel={() => alertOpen.set(false)}
      />

      <Sheet
        open={sheetOpen()}
        testID="sheet-filters"
        side="right"
        title="筛选"
        onOpenChange={(open) => {
          if (!open) sheetOpen.set(false);
        }}
      >
        <Text style={{ fontSize: typeScale.sm }}>抽屉内容</Text>
      </Sheet>

      <Dialog
        open={countedDialogOpen()}
        testID="counted-dialog"
        title="计数对话框"
        closeLabel="关闭计数对话框"
        onOpenChange={(open) => countedDialogOpen.set(open)}
      >
        <MountCounter counter={dialogMounts} testID="counted-dialog-mounts" />
      </Dialog>

      <Sheet
        open={countedSheetOpen()}
        testID="counted-sheet"
        side="right"
        title="计数抽屉"
        closeLabel="关闭计数抽屉"
        onOpenChange={(open) => countedSheetOpen.set(open)}
      >
        <MountCounter counter={sheetMounts} testID="counted-sheet-mounts" />
      </Sheet>

      {/* sg-v2.12.0 additive container layer (`layer="container"`): the same
          glass panes inside a positioned host box instead of the window layer. */}
      <View testID="container-host-stage" style={{ position: "relative", width: 360, height: 280, borderWidth: 1 }}>
        <Dialog
          layer="container"
          open={containerDialogOpen()}
          testID="container-dialog"
          title="容器对话框"
          description="随卡片定位"
          onOpenChange={(open) => { if (!open) containerDialogOpen.set(false); }}
        >
          <Text style={{ fontSize: typeScale.sm }}>容器对话框内容</Text>
        </Dialog>
        <AlertDialog
          layer="container"
          open={containerAlertOpen()}
          testID="container-alert"
          title="容器确认？"
          description="仅限当前卡片"
          confirmLabel="确定"
          cancelLabel="取消"
          onConfirm={() => containerAlertOpen.set(false)}
          onCancel={() => containerAlertOpen.set(false)}
        />
        <Sheet
          layer="container"
          open={containerSheetOpen()}
          testID="container-sheet"
          side="right"
          title="容器抽屉"
          closeLabel="关闭容器抽屉"
          onOpenChange={(open) => { if (!open) containerSheetOpen.set(false); }}
        >
          <Text style={{ fontSize: typeScale.sm }}>容器抽屉内容</Text>
        </Sheet>
      </View>

      <ToastViewport
        testID="toast-viewport"
        toasts={toasts()}
        onDismiss={(id) => toasts.set(toasts().filter((item) => item.id !== id))}
      />
    </View>
  );
}

mount(Harness);
