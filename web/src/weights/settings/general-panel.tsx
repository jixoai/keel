// The 通用 section UI, composed from kit atoms (issue #717). Moved out of the
// settings screen; SettingsGeneralWeight owns the state and dispatches toggle.
import { Text, View } from "nsh";
import { Card, CardContent, CardHeader, Switch, space } from "../../ui/kit";

export function GeneralPanel(props: { enabled: () => boolean; onToggle: (enabled: boolean) => void }) {
  return (
    <View style={{ flexDirection: "column", gap: space.xl }}>
      <Card testID="settings-general">
        <CardHeader title="通用" description="会话的阅读偏好；只影响这台设备的界面，不进模型配置。" />
        <CardContent>
          <Switch
            checked={props.enabled()}
            onChange={props.onToggle}
            label={`逐字预览 ${props.enabled() ? "开" : "关"}`}
            detail="回答生成时逐字显示；关闭后整段回复完成才出现。运行中的任务不受影响，下一次生成按新设置进行。"
            testID="settings-partials"
          />
        </CardContent>
      </Card>
    </View>
  );
}
