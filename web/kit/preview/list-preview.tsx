// Preview-only composite list specimen: a page-body data list with real
// selection plus loading, empty, error/retry and permission-denied states.
// It exercises the same kit primitives designers use for list surfaces, so the
// preview covers composite page bodies beyond atomic controls.
import { Text, View, signal } from "nsh";
import { Avatar } from "../../src/ui/kit/components/avatar";
import { Badge } from "../../src/ui/kit/components/badge";
import { Button } from "../../src/ui/kit/components/button";
import { Checkbox } from "../../src/ui/kit/components/checkbox";
import { Empty } from "../../src/ui/kit/components/empty";
import { Separator } from "../../src/ui/kit/components/separator";
import { Skeleton } from "../../src/ui/kit/components/skeleton";
import { Spinner } from "../../src/ui/kit/components/spinner";
import { alpha, color, radius, space, typeScale, weight } from "../../src/ui/kit/tokens";

type BadgeTone = "default" | "secondary" | "success" | "warning" | "info" | "destructive";

type ListRow = {
  id: string;
  title: string;
  meta: string;
  owner: string;
  status: string;
  tone: BadgeTone;
  time: string;
};

const ITEMS: readonly ListRow[] = [
  { id: "select-anchor", title: "修复 Select 弹层锚定", meta: "设计评审 · 2 个变体待确认", owner: "林澈", status: "进行中", tone: "info", time: "10:42" },
  { id: "presentation-review", title: "复核 Presentation World", meta: "浮层结果图层 · 键盘关闭", owner: "周遥", status: "待验收", tone: "warning", time: "昨天" },
  { id: "preview-build", title: "更新预览构建脚本", meta: "三 Player 无 iframe 画布", owner: "陈墨", status: "已完成", tone: "success", time: "周一" },
];

/** Width below which a row stacks (checkbox row, then avatar + copy + status):
 * the 390 single column keeps every line horizontal instead of wrapping the
 * compact density row into one-character columns. */
const STACK_ROW_BELOW_PX = 520;

