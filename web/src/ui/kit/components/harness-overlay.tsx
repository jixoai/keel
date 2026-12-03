// TUI harness · C4 overlays & navigation — Dialog / AlertDialog / Sheet with
// app-owned `open` signals, Popover / Tooltip / DropdownMenu / ContextMenu,
// a Toast viewport fed by a signal list, and the Empty / Breadcrumb surfaces.
import { mount, signal, Text, View } from "nsh";
import { typeScale } from "../tokens";
import {
  AlertDialog,
  Button,
  ContextMenu,
  ContextMenuItem,
  Breadcrumb,
  BreadcrumbItem,
  BreadcrumbLink,
  BreadcrumbList,
  BreadcrumbPage,
  BreadcrumbSeparator,
  Dialog,
  DropdownMenu,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  Empty,
  EmptyContent,
  EmptyDescription,
  EmptyMedia,
  EmptyTitle,
  Popover,
  Sheet,
  ToastViewport,
  Tooltip,
} from "../index";

const dialogOpen = signal(false);
const dialogShortOpen = signal(false);
const dialogLongOpen = signal(false);
const dialogNavOpen = signal(false);
const dialogFillOpen = signal(false);
const dialogCappedOpen = signal(false);
const alertOpen = signal(false);
const sheetOpen = signal(false);
const popoverOpen = signal(false);
const menuOpen = signal(false);
const toasts = signal<{ id: string; title: string; description?: string; tone?: "success" | "danger" }[]>([
  { id: "t1", title: "已保存", description: "模型配置", tone: "success" },
]);
const lastAction = signal("未操作");
// Enough rows to overflow every hosted dialog cap the layout tests use.
const dialogLines = Array.from({ length: 40 }, (_, index) => index);

