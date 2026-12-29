// The 快捷键 section UI (issue #717): the read-only shortcut table, moved out
// of the settings screen; the Shortcuts machine has one immutable state.
import { Text, View } from "nsh";
import { Card, CardContent, CardHeader, Kbd, color, space, typeScale } from "../../ui/kit";

const SHORTCUTS: Array<{ keys: string[]; label: string }> = [
  { keys: ["mod", "K"], label: "聚焦会话搜索" },
  { keys: ["Enter"], label: "发送消息" },
  { keys: ["Shift", "Enter"], label: "输入换行" },
  { keys: ["Esc"], label: "关闭弹层、取消当前选择" },
];

export function ShortcutsPanel() {
  return (
    <Card testID="settings-shortcuts">
      <CardHeader title="快捷键" description="当前版本的键位；这里只读展示，不做改键。" />
      <CardContent>
        <Each of={SHORTCUTS} key={(row) => row.label}>
          {(row) => (
            <View style={{ flexDirection: "row", alignItems: "center", gap: space.lg, paddingVertical: space.sm }}>
              <Kbd keys={row().keys} accessibilityLabel={row().keys.join("+")} />
              <Text style={{ flex: 1, fontSize: typeScale.sm, color: color.foreground }}>{row().label}</Text>
            </View>
          )}
        </Each>
      </CardContent>
    </Card>
  );
}
