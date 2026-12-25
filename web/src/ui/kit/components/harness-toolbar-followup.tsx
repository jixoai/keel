// TUI harness · Toolbar follow-up (issue #466) — the folding and phone-target
// contract the P1 fix pins. Not a product screen: it exposes a narrow bar
// (180px, folding at any viewport) with a no-menu tool, an explicit
// `foldable={false}` tool and a complete overflow menu; a narrower bar whose
// tools all lack a menu row (nothing may fold, so the bar must wrap them and
// keep the trigger inside); plus a full-width bar whose tools and trigger must
// hold the 44px floor at 390.
import { mount, signal, Text, View } from "nsh";
import { color } from "../tokens";
import {
  Button,
  MenuItem,
  Toolbar,
  ToolbarGroup,
  ToolbarItem,
  ToolbarOverflow,
  ToolbarSeparator,
  Toggle,
} from "../index";

const chosen = signal(0);

/** A folded tool's overflow row: sg `MenuItem` with the label as its accessible
 * name and content (the caller owns the row's content in the overflow). */
const Row = (props: { label: string; testID?: string; onSelect?: () => void }) => (
  <MenuItem testID={props.testID} accessibilityLabel={props.label} onSelect={props.onSelect}>
    <Text style={{ color: color.popoverForeground }}>{props.label}</Text>
  </MenuItem>
);

function Harness() {
  return (
    <View style={{ flex: 1, flexDirection: "column", gap: 8, padding: 8 }}>
      {/* 180px: always narrower than its tools, so folding is deterministic. */}
      <Toolbar testID="followup-toolbar" accessibilityLabel="跟随工具栏" style={{ width: 180 }}>
        <ToolbarGroup accessibilityLabel="文本样式" priority={2}>
          <ToolbarItem priority={2} menu={<Row label="加粗菜单" testID="followup-bold-menu" onSelect={() => chosen.update((count) => count + 1)} />}>
            <Toggle testID="followup-bold" label="加粗" />
          </ToolbarItem>
          <ToolbarItem priority={2} menu={<Row label="斜体菜单" testID="followup-italic-menu" />}>
            <Toggle testID="followup-italic" label="斜体" />
          </ToolbarItem>
        </ToolbarGroup>
        <ToolbarSeparator />
        <ToolbarGroup accessibilityLabel="历史" priority={1}>
          <ToolbarItem priority={1} menu={<Row label="撤销菜单" testID="followup-undo-menu" />}>
            <Button testID="followup-undo" label="撤销" size="sm" />
          </ToolbarItem>
          <ToolbarItem priority={0} menu={<Row label="重做菜单" testID="followup-redo-menu" />}>
            <Button testID="followup-redo" label="重做" size="sm" />
          </ToolbarItem>
        </ToolbarGroup>
        {/* No `menu`: must never fold (it would vanish without a row). */}
        <ToolbarItem priority={-1} testID="followup-ruler-item">
          <Toggle testID="followup-ruler" label="标尺" />
        </ToolbarItem>
        {/* A menu but explicitly not foldable: must stay on the bar. */}
        <ToolbarItem priority={0} foldable={false} menu={<Row label="锁定菜单" testID="followup-lock-menu" />}>
          <Toggle testID="followup-lock" label="锁定" />
        </ToolbarItem>
        <ToolbarOverflow testID="followup-overflow" accessibilityLabel="更多操作" label="更多工具">
          <Row label="清空格式" testID="followup-clear-menu" onSelect={() => chosen.update((count) => count + 1)} />
        </ToolbarOverflow>
      </Toolbar>
      <Text testID="followup-readout" style={{ fontSize: 12 }}>{`chosen=${chosen()}`}</Text>

      {/* 180px and nothing to fold: a unit group of three no-menu tools (60px
          each) plus the trigger exceed the bar, so the bar itself must keep
          them inside (the fallback wraps) rather than pushing the trigger out
          of its box. The group has no foldable member, so it stays whole. */}
      <Toolbar testID="rigid-toolbar" accessibilityLabel="不可折叠工具栏" style={{ width: 180 }}>
        <ToolbarGroup accessibilityLabel="不可折叠组" testID="rigid-group">
          <ToolbarItem priority={2} testID="rigid-one-item" style={{ width: 60 }}>
            <Toggle testID="rigid-one" label="一" />
          </ToolbarItem>
          <ToolbarItem priority={1} testID="rigid-two-item" style={{ width: 60 }}>
            <Toggle testID="rigid-two" label="二" />
          </ToolbarItem>
          <ToolbarItem priority={0} testID="rigid-three-item" style={{ width: 60 }}>
            <Toggle testID="rigid-three" label="三" />
          </ToolbarItem>
        </ToolbarGroup>
        <ToolbarOverflow testID="rigid-overflow" accessibilityLabel="更多操作">
          <Row label="固定行" />
        </ToolbarOverflow>
      </Toolbar>

      {/* Full-width: at 390 every visible tool box and the trigger own a 44×44
          press target (the no-menu tool stays on the bar). */}
      <Toolbar testID="phone-toolbar" accessibilityLabel="手机工具栏" style={{ width: "100%" }}>
        <ToolbarGroup accessibilityLabel="手机工具">
          <ToolbarItem priority={2} testID="phone-bold-item" menu={<Row label="加粗菜单" />}>
            <Toggle testID="phone-bold" label="加粗" />
          </ToolbarItem>
          <ToolbarItem priority={1} testID="phone-italic-item" menu={<Row label="斜体菜单" />}>
            <Toggle testID="phone-italic" label="斜体" />
          </ToolbarItem>
        </ToolbarGroup>
        <ToolbarItem priority={0} testID="phone-ruler-item">
          <Button testID="phone-ruler" label="标尺" size="sm" />
        </ToolbarItem>
        <ToolbarOverflow testID="phone-overflow" accessibilityLabel="更多操作">
          <Row label="清空格式" />
        </ToolbarOverflow>
      </Toolbar>
      {/* A 44px point square: exactly 44 on a point layout, cell-quantized on
          the terminal target. The test uses it to skip pixel-only assertions
          there without reading the test process's own platform. */}
      <View testID="followup-probe" style={{ width: 44, height: 44 }} />
    </View>
  );
}

mount(Harness);