function Harness() {
  return (
    <View style={{ flex: 1, flexDirection: "column", gap: 8, padding: 8 }}>
      <View style={{ flexDirection: "row", gap: 8 }}>
        <Button testID="open-dialog" label="打开对话框" onPress={() => dialogOpen.set(true)} />
        <Button testID="open-alert" label="打开确认框" onPress={() => alertOpen.set(true)} />
        <Button testID="open-sheet" label="打开抽屉" onPress={() => sheetOpen.set(true)} />
        <Button
          testID="add-danger-toast"
          label="加错误提示"
          onPress={() =>
            toasts.update((list) => [
              ...list,
              {
                id: "t-danger",
                title: "新建会话失败",
                description: "a valid X-Keel-CSRF header is required for writes",
                tone: "danger",
              },
            ])
          }
        />
      </View>

      <View style={{ flexDirection: "row", gap: 8 }}>
        <Button testID="open-dialog-short" label="短对话框" onPress={() => dialogShortOpen.set(true)} />
        <Button testID="open-dialog-long" label="长对话框" onPress={() => dialogLongOpen.set(true)} />
        <Button testID="open-dialog-nav" label="导航对话框" onPress={() => dialogNavOpen.set(true)} />
        <Button testID="open-dialog-fill" label="填充对话框" onPress={() => dialogFillOpen.set(true)} />
        <Button testID="open-dialog-capped" label="上限短对话框" onPress={() => dialogCappedOpen.set(true)} />
      </View>

      <Button
        testID="tooltip-target"
        variant="outline"
        label="带提示的按钮"
        tooltip={<Tooltip label="保存并继续" />}
      />

      {/* A controlled tooltip: the app opens it, so the terminal host shows the
          hint without a pointer to rest on the trigger. */}
      <View
        testID="tooltip-open-target"
        tooltip={<Tooltip label="常显提示" open={true} />}
        style={{ padding: 6, borderWidth: 1 }}
      >
        <Text style={{ fontSize: typeScale.sm }}>常显提示目标</Text>
      </View>

      <Popover
        trigger={<Button testID="popover-trigger" label="气泡" />}
        open={popoverOpen()}
        onOpenChange={(event) => popoverOpen.set(event.open)}
        accessibilityLabel="气泡说明"
      >
        <Text style={{ fontSize: typeScale.sm }}>气泡内容</Text>
        <Button testID="popover-close" variant="ghost" label="关闭气泡" onPress={() => popoverOpen.set(false)} />
      </Popover>

      <DropdownMenu
        trigger={<Button testID="menu-trigger" label="操作菜单" />}
        open={menuOpen()}
        onOpenChange={(event) => menuOpen.set(event.open)}
        accessibilityLabel="操作菜单"
      >
        <DropdownMenuLabel label="会话" />
        <DropdownMenuItem
          testID="menu-item-a"
          label="重命名"
          onSelect={() => lastAction.set("已选 重命名")}
        />
        <DropdownMenuSeparator />
        <DropdownMenuItem
          testID="menu-item-danger"
          label="删除"
          danger
          onSelect={() => lastAction.set("已选 删除")}
        />
      </DropdownMenu>

      <ContextMenu
        trigger={
          <View testID="context-area" style={{ padding: 6, borderWidth: 1 }}>
            <Text style={{ fontSize: typeScale.sm }}>右键区域</Text>
          </View>
        }
        menu={<ContextMenuItem testID="context-item" label="复制路径" onSelect={() => lastAction.set("已选 复制路径")} />}
      />

      <Empty accessibilityLabel="空态" testID="empty-state">
        <EmptyMedia icon="message" tone="neutral" />
        <EmptyTitle label="还没有消息" />
        <EmptyDescription label="发送一条消息，Keel 会在这里开始工作。" />
        <EmptyContent>
          <Button testID="empty-action" label="新建会话" />
        </EmptyContent>
      </Empty>

      <Breadcrumb accessibilityLabel="面包屑">
        <BreadcrumbList>
          <BreadcrumbItem>
            <BreadcrumbLink
              testID="crumb-home"
              label="首页"
              onPress={() => lastAction.set("已选 首页")}
            />
          </BreadcrumbItem>
          <BreadcrumbSeparator />
          <BreadcrumbItem>
            <BreadcrumbPage label="设置" />
          </BreadcrumbItem>
        </BreadcrumbList>
      </Breadcrumb>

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
        onOpenChange={(event) => {
          if (!event.open) dialogOpen.set(false);
        }}
        footer={<Button testID="dialog-cancel" variant="outline" label="取消" onPress={() => dialogOpen.set(false)} />}
      >
        <Text style={{ fontSize: typeScale.sm }}>对话框内容</Text>
      </Dialog>

      {/* Frame probes: a short card, a capped long card, a card with a fixed
          left nav, and a fill card. The TUI gate measures their regions. */}
      <Dialog
        open={dialogShortOpen()}
        testID="dialog-short"
        title="短对话框"
        description="内容不多，卡片按内容收缩"
        onOpenChange={(event) => {
          if (!event.open) dialogShortOpen.set(false);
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
        onOpenChange={(event) => {
          if (!event.open) dialogLongOpen.set(false);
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
        open={dialogNavOpen()}
        testID="dialog-nav"
        title="导航对话框"
        description="左侧导航固定，右侧正文滚动"
        navWidth={180}
        maxHeight={420}
        nav={
          <View style={{ flexDirection: "column", gap: 8 }}>
            <Text testID="dialog-nav-item-0" style={{ fontSize: typeScale.sm }}>常规</Text>
            <Text testID="dialog-nav-item-1" style={{ fontSize: typeScale.sm }}>模型</Text>
            <Text testID="dialog-nav-item-2" style={{ fontSize: typeScale.sm }}>凭据</Text>
          </View>
        }
        onOpenChange={(event) => {
          if (!event.open) dialogNavOpen.set(false);
        }}
        footer={<Button testID="dialog-nav-close" variant="outline" label="关闭导航对话框" onPress={() => dialogNavOpen.set(false)} />}
      >
        {dialogLines.map((line) => (
          <Text testID={`dialog-nav-line-${line}`} style={{ fontSize: typeScale.sm }}>
            {`导航右侧第 ${line + 1} 行`}
          </Text>
        ))}
      </Dialog>

      <Dialog
        open={dialogFillOpen()}
        testID="dialog-fill"
        title="填充对话框"
        description="正文占满剩余高度"
        fill
        onOpenChange={(event) => {
          if (!event.open) dialogFillOpen.set(false);
        }}
        footer={<Button testID="dialog-fill-close" variant="outline" label="关闭填充对话框" onPress={() => dialogFillOpen.set(false)} />}
      >
        <View testID="dialog-fill-content" style={{ flexDirection: "column", gap: 4 }}>
          <Text style={{ fontSize: typeScale.sm }}>填充对话框正文</Text>
        </View>
      </Dialog>

      <Dialog
        open={dialogCappedOpen()}
        testID="dialog-capped"
        title="上限短对话框"
        description="有 maxHeight，但正文很短"
        maxHeight={720}
        onOpenChange={(event) => {
          if (!event.open) dialogCappedOpen.set(false);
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
        onOpenChange={(event) => {
          if (!event.open) sheetOpen.set(false);
        }}
      >
        <Text style={{ fontSize: typeScale.sm }}>抽屉内容</Text>
      </Sheet>

      <ToastViewport
        testID="toast-viewport"
        toasts={toasts()}
        onDismiss={(id) => toasts.set(toasts().filter((item) => item.id !== id))}
      />
    </View>
  );
}

mount(Harness);
