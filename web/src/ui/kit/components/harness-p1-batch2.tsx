// TUI harness · P1 Batch 2 (#433) — the Toolbar and Item kit exports, each
// driving a readout the TUI gate asserts on. Not a product screen: it exists
// so the extracted families have stable testIDs and live values to read back.
import { mount, signal, Text, View } from "nsh";
import { color } from "../tokens";
import {
  Button,
  MenuItem,
  Item,
  ItemActions,
  ItemContent,
  ItemDescription,
  ItemGroup,
  ItemMedia,
  ItemSeparator,
  ItemTitle,
  Toolbar,
  ToolbarGroup,
  ToolbarItem,
  ToolbarOverflow,
  ToolbarSeparator,
  Toggle,
} from "../index";

const bold = signal(false);
const undo = signal(0);
const opened = signal(0);

/** A permanent overflow row: sg `MenuItem` content supplied by the caller. */
const Row = (props: { label: string }) => (
  <MenuItem accessibilityLabel={props.label}>
    <Text style={{ color: color.popoverForeground }}>{props.label}</Text>
  </MenuItem>
);

function Harness() {
  return (
    <View style={{ flex: 1, flexDirection: "column", gap: 8, padding: 8 }}>
      <Toolbar testID="toolbar" accessibilityLabel="编辑器工具栏">
        <ToolbarGroup accessibilityLabel="文本样式" testID="toolbar-marks">
          <ToolbarItem testID="toolbar-bold-item">
            <Toggle testID="toolbar-bold" label="加粗" onPressedChange={(pressed) => bold.set(pressed)} />
          </ToolbarItem>
          <ToolbarItem testID="toolbar-italic-item">
            <Toggle testID="toolbar-italic" label="斜体" />
          </ToolbarItem>
        </ToolbarGroup>
        <ToolbarSeparator testID="toolbar-separator" />
        <ToolbarGroup accessibilityLabel="历史">
          <ToolbarItem testID="toolbar-undo-item">
            <Button testID="toolbar-undo" label="撤销" size="sm" onPress={() => undo.update((count) => count + 1)} />
          </ToolbarItem>
          <ToolbarItem testID="toolbar-redo-item">
            <Button testID="toolbar-redo" label="重做" size="sm" disabled />
          </ToolbarItem>
        </ToolbarGroup>
      </Toolbar>
      <Text testID="toolbar-readout" style={{ fontSize: 12 }}>{`bold=${bold()} undo=${undo()}`}</Text>

      <Toolbar testID="toolbar-overflow-bar" accessibilityLabel="溢出工具栏">
        <ToolbarOverflow testID="toolbar-overflow" accessibilityLabel="更多操作">
          <Row label="清空格式" />
        </ToolbarOverflow>
      </Toolbar>
      <Toolbar testID="toolbar-overflow-disabled-bar" accessibilityLabel="溢出禁用工具栏" disabled>
        <ToolbarOverflow testID="toolbar-overflow-disabled" accessibilityLabel="更多操作">
          <Row label="清空格式" />
        </ToolbarOverflow>
      </Toolbar>
      <Toolbar testID="toolbar-disabled" accessibilityLabel="禁用工具栏" disabled>
        <ToolbarGroup accessibilityLabel="禁用组">
          <ToolbarItem>
            <Button testID="toolbar-disabled-button" label="不可用" size="sm" />
          </ToolbarItem>
        </ToolbarGroup>
      </Toolbar>

      <ItemGroup testID="item-group">
        <Item testID="item-row">
          <ItemMedia testID="item-media" variant="icon">
            <Text>K</Text>
          </ItemMedia>
          <ItemContent>
            <ItemTitle>模型配置</ItemTitle>
            <ItemDescription>本地推理已启用</ItemDescription>
          </ItemContent>
          <ItemActions>
            <Button testID="item-open" label="打开" size="sm" onPress={() => opened.update((count) => count + 1)} />
          </ItemActions>
        </Item>
        <ItemSeparator testID="item-separator" />
        <Item testID="item-row-plain" size="sm" selectable={false}>
          <ItemContent>
            <ItemTitle>工作区同步</ItemTitle>
            <ItemDescription>事件日志已追平</ItemDescription>
          </ItemContent>
        </Item>
      </ItemGroup>
      <Text testID="item-readout" style={{ fontSize: 12 }}>{`opened=${opened()}`}</Text>
    </View>
  );
}

mount(Harness);