export function ListPreview(props: { state?: string; density?: "comfortable" | "compact" }) {
  const mode = () => props.state ?? "default";
  const dense = () => props.density === "compact";
  const measuredWidth = signal(0);
  const narrow = () => measuredWidth() > 0 && measuredWidth() < STACK_ROW_BELOW_PX;
  const selectedId = signal<string | null>("select-anchor");
  const created = signal(false);
  const retried = signal(false);
  const requested = signal(false);

  const rows = () => created()
    ? [
        { id: "new-draft", title: "新的会话草稿", meta: "刚创建 · 尚未发送消息", owner: "你", status: "草稿", tone: "secondary" as BadgeTone, time: "现在" },
        ...ITEMS,
      ]
    : ITEMS;
  const showingList = () => {
    if (mode() === "loading") return false;
    if (mode() === "empty") return created();
    if (mode() === "error") return retried();
    if (mode() === "permission-denied") return false;
    return true;
  };
  const rowPadding = () => dense() ? space.sm : space.md;
  const avatarSize = () => dense() ? "sm" : "default";

  const listSurface = () => <View testID="list-preview-rows" style={{ borderWidth: 1, borderColor: color.border, borderRadius: radius.xl, backgroundColor: color.card, boxShadow: `0 8px 24px ${alpha(color.foreground, 0.04)}` }}>
    <Each of={rows()} key={(item) => item.id}>
      {(item) => <View testID={`list-preview-row-${item().id}`} role="button" accessibilityLabel={`${item().title} · ${item().status}`} onPress={() => selectedId.set(selectedId() === item().id ? null : item().id)} hoverStyle={{ backgroundColor: alpha(color.foreground, 0.035) }} style={{ flexDirection: narrow() ? "column" : "row", alignItems: narrow() ? "stretch" : "center", gap: narrow() ? space.xs : space.md, paddingHorizontal: narrow() ? space.md : space.lg, paddingVertical: rowPadding(), borderBottomWidth: 1, borderColor: alpha(color.border, 0.65), backgroundColor: selectedId() === item().id ? alpha(color.primary, 0.08) : "transparent" }}>
        <Checkbox checked={selectedId() === item().id} onChange={(next: boolean) => selectedId.set(next ? item().id : null)} label={`选择 ${item().title}`} />
        <View style={{ flex: narrow() ? undefined : 1, flexDirection: "row", alignItems: "center", gap: narrow() ? space.sm : space.md, minWidth: 0 }}>
          <Avatar name={item().owner} size={avatarSize()} />
          <View style={{ flex: 1, minWidth: 0, gap: space.xxs }}>
            <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>{item().title}</Text>
            <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{`${item().meta} · ${item().owner}`}</Text>
          </View>
          <Badge variant={item().tone} label={item().status} />
          <Text style={{ width: narrow() ? undefined : 44, textAlign: "right", fontSize: typeScale.xs, color: color.mutedForeground }}>{item().time}</Text>
        </View>
      </View>}
    </Each>
  </View>;

  const loadingRows = () => <View testID="list-preview-loading" style={{ borderWidth: 1, borderColor: color.border, borderRadius: radius.xl, backgroundColor: color.card }}>
    <Each of={[0, 1, 2]} key={(index) => index}>
      {(index) => <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, paddingHorizontal: narrow() ? space.md : space.lg, paddingVertical: rowPadding(), borderBottomWidth: index() === 2 ? 0 : 1, borderColor: alpha(color.border, 0.65) }}>
        <View style={{ width: 16, height: 16, borderRadius: radius.xs, backgroundColor: color.muted }} />
        <View style={{ width: 32, height: 32, borderRadius: radius.pill, backgroundColor: color.muted }} />
        <View style={{ flex: 1, minWidth: 0, gap: space.xs }}>
          <Skeleton width={narrow() ? 150 : 180} height={12} />
          <Skeleton width={narrow() ? 96 : 120} height={10} />
        </View>
        <Skeleton width={narrow() ? 48 : 64} height={20} radius={radius.pill} />
      </View>}
    </Each>
  </View>;

  const emptyPanel = () => {
    if (mode() === "error") {
      return <View testID="list-preview-error" style={{ borderWidth: 1, borderColor: color.border, borderRadius: radius.xl, backgroundColor: color.card }}>
        <Empty
          icon="alert"
          title="加载会话失败"
          description="网络中断或服务暂时不可用，已保留上次筛选条件。"
          action={<Button testID="list-preview-retry" size="sm" variant="outline" label="重试" onPress={() => retried.set(true)} />}
        />
      </View>;
    }
    if (mode() === "permission-denied") {
      return <View testID="list-preview-permission" style={{ borderWidth: 1, borderColor: color.border, borderRadius: radius.xl, backgroundColor: color.card }}>
        <Empty
          icon="lock"
          title="无法查看此列表"
          description="当前工作区未获得查看会话列表的权限。"
          action={
            <View style={{ alignItems: "center", gap: space.sm }}>
              <Button testID="list-preview-request-access" size="sm" variant="outline" label="申请访问" onPress={() => requested.set(true)} />
              <If when={requested()}><Badge testID="list-preview-request-sent" variant="success" label="已提交访问申请" /></If>
            </View>
          }
        />
      </View>;
    }
    return <View testID="list-preview-empty" style={{ borderWidth: 1, borderColor: color.border, borderRadius: radius.xl, backgroundColor: color.card }}>
      <Empty
        icon="message"
        title="还没有会话"
        description="新建一个会话后，这里会显示最近的工作记录。"
        action={<Button testID="list-preview-create" size="sm" label="新建会话" onPress={() => created.set(true)} />}
      />
    </View>;
  };

  return <View testID="list-preview" onLayout={(event) => { const next = Math.round(event.bounds.size.width); if (next !== measuredWidth()) measuredWidth.set(next); }} style={{ width: "100%", gap: space.md }}>
    <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, flexWrap: "wrap" }}>
      <View style={{ flex: 1, minWidth: 160, gap: space.xxs }}>
        <Text style={{ fontSize: typeScale.base, fontWeight: weight.semibold, color: color.foreground }}>近期会话</Text>
        <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{`${props.density === "compact" ? "紧凑密度" : "标准密度"} · ${showingList() ? `${rows().length} 个工作项` : mode() === "loading" ? "同步中…" : mode() === "empty" ? "0 个工作项" : mode() === "error" ? "加载失败" : "权限受限"}`}</Text>
      </View>
      <If when={mode() === "loading"}>
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.xs }}>
          <Spinner size={16} tint={color.mutedForeground} />
          <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>加载中</Text>
        </View>
      </If>
      <Badge variant={mode() === "error" ? "destructive" : mode() === "permission-denied" ? "warning" : mode() === "loading" ? "info" : "secondary"} label={mode() === "loading" ? "骨架屏" : mode() === "empty" ? "空列表" : mode() === "error" ? "错误" : mode() === "permission-denied" ? "无权限" : "列表"} />
      <Button size="sm" variant="outline" icon="plus" label="新建" disabled={mode() === "loading"} onPress={() => created.set(true)} />
    </View>
    <Separator />
    <If when={mode() === "loading"} else={<If when={showingList()} else={emptyPanel()}>{listSurface()}</If>}>{loadingRows()}</If>
  </View>;
}
